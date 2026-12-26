package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &pcgDataSource{}
	_ datasource.DataSourceWithConfigure = &pcgDataSource{}
)

// NewPCGDataSource returns the spectrocloud_private_cloud_gateway data source.
func NewPCGDataSource() datasource.DataSource {
	return &pcgDataSource{}
}

type pcgDataSource struct {
	frameworkDataSource
}

type pcgDataSourceModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
}

func (d *pcgDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_private_cloud_gateway"
}

func (d *pcgDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A data resource to get the ID or name of Private Cloud Gateway.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Optional:    true,
				Description: "The ID of Private Cloud Gateway.",
				Validators:  []validator.String{stringvalidator.ConflictsWith(path.MatchRoot("name"))},
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Optional:    true,
				Description: "The name of Private Cloud Gateway.",
			},
		},
	}
}

func (d *pcgDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *pcgDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg pcgDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	// Only `name` looks a gateway up; without it the result is empty, as it was
	// with the SDK v2 data source (see projectDataSource.Read).
	name := cfg.Name.ValueString()
	if name == "" {
		noResult(ctx, resp)
		return
	}
	uid, err := d.client("").GetPCGId(&name)
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &pcgDataSourceModel{
		ID:   types.StringValue(uid),
		Name: types.StringValue(name),
	})...)
}
