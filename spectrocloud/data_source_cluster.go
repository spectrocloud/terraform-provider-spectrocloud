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
	_ datasource.DataSource              = &clusterDataSource{}
	_ datasource.DataSourceWithConfigure = &clusterDataSource{}
)

// defaultClusterContext is the context used when none is configured. Data source
// schemas in the Framework have no Default, so it is applied in Read.
const defaultClusterContext = "project"

// NewClusterDataSource returns the spectrocloud_cluster data source.
func NewClusterDataSource() datasource.DataSource {
	return &clusterDataSource{}
}

type clusterDataSource struct {
	frameworkDataSource
}

type clusterDataSourceModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	AdminKubeConfig types.String `tfsdk:"admin_kube_config"`
	KubeConfig      types.String `tfsdk:"kube_config"`
	Context         types.String `tfsdk:"context"`
	Virtual         types.Bool   `tfsdk:"virtual"`
	State           types.String `tfsdk:"state"`
	Health          types.String `tfsdk:"health"`
	ClusterTimezone types.String `tfsdk:"cluster_timezone"`
}

func (d *clusterDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster"
}

func (d *clusterDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up a cluster by name and retrieving connection details.",
		Attributes: map[string]schema.Attribute{
			// The SDK v2 provider added `id` to every schema, as optional and computed.
			"id": schema.StringAttribute{
				Optional: true,
				Computed: true,
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the cluster.",
			},
			"admin_kube_config": schema.StringAttribute{
				Computed:    true,
				Sensitive:   true,
				Description: "Admin kubeconfig (cluster-admin credential). Computed from the cluster; treat as a highly sensitive secret.",
			},
			"kube_config": schema.StringAttribute{
				Computed:    true,
				Sensitive:   true,
				Description: "Non-admin kubeconfig (credential material). Computed from the cluster; protect like any kubeconfig secret.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Validators: []validator.String{stringvalidator.OneOf("project", "tenant")},
				Description: "The context of the cluster. Allowed values are `project` or `tenant`. " +
					"Defaults to `project`." + PROJECT_NAME_NUANCE,
			},
			"virtual": schema.BoolAttribute{
				Optional:    true,
				Description: "If set to true, the cluster will treated as a virtual cluster. Defaults to `false`.",
			},
			"state": schema.StringAttribute{
				Computed:    true,
				Description: "The current state of the cluster. This is computed automatically.",
			},
			"health": schema.StringAttribute{
				Computed:    true,
				Description: "The current health status of the cluster. This is computed automatically.",
			},
			"cluster_timezone": schema.StringAttribute{
				Computed:    true,
				Description: "The time zone used by this cluster to interpret scheduled operations. Maintenance tasks like upgrades follow this time zone to ensure they run at the appropriate local time for the cluster. Value is in IANA timezone format (e.g., 'America/New_York', 'Asia/Kolkata').",
			},
		},
	}
}

func (d *clusterDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *clusterDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg clusterDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	resourceContext := defaultClusterContext
	if !cfg.Context.IsNull() {
		resourceContext = cfg.Context.ValueString()
	}
	name := cfg.Name.ValueString()
	if name == "" {
		noResult(ctx, resp)
		return
	}

	c := d.client(resourceContext)
	cluster, err := c.GetClusterByName(name, cfg.Virtual.ValueBool())
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	if cluster == nil {
		noResult(ctx, resp)
		return
	}

	uid := cluster.Metadata.UID
	state := clusterDataSourceModel{
		ID:              types.StringValue(uid),
		Name:            types.StringValue(cluster.Metadata.Name),
		AdminKubeConfig: types.StringNull(),
		Context:         types.StringValue(resourceContext),
		Virtual:         cfg.Virtual,
		State:           types.StringNull(),
		Health:          types.StringNull(),
		ClusterTimezone: types.StringNull(),
	}
	// The kubeconfigs are best effort: a failure to fetch one is not an error.
	kubeConfig, _ := c.GetClusterClientKubeConfig(uid)
	state.KubeConfig = types.StringValue(kubeConfig)
	if adminKubeConfig, _ := c.GetClusterAdminKubeConfig(uid); adminKubeConfig != "" {
		state.AdminKubeConfig = types.StringValue(adminKubeConfig)
	}
	if cluster.Status != nil && cluster.Status.State != "" {
		state.State = types.StringValue(cluster.Status.State)
	}
	if summary, summaryErr := c.GetClusterOverview(uid); summaryErr == nil && summary.Status != nil &&
		summary.Status.Health != nil && summary.Status.Health.State != "" {
		state.Health = types.StringValue(summary.Status.Health.State)
	}
	if cluster.Spec != nil && cluster.Spec.ClusterConfig != nil && cluster.Spec.ClusterConfig.Timezone != "" {
		state.ClusterTimezone = types.StringValue(cluster.Spec.ClusterConfig.Timezone)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
