package spectrocloud

import (
	"context"
	"fmt"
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
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &clusterConfigPolicyResource{}
	_ resource.ResourceWithConfigure   = &clusterConfigPolicyResource{}
	_ resource.ResourceWithImportState = &clusterConfigPolicyResource{}
)

const clusterConfigPolicyOperationTimeout = 10 * time.Minute

// NewClusterConfigPolicyResource returns the spectrocloud_cluster_config_policy resource.
func NewClusterConfigPolicyResource() resource.Resource {
	return &clusterConfigPolicyResource{}
}

type clusterConfigPolicyResource struct {
	frameworkResource
}

type clusterConfigPolicyModel struct {
	ID         types.String   `tfsdk:"id"`
	Name       types.String   `tfsdk:"name"`
	Context    types.String   `tfsdk:"context"`
	Tags       types.Set      `tfsdk:"tags"`
	PolicyType types.String   `tfsdk:"policy_type"`
	Schedules  types.Set      `tfsdk:"schedules"`
	Timeouts   timeouts.Value `tfsdk:"timeouts"`
}

type clusterConfigPolicyScheduleModel struct {
	Name        types.String `tfsdk:"name"`
	StartCron   types.String `tfsdk:"start_cron"`
	DurationHrs types.Int64  `tfsdk:"duration_hrs"`
}

var clusterConfigPolicyScheduleAttrTypes = map[string]attr.Type{
	"name":         types.StringType,
	"start_cron":   types.StringType,
	"duration_hrs": types.Int64Type,
}

func (r *clusterConfigPolicyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster_config_policy"
}

func (r *clusterConfigPolicyResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     1,
		Description: "A resource for creating and managing cluster config policies (maintenance policies).",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the cluster config policy.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString("project"),
				Validators: []validator.String{stringvalidator.OneOf("project", "tenant")},
				Description: "The context of the cluster config policy. Allowed values are `project` or `tenant`. " +
					"Default value is `project`. " + PROJECT_NAME_NUANCE,
			},
			"tags": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Assign tags to the cluster config policy. Tags can be in the format `key:value` or just `key`.",
			},
			"policy_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("maintenance"),
				Description: "Type of the policy. Allowed values are `maintenance` or `upgrade`(not supported yet). Default value is `maintenance`.",
			},
		},
		Blocks: map[string]schema.Block{
			"schedules": schema.SetNestedBlock{
				Description: "Set of maintenance schedules for the policy.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Required:    true,
							Description: "Name of the upgrade schedule.",
						},
						"start_cron": schema.StringAttribute{
							Required:    true,
							Description: "Cron expression for the start time of the schedule.",
						},
						"duration_hrs": schema.Int64Attribute{
							Required:    true,
							Description: "Specifies the time window in hours during which the system is allowed to start upgrades on eligible clusters. Valid range: 1-24.",
						},
					},
				},
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *clusterConfigPolicyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func (r *clusterConfigPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan clusterConfigPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, clusterConfigPolicyOperationTimeout)
	resp.Diagnostics.Append(diags...)

	policy, d := toClusterConfigPolicy(ctx, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	uid, err := r.client(plan.Context.ValueString()).CreateClusterConfigPolicy(policy)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(*uid.UID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *clusterConfigPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state clusterConfigPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	policy, err := r.client(state.Context.ValueString()).GetClusterConfigPolicy(state.ID.ValueString())
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	if policy == nil || policy.Metadata == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(flattenClusterConfigPolicy(ctx, &state, policy)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// flattenClusterConfigPolicy refreshes the state from the policy.
func flattenClusterConfigPolicy(ctx context.Context, state *clusterConfigPolicyModel, policy *models.V1SpcPolicyEntity) diag.Diagnostics {
	var diags diag.Diagnostics
	state.Name = types.StringValue(policy.Metadata.Name)
	tags, d := tagsToSet(ctx, policy.Metadata.Labels, state.Tags)
	diags.Append(d...)
	state.Tags = tags
	// currently only maintenance policy is supported, hence setting it to maintenance directly
	state.PolicyType = types.StringValue("maintenance")
	if policy.Spec != nil {
		schedules, d := flattenClusterConfigPolicySchedules(ctx, policy.Spec.Schedules)
		diags.Append(d...)
		state.Schedules = schedules
	}
	return diags
}

func (r *clusterConfigPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state clusterConfigPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, clusterConfigPolicyOperationTimeout)
	resp.Diagnostics.Append(diags...)

	policy, d := toClusterConfigPolicy(ctx, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	// A failed update returns without saving, so Terraform keeps the prior state.
	if err := r.client(plan.Context.ValueString()).UpdateClusterConfigPolicy(state.ID.ValueString(), policy); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *clusterConfigPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state clusterConfigPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, clusterConfigPolicyOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.client(state.Context.ValueString()).DeleteClusterConfigPolicy(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState accepts `id_or_name:context`, the context being `project` or `tenant`.
func (r *clusterConfigPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	resourceContext, policyID, err := parseScopedID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	c := r.client(resourceContext)

	uid := ""
	// Try by UID first
	policy, err := c.GetClusterConfigPolicy(policyID)
	if err == nil && policy != nil && policy.Metadata != nil {
		uid = policy.Metadata.UID
	} else if err != nil && !herr.IsNotFound(err) {
		resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve cluster config policy '%s': %s", policyID, err), "")
		return
	}

	if uid == "" {
		// Try by name
		summary, nameErr := c.GetClusterConfigPolicyByName(policyID)
		if nameErr != nil {
			resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve cluster config policy by name or id '%s': %s", policyID, nameErr), "")
			return
		}
		if summary == nil || summary.Metadata == nil {
			resp.Diagnostics.AddError(fmt.Sprintf("cluster config policy '%s' not found in context %s", policyID, resourceContext), "")
			return
		}
		uid = summary.Metadata.UID
		if uid == "" {
			resp.Diagnostics.AddError(fmt.Sprintf("cluster config policy with name '%s' has no UID", policyID), "")
			return
		}
	}

	// Terraform reads the policy after this, to fill in the rest of the state.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), uid)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("context"), resourceContext)...)
}

func toClusterConfigPolicy(ctx context.Context, m clusterConfigPolicyModel) (*models.V1SpcPolicyEntity, diag.Diagnostics) {
	labels, diags := tagsFromSet(ctx, m.Tags)
	schedules, d := expandClusterConfigPolicySchedules(ctx, m.Schedules)
	diags.Append(d...)
	return &models.V1SpcPolicyEntity{
		Metadata: &models.V1ObjectMeta{
			Name:   m.Name.ValueString(),
			Labels: labels,
		},
		Spec: &models.V1SpcPolicySpec{
			Schedules: schedules,
		},
	}, diags
}

func expandClusterConfigPolicySchedules(ctx context.Context, set types.Set) ([]*models.V1Schedule, diag.Diagnostics) {
	if set.IsNull() || set.IsUnknown() || len(set.Elements()) == 0 {
		return nil, nil
	}
	var schedules []clusterConfigPolicyScheduleModel
	diags := set.ElementsAs(ctx, &schedules, false)
	result := make([]*models.V1Schedule, len(schedules))
	for i, s := range schedules {
		name := s.Name.ValueString()
		startCron := s.StartCron.ValueString()
		durationHrs := s.DurationHrs.ValueInt64()
		result[i] = &models.V1Schedule{
			Name:        &name,
			StartCron:   &startCron,
			DurationHrs: &durationHrs,
		}
	}
	return result, diags
}

func flattenClusterConfigPolicySchedules(ctx context.Context, schedules []*models.V1Schedule) (types.Set, diag.Diagnostics) {
	elems := make([]clusterConfigPolicyScheduleModel, 0, len(schedules))
	for _, schedule := range schedules {
		if schedule == nil {
			continue
		}
		m := clusterConfigPolicyScheduleModel{
			Name:        types.StringValue(""),
			StartCron:   types.StringValue(""),
			DurationHrs: types.Int64Value(0),
		}
		if schedule.Name != nil {
			m.Name = types.StringValue(*schedule.Name)
		}
		if schedule.StartCron != nil {
			m.StartCron = types.StringValue(*schedule.StartCron)
		}
		if schedule.DurationHrs != nil {
			m.DurationHrs = types.Int64Value(*schedule.DurationHrs)
		}
		elems = append(elems, m)
	}
	return types.SetValueFrom(ctx, types.ObjectType{AttrTypes: clusterConfigPolicyScheduleAttrTypes}, elems)
}
