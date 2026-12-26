package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &appliancesDataSource{}
	_ datasource.DataSourceWithConfigure = &appliancesDataSource{}
)

// defaultAppliancesContext is the context used when none is configured. Data
// source schemas in the Framework have no Default, so it is applied in Read.
const defaultAppliancesContext = "project"

// NewAppliancesDataSource returns the spectrocloud_appliances data source.
func NewAppliancesDataSource() datasource.DataSource {
	return &appliancesDataSource{}
}

type appliancesDataSource struct {
	frameworkDataSource
}

type appliancesDataSourceModel struct {
	ID           types.String `tfsdk:"id"`
	IDs          types.List   `tfsdk:"ids"`
	Context      types.String `tfsdk:"context"`
	Tags         types.Map    `tfsdk:"tags"`
	Status       types.String `tfsdk:"status"`
	Health       types.String `tfsdk:"health"`
	Architecture types.String `tfsdk:"architecture"`
}

func (d *appliancesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_appliances"
}

func (d *appliancesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Provides details about a set of appliances used for Edge Native cluster provisioning. " +
			"Various attributes could be used to search for appliances like `tags`, `status`, `health`, and `architecture`.",
		Attributes: map[string]schema.Attribute{
			// The SDK v2 provider added `id` to every schema, as optional and computed.
			"id": schema.StringAttribute{
				Optional: true,
				Computed: true,
			},
			"ids": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The unique ids of the appliances. This is a computed field and is not required to be set.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Validators: []validator.String{stringvalidator.OneOf("project", "tenant")},
				Description: "The context of the appliances. Allowed values are `project` or `tenant`. " +
					"Defaults to `project`." + PROJECT_NAME_NUANCE,
			},
			"tags": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "A list of tags to filter the appliances.",
			},
			"status": schema.StringAttribute{
				Optional:    true,
				Description: APPLIANCE_STATUS_DESC + " If not specified, all appliances are returned.",
			},
			"health": schema.StringAttribute{
				Optional:    true,
				Description: APPLIANCE_HEALTH_DESC + " If not specified, all appliances are returned.",
			},
			"architecture": schema.StringAttribute{
				Optional:    true,
				Description: ARCH_DESC + " If not specified, all appliances are returned.",
			},
		},
	}
}

func (d *appliancesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *appliancesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg appliancesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	resourceContext := defaultAppliancesContext
	if !cfg.Context.IsNull() {
		resourceContext = cfg.Context.ValueString()
	}

	var tags map[string]string
	stateTags := cfg.Tags
	if !cfg.Tags.IsNull() {
		resp.Diagnostics.Append(cfg.Tags.ElementsAs(ctx, &tags, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if len(tags) == 0 {
			// An empty map filters nothing and, as with SDK v2, is stored as null.
			tags = nil
			stateTags = types.MapNull(types.StringType)
		}
	}

	appliances, err := d.client(resourceContext).GetAppliances(tags, cfg.Status.ValueString(), cfg.Health.ValueString(), cfg.Architecture.ValueString())
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}

	var applianceIDs []string
	for _, appliance := range appliances {
		applianceIDs = append(applianceIDs, appliance.Metadata.UID)
	}
	ids, diags := stringList(ctx, applianceIDs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &appliancesDataSourceModel{
		ID:           types.StringValue(toDatasourcesId("appliance", tags)),
		IDs:          ids,
		Context:      types.StringValue(resourceContext),
		Tags:         stateTags,
		Status:       nullIfEmpty(cfg.Status),
		Health:       nullIfEmpty(cfg.Health),
		Architecture: nullIfEmpty(cfg.Architecture),
	})...)
}
