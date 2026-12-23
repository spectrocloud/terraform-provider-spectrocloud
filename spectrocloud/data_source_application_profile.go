package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &applicationProfileDataSource{}
	_ datasource.DataSourceWithConfigure = &applicationProfileDataSource{}
)

// defaultApplicationProfileVersion is the version looked up when none is given.
const defaultApplicationProfileVersion = "1.0.0"

// NewApplicationProfileDataSource returns the spectrocloud_application_profile data source.
func NewApplicationProfileDataSource() datasource.DataSource {
	return &applicationProfileDataSource{}
}

type applicationProfileDataSource struct {
	frameworkDataSource
}

type applicationProfileDataSourceModel struct {
	ID      types.String `tfsdk:"id"`
	Name    types.String `tfsdk:"name"`
	Version types.String `tfsdk:"version"`
}

func (d *applicationProfileDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_application_profile"
}

func (d *applicationProfileDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to get the details of an existing application profile.",
		Attributes: map[string]schema.Attribute{
			// The SDK v2 provider added `id` to every schema, as optional and computed.
			"id": schema.StringAttribute{
				Computed: true,
				Optional: true,
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Name of the application profile to look up.",
			},
			"version": schema.StringAttribute{
				Computed:    true,
				Optional:    true,
				Description: "The version of the app profile. Default value is '1.0.0'.",
			},
		},
	}
}

func (d *applicationProfileDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *applicationProfileDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg applicationProfileDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	name := cfg.Name.ValueString()
	if name == "" {
		noResult(ctx, resp)
		return
	}
	version := cfg.Version.ValueString()
	if version == "" {
		version = defaultApplicationProfileVersion
	}

	profile, uid, foundVersion, err := d.client("").GetApplicationProfileByNameAndVersion(name, version)
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &applicationProfileDataSourceModel{
		ID:      types.StringValue(uid),
		Name:    types.StringValue(profile.Metadata.Name),
		Version: types.StringValue(foundVersion),
	})...)
}
