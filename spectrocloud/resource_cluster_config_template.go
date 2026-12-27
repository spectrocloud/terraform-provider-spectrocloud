package spectrocloud

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &clusterConfigTemplateResource{}
	_ resource.ResourceWithConfigure   = &clusterConfigTemplateResource{}
	_ resource.ResourceWithImportState = &clusterConfigTemplateResource{}
)

const clusterConfigTemplateOperationTimeout = 10 * time.Minute

// NewClusterConfigTemplateResource returns the spectrocloud_cluster_config_template resource.
func NewClusterConfigTemplateResource() resource.Resource {
	return &clusterConfigTemplateResource{}
}

type clusterConfigTemplateResource struct {
	frameworkResource
}

type clusterConfigTemplateModel struct {
	ID              types.String   `tfsdk:"id"`
	Name            types.String   `tfsdk:"name"`
	Context         types.String   `tfsdk:"context"`
	Description     types.String   `tfsdk:"description"`
	Tags            types.Set      `tfsdk:"tags"`
	CloudType       types.String   `tfsdk:"cloud_type"`
	ClusterProfile  types.Set      `tfsdk:"cluster_profile"`
	Policy          types.List     `tfsdk:"policy"`
	AttachedCluster types.List     `tfsdk:"attached_cluster"`
	ExecutionState  types.String   `tfsdk:"execution_state"`
	UpgradeNow      types.String   `tfsdk:"upgrade_now"`
	Timeouts        timeouts.Value `tfsdk:"timeouts"`
}

type clusterConfigTemplatePolicyModel struct {
	ID   types.String `tfsdk:"id"`
	Kind types.String `tfsdk:"kind"`
}

type clusterConfigTemplateAttachedModel struct {
	ClusterUID types.String `tfsdk:"cluster_uid"`
	Name       types.String `tfsdk:"name"`
}

var (
	clusterConfigTemplatePolicyAttrTypes = map[string]attr.Type{
		"id": types.StringType, "kind": types.StringType,
	}
	clusterConfigTemplateAttachedAttrTypes = map[string]attr.Type{
		"cluster_uid": types.StringType, "name": types.StringType,
	}
)

func (r *clusterConfigTemplateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster_config_template"
}

func (r *clusterConfigTemplateResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     1,
		Description: "A resource for creating and managing cluster config templates.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the cluster config template.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString("project"),
				Validators: []validator.String{stringvalidator.OneOf("project", "tenant")},
				Description: "The context of the cluster config template. Allowed values are `project` or `tenant`. " +
					"Default value is `project`. " + PROJECT_NAME_NUANCE,
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "The description of the cluster config template.",
			},
			"tags": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Assign tags to the cluster config template. Tags can be in the format `key:value` or just `key`.",
			},
			"cloud_type": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "The cloud type for the cluster template. Examples: 'aws', 'azure', 'gcp', 'vsphere', etc.",
			},
			"attached_cluster": schema.ListAttribute{
				Computed:    true,
				Description: "List of clusters attached to this template.",
				ElementType: types.ObjectType{AttrTypes: clusterConfigTemplateAttachedAttrTypes},
			},
			"execution_state": schema.StringAttribute{
				Computed:    true,
				Description: "Current execution state of the cluster template. Possible values: `Pending`, `Applied`, `Failed`, `PartiallyApplied`.",
			},
			"upgrade_now": schema.StringAttribute{
				Optional:   true,
				Validators: []validator.String{rfc3339Validator{}},
				Description: "Timestamp to trigger an immediate upgrade for all clusters launched from this template. " +
					"NOTE: The upgrade executes immediately when this value changes - the timestamp does NOT schedule a future upgrade. " +
					"Set this to the current timestamp each time you want to trigger an upgrade. " +
					"This field can also be used for tracking when upgrades were triggered by the user. " +
					"Format: RFC3339 (e.g., '2024-01-15T10:30:00Z'). " +
					"Example: To trigger an upgrade now, set to current time like '2024-11-12T15:30:00Z'.",
			},
		},
		Blocks: map[string]schema.Block{
			"cluster_profile": schema.SetNestedBlock{
				Description:   "Set of cluster profile references.",
				PlanModifiers: []planmodifier.Set{carryStoredTemplateVariables{}},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Required:    true,
							Description: "ID of the cluster profile.",
						},
					},
					Blocks: map[string]schema.Block{
						"variables": schema.SetNestedBlock{
							Description: "Set of profile variable values and assignment strategies stored on the template. " +
								"When omitted, the variables already stored on the template are kept. " +
								"Only the variables listed here are managed; other variables on the template (for example, ones added by Palette or the UI) are left untouched. " +
								"Values are applied to attached clusters on the next cluster profile version upgrade; " +
								"a variable whose definition is unchanged keeps the value already running on each cluster.",
							NestedObject: schema.NestedBlockObject{
								Attributes: map[string]schema.Attribute{
									"name": schema.StringAttribute{
										Required:    true,
										Description: "Name of the variable.",
									},
									"value": schema.StringAttribute{
										Optional:    true,
										Description: "Value of the variable. Applied to every attached cluster when `assign_strategy` is `all`, or to each cluster in `cluster_ids` when `assign_strategy` is `cluster`.",
									},
									"assign_strategy": schema.StringAttribute{
										Optional:    true,
										Computed:    true,
										Default:     stringdefault.StaticString(clusterTemplateAssignStrategyAll),
										Validators:  []validator.String{stringvalidator.OneOf(clusterTemplateAssignStrategyAll, clusterTemplateAssignStrategyCluster)},
										Description: "Assignment strategy for the variable. Allowed values are `all` or `cluster`. Default is `all`.",
									},
									"cluster_ids": schema.SetAttribute{
										Optional:    true,
										ElementType: types.StringType,
										Description: "UIDs of the specific clusters `value` applies to when `assign_strategy` is `cluster`. Ignored when `assign_strategy` is `all` (the value applies to every cluster attached to the template).",
									},
								},
							},
						},
					},
				},
			},
			"policy": schema.ListNestedBlock{
				Description: "List of policy references.",
				Validators:  atMostOne(), // Only one policy is supported for now
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Required:    true,
							Description: "ID of the policy.",
						},
						"kind": schema.StringAttribute{
							Optional:    true,
							Description: "Kind of the policy.",
						},
					},
				},
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

// ModifyPlan keeps the computed attributes when nothing else changes. The
// Framework marks them unknown as soon as the configuration differs from the
// state, which is also the case when the attribute plan modifiers then carry
// the stored variables over, and Terraform would report a pointless update.
func (r *clusterConfigTemplateResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state clusterConfigTemplateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !plan.AttachedCluster.IsUnknown() && !plan.ExecutionState.IsUnknown() {
		return
	}
	if !plan.Name.Equal(state.Name) || !plan.Context.Equal(state.Context) || !plan.Description.Equal(state.Description) ||
		!plan.Tags.Equal(state.Tags) || !plan.CloudType.Equal(state.CloudType) || !plan.ClusterProfile.Equal(state.ClusterProfile) ||
		!plan.Policy.Equal(state.Policy) || !plan.UpgradeNow.Equal(state.UpgradeNow) || !plan.Timeouts.Equal(state.Timeouts) {
		return
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("attached_cluster"), state.AttachedCluster)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("execution_state"), state.ExecutionState)...)
}

func (r *clusterConfigTemplateResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func (r *clusterConfigTemplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan clusterConfigTemplateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, clusterConfigTemplateOperationTimeout)
	resp.Diagnostics.Append(diags...)

	template, err := toClusterConfigTemplate(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	c := r.client(plan.Context.ValueString())
	uid, err := c.CreateClusterConfigTemplate(template)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(*uid.UID)
	r.save(ctx, plan.Context.ValueString(), &plan, &resp.Diagnostics, &resp.State, resp.Private)
}

// save reads what Palette computes, and saves the state: apart from that the state is the plan, as the
// Framework requires. An error in reading it still saves the template that was written.
func (r *clusterConfigTemplateResource) save(ctx context.Context, templateContext string, plan *clusterConfigTemplateModel, diags *diag.Diagnostics, state stateSetter, private privateStateWriter) {
	plan.AttachedCluster = types.ListValueMust(types.ObjectType{AttrTypes: clusterConfigTemplateAttachedAttrTypes}, []attr.Value{})
	plan.ExecutionState = types.StringNull()
	template, err := r.client(templateContext).GetClusterConfigTemplate(plan.ID.ValueString())
	if err != nil {
		addAPIError(diags, err)
	} else if template != nil {
		var d diag.Diagnostics
		plan.AttachedCluster, d = flattenClusterConfigTemplateAttached(ctx, template)
		diags.Append(d...)
		if template.Status != nil {
			plan.ExecutionState = types.StringValue(template.Status.State)
		}
	}
	diags.Append(saveExplicitEmpty(ctx, private, plan.refreshedOptionals(ctx))...)
	diags.Append(state.Set(ctx, plan)...)
}

func (r *clusterConfigTemplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state clusterConfigTemplateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client(state.Context.ValueString())
	template, err := c.GetClusterConfigTemplate(state.ID.ValueString())
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	if template == nil || template.Metadata == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(r.flatten(ctx, c, &state, template, loadExplicitEmpty(ctx, req.Private))...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// flatten refreshes the state from the template.
func (r *clusterConfigTemplateResource) flatten(ctx context.Context, c *client.V1Client, state *clusterConfigTemplateModel, template *models.V1ClusterTemplate, explicit explicitEmpty) diag.Diagnostics {
	var diags diag.Diagnostics
	state.Name = types.StringValue(template.Metadata.Name)
	var d diag.Diagnostics
	state.Tags, d = explicit.refreshStringSet(ctx, "tags", state.Tags, tagsOfLabels(template.Metadata.Labels))
	diags.Append(d...)
	// The description is kept in an annotation; one that is not there is not refreshed.
	if description, found := template.Metadata.Annotations["description"]; found {
		state.Description = explicit.refreshString("description", state.Description, description)
	}

	if template.Spec != nil {
		state.CloudType = types.StringValue(template.Spec.CloudType)
		state.AttachedCluster, d = flattenClusterConfigTemplateAttached(ctx, template)
		diags.Append(d...)

		// Only the variables already managed in state are read back (all of them on import);
		// "cluster"-strategy values come from the per-cluster assignments.
		state.ClusterProfile, d = flattenClusterTemplateProfilesForState(ctx, c, state.ID.ValueString(), template.Spec.Profiles, state.ClusterProfile, explicit)
		diags.Append(d...)

		state.Policy, d = flattenClusterConfigTemplatePolicies(ctx, template.Spec.Policies, state.Policy, explicit)
		diags.Append(d...)
	}
	if template.Status != nil {
		state.ExecutionState = types.StringValue(template.Status.State)
	}
	return diags
}

// tagsOfLabels is the tags of the labels of the API, as `key:value` or `key`.
func tagsOfLabels(labels map[string]string) []string {
	flat := flattenTags(labels)
	out := make([]string, len(flat))
	for i, t := range flat {
		out[i] = t.(string)
	}
	return out
}

func flattenClusterConfigTemplateAttached(ctx context.Context, template *models.V1ClusterTemplate) (types.List, diag.Diagnostics) {
	clusters := []clusterConfigTemplateAttachedModel{}
	if template.Spec != nil {
		for _, cluster := range template.Spec.Clusters {
			clusters = append(clusters, clusterConfigTemplateAttachedModel{ClusterUID: types.StringValue(cluster.ClusterUID), Name: types.StringValue(cluster.Name)})
		}
	}
	// The API returns a map: keep the order stable.
	sort.Slice(clusters, func(i, j int) bool {
		return clusters[i].ClusterUID.ValueString() < clusters[j].ClusterUID.ValueString()
	})
	return listOf(ctx, clusterConfigTemplateAttachedAttrTypes, clusters)
}

func flattenClusterConfigTemplatePolicies(ctx context.Context, policies []*models.V1PolicyRef, prior types.List, explicit explicitEmpty) (types.List, diag.Diagnostics) {
	old, _ := decodeList[clusterConfigTemplatePolicyModel](ctx, prior)
	out := make([]clusterConfigTemplatePolicyModel, 0, len(policies))
	for i, policy := range policies {
		if policy == nil {
			continue
		}
		var priorKind types.String
		if i < len(old) {
			priorKind = old[i].Kind
		}
		out = append(out, clusterConfigTemplatePolicyModel{
			ID:   types.StringValue(policy.UID),
			Kind: explicit.refreshString(fmt.Sprintf("policy.%d.kind", i), priorKind, policy.Kind),
		})
	}
	return listOf(ctx, clusterConfigTemplatePolicyAttrTypes, out)
}

// refreshedOptionals lists the optional attributes that Read refreshes, to remember in private
// state which of them the configuration set to an empty value.
func (m clusterConfigTemplateModel) refreshedOptionals(ctx context.Context) map[string]attr.Value {
	values := map[string]attr.Value{
		"description": m.Description,
		"tags":        m.Tags,
	}
	policies, _ := decodeList[clusterConfigTemplatePolicyModel](ctx, m.Policy)
	for i, p := range policies {
		values[fmt.Sprintf("policy.%d.kind", i)] = p.Kind
	}
	profiles, _ := decodeSet[clusterTemplateProfileModel](ctx, m.ClusterProfile)
	for _, p := range profiles {
		variables, _ := decodeSet[clusterTemplateVariableModel](ctx, p.Variables)
		for _, v := range variables {
			key := "cluster_profile." + p.ID.ValueString() + ".variables." + v.Name.ValueString()
			values[key+".value"] = v.Value
			values[key+".cluster_ids"] = v.ClusterIDs
		}
	}
	return values
}

func (r *clusterConfigTemplateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state clusterConfigTemplateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, clusterConfigTemplateOperationTimeout)
	resp.Diagnostics.Append(diags...)
	plan.ID = state.ID
	uid := state.ID.ValueString()
	c := r.client(plan.Context.ValueString())

	// Handle metadata updates (name, tags, description)
	if plan.Name.ValueString() != state.Name.ValueString() || plan.Description.ValueString() != state.Description.ValueString() || !sameStringSets(ctx, plan.Tags, state.Tags) {
		labels, d := tagsFromSet(ctx, plan.Tags)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		metadata := &models.V1ObjectMetaInputEntity{
			Name:        plan.Name.ValueString(),
			Labels:      labels,
			Annotations: clusterConfigTemplateAnnotations(plan),
		}
		if err := c.UpdateClusterConfigTemplate(uid, &models.V1ObjectMetaInputEntitySchema{Metadata: metadata}); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
	}

	// Handle policy updates
	if !plan.Policy.Equal(state.Policy) {
		policies, d := toClusterConfigTemplatePolicies(ctx, plan.Policy)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		if err := c.UpdateClusterConfigTemplatePolicies(uid, &models.V1ClusterTemplatePoliciesUpdateEntity{Policies: policies}); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
	}

	// Structural changes go through the profiles PUT (merged with the variables Terraform does not
	// manage); each changed "cluster"-strategy value goes through its own variables PATCH, as the UI does.
	if !plan.ClusterProfile.Equal(state.ClusterProfile) {
		if err := updateClusterConfigTemplateProfiles(ctx, c, uid, state.ClusterProfile, plan.ClusterProfile); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
	}

	// Handle upgrade trigger
	if plan.UpgradeNow.ValueString() != state.UpgradeNow.ValueString() {
		// Trigger immediate upgrade for all clusters launched from this template
		if err := c.UpgradeClusterConfigTemplateClusters(uid); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
	}
	r.save(ctx, plan.Context.ValueString(), &plan, &resp.Diagnostics, &resp.State, resp.Private)
}

func (r *clusterConfigTemplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state clusterConfigTemplateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, clusterConfigTemplateOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.client(state.Context.ValueString()).DeleteClusterConfigTemplate(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState accepts `id_or_name:context`, the context being `project` or `tenant`.
func (r *clusterConfigTemplateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	scope, templateID, err := parseScopedID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	c := r.client(scope)

	uid := ""
	// Try by UID first
	template, err := c.GetClusterConfigTemplate(templateID)
	if err == nil && template != nil && template.Metadata != nil {
		uid = template.Metadata.UID
	} else if err != nil && !herr.IsNotFound(err) {
		resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve cluster config template '%s': %s", templateID, err), "")
		return
	}

	if uid == "" {
		// Try by name
		summary, nameErr := c.GetClusterConfigTemplateByName(templateID)
		if nameErr != nil {
			resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve cluster config template by name or id '%s': %s", templateID, nameErr), "")
			return
		}
		if summary == nil || summary.Metadata == nil {
			resp.Diagnostics.AddError(fmt.Sprintf("cluster config template '%s' not found in context %s", templateID, scope), "")
			return
		}
		uid = summary.Metadata.UID
		if uid == "" {
			resp.Diagnostics.AddError(fmt.Sprintf("cluster config template with name '%s' has no UID", templateID), "")
			return
		}
	}

	// Terraform reads the template after this, to fill in the rest of the state.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), uid)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("context"), scope)...)
}

func clusterConfigTemplateAnnotations(m clusterConfigTemplateModel) map[string]string {
	if m.Description.ValueString() == "" {
		return nil
	}
	return map[string]string{"description": m.Description.ValueString()}
}

func toClusterConfigTemplatePolicies(ctx context.Context, list types.List) ([]*models.V1PolicyRef, diag.Diagnostics) {
	policies, diags := decodeList[clusterConfigTemplatePolicyModel](ctx, list)
	if len(policies) == 0 {
		return nil, diags
	}
	out := make([]*models.V1PolicyRef, 0, len(policies))
	for _, p := range policies {
		out = append(out, &models.V1PolicyRef{UID: p.ID.ValueString(), Kind: p.Kind.ValueString()})
	}
	return out, diags
}

// toClusterConfigTemplate builds the request that creates the template.
func toClusterConfigTemplate(ctx context.Context, plan clusterConfigTemplateModel) (*models.V1ClusterTemplateEntity, error) {
	labels, diags := tagsFromSet(ctx, plan.Tags)
	if diags.HasError() {
		return nil, fmt.Errorf("cannot read the tags")
	}
	profiles, diags := toClusterTemplateProfiles(ctx, plan.ClusterProfile)
	if diags.HasError() {
		return nil, fmt.Errorf("cannot read the cluster_profile")
	}
	policies, diags := toClusterConfigTemplatePolicies(ctx, plan.Policy)
	if diags.HasError() {
		return nil, fmt.Errorf("cannot read the policy")
	}
	return &models.V1ClusterTemplateEntity{
		Metadata: &models.V1ObjectMetaInputEntity{
			Name:        plan.Name.ValueString(),
			Labels:      labels,
			Annotations: clusterConfigTemplateAnnotations(plan),
		},
		Spec: &models.V1ClusterTemplateEntitySpec{
			CloudType: plan.CloudType.ValueString(),
			Profiles:  profiles,
			Policies:  policies,
		},
	}, nil
}
