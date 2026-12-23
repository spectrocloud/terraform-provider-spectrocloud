package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

var (
	_ datasource.DataSource              = &clusterConfigPolicyDataSource{}
	_ datasource.DataSourceWithConfigure = &clusterConfigPolicyDataSource{}
)

var policyScheduleType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"name":         types.StringType,
	"start_cron":   types.StringType,
	"duration_hrs": types.Int64Type,
}}

// NewClusterConfigPolicyDataSource returns the spectrocloud_cluster_config_policy data source.
func NewClusterConfigPolicyDataSource() datasource.DataSource {
	return &clusterConfigPolicyDataSource{}
}

type clusterConfigPolicyDataSource struct {
	frameworkDataSource
}

func (d *clusterConfigPolicyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster_config_policy"
}

func (d *clusterConfigPolicyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for retrieving information about a cluster config policy (maintenance policy).",
		Attributes: map[string]schema.Attribute{
			// The SDK v2 provider added `id` to every schema, as optional and computed.
			"id": schema.StringAttribute{
				Optional: true,
				Computed: true,
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the cluster config policy.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Validators: []validator.String{stringvalidator.OneOf("project", "tenant")},
				Description: "The context of the cluster config policy. Allowed values are `project` or `tenant`. " +
					"Default value is `project`. " + PROJECT_NAME_NUANCE,
			},
			"tags": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Set of tag strings assigned to the cluster config policy.",
			},
			"schedules": schema.ListAttribute{
				Computed:    true,
				ElementType: policyScheduleType,
				Description: "List of maintenance schedules for the policy.",
			},
		},
	}
}

func (d *clusterConfigPolicyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *clusterConfigPolicyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var name, configContext types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("name"), &name)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("context"), &configContext)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	policyContext := defaultConfigContext
	if !configContext.IsNull() {
		policyContext = configContext.ValueString()
	}
	c := d.client(policyContext)

	summary, err := c.GetClusterConfigPolicyByName(name.ValueString())
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	policy, err := c.GetClusterConfigPolicy(summary.Metadata.UID)
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}

	values := map[string]interface{}{
		"id":      policy.Metadata.UID,
		"name":    policy.Metadata.Name,
		"context": policyContext,
		"tags":    flattenTags(policy.Metadata.Labels),
	}
	if policy.Spec != nil {
		values["schedules"] = flattenClusterConfigPolicySchedulesForDataSource(policy.Spec.Schedules)
	}
	resp.Diagnostics.Append(setStateFromMap(ctx, &resp.State, values)...)
}

// flattenClusterConfigPolicySchedulesForDataSource returns a slice for use with TypeList in data sources
func flattenClusterConfigPolicySchedulesForDataSource(schedules []*models.V1Schedule) []interface{} {
	if schedules == nil {
		return []interface{}{}
	}

	result := make([]interface{}, len(schedules))
	for i, schedule := range schedules {
		m := map[string]interface{}{}
		if schedule.Name != nil {
			m["name"] = *schedule.Name
		}
		if schedule.StartCron != nil {
			m["start_cron"] = *schedule.StartCron
		}
		if schedule.DurationHrs != nil {
			m["duration_hrs"] = int(*schedule.DurationHrs)
		}
		result[i] = m
	}

	return result
}
