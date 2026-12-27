package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
)

// flattenAddonDeployment refreshes the profile of an addon deployment from the profile that is
// attached to the cluster.
func flattenAddonDeployment(ctx context.Context, c *client.V1Client, state *addonDeploymentModel, profile *models.V1ClusterProfileTemplate, explicit explicitEmpty) diag.Diagnostics {
	var diags diag.Diagnostics

	priorProfiles, d := decodeAddonProfiles(ctx, state.ClusterProfile)
	diags.Append(d...)
	var priorPacks []clusterProfilePackModel
	var priorVariables types.Map
	hasPacksInConfig := false
	for _, p := range priorProfiles {
		packs, d := decodeClusterProfilePacks(ctx, p.Pack)
		diags.Append(d...)
		if len(packs) > 0 {
			hasPacksInConfig = true
			priorPacks = append(priorPacks, packs...)
		}
		if p.ID.ValueString() == profile.UID {
			priorVariables = p.Variables
		}
	}

	element := addonClusterProfileModel{
		ID:        types.StringValue(profile.UID),
		Name:      types.StringNull(),
		Variables: types.MapNull(types.StringType),
	}
	packList, d := encodeClusterProfilePacks(ctx, nil)
	diags.Append(d...)
	element.Pack = packList

	// Only flatten packs if user has defined them in config
	if hasPacksInConfig {
		packs, d := flattenAddonPacks(ctx, c, profile, priorPacks, explicit)
		diags.Append(d...)
		if diags.HasError() {
			return diags
		}
		element.Pack = packs
	}

	// Flatten profile variables
	if clusterUID := state.ClusterUID.ValueString(); clusterUID != "" {
		clusterVars, err := c.GetClusterVariables(clusterUID)
		if err == nil {
			// Find variables for this specific profile
			for _, clusterVar := range clusterVars {
				if clusterVar.ProfileUID != nil && *clusterVar.ProfileUID == profile.UID && clusterVar.Variables != nil {
					vars, d := addonVariablesFromAPI(ctx, priorVariables, clusterVar.Variables)
					diags.Append(d...)
					element.Variables = vars
					break
				}
			}
		}
	}

	set, d := encodeAddonProfiles(ctx, []addonClusterProfileModel{element})
	diags.Append(d...)
	state.ClusterProfile = set
	return diags
}

func flattenAddonPacks(ctx context.Context, c *client.V1Client, profile *models.V1ClusterProfileTemplate, priorPacks []clusterProfilePackModel, explicit explicitEmpty) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	manifestContent := make(map[string]map[string]string)
	for _, p := range profile.Packs {
		if p == nil || p.Name == nil || len(p.Manifests) == 0 {
			continue
		}
		content, err := c.GetClusterProfileManifestPack(profile.UID, *p.Name)
		if err != nil {
			addAPIError(&diags, err)
			return types.ListNull(types.ObjectType{AttrTypes: clusterProfilePackAttrTypes}), diags
		}
		if len(content) > 0 {
			byName := make(map[string]string)
			for _, co := range content {
				byName[co.Metadata.Name] = co.Spec.Published.Content
			}
			manifestContent[p.PackUID] = byName
		}
	}

	if !clusterProfilePacksRefreshable(priorPacks) {
		// SDK v2 skipped the refresh of the packs, and only that, when it could not convert
		// them to a request: see clusterProfilePacksRefreshable.
		list, d := nullEmptyClusterProfilePackValues(ctx, priorPacks, explicit)
		diags.Append(d...)
		return list, diags
	}
	priorByName := map[string]clusterProfilePackModel{}
	for _, p := range priorPacks {
		priorByName[p.Name.ValueString()] = p
	}
	packs := make([]clusterProfilePackModel, 0, len(profile.Packs))
	for _, ref := range profile.Packs {
		if ref == nil || ref.Name == nil {
			continue
		}
		p, d := flattenClusterProfilePack(ctx, c, ref, manifestContent, priorByName, explicit)
		diags.Append(d...)
		packs = append(packs, p)
	}
	list, d := encodeClusterProfilePacks(ctx, packs)
	diags.Append(d...)
	return list, diags
}

// addonVariablesFromAPI builds the variables for the state from the cluster variables API response.
func addonVariablesFromAPI(ctx context.Context, prior types.Map, apiVars []*models.V1SpectroClusterVariableResponse) (types.Map, diag.Diagnostics) {
	priorVars := map[string]string{}
	if !prior.IsNull() && !prior.IsUnknown() {
		_ = prior.ElementsAs(ctx, &priorVars, false)
	}
	vars := make(map[string]string)
	for _, v := range apiVars {
		if v.Name == nil {
			continue
		}
		name := *v.Name
		resolved := resolveProfileVariableValue(priorVars[name], v.Value, v.IsSensitive)
		if resolved != "" {
			vars[name] = resolved
			continue
		}
		// Import / first read: sensitive values are masked in the API and cannot be returned in cleartext.
		// Still record the variable name so import populates state; set the real value in Terraform config.
		if v.IsSensitive && priorVars[name] == "" && v.Value != "" {
			vars[name] = ""
		}
	}
	if len(vars) == 0 {
		// Nothing to report: an empty map stays empty if the configuration set it so.
		if !prior.IsNull() && !prior.IsUnknown() && len(prior.Elements()) == 0 {
			return prior, nil
		}
		return types.MapNull(types.StringType), nil
	}
	return types.MapValueFrom(ctx, types.StringType, vars)
}

// resolveAddonComputed fills in what Palette assigns and is still unknown after the profile was
// attached: the name, and the uids of the packs and manifests. What cannot be found becomes null.
func resolveAddonComputed(ctx context.Context, c *client.V1Client, plan *addonDeploymentModel) diag.Diagnostics {
	var diags diag.Diagnostics
	profiles, d := decodeAddonProfiles(ctx, plan.ClusterProfile)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}

	needed := false
	packsOf := make([][]clusterProfilePackModel, len(profiles))
	manifestsOf := make([][][]clusterProfileManifestModel, len(profiles))
	for i, profile := range profiles {
		packsOf[i], d = decodeClusterProfilePacks(ctx, profile.Pack)
		diags.Append(d...)
		manifestsOf[i] = make([][]clusterProfileManifestModel, len(packsOf[i]))
		for j, p := range packsOf[i] {
			if p.UID.IsUnknown() {
				needed = true
			}
			manifestsOf[i][j], d = decodeClusterProfileManifests(ctx, p.Manifest)
			diags.Append(d...)
			for _, m := range manifestsOf[i][j] {
				if m.UID.IsUnknown() {
					needed = true
				}
			}
		}
	}
	if diags.HasError() {
		return diags
	}

	var templates []*models.V1ClusterProfileTemplate
	if needed {
		cluster, err := c.GetCluster(plan.ClusterUID.ValueString())
		if err != nil || cluster == nil || cluster.Spec == nil {
			msg := "the cluster was not found"
			if err != nil {
				msg = err.Error()
			}
			diags.AddWarning("Unable to read the uids of the packs of the addon deployment", msg)
		} else {
			templates = cluster.Spec.ClusterProfileTemplates
		}
	}

	for i := range profiles {
		profiles[i].Name = types.StringNull()
		var refs []*models.V1PackRef
		for _, t := range templates {
			if t != nil && t.UID == profiles[i].ID.ValueString() {
				refs = t.Packs
				break
			}
		}
		for j := range packsOf[i] {
			ref := findPackRef(refs, packsOf[i][j].Name.ValueString(), "")
			if packsOf[i][j].UID.IsUnknown() {
				packsOf[i][j].UID = types.StringNull()
				if ref != nil {
					packsOf[i][j].UID = types.StringValue(ref.PackUID)
				}
			}
			for k := range manifestsOf[i][j] {
				if !manifestsOf[i][j][k].UID.IsUnknown() {
					continue
				}
				manifestsOf[i][j][k].UID = types.StringNull()
				if ref == nil {
					continue
				}
				for _, m := range ref.Manifests {
					if m != nil && m.Name == manifestsOf[i][j][k].Name.ValueString() {
						manifestsOf[i][j][k].UID = types.StringValue(m.UID)
						break
					}
				}
			}
			packsOf[i][j].Manifest, d = listOf(ctx, clusterProfileManifestAttrTypes, manifestsOf[i][j])
			diags.Append(d...)
		}
		profiles[i].Pack, d = encodeClusterProfilePacks(ctx, packsOf[i])
		diags.Append(d...)
	}
	plan.ClusterProfile, d = encodeAddonProfiles(ctx, profiles)
	diags.Append(d...)
	return diags
}
