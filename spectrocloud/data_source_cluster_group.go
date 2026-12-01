package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &clusterGroupDataSource{}
	_ datasource.DataSourceWithConfigure = &clusterGroupDataSource{}
)

// defaultClusterGroupContext is the context used when none is configured. Data
// source schemas in the Framework have no Default, so it is applied in Read.
const defaultClusterGroupContext = "tenant"

// NewClusterGroupDataSource returns the spectrocloud_cluster_group data source.
func NewClusterGroupDataSource() datasource.DataSource {
	return &clusterGroupDataSource{}
}

type clusterGroupDataSource struct {
	frameworkDataSource
}

type clusterGroupDataSourceModel struct {
	ID      types.String `tfsdk:"id"`
	Name    types.String `tfsdk:"name"`
	Context types.String `tfsdk:"context"`
}

func (d *clusterGroupDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster_group"
}

func (d *clusterGroupDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up a cluster group by name within a given context.",
		Attributes: map[string]schema.Attribute{
			// The SDK v2 provider added `id` to every schema, as optional and computed.
			"id": schema.StringAttribute{
				Computed: true,
				Optional: true,
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the cluster group.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Validators: []validator.String{stringvalidator.OneOf("", "tenant", "system", "project")},
				Description: "The context of where the cluster group is located. " +
					"Allowed values  are `system` or `tenant`. Defaults to `tenant`." + PROJECT_NAME_NUANCE,
			},
		},
	}
}

func (d *clusterGroupDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *clusterGroupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg clusterGroupDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	groupContext := defaultClusterGroupContext
	if !cfg.Context.IsNull() {
		groupContext = cfg.Context.ValueString()
	}
	name := cfg.Name.ValueString()
	if name == "" {
		noResult(ctx, resp)
		return
	}

	var uid, groupName string
	switch groupContext {
	case "system", "tenant":
		group, err := d.client(groupContext).GetClusterGroupScopeMetadataByName(name)
		if err != nil {
			readFailed(ctx, resp, err)
			return
		}
		if group == nil {
			noResult(ctx, resp)
			return
		}
		uid, groupName = group.UID, group.Name
	case "project":
		group, err := d.client(groupContext).GetClusterGroupSummaryByName(name)
		if err != nil {
			readFailed(ctx, resp, err)
			return
		}
		if group == nil {
			noResult(ctx, resp)
			return
		}
		uid, groupName = group.Metadata.UID, group.Metadata.Name
	default: // the empty context looks nothing up
		noResult(ctx, resp)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &clusterGroupDataSourceModel{
		ID:      types.StringValue(uid),
		Name:    types.StringValue(groupName),
		Context: types.StringValue(groupContext),
	})...)
}
