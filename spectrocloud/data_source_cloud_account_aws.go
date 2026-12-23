package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

var (
	_ datasource.DataSource                     = &cloudAccountAwsDataSource{}
	_ datasource.DataSourceWithConfigure        = &cloudAccountAwsDataSource{}
	_ datasource.DataSourceWithConfigValidators = &cloudAccountAwsDataSource{}
)

// NewCloudAccountAwsDataSource returns the spectrocloud_cloudaccount_aws data source.
func NewCloudAccountAwsDataSource() datasource.DataSource {
	return &cloudAccountAwsDataSource{}
}

type cloudAccountAwsDataSource struct {
	frameworkDataSource
}

type cloudAccountAwsDataSourceModel struct {
	ID      types.String `tfsdk:"id"`
	Name    types.String `tfsdk:"name"`
	Context types.String `tfsdk:"context"`
	Depends types.String `tfsdk:"depends"`
}

var cloudAccountAwsLookup = cloudAccountLookup[*models.V1AwsAccount]{
	meta:            func(a *models.V1AwsAccount) *models.V1ObjectMeta { return a.Metadata },
	multipleSummary: "Found more than 1 AWS account",
	multipleDetail:  "more than 1 aws account found for name - '%s'. Kindly re-try with `context` set, Allowed value `project` or `tenant`",
	notFoundSummary: "Unable to find aws cloud account",
	notFoundDetail:  "Unable to find the specified aws cloud account",
}

func (d *cloudAccountAwsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudaccount_aws"
}

func (d *cloudAccountAwsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A data source for retrieving information about an AWS cloud account registered in Palette.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "ID of the AWS cloud account registered in Palette.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Name of the AWS cloud account registered in Palette.",
			},
			"context": schema.StringAttribute{
				Optional:    true,
				Validators:  cloudAccountContextValidators(),
				Description: "The context of the cluster. Allowed values are `project` or `tenant` or ``. ",
			},
			"depends": schema.StringAttribute{
				Optional: true,
				Computed: true,
				// With the SDK v2 provider `depends` took part in "exactly one of id, name", so
				// it could never be set together with either; this keeps that.
				Validators:  []validator.String{stringvalidator.ConflictsWith(path.MatchRoot("id"), path.MatchRoot("name"))},
				Description: "Dependency marker used internally by Terraform graph evaluation.",
			},
		},
	}
}

func (d *cloudAccountAwsDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return cloudAccountConfigValidators()
}

func (d *cloudAccountAwsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *cloudAccountAwsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg cloudAccountAwsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	accounts, err := d.client("").GetCloudAccountsAws()
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	account, ok := cloudAccountAwsLookup.find(accounts, cfg.ID.ValueString(), cfg.Name.ValueString(), cfg.Context.ValueString(), &resp.Diagnostics)
	if !ok {
		return
	}

	// context is null when not set or empty (the SDK v2 provider stored "" as null).
	resp.Diagnostics.Append(resp.State.Set(ctx, &cloudAccountAwsDataSourceModel{
		ID:      types.StringValue(account.Metadata.UID),
		Name:    types.StringValue(account.Metadata.Name),
		Context: cloudAccountContextState(cfg.Context),
		Depends: cfg.Depends,
	})...)
}
