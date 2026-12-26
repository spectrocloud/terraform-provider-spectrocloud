package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

var (
	_ datasource.DataSource                     = &cloudAccountGcpDataSource{}
	_ datasource.DataSourceWithConfigure        = &cloudAccountGcpDataSource{}
	_ datasource.DataSourceWithConfigValidators = &cloudAccountGcpDataSource{}
)

// NewCloudAccountGcpDataSource returns the spectrocloud_cloudaccount_gcp data source.
func NewCloudAccountGcpDataSource() datasource.DataSource {
	return &cloudAccountGcpDataSource{}
}

type cloudAccountGcpDataSource struct {
	frameworkDataSource
}

type cloudAccountGcpDataSourceModel struct {
	ID      types.String `tfsdk:"id"`
	Name    types.String `tfsdk:"name"`
	Context types.String `tfsdk:"context"`
}

var cloudAccountGcpLookup = cloudAccountLookup[*models.V1GcpAccount]{
	meta:            func(a *models.V1GcpAccount) *models.V1ObjectMeta { return a.Metadata },
	multipleSummary: "Found multiple cloud accounts",
	multipleDetail:  "more than 1 account found for name - '%s'. Kindly re-try with `context` set, Allowed value `project` or `tenant`",
	notFoundSummary: "Unable to find gcp cloud account",
	notFoundDetail:  "Unable to find the specified gcp cloud account",
}

func (d *cloudAccountGcpDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudaccount_gcp"
}

func (d *cloudAccountGcpDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A data source for retrieving information about a GCP cloud account registered in Palette.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "ID of the GCP cloud account registered in Palette.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Name of the GCP cloud account registered in Palette.",
			},
			"context": schema.StringAttribute{
				Optional:    true,
				Validators:  cloudAccountContextValidators(),
				Description: "The context of the cluster. Allowed values are `project` or `tenant` or ``. ",
			},
		},
	}
}

func (d *cloudAccountGcpDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return cloudAccountConfigValidators()
}

func (d *cloudAccountGcpDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *cloudAccountGcpDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg cloudAccountGcpDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	accounts, err := d.client("").GetCloudAccountsGcp()
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	account, ok := cloudAccountGcpLookup.find(accounts, cfg.ID.ValueString(), cfg.Name.ValueString(), cfg.Context.ValueString(), &resp.Diagnostics)
	if !ok {
		return
	}

	// context is null when not set or empty (the SDK v2 provider stored "" as null).
	resp.Diagnostics.Append(resp.State.Set(ctx, &cloudAccountGcpDataSourceModel{
		ID:      types.StringValue(account.Metadata.UID),
		Name:    types.StringValue(account.Metadata.Name),
		Context: cloudAccountContextState(cfg.Context),
	})...)
}
