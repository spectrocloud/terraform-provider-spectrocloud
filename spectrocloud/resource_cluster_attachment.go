package spectrocloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"

	spectypes "github.com/spectrocloud/terraform-provider-spectrocloud/types"
)

var (
	_ resource.Resource                 = &addonDeploymentResource{}
	_ resource.ResourceWithConfigure    = &addonDeploymentResource{}
	_ resource.ResourceWithModifyPlan   = &addonDeploymentResource{}
	_ resource.ResourceWithUpgradeState = &addonDeploymentResource{}
)

const addonDeploymentOperationTimeout = 60 * time.Minute

// NewAddonDeploymentResource returns the spectrocloud_addon_deployment resource.
func NewAddonDeploymentResource() resource.Resource {
	return &addonDeploymentResource{}
}

type addonDeploymentResource struct {
	frameworkResource
}

type addonDeploymentModel struct {
	ID             types.String   `tfsdk:"id"`
	ClusterUID     types.String   `tfsdk:"cluster_uid"`
	Context        types.String   `tfsdk:"context"`
	ClusterProfile types.Set      `tfsdk:"cluster_profile"`
	ApplySetting   types.String   `tfsdk:"apply_setting"`
	Timeouts       timeouts.Value `tfsdk:"timeouts"`
}

type addonClusterProfileModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	Pack      types.List   `tfsdk:"pack"`
	Variables types.Map    `tfsdk:"variables"`
}

var addonClusterProfileAttrTypes = map[string]attr.Type{
	"id":        types.StringType,
	"name":      types.StringType,
	"pack":      types.ListType{ElemType: types.ObjectType{AttrTypes: clusterProfilePackAttrTypes}},
	"variables": types.MapType{ElemType: types.StringType},
}

func (r *addonDeploymentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_addon_deployment"
}

func (r *addonDeploymentResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// SDK v2 had schema version 3.
		Version:     3,
		Description: "Resource for attaching cluster profiles as addon deployments to an existing cluster.",
		Attributes: map[string]schema.Attribute{
			// The id is `<cluster uid>_<profile uid>`, so it changes when the profile is swapped:
			// ModifyPlan keeps it from the state, or marks it unknown.
			"id": schema.StringAttribute{
				Optional: true,
				Computed: true,
			},
			"cluster_uid": schema.StringAttribute{
				Required:    true,
				Description: "The UID of the cluster to attach the addon profile to.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString("project"),
				Validators: []validator.String{stringvalidator.OneOf("project", "tenant")},
				Description: "Specifies cluster context where addon profile is attached. " +
					"Allowed values are `project` or `tenant`. Defaults to `project`. " + PROJECT_NAME_NUANCE,
			},
			"apply_setting": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString("DownloadAndInstall"),
				Validators: []validator.String{stringvalidator.OneOf("DownloadAndInstall", "DownloadAndInstallLater")},
				Description: "The setting to apply the cluster profile. `DownloadAndInstall` will download and install packs in one action. " +
					"`DownloadAndInstallLater` will only download artifact and postpone install for later. " +
					"Default value is `DownloadAndInstall`.",
			},
		},
		Blocks: map[string]schema.Block{
			"cluster_profile": attachedClusterProfileBlock(),
			"timeouts":        timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

// attachedClusterProfileBlock is the cluster_profile block of the resources that attach profiles to
// something that exists already: an addon deployment and a cluster group.
func attachedClusterProfileBlock() schema.Block {
	return schema.SetNestedBlock{
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"id": schema.StringAttribute{
					Required:    true,
					Description: "The ID of the cluster profile.",
				},
				// Computed-only, so it is not part of what identifies the element.
				"name": schema.StringAttribute{
					Computed:    true,
					Description: "The name of the cluster profile, read from Palette.",
				},
				"variables": schema.MapAttribute{
					Optional:    true,
					ElementType: types.StringType,
					Description: "A map of cluster profile variables, specified as key-value pairs. For example: `priority = \"5\"`.",
				},
			},
			Blocks: map[string]schema.Block{
				"pack": clusterProfilePackBlock(false),
			},
		},
	}
}

func (r *addonDeploymentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// UpgradeState upgrades the states of the earlier schema versions. Version 2 had the cluster
// profiles in a list, version 3 has them in a set, which holds the same JSON.
func (r *addonDeploymentResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	upgrade := func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
		if addonDeploymentResourceDisabled() {
			resp.Diagnostics.AddError(addonDeploymentResourceDisabledError().Error(), "")
			return
		}
		log.Printf("[DEBUG] Upgrading addon deployment state to version 3")
		if req.RawState == nil || req.RawState.JSON == nil {
			resp.Diagnostics.AddError("The state of the addon deployment cannot be upgraded", "The state is empty.")
			return
		}

		var schemaResp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
		// Terraform sends the state of version 2 as JSON, to read it with the current schema.
		// The cluster profiles of an older state have no name, and no timeouts are saved.
		raw := map[string]json.RawMessage{}
		if err := json.Unmarshal(req.RawState.JSON, &raw); err != nil {
			resp.Diagnostics.AddError("The state of the addon deployment cannot be upgraded", err.Error())
			return
		}
		if profiles, ok := raw["cluster_profile"]; ok && string(profiles) != "null" {
			var list []map[string]json.RawMessage
			if err := json.Unmarshal(profiles, &list); err != nil {
				resp.Diagnostics.AddError("The state of the addon deployment cannot be upgraded", err.Error())
				return
			}
			for _, profile := range list {
				if _, ok := profile["name"]; !ok {
					profile["name"] = json.RawMessage("null")
				}
			}
			upgraded, _ := json.Marshal(list)
			raw["cluster_profile"] = upgraded
		}
		fixed, _ := json.Marshal(raw)
		value, err := (&tfprotov6.RawState{JSON: fixed}).Unmarshal(schemaResp.Schema.Type().TerraformType(ctx))
		if err != nil {
			resp.Diagnostics.AddError("The state of the addon deployment cannot be upgraded", err.Error())
			return
		}
		resp.State.Raw = value
	}
	return map[int64]resource.StateUpgrader{
		0: {StateUpgrader: upgrade},
		1: {StateUpgrader: upgrade},
		2: {StateUpgrader: upgrade},
	}
}

// ModifyPlan applies the feature flag that disables the resource, and keeps the id of the
// resource while neither the cluster nor the profile change.
func (r *addonDeploymentResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	if addonDeploymentResourceDisabled() {
		resp.Diagnostics.AddError(addonDeploymentResourceDisabledError().Error(), "")
		return
	}
	if req.State.Raw.IsNull() {
		return
	}
	var plan, state addonDeploymentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	planIDs, d1 := addonProfileIDs(ctx, plan.ClusterProfile)
	stateIDs, d2 := addonProfileIDs(ctx, state.ClusterProfile)
	resp.Diagnostics.Append(d1...)
	resp.Diagnostics.Append(d2...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := types.StringUnknown()
	if plan.ClusterUID.Equal(state.ClusterUID) && strings.Join(planIDs, ",") == strings.Join(stateIDs, ",") {
		id = state.ID
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("id"), id)...)
}

func addonProfileIDs(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	profiles, diags := decodeAddonProfiles(ctx, set)
	var ids []string
	for _, p := range profiles {
		if !p.ID.IsUnknown() && p.ID.ValueString() != "" {
			ids = append(ids, p.ID.ValueString())
		}
	}
	sort.Strings(ids)
	return ids, diags
}

func decodeAddonProfiles(ctx context.Context, set types.Set) ([]addonClusterProfileModel, diag.Diagnostics) {
	if set.IsNull() || set.IsUnknown() {
		return nil, nil
	}
	var profiles []addonClusterProfileModel
	diags := set.ElementsAs(ctx, &profiles, false)
	return profiles, diags
}

func encodeAddonProfiles(ctx context.Context, profiles []addonClusterProfileModel) (types.Set, diag.Diagnostics) {
	if profiles == nil {
		profiles = []addonClusterProfileModel{}
	}
	return types.SetValueFrom(ctx, types.ObjectType{AttrTypes: addonClusterProfileAttrTypes}, profiles)
}

// activeAddonProfiles drops the elements without an id.
func activeAddonProfiles(profiles []addonClusterProfileModel) []addonClusterProfileModel {
	var out []addonClusterProfileModel
	for _, p := range profiles {
		if p.ID.IsUnknown() || p.ID.ValueString() != "" {
			out = append(out, p)
		}
	}
	return out
}

// validateSingleClusterProfile validates that exactly one cluster_profile is specified
func validateSingleClusterProfile(profiles []addonClusterProfileModel) error {
	profiles = activeAddonProfiles(profiles)
	if len(profiles) == 0 {
		return errors.New("exactly one cluster_profile is required, but none was specified")
	}
	if len(profiles) > 1 {
		return fmt.Errorf("exactly one cluster_profile is allowed per addon deployment, but %d were specified. Use separate spectrocloud_addon_deployment resources for each profile", len(profiles))
	}
	return nil
}

func getAddonDeploymentId(clusterUid string, clusterProfile *models.V1ClusterProfile) string {
	return clusterUid + "_" + clusterProfile.Metadata.UID
}

func getClusterUID(addonDeploymentId string) string {
	return strings.Split(addonDeploymentId, "_")[0]
}

func getClusterProfileUID(addonDeploymentId string) (string, error) {
	sp := strings.Split(addonDeploymentId, "_")
	if len(sp) < 2 {
		return "", errors.New("invalid addon deployment ID format")
	}
	return sp[1], nil
}

func isProfileAttached(cluster *models.V1SpectroCluster, uid string) bool {
	if cluster == nil || cluster.Spec == nil {
		return false
	}
	for _, profile := range cluster.Spec.ClusterProfileTemplates {
		if profile != nil && profile.UID == uid {
			return true
		}
	}

	return false
}

func (r *addonDeploymentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan addonDeploymentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	if addonDeploymentResourceDisabled() {
		resp.Diagnostics.AddError(addonDeploymentResourceDisabledError().Error(), "")
		return
	}
	profiles, diags := decodeAddonProfiles(ctx, plan.ClusterProfile)
	resp.Diagnostics.Append(diags...)
	// Validate exactly one cluster_profile is specified
	if err := validateSingleClusterProfile(profiles); err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	createTimeout, diags := plan.Timeouts.Create(ctx, addonDeploymentOperationTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	c := r.client(plan.Context.ValueString())
	clusterUID := plan.ClusterUID.ValueString()

	cluster, err := c.GetCluster(clusterUID)
	if (err != nil && cluster == nil) || cluster == nil {
		resp.Diagnostics.AddError(fmt.Sprintf("cluster not found: %s", clusterUID), "")
		return
	}

	addon, err := toAddonDeployment(ctx, c, plan)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}

	warning, err := waitUntilClusterRunning(ctx, c, clusterUID, createTimeout-1*time.Minute)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	if warning != nil {
		resp.Diagnostics.AddWarning(warning.Summary, warning.Detail)
	}

	if isProfileAttached(cluster, addon.Profiles[0].UID) {
		plan.ID = types.StringValue("")
		updateTimeout, d := plan.Timeouts.Update(ctx, addonDeploymentOperationTimeout)
		resp.Diagnostics.Append(d...)
		r.updateAddonDeployment(ctx, c, &plan, cluster, updateTimeout, &resp.Diagnostics, &resp.State, resp.Private)
		return
	}

	if err := c.CreateAddonDeployment(cluster, addon); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	clusterProfile, err := c.GetClusterProfile(addon.Profiles[0].UID)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if clusterProfile == nil || clusterProfile.Metadata == nil {
		resp.Diagnostics.AddError(fmt.Sprintf("cluster profile %s not found", addon.Profiles[0].UID), "")
		return
	}
	plan.ID = types.StringValue(getAddonDeploymentId(clusterUID, clusterProfile))

	if err := waitForAddonDeploymentReady(ctx, c, clusterUID, addon.Profiles[0].UID, createTimeout-1*time.Minute); err != nil {
		// The profile is attached now, so Terraform must track it: it marks the resource tainted.
		r.saveAddonState(ctx, c, &plan, &resp.Diagnostics, &resp.State, resp.Private)
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	r.saveAddonState(ctx, c, &plan, &resp.Diagnostics, &resp.State, resp.Private)
}

type stateSetter interface {
	Set(ctx context.Context, val interface{}) diag.Diagnostics
}

// saveAddonState fills in what Palette assigns, and saves the state: the state is the plan,
// as the Framework requires.
func (r *addonDeploymentResource) saveAddonState(ctx context.Context, c *client.V1Client, plan *addonDeploymentModel, diags *diag.Diagnostics, state stateSetter, private privateStateWriter) {
	diags.Append(resolveAddonComputed(ctx, c, plan)...)
	diags.Append(saveExplicitEmpty(ctx, private, plan.refreshedOptionals(ctx))...)
	diags.Append(state.Set(ctx, plan)...)
}

func (r *addonDeploymentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state addonDeploymentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	if addonDeploymentResourceDisabled() {
		resp.Diagnostics.AddError(addonDeploymentResourceDisabledError().Error(), "")
		return
	}
	c := r.client(state.Context.ValueString())
	clusterUID := state.ClusterUID.ValueString()

	if !strings.Contains(state.ID.ValueString(), clusterUID) {
		resp.State.RemoveResource(ctx)
		return
	}

	cluster, err := c.GetCluster(clusterUID)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if cluster == nil || cluster.Spec == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	profileID, err := getClusterProfileUID(state.ID.ValueString())
	if err != nil {
		return
	}
	clusterProfile, err := c.GetClusterProfile(profileID)
	if err != nil {
		// As SDK v2 did, a profile that cannot be read leaves the state as it is.
		return
	}

	if clusterProfile != nil && clusterProfile.Metadata != nil && clusterProfile.Spec != nil && clusterProfile.Spec.Published != nil {
		for _, profile := range cluster.Spec.ClusterProfileTemplates {
			if profile == nil || profile.Name != clusterProfile.Metadata.Name || profile.ProfileVersion != clusterProfile.Spec.Published.ProfileVersion {
				continue
			}
			explicit := loadExplicitEmpty(ctx, req.Private)
			resp.Diagnostics.Append(flattenAddonDeployment(ctx, c, &state, profile, explicit)...)
			if resp.Diagnostics.HasError() {
				return
			}
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx) // deleted.
}

func (r *addonDeploymentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state addonDeploymentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	if addonDeploymentResourceDisabled() {
		resp.Diagnostics.AddError(addonDeploymentResourceDisabledError().Error(), "")
		return
	}
	profiles, diags := decodeAddonProfiles(ctx, plan.ClusterProfile)
	resp.Diagnostics.Append(diags...)
	// Validate exactly one cluster_profile is specified
	if err := validateSingleClusterProfile(profiles); err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	updateTimeout, diags := plan.Timeouts.Update(ctx, addonDeploymentOperationTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	c := r.client(plan.Context.ValueString())
	plan.ID = state.ID

	changed, diags := addonDeploymentChanged(ctx, plan, state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !changed {
		// A change to the apply setting, or to the timeouts, is only saved in the state.
		r.saveAddonState(ctx, c, &plan, &resp.Diagnostics, &resp.State, resp.Private)
		return
	}

	clusterUID := plan.ClusterUID.ValueString()
	cluster, err := c.GetCluster(clusterUID)
	if (err != nil && cluster == nil) || cluster == nil {
		resp.Diagnostics.AddError(fmt.Sprintf("cluster not found: %s", clusterUID), "")
		return
	}
	r.updateAddonDeployment(ctx, c, &plan, cluster, updateTimeout, &resp.Diagnostics, &resp.State, resp.Private)
}

// addonDeploymentChanged reports whether the cluster, or the profile, changed: what is attached
// to the cluster is then updated.
func addonDeploymentChanged(ctx context.Context, plan, state addonDeploymentModel) (bool, diag.Diagnostics) {
	if !plan.ClusterUID.Equal(state.ClusterUID) {
		return true, nil
	}
	p, diags := decodeAddonProfiles(ctx, plan.ClusterProfile)
	s, d := decodeAddonProfiles(ctx, state.ClusterProfile)
	diags.Append(d...)
	if diags.HasError() {
		return false, diags
	}
	a, b := canonicalAddonProfiles(ctx, p), canonicalAddonProfiles(ctx, s)
	return a != b, diags
}

// canonicalAddonProfiles is what a user would consider the configuration of the profiles: the
// computed name and uids are left out, and values are compared without surrounding whitespace.
func canonicalAddonProfiles(ctx context.Context, profiles []addonClusterProfileModel) string {
	type canonical struct {
		ID        string
		Packs     []canonicalClusterProfilePack
		Variables map[string]string
	}
	var all []canonical
	for _, p := range activeAddonProfiles(profiles) {
		packs, _ := decodeClusterProfilePacks(ctx, p.Pack)
		vars := map[string]string{}
		if !p.Variables.IsNull() && !p.Variables.IsUnknown() {
			_ = p.Variables.ElementsAs(ctx, &vars, false)
		}
		all = append(all, canonical{ID: p.ID.ValueString(), Packs: canonicalClusterProfilePacks(ctx, packs), Variables: vars})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })
	out, _ := json.Marshal(all)
	return string(out)
}

// updateAddonDeployment attaches the profile of the plan to the cluster, replacing the profile that the id
// of the resource tells it attached before, and waits for it.
func (r *addonDeploymentResource) updateAddonDeployment(ctx context.Context, c *client.V1Client, plan *addonDeploymentModel, cluster *models.V1SpectroCluster, updateTimeout time.Duration, diags *diag.Diagnostics, state stateSetter, private privateStateWriter) {
	// This resource manages exactly one cluster_profile slot per cluster (PLT-2503), and its own
	// ID encodes exactly which profile it previously attached. Capture that here, so a
	// profile-version swap (new UID, usually a new name too under create_before_destroy) can tell
	// the backend which attached profile to replace without relying on UpdateAddonDeployment's
	// name-match fallback - that only finds the right target when the new profile happens to
	// share the old one's name, which isn't true across a create_before_destroy version bump.
	oldProfileUID, _ := getClusterProfileUID(plan.ID.ValueString())
	clusterUID := plan.ClusterUID.ValueString()

	addon, err := toAddonDeployment(ctx, c, *plan)
	if err != nil {
		diags.AddError(err.Error(), "")
		return
	}
	if len(addon.Profiles) == 0 {
		diags.AddError("cannot convert addon deployment: zero profiles found", "")
		return
	}

	newProfile, err := c.GetClusterProfile(addon.Profiles[0].UID)
	if err != nil {
		addAPIError(diags, err)
		return
	}
	if newProfile == nil || newProfile.Metadata == nil {
		diags.AddError(fmt.Sprintf("cluster profile %s not found", addon.Profiles[0].UID), "")
		return
	}
	if oldProfileUID != "" && oldProfileUID != newProfile.Metadata.UID {
		addon.Profiles[0].ReplaceWithProfile = oldProfileUID
	}
	if err := c.UpdateAddonDeployment(cluster, addon, newProfile); err != nil {
		addAPIError(diags, err)
		return
	}

	clusterProfile, err := c.GetClusterProfile(addon.Profiles[0].UID)
	if err != nil {
		addAPIError(diags, err)
		return
	}
	if clusterProfile == nil || clusterProfile.Metadata == nil {
		diags.AddError(fmt.Sprintf("cluster profile %s not found", addon.Profiles[0].UID), "")
		return
	}
	plan.ID = types.StringValue(getAddonDeploymentId(clusterUID, clusterProfile))

	if err := waitForAddonDeploymentReady(ctx, c, clusterUID, addon.Profiles[0].UID, updateTimeout-1*time.Minute); err != nil {
		r.saveAddonState(ctx, c, plan, diags, state, private)
		diags.AddError(err.Error(), "")
		return
	}
	r.saveAddonState(ctx, c, plan, diags, state, private)
}

func (r *addonDeploymentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state addonDeploymentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	if addonDeploymentResourceDisabled() {
		resp.Diagnostics.AddError(addonDeploymentResourceDisabledError().Error(), "")
		return
	}
	_, diags := state.Timeouts.Delete(ctx, addonDeploymentOperationTimeout)
	resp.Diagnostics.Append(diags...)

	c := r.client(state.Context.ValueString())
	clusterUID := state.ClusterUID.ValueString()

	cluster, err := c.GetCluster(clusterUID)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	} else if cluster == nil {
		return
	}

	// Get single profile UID from the resource ID
	profileID, err := getClusterProfileUID(state.ID.ValueString())
	if err != nil {
		return
	}

	log.Printf("Deleting addon profile %s from cluster %s", profileID, clusterUID)
	if err := c.DeleteAddonDeployment(clusterUID, &models.V1SpectroClusterProfilesDeleteEntity{
		ProfileUids: []string{profileID},
	}); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// toAddonDeployment builds the request that attaches the profile of the plan to the cluster.
func toAddonDeployment(ctx context.Context, c *client.V1Client, plan addonDeploymentModel) (*models.V1SpectroClusterProfiles, error) {
	clusterContext := plan.Context.ValueString()
	if err := ValidateContext(clusterContext); err != nil {
		return nil, err
	}
	clusterUID := plan.ClusterUID.ValueString()
	cluster, err := c.GetClusterWithoutStatus(clusterUID)
	if err != nil || cluster == nil {
		return nil, fmt.Errorf("cluster %s cannot be retrieved in context %s", clusterUID, clusterContext)
	}

	profiles, diags := decodeAddonProfiles(ctx, plan.ClusterProfile)
	if diags.HasError() {
		return nil, errors.New("cannot read the cluster profiles")
	}
	entities, err := toClusterProfileEntities(ctx, cluster, profiles)
	if err != nil {
		return nil, err
	}

	deployment := &models.V1SpectroClusterProfiles{Profiles: entities}
	if setting := plan.ApplySetting.ValueString(); setting != "" {
		deployment.SpcApplySettings = &models.V1SpcApplySettings{ActionType: setting}
	}
	return deployment, nil
}

// toClusterProfileEntities builds the profiles to attach to a cluster, or to a cluster group (cluster is nil
// then), from the cluster_profile blocks of the configuration.
func toClusterProfileEntities(ctx context.Context, cluster *models.V1SpectroCluster, profiles []addonClusterProfileModel) ([]*models.V1SpectroClusterProfileEntity, error) {
	entities := make([]*models.V1SpectroClusterProfileEntity, 0)
	for _, p := range activeAddonProfiles(profiles) {
		vars := make(map[string]string)
		if !p.Variables.IsNull() && !p.Variables.IsUnknown() {
			if d := p.Variables.ElementsAs(ctx, &vars, false); d.HasError() {
				return nil, errors.New("cannot read the variables of the cluster profile")
			}
		}
		names := make([]string, 0, len(vars))
		for name := range vars {
			names = append(names, name)
		}
		sort.Strings(names)
		pVars := make([]*models.V1SpectroClusterVariable, 0, len(names))
		for _, name := range names {
			pVars = append(pVars, &models.V1SpectroClusterVariable{Name: StringPtr(name), Value: vars[name]})
		}

		packs, d := decodeClusterProfilePacks(ctx, p.Pack)
		if d.HasError() {
			return nil, errors.New("cannot read the packs of the cluster profile")
		}
		packValues := make([]*models.V1PackValuesEntity, 0, len(packs))
		for _, pack := range packs {
			value, err := toAddonPackValues(ctx, cluster, pack)
			if err != nil {
				return nil, err
			}
			packValues = append(packValues, value)
		}

		entities = append(entities, &models.V1SpectroClusterProfileEntity{
			UID:        p.ID.ValueString(),
			PackValues: packValues,
			Variables:  pVars,
		})
	}
	return entities, nil
}

// toAddonPackValues builds the values of a pack of the profile; the uid of a manifest is the
// one it has on the cluster.
func toAddonPackValues(ctx context.Context, cluster *models.V1SpectroCluster, p clusterProfilePackModel) (*models.V1PackValuesEntity, error) {
	pack := &models.V1PackValuesEntity{Name: spectypes.Ptr(p.Name.ValueString())}
	if v := p.Values.ValueString(); len(v) > 0 {
		pack.Values = v
	}
	if v := p.Tag.ValueString(); len(v) > 0 {
		pack.Tag = v
	}
	if v := p.Type.ValueString(); len(v) > 0 {
		pack.Type = spectypes.Ptr(models.V1PackType(v))
	}
	manifests, diags := decodeClusterProfileManifests(ctx, p.Manifest)
	if diags.HasError() {
		return nil, fmt.Errorf("pack %s: cannot read the manifests", p.Name.ValueString())
	}
	if len(manifests) > 0 {
		packs := make([]*models.V1PackRef, 0)
		if cluster != nil && cluster.Spec != nil {
			for _, profile := range cluster.Spec.ClusterProfileTemplates {
				packs = append(packs, profile.Packs...)
			}
		}
		pack.Manifests = make([]*models.V1ManifestRefUpdateEntity, len(manifests))
		for i, m := range manifests {
			pack.Manifests[i] = &models.V1ManifestRefUpdateEntity{
				Name:    spectypes.Ptr(m.Name.ValueString()),
				Content: m.Content.ValueString(),
				UID:     getManifestUID(m.Name.ValueString(), packs),
			}
		}
	}
	return pack, nil
}

// refreshedOptionals lists the optional attributes that Read refreshes from Palette, to remember
// in private state which of them the configuration set to an empty value.
func (m addonDeploymentModel) refreshedOptionals(ctx context.Context) map[string]attr.Value {
	values := map[string]attr.Value{}
	profiles, _ := decodeAddonProfiles(ctx, m.ClusterProfile)
	for _, profile := range profiles {
		packs, _ := decodeClusterProfilePacks(ctx, profile.Pack)
		for _, p := range packs {
			prefix := "pack." + p.Name.ValueString() + "."
			values[prefix+"registry_uid"] = p.RegistryUID
			values[prefix+"registry_name"] = p.RegistryName
			values[prefix+"tag"] = p.Tag
			values[prefix+"values"] = p.Values
		}
	}
	return values
}
