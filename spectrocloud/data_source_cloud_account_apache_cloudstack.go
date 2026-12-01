package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

var (
	_ datasource.DataSource                     = &cloudAccountApacheCloudStackDataSource{}
	_ datasource.DataSourceWithConfigure        = &cloudAccountApacheCloudStackDataSource{}
	_ datasource.DataSourceWithConfigValidators = &cloudAccountApacheCloudStackDataSource{}
)

// NewCloudAccountApacheCloudStackDataSource returns the spectrocloud_cloudaccount_apache_cloudstack data source.
func NewCloudAccountApacheCloudStackDataSource() datasource.DataSource {
	return &cloudAccountApacheCloudStackDataSource{}
}

type cloudAccountApacheCloudStackDataSource struct {
	frameworkDataSource
}

type cloudAccountApacheCloudStackDataSourceModel struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	Context               types.String `tfsdk:"context"`
	PrivateCloudGatewayID types.String `tfsdk:"private_cloud_gateway_id"`
}

var cloudAccountApacheCloudStackLookup = cloudAccountLookup[*models.V1CloudStackAccount]{
	meta:            func(a *models.V1CloudStackAccount) *models.V1ObjectMeta { return a.Metadata },
	multipleSummary: "Found multiple cloud accounts",
	multipleDetail:  "more than 1 account found for name - '%s'. Kindly re-try with `context` set, Allowed value `project` or `tenant`",
	notFoundSummary: "Unable to find Apache CloudStack cloud account",
	notFoundDetail:  "Unable to find the specified Apache CloudStack cloud account",
}

func (d *cloudAccountApacheCloudStackDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudaccount_apache_cloudstack"
}

func (d *cloudAccountApacheCloudStackDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up an Apache CloudStack cloud account by ID or name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The unique ID of the Apache CloudStack cloud account. Either `id` or `name` must be provided, but not both.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the Apache CloudStack cloud account. Either `id` or `name` must be provided, but not both.",
			},
			"context": schema.StringAttribute{
				Optional:    true,
				Validators:  cloudAccountContextValidators(),
				Description: "The context of the account. Allowed values are `project` or `tenant` or ``. ",
			},
			"private_cloud_gateway_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the Private Cloud Gateway associated with this Apache CloudStack cloud account.",
			},
		},
	}
}

func (d *cloudAccountApacheCloudStackDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return cloudAccountConfigValidators()
}

func (d *cloudAccountApacheCloudStackDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *cloudAccountApacheCloudStackDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg cloudAccountApacheCloudStackDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	accounts, err := d.client("").GetCloudAccountsCloudStack()
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	account, ok := cloudAccountApacheCloudStackLookup.find(accounts, cfg.ID.ValueString(), cfg.Name.ValueString(), cfg.Context.ValueString(), &resp.Diagnostics)
	if !ok {
		return
	}

	// context is null when not set or empty (the SDK v2 provider stored "" as null).
	resp.Diagnostics.Append(resp.State.Set(ctx, &cloudAccountApacheCloudStackDataSourceModel{
		ID:                    types.StringValue(account.Metadata.UID),
		Name:                  types.StringValue(account.Metadata.Name),
		Context:               cloudAccountContextState(cfg.Context),
		PrivateCloudGatewayID: types.StringValue(privateCloudGatewayID(account.Metadata)),
	})...)
}
