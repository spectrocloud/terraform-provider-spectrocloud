package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &registryHelmDataSource{}
	_ datasource.DataSourceWithConfigure = &registryHelmDataSource{}
)

// NewRegistryHelmDataSource returns the spectrocloud_registry_helm data source.
func NewRegistryHelmDataSource() datasource.DataSource {
	return &registryHelmDataSource{}
}

type registryHelmDataSource struct {
	frameworkDataSource
}

type registryHelmDataSourceModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
}

func (d *registryHelmDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_registry_helm"
}

func (d *registryHelmDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up a Helm registry by name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				Optional: true,
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Name of the Helm registry to look up.",
			},
		},
	}
}

func (d *registryHelmDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *registryHelmDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg registryHelmDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	name := cfg.Name.ValueString()
	if name == "" {
		noResult(ctx, resp)
		return
	}
	registry, err := d.client("").GetHelmRegistryByName(name)
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &registryHelmDataSourceModel{
		ID:   types.StringValue(registry.Metadata.UID),
		Name: types.StringValue(registry.Metadata.Name),
	})...)
}
