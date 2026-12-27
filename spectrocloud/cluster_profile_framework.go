package spectrocloud

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"

	"github.com/spectrocloud/terraform-provider-spectrocloud/spectrocloud/schemas"
	spectypes "github.com/spectrocloud/terraform-provider-spectrocloud/types"
)

type clusterProfileModel struct {
	ID               types.String   `tfsdk:"id"`
	Name             types.String   `tfsdk:"name"`
	Version          types.String   `tfsdk:"version"`
	SkipDestroy      types.Bool     `tfsdk:"skip_destroy"`
	Context          types.String   `tfsdk:"context"`
	Tags             types.Set      `tfsdk:"tags"`
	Description      types.String   `tfsdk:"description"`
	Cloud            types.String   `tfsdk:"cloud"`
	Type             types.String   `tfsdk:"type"`
	ProfileVariables types.List     `tfsdk:"profile_variables"`
	Pack             types.List     `tfsdk:"pack"`
	Timeouts         timeouts.Value `tfsdk:"timeouts"`
}

type clusterProfileVariablesModel struct {
	Variable types.List `tfsdk:"variable"`
}

type clusterProfileVariableModel struct {
	Name         types.String `tfsdk:"name"`
	DisplayName  types.String `tfsdk:"display_name"`
	Format       types.String `tfsdk:"format"`
	Description  types.String `tfsdk:"description"`
	DefaultValue types.String `tfsdk:"default_value"`
	Regex        types.String `tfsdk:"regex"`
	Required     types.Bool   `tfsdk:"required"`
	Immutable    types.Bool   `tfsdk:"immutable"`
	IsSensitive  types.Bool   `tfsdk:"is_sensitive"`
	Hidden       types.Bool   `tfsdk:"hidden"`
	InputType    types.String `tfsdk:"input_type"`
	Options      types.List   `tfsdk:"options"`
}

type clusterProfileOptionModel struct {
	Default     types.Bool   `tfsdk:"default"`
	Description types.String `tfsdk:"description"`
	Label       types.String `tfsdk:"label"`
	Value       types.String `tfsdk:"value"`
}

type clusterProfilePackModel struct {
	UID          types.String `tfsdk:"uid"`
	Type         types.String `tfsdk:"type"`
	Name         types.String `tfsdk:"name"`
	RegistryUID  types.String `tfsdk:"registry_uid"`
	RegistryName types.String `tfsdk:"registry_name"`
	Tag          types.String `tfsdk:"tag"`
	Values       types.String `tfsdk:"values"`
	Manifest     types.List   `tfsdk:"manifest"`
}

type clusterProfileManifestModel struct {
	UID     types.String `tfsdk:"uid"`
	Name    types.String `tfsdk:"name"`
	Content types.String `tfsdk:"content"`
}

var (
	clusterProfileOptionAttrTypes = map[string]attr.Type{
		"default":     types.BoolType,
		"description": types.StringType,
		"label":       types.StringType,
		"value":       types.StringType,
	}
	clusterProfileVariableAttrTypes = map[string]attr.Type{
		"name":          types.StringType,
		"display_name":  types.StringType,
		"format":        types.StringType,
		"description":   types.StringType,
		"default_value": types.StringType,
		"regex":         types.StringType,
		"required":      types.BoolType,
		"immutable":     types.BoolType,
		"is_sensitive":  types.BoolType,
		"hidden":        types.BoolType,
		"input_type":    types.StringType,
		"options":       types.ListType{ElemType: types.ObjectType{AttrTypes: clusterProfileOptionAttrTypes}},
	}
	clusterProfileVariablesAttrTypes = map[string]attr.Type{
		"variable": types.ListType{ElemType: types.ObjectType{AttrTypes: clusterProfileVariableAttrTypes}},
	}
	clusterProfileManifestAttrTypes = map[string]attr.Type{
		"uid":     types.StringType,
		"name":    types.StringType,
		"content": types.StringType,
	}
	clusterProfilePackAttrTypes = map[string]attr.Type{
		"uid":           types.StringType,
		"type":          types.StringType,
		"name":          types.StringType,
		"registry_uid":  types.StringType,
		"registry_name": types.StringType,
		"tag":           types.StringType,
		"values":        types.StringType,
		"manifest":      types.ListType{ElemType: types.ObjectType{AttrTypes: clusterProfileManifestAttrTypes}},
	}
)

func decodeClusterProfilePacks(ctx context.Context, list types.List) ([]clusterProfilePackModel, diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var packs []clusterProfilePackModel
	diags := list.ElementsAs(ctx, &packs, false)
	return packs, diags
}

func encodeClusterProfilePacks(ctx context.Context, packs []clusterProfilePackModel) (types.List, diag.Diagnostics) {
	return listOf(ctx, clusterProfilePackAttrTypes, packs)
}

func decodeClusterProfileManifests(ctx context.Context, list types.List) ([]clusterProfileManifestModel, diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var manifests []clusterProfileManifestModel
	diags := list.ElementsAs(ctx, &manifests, false)
	return manifests, diags
}

func decodeClusterProfileOptions(ctx context.Context, list types.List) ([]clusterProfileOptionModel, diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var options []clusterProfileOptionModel
	diags := list.ElementsAs(ctx, &options, false)
	return options, diags
}

// decodeClusterProfileVariables returns the variables of the first (and only) profile_variables
// block.
func decodeClusterProfileVariables(ctx context.Context, list types.List) ([]clusterProfileVariableModel, diag.Diagnostics) {
	wrapper, ok, diags := firstElement[clusterProfileVariablesModel](ctx, list)
	if !ok || diags.HasError() || wrapper.Variable.IsNull() || wrapper.Variable.IsUnknown() {
		return nil, diags
	}
	var vars []clusterProfileVariableModel
	diags.Append(wrapper.Variable.ElementsAs(ctx, &vars, false)...)
	return vars, diags
}

// encodeClusterProfileVariables builds the profile_variables block: no variables is no block.
func encodeClusterProfileVariables(ctx context.Context, vars []clusterProfileVariableModel) (types.List, diag.Diagnostics) {
	if len(vars) == 0 {
		return listOf(ctx, clusterProfileVariablesAttrTypes, []clusterProfileVariablesModel{})
	}
	inner, diags := listOf(ctx, clusterProfileVariableAttrTypes, vars)
	if diags.HasError() {
		return types.ListNull(types.ObjectType{AttrTypes: clusterProfileVariablesAttrTypes}), diags
	}
	list, d := listOf(ctx, clusterProfileVariablesAttrTypes, []clusterProfileVariablesModel{{Variable: inner}})
	diags.Append(d...)
	return list, diags
}

// --- requests ---

func clusterProfileDescription(plan clusterProfileModel) string {
	return plan.Description.ValueString()
}

func toClusterProfileCreate(ctx context.Context, c *client.V1Client, plan clusterProfileModel) (*models.V1ClusterProfileEntity, diag.Diagnostics) {
	labels, diags := tagsFromSet(ctx, plan.Tags)
	entity := &models.V1ClusterProfileEntity{
		Metadata: &models.V1ObjectMeta{
			Name: plan.Name.ValueString(),
			Annotations: map[string]string{
				"description": clusterProfileDescription(plan),
			},
			Labels: labels,
		},
		Spec: &models.V1ClusterProfileEntitySpec{
			Template: &models.V1ClusterProfileTemplateDraft{
				CloudType: plan.Cloud.ValueString(),
				Type:      spectypes.Ptr(models.V1ProfileType(plan.Type.ValueString())),
			},
			Version: plan.Version.ValueString(),
		},
	}

	packs, d := decodeClusterProfilePacks(ctx, plan.Pack)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}
	entityPacks := make([]*models.V1PackManifestEntity, 0, len(packs))
	for _, p := range packs {
		pack, err := toClusterProfilePackCreate(ctx, c, p)
		if err != nil {
			diags.AddError(err.Error(), "")
			return nil, diags
		}
		entityPacks = append(entityPacks, pack)
	}
	entity.Spec.Template.Packs = entityPacks

	vars, d := toClusterProfileVariables(ctx, plan)
	diags.Append(d...)
	entity.Spec.Variables = vars
	return entity, diags
}

func (p clusterProfilePackModel) validationMap() map[string]interface{} {
	return map[string]interface{}{
		"uid":           p.UID.ValueString(),
		"name":          p.Name.ValueString(),
		"tag":           p.Tag.ValueString(),
		"registry_uid":  p.RegistryUID.ValueString(),
		"registry_name": p.RegistryName.ValueString(),
		"type":          p.Type.ValueString(),
	}
}

// resolveRegistryUID gives the uid of the registry of a pack that is configured with its name.
func resolveClusterProfileRegistryUID(c *client.V1Client, p clusterProfilePackModel) (string, error) {
	registryUID := p.RegistryUID.ValueString()
	registryName := p.RegistryName.ValueString()
	if registryName != "" && registryUID == "" {
		resolved, err := resolveRegistryNameToUID(c, registryName, p.Type.ValueString())
		if err != nil {
			return "", fmt.Errorf("pack %s: %w", p.Name.ValueString(), err)
		}
		registryUID = resolved
	}
	return registryUID, nil
}

func toClusterProfilePackCreate(ctx context.Context, c *client.V1Client, p clusterProfilePackModel) (*models.V1PackManifestEntity, error) {
	pName := p.Name.ValueString()
	pTag := p.Tag.ValueString()
	pUID := p.UID.ValueString()
	pType := models.V1PackType(p.Type.ValueString())

	// Validate pack UID or resolution fields
	if err := schemas.ValidatePackUIDOrResolutionFields(p.validationMap()); err != nil {
		return nil, err
	}

	// If registry_name is provided, resolve it to registry_uid
	pRegistryUID, err := resolveClusterProfileRegistryUID(c, p)
	if err != nil {
		return nil, err
	}

	switch pType {
	case models.V1PackTypeOci, models.V1PackTypeSpectro, models.V1PackTypeHelm:
		if pUID == "" {
			isSyncSupported, found := getRegistryIsSyncSupported(c, pRegistryUID, pType)
			if found && isSyncSupported {
				resolvedUID, err := resolvePackUID(c, pName, pTag, pRegistryUID)
				if err != nil {
					return nil, fmt.Errorf("failed to resolve pack UID for pack %s: %w", pName, err)
				}
				pUID = resolvedUID
			}
			// Else skip pack UID resolution when sync is not supported or registry not found
		}
	case models.V1PackTypeManifest:
		if pUID == "" {
			pUID = "spectro-manifest-pack"
		}
	}

	pack := &models.V1PackManifestEntity{
		Name:        spectypes.Ptr(pName),
		Tag:         pTag,
		RegistryUID: pRegistryUID,
		UID:         pUID,
		Type:        &pType,
		// UI strips a single newline, so we should do the same
		Values: strings.TrimSpace(p.Values.ValueString()),
	}

	manifests, diags := decodeClusterProfileManifests(ctx, p.Manifest)
	if diags.HasError() {
		return nil, fmt.Errorf("pack %s: cannot read the manifests", pName)
	}
	pack.Manifests = make([]*models.V1ManifestInputEntity, 0, len(manifests))
	for _, m := range manifests {
		pack.Manifests = append(pack.Manifests, &models.V1ManifestInputEntity{
			Content: strings.TrimSpace(m.Content.ValueString()),
			Name:    m.Name.ValueString(),
		})
	}
	return pack, nil
}

// toClusterProfileUpdate builds the update of the packs of a published profile. configPacks are
// the packs as configured: a uid that is not configured comes from the state, and may belong to
// the previous tag of the pack.
func toClusterProfileUpdate(ctx context.Context, c *client.V1Client, plan clusterProfileModel, cp *models.V1ClusterProfile, configPacks []clusterProfilePackModel) (*models.V1ClusterProfileUpdateEntity, diag.Diagnostics) {
	var diags diag.Diagnostics
	update := &models.V1ClusterProfileUpdateEntity{
		Metadata: &models.V1ObjectMeta{
			Name: plan.Name.ValueString(),
			UID:  plan.ID.ValueString(),
		},
		Spec: &models.V1ClusterProfileUpdateEntitySpec{
			Template: &models.V1ClusterProfileTemplateUpdate{
				Type: spectypes.Ptr(models.V1ProfileType(plan.Type.ValueString())),
			},
			Version: plan.Version.ValueString(),
		},
	}
	packs, d := decodeClusterProfilePacks(ctx, plan.Pack)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}
	update.Spec.Template.Packs = make([]*models.V1PackManifestUpdateEntity, 0, len(packs))
	for i, p := range packs {
		var configured *bool
		if len(configPacks) == len(packs) {
			v := !configPacks[i].UID.IsNull()
			configured = &v
		}
		pack, err := toClusterProfilePackUpdate(ctx, c, p, cp.Spec.Published.Packs, configured)
		if err != nil {
			diags.AddError(err.Error(), "")
			return nil, diags
		}
		update.Spec.Template.Packs = append(update.Spec.Template.Packs, pack)
	}
	return update, diags
}

func toClusterProfilePatch(ctx context.Context, plan clusterProfileModel) (*models.V1ProfileMetaEntity, diag.Diagnostics) {
	labels, diags := tagsFromSet(ctx, plan.Tags)
	return &models.V1ProfileMetaEntity{
		Metadata: &models.V1ObjectMetaInputEntity{
			Name: plan.Name.ValueString(),
			Annotations: map[string]string{
				"description": clusterProfileDescription(plan),
			},
			Labels: labels,
		},
		Spec: &models.V1ClusterProfileSpecEntity{
			Version: plan.Version.ValueString(),
		},
	}, diags
}

// findPackRef returns the profile's current pack with this name, and with this registry when both sides have one.
func findPackRef(packs []*models.V1PackRef, name, registryUID string) *models.V1PackRef {
	for _, ref := range packs {
		if ref == nil || ref.Name == nil || *ref.Name != name {
			continue
		}
		if registryUID != "" && ref.RegistryUID != "" && ref.RegistryUID != registryUID {
			continue
		}
		return ref
	}
	return nil
}

// toClusterProfilePackUpdate builds a pack for a cluster profile update. uidConfigured says whether the
// configuration sets pack.uid; nil means it is not known.
func toClusterProfilePackUpdate(ctx context.Context, c *client.V1Client, p clusterProfilePackModel, packs []*models.V1PackRef, uidConfigured *bool) (*models.V1PackManifestUpdateEntity, error) {
	pName := p.Name.ValueString()
	pTag := p.Tag.ValueString()
	pUID := p.UID.ValueString()
	pType := models.V1PackType(p.Type.ValueString())

	// Validate pack UID or resolution fields
	if err := schemas.ValidatePackUIDOrResolutionFields(p.validationMap()); err != nil {
		return nil, err
	}

	// Resolve registry_name to a registry UID, as create does.
	pRegistryUID, err := resolveClusterProfileRegistryUID(c, p)
	if err != nil {
		return nil, err
	}

	switch pType {
	case models.V1PackTypeOci, models.V1PackTypeSpectro, models.V1PackTypeHelm:
		// A uid the configuration does not set comes from state and may belong to the pack's previous tag (or to
		// another pack after a reorder). Use the profile's current UID only when this pack's name, registry and tag
		// are unchanged; otherwise resolve it below for the tag being sent.
		ref := findPackRef(packs, pName, pRegistryUID)
		switch {
		case uidConfigured == nil:
			if ref != nil && ref.Tag != pTag {
				pUID = ""
			}
		case !*uidConfigured:
			pUID = ""
			if ref != nil && ref.Tag == pTag {
				pUID = ref.PackUID
			}
		}
		if pUID == "" {
			isSyncSupported, found := getRegistryIsSyncSupported(c, pRegistryUID, pType)
			if found && isSyncSupported {
				resolvedUID, err := resolvePackUID(c, pName, pTag, pRegistryUID)
				if err != nil {
					return nil, fmt.Errorf("failed to resolve pack UID for pack %s: %w", pName, err)
				}
				pUID = resolvedUID
			}
			// Else skip pack UID resolution when sync is not supported or registry not found
		}
	case models.V1PackTypeManifest:
		if pUID == "" {
			// The plan has no uid while the pack changes: the pack keeps the uid it has in the profile.
			if ref := findPackRef(packs, pName, ""); ref != nil && ref.PackUID != "" {
				pUID = ref.PackUID
			} else {
				pUID = "spectro-manifest-pack"
			}
		}
	}

	pack := &models.V1PackManifestUpdateEntity{
		Name:        spectypes.Ptr(pName),
		Tag:         pTag,
		RegistryUID: pRegistryUID,
		UID:         pUID,
		Type:        &pType,
		// UI strips a single newline, so we should do the same
		Values: strings.TrimSpace(p.Values.ValueString()),
	}

	manifests, diags := decodeClusterProfileManifests(ctx, p.Manifest)
	if diags.HasError() {
		return nil, fmt.Errorf("pack %s: cannot read the manifests", pName)
	}
	pack.Manifests = make([]*models.V1ManifestRefUpdateEntity, 0, len(manifests))
	for _, m := range manifests {
		pack.Manifests = append(pack.Manifests, &models.V1ManifestRefUpdateEntity{
			Content: strings.TrimSpace(m.Content.ValueString()),
			Name:    spectypes.Ptr(m.Name.ValueString()),
			UID:     getManifestUID(m.Name.ValueString(), packs),
		})
	}
	return pack, nil
}

func getManifestUID(name string, packs []*models.V1PackRef) string {
	for _, pack := range packs {
		for _, manifest := range pack.Manifests {
			if manifest.Name == name {
				return manifest.UID
			}
		}
	}

	return ""
}

func toClusterProfileVariables(ctx context.Context, plan clusterProfileModel) ([]*models.V1Variable, diag.Diagnostics) {
	vars, diags := decodeClusterProfileVariables(ctx, plan.ProfileVariables)
	var out []*models.V1Variable
	for _, v := range vars {
		format := "string"
		if !v.Format.IsNull() && !v.Format.IsUnknown() {
			format = v.Format.ValueString()
		}
		inputType := "text"
		if !v.InputType.IsNull() && !v.InputType.IsUnknown() {
			inputType = v.InputType.ValueString()
		}
		options, d := decodeClusterProfileOptions(ctx, v.Options)
		diags.Append(d...)
		out = append(out, &models.V1Variable{
			DefaultValue: v.DefaultValue.ValueString(),
			Description:  v.Description.ValueString(),
			DisplayName:  v.DisplayName.ValueString(),
			Format:       spectypes.Ptr(models.V1VariableFormat(format)),
			Hidden:       v.Hidden.ValueBool(),
			Immutable:    v.Immutable.ValueBool(),
			Name:         StringPtr(v.Name.ValueString()),
			Regex:        v.Regex.ValueString(),
			IsSensitive:  v.IsSensitive.ValueBool(),
			Required:     v.Required.ValueBool(),
			InputType:    spectypes.Ptr(models.V1VariableInputType(inputType)),
			Options:      toVariableOptions(options),
		})
	}
	return out, diags
}

// toVariableOptions converts the options of a variable to the API; the default flag is computed,
// and is only known for an option that is already in the state.
func toVariableOptions(options []clusterProfileOptionModel) []*models.V1VariableOption {
	if len(options) == 0 {
		return nil
	}
	out := make([]*models.V1VariableOption, 0, len(options))
	for _, o := range options {
		out = append(out, &models.V1VariableOption{
			Value:       spectypes.Ptr(o.Value.ValueString()),
			Label:       o.Label.ValueString(),
			Description: o.Description.ValueString(),
			Default:     o.Default.ValueBool(),
		})
	}
	return out
}

// addNewProfileVariablesFromConfig registers, via PATCH, any profile_variables in the plan that
// the cloned profile doesn't already have. This is always safe to run immediately after clone:
// it only ever adds variables, never removes ones the cloned pack's (not-yet-overwritten)
// content might still reference.
func addNewProfileVariablesFromConfig(ctx context.Context, c *client.V1Client, plan clusterProfileModel, uid string) error {
	desired, existingNames, err := desiredAndExistingProfileVariableNames(ctx, c, plan, uid)
	if err != nil || desired == nil {
		return err
	}

	var newVars []*models.V1Variable
	for _, v := range desired {
		if v.Name == nil {
			continue
		}
		if _, ok := existingNames[*v.Name]; !ok {
			newVars = append(newVars, v)
		}
	}
	if len(newVars) == 0 {
		return nil
	}
	return c.PatchProfileVariables(&models.V1Variables{Variables: newVars}, uid)
}

// pruneProfileVariablesToConfig replaces the profile's full variable set with exactly what the
// plan declares, via PUT -- dropping any variable a clone source had that the configuration no
// longer declares. It must run AFTER the new pack content has been pushed: removing a variable
// while the pack content still references it fails the server-side validation.
func pruneProfileVariablesToConfig(ctx context.Context, c *client.V1Client, plan clusterProfileModel, uid string) error {
	desired, _, err := desiredAndExistingProfileVariableNames(ctx, c, plan, uid)
	if err != nil || desired == nil {
		return err
	}
	return c.UpdateProfileVariables(&models.V1Variables{Variables: desired}, uid)
}

// desiredAndExistingProfileVariableNames returns the profile_variables the plan declares, and the
// set of variable names already present on uid. Returns (nil, nil, nil) when there's nothing to
// reconcile: no profile_variables block.
func desiredAndExistingProfileVariableNames(ctx context.Context, c *client.V1Client, plan clusterProfileModel, uid string) ([]*models.V1Variable, map[string]struct{}, error) {
	desired, diags := toClusterProfileVariables(ctx, plan)
	if diags.HasError() {
		return nil, nil, fmt.Errorf("cannot read profile_variables: %s", diags.Errors()[0].Summary())
	}
	if len(desired) == 0 {
		return nil, nil, nil
	}

	existing, err := c.GetProfileVariables(uid)
	if err != nil {
		return nil, nil, err
	}
	existingNames := make(map[string]struct{}, len(existing))
	for _, v := range existing {
		if v != nil && v.Name != nil {
			existingNames[*v.Name] = struct{}{}
		}
	}
	return desired, existingNames, nil
}

// getRegistryIsSyncSupported returns (isSyncSupported, found). Resolve pack UID only when found and isSyncSupported is true.
func getRegistryIsSyncSupported(c *client.V1Client, registryUID string, packType models.V1PackType) (isSyncSupported bool, found bool) {
	if registryUID == "" {
		return false, false
	}
	var status *models.V1RegistrySyncStatus
	var err error
	switch packType {
	case models.V1PackTypeHelm:
		status, err = c.GetHelmRegistrySyncStatus(registryUID)
	case models.V1PackTypeOci:
		status, err = getOciRegistrySyncStatusByUID(c, registryUID)
	case models.V1PackTypeSpectro:
		status, err = c.GetPackRegistrySyncStatus(registryUID)
	default:
		return false, false
	}
	if err != nil || status == nil {
		return false, false
	}
	return status.IsSyncSupported, true
}

// getOciRegistrySyncStatusByUID returns the sync status of an OCI registry known only by UID. Basic and
// ECR registries (Palette Registry is ECR-type) have separate sync-status endpoints, and each returns 404
// for a registry of the other type, so try basic first and fall back to ECR.
func getOciRegistrySyncStatusByUID(c *client.V1Client, registryUID string) (*models.V1RegistrySyncStatus, error) {
	status, basicErr := c.GetOciBasicRegistrySyncStatus(registryUID)
	if basicErr == nil && status != nil {
		return status, nil
	}
	status, ecrErr := c.GetOciEcrRegistrySyncStatus(registryUID)
	if ecrErr == nil && status != nil {
		return status, nil
	}
	return nil, fmt.Errorf("sync status for OCI registry %s: basic: %v; ecr: %v", registryUID, basicErr, ecrErr)
}

// resolvePackUID resolves the pack UID based on name, tag, and registry_uid
func resolvePackUID(c *client.V1Client, name, tag, registryUID string) (string, error) {
	if name == "" || tag == "" || registryUID == "" {
		return "", fmt.Errorf("name, tag, and registry_uid are all required for pack resolution")
	}

	// Get pack versions by name and registry
	packVersions, err := c.GetPacksByNameAndRegistry(name, registryUID)
	if err != nil {
		return "", fmt.Errorf("failed to get pack versions for name %s in registry %s: %w", name, registryUID, err)
	}

	if packVersions == nil || len(packVersions.Tags) == 0 {
		return "", fmt.Errorf("no pack found with name %s in registry %s", name, registryUID)
	}

	// Find the pack with matching tag/version
	for _, packTag := range packVersions.Tags {
		if packTag.Version == tag {
			return packTag.PackUID, nil
		}
	}

	return "", fmt.Errorf("no pack found with name %s, tag %s in registry %s", name, tag, registryUID)
}

// --- comparisons ---

type canonicalClusterProfilePack struct {
	Name, Tag, Type, Values, RegistryUID, RegistryName string
	Manifests                                          []canonicalClusterProfileManifest
}

type canonicalClusterProfileManifest struct{ Name, Content string }

// canonicalClusterProfilePacks reduces the packs to what a user would consider an edit: values
// and manifest content are compared without surrounding whitespace, and the uid, which is
// computed, is left out.
func canonicalClusterProfilePacks(ctx context.Context, packs []clusterProfilePackModel) []canonicalClusterProfilePack {
	out := make([]canonicalClusterProfilePack, 0, len(packs))
	for _, p := range packs {
		packType := p.Type.ValueString()
		if packType == "" {
			packType = "spectro"
		}
		manifests, _ := decodeClusterProfileManifests(ctx, p.Manifest)
		cms := make([]canonicalClusterProfileManifest, 0, len(manifests))
		for _, m := range manifests {
			cms = append(cms, canonicalClusterProfileManifest{
				Name:    m.Name.ValueString(),
				Content: strings.TrimSpace(m.Content.ValueString()),
			})
		}
		out = append(out, canonicalClusterProfilePack{
			Name:         p.Name.ValueString(),
			Tag:          p.Tag.ValueString(),
			Type:         packType,
			Values:       strings.TrimSpace(p.Values.ValueString()),
			RegistryUID:  p.RegistryUID.ValueString(),
			RegistryName: p.RegistryName.ValueString(),
			Manifests:    cms,
		})
	}
	return out
}

type canonicalClusterProfileVariable struct {
	Name, DisplayName, Description, Format, DefaultValue, Regex, InputType string
	Required, Immutable, Hidden, IsSensitive                               bool
	Options                                                                []canonicalClusterProfileOption
}

type canonicalClusterProfileOption struct{ Description, Label, Value string }

// canonicalClusterProfileVariables reduces the variables to what a user would consider an edit:
// the format and the input type have defaults the API may return as empty, and the default flag
// of an option is computed.
func canonicalClusterProfileVariables(ctx context.Context, vars []clusterProfileVariableModel) []canonicalClusterProfileVariable {
	out := make([]canonicalClusterProfileVariable, 0, len(vars))
	for _, v := range vars {
		format := v.Format.ValueString()
		if format == "" {
			format = "string"
		}
		inputType := v.InputType.ValueString()
		if inputType == "" {
			inputType = "text"
		}
		options, _ := decodeClusterProfileOptions(ctx, v.Options)
		cos := make([]canonicalClusterProfileOption, 0, len(options))
		for _, o := range options {
			cos = append(cos, canonicalClusterProfileOption{
				Description: o.Description.ValueString(),
				Label:       o.Label.ValueString(),
				Value:       o.Value.ValueString(),
			})
		}
		out = append(out, canonicalClusterProfileVariable{
			Name:         v.Name.ValueString(),
			DisplayName:  v.DisplayName.ValueString(),
			Description:  v.Description.ValueString(),
			Format:       format,
			DefaultValue: v.DefaultValue.ValueString(),
			Regex:        v.Regex.ValueString(),
			InputType:    inputType,
			Required:     v.Required.ValueBool(),
			Immutable:    v.Immutable.ValueBool(),
			Hidden:       v.Hidden.ValueBool(),
			IsSensitive:  v.IsSensitive.ValueBool(),
			Options:      cos,
		})
	}
	return out
}

// clusterProfilePacksChanged compares the packs as configured: the uids are computed, so only a
// uid that is set, and differs from the state, is a change, and a value or manifest content that
// only differs in surrounding whitespace is not a change.
func clusterProfilePacksChanged(ctx context.Context, plan, state types.List) (bool, diag.Diagnostics) {
	planPacks, diags := decodeClusterProfilePacks(ctx, plan)
	statePacks, d := decodeClusterProfilePacks(ctx, state)
	diags.Append(d...)
	if diags.HasError() {
		return false, diags
	}
	if len(planPacks) != len(statePacks) {
		return true, diags
	}
	for i := range planPacks {
		if !planPacks[i].UID.IsUnknown() && !planPacks[i].UID.Equal(statePacks[i].UID) {
			return true, diags
		}
	}
	a, b := canonicalClusterProfilePacks(ctx, planPacks), canonicalClusterProfilePacks(ctx, statePacks)
	return !equalCanonicalPacks(a, b), diags
}

func equalCanonicalPacks(a, b []canonicalClusterProfilePack) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.Name != y.Name || x.Tag != y.Tag || x.Type != y.Type || x.Values != y.Values ||
			x.RegistryUID != y.RegistryUID || x.RegistryName != y.RegistryName || len(x.Manifests) != len(y.Manifests) {
			return false
		}
		for j := range x.Manifests {
			if x.Manifests[j] != y.Manifests[j] {
				return false
			}
		}
	}
	return true
}

// --- refresh ---

// resolveClusterProfileComputed fills in what Palette assigns and is still unknown after a
// profile was created or updated: the uids of the packs and manifests, and the default flag of
// the variable options. What cannot be found becomes null, with a warning.
func resolveClusterProfileComputed(ctx context.Context, c *client.V1Client, plan *clusterProfileModel) diag.Diagnostics {
	var diags diag.Diagnostics
	packs, d := decodeClusterProfilePacks(ctx, plan.Pack)
	diags.Append(d...)
	manifestsOf := make([][]clusterProfileManifestModel, len(packs))
	unknownPacks := false
	for i, p := range packs {
		if p.UID.IsUnknown() {
			unknownPacks = true
		}
		manifestsOf[i], d = decodeClusterProfileManifests(ctx, p.Manifest)
		diags.Append(d...)
		for _, m := range manifestsOf[i] {
			if m.UID.IsUnknown() {
				unknownPacks = true
			}
		}
	}
	vars, d := decodeClusterProfileVariables(ctx, plan.ProfileVariables)
	diags.Append(d...)
	optionsOf := make([][]clusterProfileOptionModel, len(vars))
	unknownOptions := false
	for i, v := range vars {
		optionsOf[i], d = decodeClusterProfileOptions(ctx, v.Options)
		diags.Append(d...)
		for _, o := range optionsOf[i] {
			if o.Default.IsUnknown() {
				unknownOptions = true
			}
		}
	}
	if diags.HasError() || (!unknownPacks && !unknownOptions) {
		return diags
	}
	id := plan.ID.ValueString()

	if unknownPacks {
		var refs []*models.V1PackRef
		cp, err := c.GetClusterProfile(id)
		if err != nil || cp == nil || cp.Spec == nil || cp.Spec.Published == nil {
			msg := "the profile has no published version"
			if err != nil {
				msg = err.Error()
			}
			diags.AddWarning("Unable to read the uids of the packs of the cluster profile", msg)
		} else {
			refs = cp.Spec.Published.Packs
		}
		for i := range packs {
			var ref *models.V1PackRef
			if i < len(refs) && refs[i] != nil && refs[i].Name != nil && *refs[i].Name == packs[i].Name.ValueString() {
				ref = refs[i]
			} else {
				ref = findPackRef(refs, packs[i].Name.ValueString(), packs[i].RegistryUID.ValueString())
			}
			if packs[i].UID.IsUnknown() {
				packs[i].UID = types.StringNull()
				if ref != nil {
					packs[i].UID = types.StringValue(ref.PackUID)
				}
			}
			for j := range manifestsOf[i] {
				if !manifestsOf[i][j].UID.IsUnknown() {
					continue
				}
				manifestsOf[i][j].UID = types.StringNull()
				if ref == nil {
					continue
				}
				for _, m := range ref.Manifests {
					if m != nil && m.Name == manifestsOf[i][j].Name.ValueString() {
						manifestsOf[i][j].UID = types.StringValue(m.UID)
						break
					}
				}
			}
			packs[i].Manifest, d = listOf(ctx, clusterProfileManifestAttrTypes, manifestsOf[i])
			diags.Append(d...)
		}
		plan.Pack, d = encodeClusterProfilePacks(ctx, packs)
		diags.Append(d...)
	}

	if unknownOptions {
		apiVars, err := c.GetProfileVariables(id)
		if err != nil {
			diags.AddWarning("Unable to read the variables of the cluster profile", err.Error())
		}
		apiOptions := map[string]bool{}
		for _, v := range apiVars {
			if v == nil || v.Name == nil {
				continue
			}
			for _, o := range v.Options {
				if o != nil && o.Value != nil {
					apiOptions[*v.Name+"\x00"+*o.Value] = o.Default
				}
			}
		}
		for i := range vars {
			for j := range optionsOf[i] {
				if !optionsOf[i][j].Default.IsUnknown() {
					continue
				}
				optionsOf[i][j].Default = types.BoolValue(apiOptions[vars[i].Name.ValueString()+"\x00"+optionsOf[i][j].Value.ValueString()])
			}
			vars[i].Options, d = listOf(ctx, clusterProfileOptionAttrTypes, optionsOf[i])
			diags.Append(d...)
		}
		plan.ProfileVariables, d = encodeClusterProfileVariables(ctx, vars)
		diags.Append(d...)
	}
	return diags
}

// flattenClusterProfile refreshes the state from the profile. The description and the context are
// not returned by the API as such and stay as they are.
func flattenClusterProfile(ctx context.Context, c *client.V1Client, state *clusterProfileModel, cp *models.V1ClusterProfile, explicit explicitEmpty) diag.Diagnostics {
	var diags diag.Diagnostics
	published := cp.Spec.Published

	state.Cloud = types.StringValue(published.CloudType)
	state.Type = types.StringValue(string(published.Type))
	state.Version = types.StringValue(published.ProfileVersion)

	tags, d := tagsToSet(ctx, cp.Metadata.Labels, state.Tags)
	diags.Append(d...)
	state.Tags = tags

	// The content of the manifests of the packs.
	manifestContent := make(map[string]map[string]string)
	for _, p := range published.Packs {
		if p == nil || p.Name == nil || len(p.Manifests) == 0 {
			continue
		}
		content, err := c.GetClusterProfileManifestPack(state.ID.ValueString(), *p.Name)
		if err != nil {
			addAPIError(&diags, err)
			return diags
		}
		if len(content) > 0 {
			byName := make(map[string]string)
			for _, co := range content {
				byName[co.Metadata.Name] = co.Spec.Published.Content
			}
			manifestContent[p.PackUID] = byName
		}
	}

	state.Name = types.StringValue(cp.Metadata.Name)

	profileVariables, err := c.GetProfileVariables(state.ID.ValueString())
	if err != nil {
		addAPIError(&diags, err)
		return diags
	}
	vars, d := flattenClusterProfileVariables(ctx, state, profileVariables, explicit)
	diags.Append(d...)
	state.ProfileVariables = vars

	priorPacks, d := decodeClusterProfilePacks(ctx, state.Pack)
	diags.Append(d...)
	if !clusterProfilePacksRefreshable(priorPacks) {
		// SDK v2 skipped the refresh of the packs, and only that, when it could not convert
		// them to a request: see clusterProfilePacksRefreshable. The packs stay as they are,
		// except that the empty strings SDK v2 stored for what is not set become null.
		normalised, d := nullEmptyClusterProfilePackValues(ctx, priorPacks, explicit)
		diags.Append(d...)
		state.Pack = normalised
		return diags
	}
	priorByName := map[string]clusterProfilePackModel{}
	for _, p := range priorPacks {
		priorByName[p.Name.ValueString()] = p
	}
	packs := make([]clusterProfilePackModel, 0, len(published.Packs))
	for _, ref := range published.Packs {
		if ref == nil || ref.Name == nil {
			continue
		}
		p, d := flattenClusterProfilePack(ctx, c, ref, manifestContent, priorByName, explicit)
		diags.Append(d...)
		packs = append(packs, p)
	}
	list, d := encodeClusterProfilePacks(ctx, packs)
	diags.Append(d...)
	state.Pack = list
	return diags
}

// clusterProfilePacksRefreshable reports whether Read refreshes the packs from Palette. SDK v2
// converted the packs of the state to a request first, and when that failed it returned without
// refreshing them. The conversion fails for a pack that has both registry_uid and registry_name,
// and for a pack that is not a manifest pack, has no uid and does not give a tag and a registry.
func clusterProfilePacksRefreshable(packs []clusterProfilePackModel) bool {
	for _, p := range packs {
		if p.RegistryUID.ValueString() != "" && p.RegistryName.ValueString() != "" {
			return false
		}
		if p.Type.ValueString() == "manifest" || p.UID.ValueString() != "" {
			continue
		}
		if p.Name.ValueString() == "" || p.Tag.ValueString() == "" ||
			(p.RegistryUID.ValueString() == "" && p.RegistryName.ValueString() == "") {
			return false
		}
	}
	return true
}

// nullEmptyClusterProfilePackValues turns the optional values of the packs that are "" into
// null, unless the configuration set them that way.
func nullEmptyClusterProfilePackValues(ctx context.Context, packs []clusterProfilePackModel, explicit explicitEmpty) (types.List, diag.Diagnostics) {
	out := make([]clusterProfilePackModel, len(packs))
	for i, p := range packs {
		key := "pack." + p.Name.ValueString() + "."
		p.RegistryUID = explicit.refreshString(key+"registry_uid", p.RegistryUID, p.RegistryUID.ValueString())
		p.RegistryName = explicit.refreshString(key+"registry_name", p.RegistryName, p.RegistryName.ValueString())
		p.Tag = explicit.refreshString(key+"tag", p.Tag, p.Tag.ValueString())
		p.Values = explicit.refreshString(key+"values", p.Values, p.Values.ValueString())
		out[i] = p
	}
	return encodeClusterProfilePacks(ctx, out)
}

func flattenClusterProfilePack(ctx context.Context, c *client.V1Client, ref *models.V1PackRef, manifestContent map[string]map[string]string, priorByName map[string]clusterProfilePackModel, explicit explicitEmpty) (clusterProfilePackModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	name := *ref.Name
	prior, hasPrior := priorByName[name]
	key := "pack." + name + "."

	p := clusterProfilePackModel{
		UID:          types.StringValue(ref.PackUID),
		Name:         types.StringValue(name),
		RegistryUID:  types.StringNull(),
		RegistryName: types.StringNull(),
	}

	// Registry: report the name or the uid, whichever the configuration used.
	usesRegistryName := hasPrior && prior.RegistryName.ValueString() != ""
	usesRegistryUID := hasPrior && prior.RegistryUID.ValueString() != ""
	if usesRegistryName || usesRegistryUID {
		registryUID := c.GetPackRegistry(ref.PackUID, ref.Type)
		if registryUID != "" {
			if usesRegistryName {
				registryName, err := resolveRegistryUIDToName(c, registryUID)
				if err == nil && registryName != "" {
					p.RegistryName = types.StringValue(registryName)
				} else {
					// Fall back to the UID if name resolution fails
					p.RegistryUID = types.StringValue(registryUID)
				}
			} else {
				p.RegistryUID = types.StringValue(registryUID)
			}
		}
	}

	p.Tag = explicit.refreshString(key+"tag", prior.Tag, ref.Tag)
	// Palette strips the trailing newline the UI strips too, so a value that only differs in
	// surrounding whitespace is kept.
	if hasPrior && !prior.Values.IsNull() && !prior.Values.IsUnknown() && strings.TrimSpace(prior.Values.ValueString()) == strings.TrimSpace(ref.Values) {
		p.Values = prior.Values
	} else {
		p.Values = explicit.refreshString(key+"values", prior.Values, ref.Values)
	}
	switch {
	case ref.Type != "":
		p.Type = types.StringValue(ref.Type)
	case hasPrior && !prior.Type.IsNull() && !prior.Type.IsUnknown():
		p.Type = prior.Type
	default:
		p.Type = types.StringValue("spectro")
	}

	priorManifests, d := decodeClusterProfileManifests(ctx, prior.Manifest)
	diags.Append(d...)
	manifests := []clusterProfileManifestModel{}
	if content, ok := manifestContent[ref.PackUID]; ok {
		for _, m := range ref.Manifests {
			if m == nil {
				continue
			}
			text := content[m.Name]
			for _, pm := range priorManifests {
				if pm.Name.ValueString() == m.Name && !pm.Content.IsNull() && !pm.Content.IsUnknown() &&
					strings.TrimSpace(pm.Content.ValueString()) == strings.TrimSpace(text) {
					text = pm.Content.ValueString()
					break
				}
			}
			manifests = append(manifests, clusterProfileManifestModel{
				UID:     types.StringValue(m.UID),
				Name:    types.StringValue(m.Name),
				Content: types.StringValue(text),
			})
		}
	}
	list, d := listOf(ctx, clusterProfileManifestAttrTypes, manifests)
	diags.Append(d...)
	p.Manifest = list
	return p, diags
}

// flattenClusterProfileVariables refreshes the profile_variables block from the variables of the
// profile. The variables are put in the order of the state, and only the ones that the state
// has, unless it has none.
func flattenClusterProfileVariables(ctx context.Context, state *clusterProfileModel, apiVars []*models.V1Variable, explicit explicitEmpty) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	priorVars, d := decodeClusterProfileVariables(ctx, state.ProfileVariables)
	diags.Append(d...)
	if len(apiVars) == 0 {
		list, d := encodeClusterProfileVariables(ctx, nil)
		diags.Append(d...)
		return list, diags
	}

	priorByName := map[string]clusterProfileVariableModel{}
	for _, v := range priorVars {
		priorByName[v.Name.ValueString()] = v
	}

	flatten := func(v *models.V1Variable) clusterProfileVariableModel {
		name := String(v.Name)
		prior := priorByName[name]
		key := "profile_variables.variable." + name + "."
		out := clusterProfileVariableModel{
			Name:        types.StringValue(name),
			DisplayName: types.StringValue(v.DisplayName),
			Description: explicit.refreshString(key+"description", prior.Description, v.Description),
			// The API masks default_value whenever the variable is sensitive, so writing it
			// straight to state would clobber the real value on every refresh.
			DefaultValue: explicit.refreshString(key+"default_value", prior.DefaultValue,
				resolveProfileVariableValue(prior.DefaultValue.ValueString(), v.DefaultValue, v.IsSensitive)),
			Regex:       explicit.refreshString(key+"regex", prior.Regex, v.Regex),
			Required:    explicit.refreshBool(key+"required", prior.Required, v.Required),
			Immutable:   explicit.refreshBool(key+"immutable", prior.Immutable, v.Immutable),
			Hidden:      explicit.refreshBool(key+"hidden", prior.Hidden, v.Hidden),
			IsSensitive: explicit.refreshBool(key+"is_sensitive", prior.IsSensitive, v.IsSensitive),
		}
		switch {
		case v.Format != nil && *v.Format != "":
			out.Format = types.StringValue(string(*v.Format))
		case !prior.Format.IsNull() && !prior.Format.IsUnknown():
			out.Format = prior.Format
		default:
			out.Format = types.StringValue("string")
		}
		if v.InputType != nil {
			out.InputType = types.StringValue(string(*v.InputType))
		} else {
			out.InputType = types.StringValue("text")
		}

		priorOptions, d := decodeClusterProfileOptions(ctx, prior.Options)
		diags.Append(d...)
		options := []clusterProfileOptionModel{}
		for _, o := range v.Options {
			if o == nil {
				continue
			}
			value := String(o.Value)
			priorOption := clusterProfileOptionModel{}
			for _, po := range priorOptions {
				if po.Value.ValueString() == value {
					priorOption = po
					break
				}
			}
			options = append(options, clusterProfileOptionModel{
				Default:     types.BoolValue(o.Default),
				Description: explicit.refreshString(key+"option."+value+".description", priorOption.Description, o.Description),
				Label:       types.StringValue(o.Label),
				Value:       types.StringValue(value),
			})
		}
		out.Options, d = listOf(ctx, clusterProfileOptionAttrTypes, options)
		diags.Append(d...)
		return out
	}

	var sorted []clusterProfileVariableModel
	if len(priorVars) > 0 {
		for _, pv := range priorVars {
			for _, v := range apiVars {
				if v != nil && pv.Name.ValueString() == String(v.Name) {
					sorted = append(sorted, flatten(v))
				}
			}
		}
	} else {
		for _, v := range apiVars {
			if v != nil {
				sorted = append(sorted, flatten(v))
			}
		}
	}
	list, d := encodeClusterProfileVariables(ctx, sorted)
	diags.Append(d...)
	return list, diags
}
