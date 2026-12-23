package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &registryPackDataSource{}
	_ datasource.DataSourceWithConfigure = &registryPackDataSource{}
)

// NewRegistryPackDataSource returns the spectrocloud_registry_pack data source.
func NewRegistryPackDataSource() datasource.DataSource {
	return &registryPackDataSource{}
}

type registryPackDataSource struct {
	frameworkDataSource
}

type registryPackDataSourceModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
}

func (d *registryPackDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_registry_pack"
}

func (d *registryPackDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up a Spectro pack registry by name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				Optional: true,
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Name of the pack registry to look up.",
			},
		},
	}
}

func (d *registryPackDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *registryPackDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg registryPackDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	name := cfg.Name.ValueString()
	if name == "" {
		noResult(ctx, resp)
		return
	}
	registry, err := d.client("").GetPackRegistryCommonByName(name)
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &registryPackDataSourceModel{
		ID:   types.StringValue(registry.UID),
		Name: types.StringValue(registry.Name),
	})...)
}
