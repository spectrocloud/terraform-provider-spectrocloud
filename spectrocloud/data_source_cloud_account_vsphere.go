package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

var (
	_ datasource.DataSource                     = &cloudAccountVsphereDataSource{}
	_ datasource.DataSourceWithConfigure        = &cloudAccountVsphereDataSource{}
	_ datasource.DataSourceWithConfigValidators = &cloudAccountVsphereDataSource{}
)

// NewCloudAccountVsphereDataSource returns the spectrocloud_cloudaccount_vsphere data source.
func NewCloudAccountVsphereDataSource() datasource.DataSource {
	return &cloudAccountVsphereDataSource{}
}

type cloudAccountVsphereDataSource struct {
	frameworkDataSource
}

type cloudAccountVsphereDataSourceModel struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	Context               types.String `tfsdk:"context"`
	PrivateCloudGatewayID types.String `tfsdk:"private_cloud_gateway_id"`
}

var cloudAccountVsphereLookup = cloudAccountLookup[*models.V1VsphereAccount]{
	meta:            func(a *models.V1VsphereAccount) *models.V1ObjectMeta { return a.Metadata },
	multipleSummary: "Found multiple cloud accounts",
	multipleDetail:  "more than 1 account found for name - '%s'. Kindly re-try with `context` set, Allowed value `project` or `tenant`",
	notFoundSummary: "Unable to find vsphere cloud account",
	notFoundDetail:  "Unable to find the specified vsphere cloud account",
}

func (d *cloudAccountVsphereDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudaccount_vsphere"
}

func (d *cloudAccountVsphereDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up a vSphere cloud account by ID or name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The unique ID of the vSphere cloud account. Either `id` or `name` must be provided, but not both.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the vSphere cloud account. Either `id` or `name` must be provided, but not both.",
			},
			"context": schema.StringAttribute{
				Optional:    true,
				Validators:  cloudAccountContextValidators(),
				Description: "The context of the cluster. Allowed values are `project` or `tenant` or ``. ",
			},
			"private_cloud_gateway_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the Private Cloud Gateway associated with this vSphere cloud account.",
			},
		},
	}
}

func (d *cloudAccountVsphereDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return cloudAccountConfigValidators()
}

func (d *cloudAccountVsphereDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *cloudAccountVsphereDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg cloudAccountVsphereDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	accounts, err := d.client("").GetCloudAccountsVsphere()
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	account, ok := cloudAccountVsphereLookup.find(accounts, cfg.ID.ValueString(), cfg.Name.ValueString(), cfg.Context.ValueString(), &resp.Diagnostics)
	if !ok {
		return
	}

	// context is null when not set or empty (the SDK v2 provider stored "" as null).
	resp.Diagnostics.Append(resp.State.Set(ctx, &cloudAccountVsphereDataSourceModel{
		ID:                    types.StringValue(account.Metadata.UID),
		Name:                  types.StringValue(account.Metadata.Name),
		Context:               cloudAccountContextState(cfg.Context),
		PrivateCloudGatewayID: types.StringValue(privateCloudGatewayID(account.Metadata)),
	})...)
}
