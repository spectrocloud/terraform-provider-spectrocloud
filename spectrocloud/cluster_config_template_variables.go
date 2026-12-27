package spectrocloud

import (
	"context"
	"fmt"
	"log"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
)

// Variable handling for spectrocloud_cluster_config_template.
//
// The template document can hold variables Terraform does not manage: Hubble
// adds every profile variable for a cluster when it is created from or
// attached to the template, and the UI assigns values per cluster. To keep
// that from showing as drift or being wiped:
//   - Read keeps only the variable names already in state for each profile
//     (everything on import, or when state holds none for that profile).
//   - "cluster"-strategy values are read from the per-cluster assignments
//     (assignedValue), because the template document does not carry them.
//   - A profile written without variables carries the variables stored for
//     the same profile (plan modifier carryStoredTemplateVariables): in SDK v2
//     the attribute was Optional+Computed, which a Framework block cannot be.
//   - Structural changes go through the profiles PUT, merged with the
//     unmanaged variables already on the template.
//   - Each changed "cluster"-strategy value goes through its own variables
//     PATCH, the same call the UI makes.

const (
	clusterTemplateAssignStrategyAll     = "all"
	clusterTemplateAssignStrategyCluster = "cluster"
)

// templateVariable is one cluster_profile.variables element in plain form.
type templateVariable struct {
	Name           string
	Value          string
	AssignStrategy string
	ClusterIDs     []string // sorted
}

// templateProfiles maps profile id -> variable name -> variable.
type templateProfiles map[string]map[string]templateVariable

// clusterTemplateVariablePatch is one per-variable PATCH request.
type clusterTemplateVariablePatch struct {
	ProfileUID string
	Name       string
	Value      string
	ClusterIDs []string
}

// clusterTemplateProfileModel is one cluster_profile block.
type clusterTemplateProfileModel struct {
	ID        types.String `tfsdk:"id"`
	Variables types.Set    `tfsdk:"variables"`
}

// clusterTemplateVariableModel is one cluster_profile.variables block.
type clusterTemplateVariableModel struct {
	Name           types.String `tfsdk:"name"`
	Value          types.String `tfsdk:"value"`
	AssignStrategy types.String `tfsdk:"assign_strategy"`
	ClusterIDs     types.Set    `tfsdk:"cluster_ids"`
}

var (
	clusterTemplateVariableAttrTypes = map[string]attr.Type{
		"name":            types.StringType,
		"value":           types.StringType,
		"assign_strategy": types.StringType,
		"cluster_ids":     types.SetType{ElemType: types.StringType},
	}
	clusterTemplateProfileAttrTypes = map[string]attr.Type{
		"id":        types.StringType,
		"variables": types.SetType{ElemType: types.ObjectType{AttrTypes: clusterTemplateVariableAttrTypes}},
	}
)

// templateVariableFromModel converts a variable block to its plain form.
func templateVariableFromModel(ctx context.Context, m clusterTemplateVariableModel) templateVariable {
	tv := templateVariable{Name: m.Name.ValueString(), Value: m.Value.ValueString(), AssignStrategy: m.AssignStrategy.ValueString()}
	if tv.AssignStrategy == "" {
		tv.AssignStrategy = clusterTemplateAssignStrategyAll
	}
	tv.ClusterIDs, _ = stringsFromSet(ctx, m.ClusterIDs)
	if len(tv.ClusterIDs) == 0 {
		tv.ClusterIDs = nil
	}
	sort.Strings(tv.ClusterIDs)
	return tv
}

// templateProfilesFromSet converts a cluster_profile set into templateProfiles.
// Every profile id is present, even when it has no variables.
func templateProfilesFromSet(ctx context.Context, set types.Set) (templateProfiles, diag.Diagnostics) {
	out := templateProfiles{}
	profiles, diags := decodeSet[clusterTemplateProfileModel](ctx, set)
	for _, p := range profiles {
		vars := map[string]templateVariable{}
		variables, d := decodeSet[clusterTemplateVariableModel](ctx, p.Variables)
		diags.Append(d...)
		for _, v := range variables {
			tv := templateVariableFromModel(ctx, v)
			vars[tv.Name] = tv
		}
		out[p.ID.ValueString()] = vars
	}
	return out, diags
}

// toClusterTemplateProfiles is the profiles of a create or update request, ordered by id.
func toClusterTemplateProfiles(ctx context.Context, set types.Set) ([]*models.V1ClusterTemplateProfile, diag.Diagnostics) {
	profiles, diags := templateProfilesFromSet(ctx, set)
	if len(profiles) == 0 {
		return nil, diags
	}
	ids := make([]string, 0, len(profiles))
	for id := range profiles {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]*models.V1ClusterTemplateProfile, 0, len(ids))
	for _, id := range ids {
		entity := &models.V1ClusterTemplateProfile{UID: id}
		for _, name := range sortedKeys(profiles[id]) {
			entity.Variables = append(entity.Variables, toClusterTemplateVariable(profiles[id][name]))
		}
		out = append(out, entity)
	}
	return out, diags
}

func toClusterTemplateVariable(tv templateVariable) *models.V1ClusterTemplateVariable {
	entity := &models.V1ClusterTemplateVariable{Name: tv.Name, Value: tv.Value, AssignStrategy: tv.AssignStrategy}
	// For "cluster" strategy the template resolves each cluster's value from its stored
	// clusters list, so cluster_ids is persisted there.
	if tv.AssignStrategy == clusterTemplateAssignStrategyCluster {
		for _, id := range tv.ClusterIDs {
			entity.Clusters = append(entity.Clusters, &models.V1ClusterVariableValue{UID: id, Value: tv.Value})
		}
	}
	return entity
}

// carryStoredTemplateVariables keeps the variables stored on the template when a profile is
// written without a variables block, as the Optional+Computed attribute of SDK v2 did. Without it
// a profile written without variables would differ from the stored one and the update would wipe
// the variables of the template. Terraform does not check the contents of a set block against
// the configuration, only how many elements there are, so this does not change the count.
type carryStoredTemplateVariables struct{}

func (carryStoredTemplateVariables) Description(context.Context) string {
	return "A profile without variables keeps the variables already stored on the template for it."
}

func (m carryStoredTemplateVariables) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (carryStoredTemplateVariables) PlanModifySet(ctx context.Context, req planmodifier.SetRequest, resp *planmodifier.SetResponse) {
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() || req.PlanValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	stored, d := decodeSet[clusterTemplateProfileModel](ctx, req.StateValue)
	resp.Diagnostics.Append(d...)
	planned, d := decodeSet[clusterTemplateProfileModel](ctx, req.PlanValue)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	variablesOf := map[string]types.Set{}
	for _, p := range stored {
		if !p.ID.IsUnknown() && !p.Variables.IsNull() && !p.Variables.IsUnknown() && len(p.Variables.Elements()) > 0 {
			variablesOf[p.ID.ValueString()] = p.Variables
		}
	}
	carried := false
	for i, p := range planned {
		if p.ID.IsNull() || p.ID.IsUnknown() || p.Variables.IsUnknown() || len(p.Variables.Elements()) > 0 {
			continue
		}
		if variables, found := variablesOf[p.ID.ValueString()]; found {
			planned[i].Variables = variables
			carried = true
		}
	}
	if !carried {
		return
	}
	set, d := modelSet(ctx, clusterTemplateProfileAttrTypes, planned)
	resp.Diagnostics.Append(d...)
	resp.PlanValue = set
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// planClusterTemplateProfileUpdate decides how a cluster_profile change is
// written. A PUT is needed for any structural change: profiles added or
// removed, variables added or removed, or a change of assign_strategy,
// cluster_ids, or an "all"-strategy value. Every "cluster"-strategy variable
// that is new or whose value, cluster_ids or strategy changed, in a profile
// that already existed, gets its own PATCH. Variables of a newly added profile
// are carried by the PUT alone.
func planClusterTemplateProfileUpdate(oldProfiles, newProfiles templateProfiles) (needPut bool, patches []clusterTemplateVariablePatch) {
	if len(oldProfiles) != len(newProfiles) {
		needPut = true
	}

	profileIDs := make([]string, 0, len(newProfiles))
	for id := range newProfiles {
		profileIDs = append(profileIDs, id)
	}
	sort.Strings(profileIDs)

	for _, profileID := range profileIDs {
		newVars := newProfiles[profileID]
		oldVars, profileExisted := oldProfiles[profileID]
		if !profileExisted {
			needPut = true
			continue
		}
		if len(oldVars) != len(newVars) {
			needPut = true
		}

		for _, name := range sortedKeys(newVars) {
			nv := newVars[name]
			ov, varExisted := oldVars[name]
			if !varExisted ||
				ov.AssignStrategy != nv.AssignStrategy ||
				!sameStrings(ov.ClusterIDs, nv.ClusterIDs) ||
				(nv.AssignStrategy == clusterTemplateAssignStrategyAll && ov.Value != nv.Value) {
				needPut = true
			}

			if nv.AssignStrategy != clusterTemplateAssignStrategyCluster || len(nv.ClusterIDs) == 0 {
				continue
			}
			if varExisted && ov.AssignStrategy == nv.AssignStrategy &&
				ov.Value == nv.Value && sameStrings(ov.ClusterIDs, nv.ClusterIDs) {
				continue
			}
			patches = append(patches, clusterTemplateVariablePatch{
				ProfileUID: profileID,
				Name:       name,
				Value:      nv.Value,
				ClusterIDs: nv.ClusterIDs,
			})
		}
	}

	// A profile present before but absent now is also a structural change.
	for id := range oldProfiles {
		if _, ok := newProfiles[id]; !ok {
			needPut = true
		}
	}
	return needPut, patches
}

// mergeUnmanagedTemplateVariables appends to each profile in the PUT body the
// variables the template already holds that Terraform does not manage: not
// in the new configuration and not in the previous state. Without this the
// PUT, which replaces spec.profiles, would drop variables and per-cluster
// assignments set by Hubble or the UI.
func mergeUnmanagedTemplateVariables(body []*models.V1ClusterTemplateProfile, server []*models.V1ClusterTemplateProfile, oldProfiles templateProfiles) {
	serverByUID := make(map[string]*models.V1ClusterTemplateProfile, len(server))
	for _, sp := range server {
		if sp != nil {
			serverByUID[sp.UID] = sp
		}
	}
	for _, bp := range body {
		if bp == nil {
			continue
		}
		sp, ok := serverByUID[bp.UID]
		if !ok {
			continue
		}
		managed := map[string]bool{}
		for _, v := range bp.Variables {
			if v != nil {
				managed[v.Name] = true
			}
		}
		for name := range oldProfiles[bp.UID] {
			managed[name] = true
		}
		for _, sv := range sp.Variables {
			if sv == nil || managed[sv.Name] {
				continue
			}
			bp.Variables = append(bp.Variables, sv)
		}
	}
}

func toClusterTemplateVariablePatchEntity(p clusterTemplateVariablePatch) *models.V1ClusterTemplateProfilesVariablesBatchEntity {
	clusters := make([]*models.V1ClusterVariableValue, 0, len(p.ClusterIDs))
	for _, id := range p.ClusterIDs {
		clusters = append(clusters, &models.V1ClusterVariableValue{UID: id, Value: p.Value})
	}
	profileUID := p.ProfileUID
	name := p.Name
	return &models.V1ClusterTemplateProfilesVariablesBatchEntity{
		Profiles: []*models.V1ClusterTemplateProfileVariablesGroup{
			{
				UID: &profileUID,
				Variables: []*models.V1ClusterTemplateVariableClusterMapping{
					{Name: &name, Clusters: clusters},
				},
			},
		},
	}
}

// updateClusterConfigTemplateProfiles writes a cluster_profile change: one
// PUT for structural changes (merged with unmanaged server variables), then
// one PATCH per changed "cluster"-strategy variable.
func updateClusterConfigTemplateProfiles(ctx context.Context, c *client.V1Client, uid string, oldSet, newSet types.Set) error {
	oldProfiles, diags := templateProfilesFromSet(ctx, oldSet)
	newProfiles, d := templateProfilesFromSet(ctx, newSet)
	diags.Append(d...)
	body, d := toClusterTemplateProfiles(ctx, newSet)
	diags.Append(d...)
	if diags.HasError() {
		return fmt.Errorf("cannot read the cluster_profile")
	}

	needPut, patches := planClusterTemplateProfileUpdate(oldProfiles, newProfiles)

	if needPut {
		template, err := c.GetClusterConfigTemplate(uid)
		if err != nil {
			return fmt.Errorf("reading cluster config template %s before updating profiles: %w", uid, err)
		}
		if template != nil && template.Spec != nil {
			mergeUnmanagedTemplateVariables(body, template.Spec.Profiles, oldProfiles)
		}
		if err := c.UpdateClusterConfigTemplateProfiles(uid, &models.V1ClusterTemplateProfilesUpdateEntity{Profiles: body}); err != nil {
			return err
		}
	}

	for _, p := range patches {
		if err := c.UpdateClusterConfigTemplateProfilesVariables(uid, toClusterTemplateVariablePatchEntity(p)); err != nil {
			return fmt.Errorf("updating variable %q of profile %s: %w", p.Name, p.ProfileUID, err)
		}
	}
	return nil
}

// clusterStrategyVariableReadValue picks the value to store for a
// "cluster"-strategy variable from its per-cluster assignments. Clusters in
// clusterIDs that have no assignment entry are ignored. If any assigned value
// differs from prior, that value is returned so the drift shows in the plan
// (a cluster still waiting for a value counts as ""). With no assignment
// information it falls back to prior, then to the template document's value.
func clusterStrategyVariableReadValue(prior, docValue string, clusterIDs []string, assigned map[string]string) string {
	seen := false
	for _, id := range clusterIDs {
		v, ok := assigned[id]
		if !ok {
			continue
		}
		seen = true
		if v != prior {
			return v
		}
	}
	if seen || prior != "" {
		return prior
	}
	return docValue
}

// clusterTemplateAssignedValues returns variable name -> cluster uid ->
// assignedValue for one profile of the template.
func clusterTemplateAssignedValues(c *client.V1Client, templateUID, profileUID string) (map[string]map[string]string, error) {
	resp, err := c.GetClusterTemplateProfileVariables(templateUID, profileUID)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]string{}
	if resp == nil {
		return out, nil
	}
	for _, v := range resp.Variables {
		if v == nil || v.Variable == nil || v.Variable.Name == nil {
			continue
		}
		byCluster := map[string]string{}
		for _, cl := range v.Clusters {
			if cl == nil || cl.UID == nil {
				continue
			}
			byCluster[*cl.UID] = cl.AssignedValue
		}
		out[*v.Variable.Name] = byCluster
	}
	return out, nil
}

// templateVariablesFromAPI converts the variables of a profile of the template to their plain form.
func templateVariablesFromAPI(variables []*models.V1ClusterTemplateVariable) []templateVariable {
	out := make([]templateVariable, 0, len(variables))
	for _, variable := range variables {
		if variable == nil {
			continue
		}
		// The backend treats an empty assign strategy as "cluster".
		tv := templateVariable{Name: variable.Name, Value: variable.Value, AssignStrategy: variable.AssignStrategy}
		if tv.AssignStrategy == "" {
			tv.AssignStrategy = clusterTemplateAssignStrategyCluster
		}
		for _, cluster := range variable.Clusters {
			if cluster == nil || cluster.UID == "" {
				continue
			}
			tv.ClusterIDs = append(tv.ClusterIDs, cluster.UID)
			if tv.Value == "" {
				tv.Value = cluster.Value
			}
		}
		sort.Strings(tv.ClusterIDs)
		out = append(out, tv)
	}
	return out
}

// flattenClusterTemplateProfilesForState builds the cluster_profile set for
// the resource state. For each profile it keeps only the variable names in
// prior (all of them when prior holds none for that profile) and reads
// "cluster"-strategy values from the per-cluster assignments. An empty value or
// empty cluster_ids stays null, as SDK v2 stored them empty, unless the
// configuration set them empty explicitly.
func flattenClusterTemplateProfilesForState(ctx context.Context, c *client.V1Client, templateUID string, profiles []*models.V1ClusterTemplateProfile, prior types.Set, explicit explicitEmpty) (types.Set, diag.Diagnostics) {
	var diags diag.Diagnostics
	priorModels, d := decodeSet[clusterTemplateProfileModel](ctx, prior)
	diags.Append(d...)
	priorVariables := map[string]map[string]clusterTemplateVariableModel{}
	for _, p := range priorModels {
		byName := map[string]clusterTemplateVariableModel{}
		variables, d := decodeSet[clusterTemplateVariableModel](ctx, p.Variables)
		diags.Append(d...)
		for _, v := range variables {
			byName[v.Name.ValueString()] = v
		}
		priorVariables[p.ID.ValueString()] = byName
	}

	result := make([]clusterTemplateProfileModel, 0, len(profiles))
	for _, profile := range profiles {
		if profile == nil {
			continue
		}
		priorVars := priorVariables[profile.UID]

		kept := make([]*models.V1ClusterTemplateVariable, 0, len(profile.Variables))
		for _, v := range profile.Variables {
			if v == nil {
				continue
			}
			if len(priorVars) > 0 {
				if _, managed := priorVars[v.Name]; !managed {
					continue
				}
			}
			kept = append(kept, v)
		}

		var assigned map[string]map[string]string
		fetched := false
		variables := make([]clusterTemplateVariableModel, 0, len(kept))
		for _, tv := range templateVariablesFromAPI(kept) {
			priorVar := priorVars[tv.Name]
			if tv.AssignStrategy == clusterTemplateAssignStrategyCluster && len(tv.ClusterIDs) > 0 {
				if !fetched {
					fetched = true
					var err error
					assigned, err = clusterTemplateAssignedValues(c, templateUID, profile.UID)
					if err != nil {
						log.Printf("[WARN] cluster config template %s: reading variable assignments of profile %s: %v", templateUID, profile.UID, err)
					}
				}
				tv.Value = clusterStrategyVariableReadValue(priorVar.Value.ValueString(), tv.Value, tv.ClusterIDs, assigned[tv.Name])
			}
			key := "cluster_profile." + profile.UID + ".variables." + tv.Name
			ids, d := explicit.refreshStringSet(ctx, key+".cluster_ids", priorVar.ClusterIDs, tv.ClusterIDs)
			diags.Append(d...)
			variables = append(variables, clusterTemplateVariableModel{
				Name:           types.StringValue(tv.Name),
				Value:          explicit.refreshString(key+".value", priorVar.Value, tv.Value),
				AssignStrategy: types.StringValue(tv.AssignStrategy),
				ClusterIDs:     ids,
			})
		}
		set, d := modelSet(ctx, clusterTemplateVariableAttrTypes, variables)
		diags.Append(d...)
		result = append(result, clusterTemplateProfileModel{ID: types.StringValue(profile.UID), Variables: set})
	}
	set, d := modelSet(ctx, clusterTemplateProfileAttrTypes, result)
	diags.Append(d...)
	return set, diags
}
