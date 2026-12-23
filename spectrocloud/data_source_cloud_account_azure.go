package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

var (
	_ datasource.DataSource                     = &cloudAccountAzureDataSource{}
	_ datasource.DataSourceWithConfigure        = &cloudAccountAzureDataSource{}
	_ datasource.DataSourceWithConfigValidators = &cloudAccountAzureDataSource{}
)

// NewCloudAccountAzureDataSource returns the spectrocloud_cloudaccount_azure data source.
func NewCloudAccountAzureDataSource() datasource.DataSource {
	return &cloudAccountAzureDataSource{}
}

type cloudAccountAzureDataSource struct {
	frameworkDataSource
}

type cloudAccountAzureDataSourceModel struct {
	ID                       types.String `tfsdk:"id"`
	Name                     types.String `tfsdk:"name"`
	Context                  types.String `tfsdk:"context"`
	AzureTenantID            types.String `tfsdk:"azure_tenant_id"`
	AzureClientID            types.String `tfsdk:"azure_client_id"`
	TenantName               types.String `tfsdk:"tenant_name"`
	DisablePropertiesRequest types.Bool   `tfsdk:"disable_properties_request"`
}

var cloudAccountAzureLookup = cloudAccountLookup[*models.V1AzureAccount]{
	meta:            func(a *models.V1AzureAccount) *models.V1ObjectMeta { return a.Metadata },
	multipleSummary: "Found multiple cloud accounts",
	multipleDetail:  "more than 1 account found for name - '%s'. Kindly re-try with `context` set, Allowed value `project` or `tenant`",
	notFoundSummary: "Unable to find azure cloud account",
	notFoundDetail:  "Unable to find the specified azure cloud account",
}

func (d *cloudAccountAzureDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudaccount_azure"
}

func (d *cloudAccountAzureDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A data source for retrieving information about an Azure cloud account registered in Palette.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "ID of the Azure cloud account registered in Palette.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Name of the Azure cloud account registered in Palette.",
			},
			"context": schema.StringAttribute{
				Optional:    true,
				Validators:  cloudAccountContextValidators(),
				Description: "The context of the cluster. Allowed values are `project` or `tenant` or ``. ",
			},
			"azure_tenant_id": schema.StringAttribute{
				Computed:    true,
				Description: "The tenant ID of the Azure cloud account registered in Palette.",
			},
			"azure_client_id": schema.StringAttribute{
				Computed:    true,
				Description: "The unique client ID from Azure Management Portal.",
			},
			"tenant_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the Azure tenant.",
			},
			"disable_properties_request": schema.BoolAttribute{
				Computed:    true,
				Description: "The status of the disable properties option.",
			},
		},
	}
}

func (d *cloudAccountAzureDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return cloudAccountConfigValidators()
}

func (d *cloudAccountAzureDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *cloudAccountAzureDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg cloudAccountAzureDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	accounts, err := d.client("").GetCloudAccountsAzure()
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	account, ok := cloudAccountAzureLookup.find(accounts, cfg.ID.ValueString(), cfg.Name.ValueString(), cfg.Context.ValueString(), &resp.Diagnostics)
	if !ok {
		return
	}

	var tenantID, clientID string
	if account.Spec != nil {
		tenantID, clientID = derefString(account.Spec.TenantID), derefString(account.Spec.ClientID)
	}
	// context is null when not set or empty (the SDK v2 provider stored "" as null).
	resp.Diagnostics.Append(resp.State.Set(ctx, &cloudAccountAzureDataSourceModel{
		ID:                       types.StringValue(account.Metadata.UID),
		Name:                     types.StringValue(account.Metadata.Name),
		Context:                  cloudAccountContextState(cfg.Context),
		AzureTenantID:            types.StringValue(tenantID),
		AzureClientID:            types.StringValue(clientID),
		TenantName:               types.StringNull(),
		DisablePropertiesRequest: types.BoolNull(),
	})...)
}
