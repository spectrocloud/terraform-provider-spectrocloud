package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &registryOciDataSource{}
	_ datasource.DataSourceWithConfigure = &registryOciDataSource{}
)

// NewRegistryOciDataSource returns the spectrocloud_registry_oci data source.
func NewRegistryOciDataSource() datasource.DataSource {
	return &registryOciDataSource{}
}

type registryOciDataSource struct {
	frameworkDataSource
}

type registryOciDataSourceModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
}

func (d *registryOciDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_registry_oci"
}

func (d *registryOciDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up an OCI registry by name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Optional:    true,
				Description: "The unique identifier of the OCI registry.",
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the OCI registry.",
			},
		},
	}
}

func (d *registryOciDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *registryOciDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg registryOciDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	name := cfg.Name.ValueString()
	if name == "" {
		noResult(ctx, resp)
		return
	}
	registry, err := d.client("").GetOciRegistryByName(name)
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &registryOciDataSourceModel{
		ID:   types.StringValue(registry.Metadata.UID),
		Name: types.StringValue(registry.Metadata.Name),
	})...)
}
