package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

var (
	_ datasource.DataSource                     = &cloudAccountCustomDataSource{}
	_ datasource.DataSourceWithConfigure        = &cloudAccountCustomDataSource{}
	_ datasource.DataSourceWithConfigValidators = &cloudAccountCustomDataSource{}
)

// NewCloudAccountCustomDataSource returns the spectrocloud_cloudaccount_custom data source.
func NewCloudAccountCustomDataSource() datasource.DataSource {
	return &cloudAccountCustomDataSource{}
}

type cloudAccountCustomDataSource struct {
	frameworkDataSource
}

type cloudAccountCustomDataSourceModel struct {
	ID      types.String `tfsdk:"id"`
	Name    types.String `tfsdk:"name"`
	Context types.String `tfsdk:"context"`
	Cloud   types.String `tfsdk:"cloud"`
}

var cloudAccountCustomLookup = cloudAccountLookup[*models.V1CustomAccount]{
	meta:            func(a *models.V1CustomAccount) *models.V1ObjectMeta { return a.Metadata },
	multipleSummary: "Found multiple cloud accounts",
	multipleDetail:  "more than 1 account found for name - '%s'. Kindly re-try with `context` set, Allowed value `project` or `tenant`",
	notFoundSummary: "Unable to find cloud account",
	notFoundDetail:  "Unable to find the specified aws cloud account",
}

func (d *cloudAccountCustomDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudaccount_custom"
}

func (d *cloudAccountCustomDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up a custom cloud account by ID or name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The unique identifier of the cloud account. Either `id` or `name` must be provided.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the cloud account. Either `id` or `name` must be provided.",
			},
			"context": schema.StringAttribute{
				Optional:    true,
				Validators:  cloudAccountContextValidators(),
				Description: "The context of the cluster. Allowed values are `project` or `tenant` or ``. ",
			},
			"cloud": schema.StringAttribute{
				Required:    true,
				Description: "The custom cloud provider name (e.g., `nutanix`).",
			},
		},
	}
}

func (d *cloudAccountCustomDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return cloudAccountConfigValidators()
}

func (d *cloudAccountCustomDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *cloudAccountCustomDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg cloudAccountCustomDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	accounts, err := d.client("").GetCustomCloudAccountList(cfg.Cloud.ValueString())
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	account, ok := cloudAccountCustomLookup.find(accounts, cfg.ID.ValueString(), cfg.Name.ValueString(), cfg.Context.ValueString(), &resp.Diagnostics)
	if !ok {
		return
	}

	// context is null when not set or empty (the SDK v2 provider stored "" as null).
	resp.Diagnostics.Append(resp.State.Set(ctx, &cloudAccountCustomDataSourceModel{
		ID:      types.StringValue(account.Metadata.UID),
		Name:    types.StringValue(account.Metadata.Name),
		Context: cloudAccountContextState(cfg.Context),
		Cloud:   cfg.Cloud,
	})...)
}
