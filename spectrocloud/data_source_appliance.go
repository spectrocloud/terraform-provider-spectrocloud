package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

const APPLIANCE_STATUS_DESC = "The status of the appliance. Supported values are: 'ready', 'in-use', and 'unpaired'. "
const APPLIANCE_HEALTH_DESC = "The health of the appliance. Supported values are: 'healthy', and 'unhealthy'. "
const ARCH_DESC = "The architecture of the appliance. Supported values are: 'amd64', and  'arm64'. "

var (
	_ datasource.DataSource                     = &applianceDataSource{}
	_ datasource.DataSourceWithConfigure        = &applianceDataSource{}
	_ datasource.DataSourceWithConfigValidators = &applianceDataSource{}
)

// NewApplianceDataSource returns the spectrocloud_appliance data source.
func NewApplianceDataSource() datasource.DataSource {
	return &applianceDataSource{}
}

type applianceDataSource struct {
	frameworkDataSource
}

type applianceDataSourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Tags         types.Map    `tfsdk:"tags"`
	Status       types.String `tfsdk:"status"`
	Health       types.String `tfsdk:"health"`
	Architecture types.String `tfsdk:"architecture"`
}

func (d *applianceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_appliance"
}

func (d *applianceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Provides details about a single appliance used for Edge Native cluster provisioning.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "ID of the appliance registered in Palette.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "The name of the appliance. ",
			},
			"tags": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The tags of the appliance.",
			},
			"status": schema.StringAttribute{
				Computed:    true,
				Description: APPLIANCE_STATUS_DESC,
			},
			"health": schema.StringAttribute{
				Computed:    true,
				Description: APPLIANCE_HEALTH_DESC,
			},
			"architecture": schema.StringAttribute{
				Computed:    true,
				Description: ARCH_DESC,
			},
		},
	}
}

func (d *applianceDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return cloudAccountConfigValidators() // exactly one of id and name
}

func (d *applianceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *applianceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg applianceDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	c := d.client("")
	var appliance *models.V1EdgeHostDevice
	var err error
	if id := cfg.ID.ValueString(); id != "" {
		if appliance, err = c.GetAppliance(id); err != nil {
			readFailed(ctx, resp, err)
			return
		}
	}
	if name := cfg.Name.ValueString(); name != "" {
		if appliance, err = c.GetApplianceByName(name, nil, "", "", ""); err != nil {
			readFailed(ctx, resp, err)
			return
		}
	}
	if appliance == nil {
		noResult(ctx, resp)
		return
	}

	state := applianceDataSourceModel{
		ID:           types.StringValue(appliance.Metadata.UID),
		Name:         types.StringValue(appliance.Metadata.Name),
		Tags:         types.MapNull(types.StringType),
		Status:       types.StringNull(),
		Health:       types.StringNull(),
		Architecture: types.StringNull(),
	}
	if labels := flattenTagsMap(appliance.Metadata.Labels); labels != nil {
		tags, diags := types.MapValueFrom(ctx, types.StringType, labels)
		resp.Diagnostics.Append(diags...)
		state.Tags = tags
	}
	if appliance.Status != nil {
		state.Status = types.StringValue(appliance.Status.State)
		if appliance.Status.Health != nil {
			state.Health = types.StringValue(appliance.Status.Health.State)
		}
	}
	if appliance.Spec != nil && appliance.Spec.Device != nil && appliance.Spec.Device.ArchType != nil {
		state.Architecture = types.StringValue(*appliance.Spec.Device.ArchType)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
