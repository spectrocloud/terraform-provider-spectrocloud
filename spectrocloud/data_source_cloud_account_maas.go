package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

var (
	_ datasource.DataSource                     = &cloudAccountMaasDataSource{}
	_ datasource.DataSourceWithConfigure        = &cloudAccountMaasDataSource{}
	_ datasource.DataSourceWithConfigValidators = &cloudAccountMaasDataSource{}
)

// NewCloudAccountMaasDataSource returns the spectrocloud_cloudaccount_maas data source.
func NewCloudAccountMaasDataSource() datasource.DataSource {
	return &cloudAccountMaasDataSource{}
}

type cloudAccountMaasDataSource struct {
	frameworkDataSource
}

type cloudAccountMaasDataSourceModel struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	Context               types.String `tfsdk:"context"`
	MaasAPIEndpoint       types.String `tfsdk:"maas_api_endpoint"`
	MaasAPIKey            types.String `tfsdk:"maas_api_key"`
	PrivateCloudGatewayID types.String `tfsdk:"private_cloud_gateway_id"`
}

var cloudAccountMaasLookup = cloudAccountLookup[*models.V1MaasAccount]{
	meta:            func(a *models.V1MaasAccount) *models.V1ObjectMeta { return a.Metadata },
	multipleSummary: "Found multiple cloud accounts",
	multipleDetail:  "more than 1 account found for name - '%s'. Kindly re-try with `context` set, Allowed value `project` or `tenant`",
	notFoundSummary: "Unable to find maas cloud account",
	notFoundDetail:  "Unable to find the specified maas cloud account",
}

func (d *cloudAccountMaasDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudaccount_maas"
}

func (d *cloudAccountMaasDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up a MaaS cloud account by ID or name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The unique ID of the cloud account. Either `id` or `name` must be provided, but not both.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the cloud account. This can be used instead of `id` to retrieve the account details. Only one of `id` or `name` can be specified.",
			},
			"context": schema.StringAttribute{
				Optional:    true,
				Validators:  cloudAccountContextValidators(),
				Description: "The context of the cluster. Allowed values are `project` or `tenant` or ``. ",
			},
			"maas_api_endpoint": schema.StringAttribute{
				Computed:    true,
				Description: "The API endpoint of the MaaS account. This value is computed based on the cloud account's configuration and is used for interaction with the MaaS service.",
			},
			"maas_api_key": schema.StringAttribute{
				Computed:    true,
				Description: "The API key associated with the MaaS account. This is used to authenticate API requests to the MaaS service and is computed from the cloud account's credentials.",
			},
			"private_cloud_gateway_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the Private Cloud Gateway associated with this MaaS cloud account.",
			},
		},
	}
}

func (d *cloudAccountMaasDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return cloudAccountConfigValidators()
}

func (d *cloudAccountMaasDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *cloudAccountMaasDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg cloudAccountMaasDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	accounts, err := d.client("").GetCloudAccountsMaas()
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	account, ok := cloudAccountMaasLookup.find(accounts, cfg.ID.ValueString(), cfg.Name.ValueString(), cfg.Context.ValueString(), &resp.Diagnostics)
	if !ok {
		return
	}

	var endpoint, apiKey string
	if account.Spec != nil {
		endpoint, apiKey = derefString(account.Spec.APIEndpoint), derefString(account.Spec.APIKey)
	}
	// context is null when not set or empty (the SDK v2 provider stored "" as null).
	resp.Diagnostics.Append(resp.State.Set(ctx, &cloudAccountMaasDataSourceModel{
		ID:                    types.StringValue(account.Metadata.UID),
		Name:                  types.StringValue(account.Metadata.Name),
		Context:               cloudAccountContextState(cfg.Context),
		MaasAPIEndpoint:       types.StringValue(endpoint),
		MaasAPIKey:            types.StringValue(apiKey),
		PrivateCloudGatewayID: types.StringValue(privateCloudGatewayID(account.Metadata)),
	})...)
}
