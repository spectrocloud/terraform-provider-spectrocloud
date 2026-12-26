package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &pcgIPPoolDataSource{}
	_ datasource.DataSourceWithConfigure = &pcgIPPoolDataSource{}
)

// NewPCGIPPoolDataSource returns the spectrocloud_ippool data source.
func NewPCGIPPoolDataSource() datasource.DataSource {
	return &pcgIPPoolDataSource{}
}

type pcgIPPoolDataSource struct {
	frameworkDataSource
}

type pcgIPPoolDataSourceModel struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	PrivateCloudGatewayID types.String `tfsdk:"private_cloud_gateway_id"`
}

func (d *pcgIPPoolDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ippool"
}

func (d *pcgIPPoolDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up a private cloud gateway IP pool by name.",
		Attributes: map[string]schema.Attribute{
			// The SDK v2 provider added `id` to every schema, as optional and computed.
			"id": schema.StringAttribute{
				Computed: true,
				Optional: true,
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the IP pool.",
			},
			"private_cloud_gateway_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the private cloud gateway.",
			},
		},
	}
}

func (d *pcgIPPoolDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *pcgIPPoolDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg pcgIPPoolDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	pcgUID := cfg.PrivateCloudGatewayID.ValueString()
	pool, err := d.client("").GetIPPoolByName(pcgUID, cfg.Name.ValueString())
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &pcgIPPoolDataSourceModel{
		ID:                    types.StringValue(pool.Metadata.UID),
		Name:                  types.StringValue(pool.Metadata.Name),
		PrivateCloudGatewayID: types.StringValue(pcgUID),
	})...)
}
