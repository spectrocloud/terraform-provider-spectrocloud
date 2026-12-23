package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &hardenedImagesDataSource{}
	_ datasource.DataSourceWithConfigure = &hardenedImagesDataSource{}
)

// hardenedImagesClusterType is one entry of the `clusters` attribute; it mirrors
// hardenedImagesClusterSchema, which the spectrocloud_hardened_images resource uses.
var hardenedImagesClusterType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"uid":          types.StringType,
	"name":         types.StringType,
	"project_uid":  types.StringType,
	"project_name": types.StringType,
	"exclude":      types.BoolType,
	"state":        types.StringType,
	"reason":       types.StringType,
	"message":      types.StringType,
}}

// NewHardenedImagesDataSource returns the spectrocloud_hardened_images data source.
func NewHardenedImagesDataSource() datasource.DataSource {
	return &hardenedImagesDataSource{}
}

type hardenedImagesDataSource struct {
	frameworkDataSource
}

func (d *hardenedImagesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hardened_images"
}

func (d *hardenedImagesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Provides the hardened image rollout status for a tenant. Palette propagates the Spectro " +
			"Cloud registry image pull secret to managed workload clusters so they can pull hardened images, and " +
			"this data source reports how far that rollout has progressed.",
		Attributes: map[string]schema.Attribute{
			// The SDK v2 provider added `id` to every schema, as optional and computed.
			"id": schema.StringAttribute{
				Optional: true,
				Computed: true,
			},
			"cluster_name": schema.StringAttribute{
				Optional:    true,
				Description: "Restrict the report to clusters whose name matches this value.",
			},
			"project_uid": schema.StringAttribute{
				Optional:    true,
				Description: "Restrict the report to clusters that belong to the project with this unique identifier.",
			},
			"state": schema.StringAttribute{
				Computed: true,
				Description: "Aggregated rollout progress for the tenant. Palette reports `Completed` once every " +
					"enrolled cluster holds the secret, `InProgress` while the rollout is running, and `Failed` " +
					"when at least one cluster could not be updated.",
			},
			"failed_clusters_count": schema.Int64Attribute{
				Computed: true,
				Description: "Number of enrolled clusters that Palette could not deliver the image pull secret to. " +
					"Inspect the `clusters` attribute for the per-cluster failure reason.",
			},
			"excluded_cluster_uids": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Unique identifiers of the clusters that are currently opted out of hardened image " +
					"pull secret propagation.",
			},
			"clusters": schema.ListAttribute{
				Computed:    true,
				ElementType: hardenedImagesClusterType,
				Description: "One entry per cluster the filters matched, reporting how far the hardened image " +
					"pull secret rollout has progressed on that cluster. Clusters that are currently opted out " +
					"are listed too.",
			},
		},
	}
}

func (d *hardenedImagesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *hardenedImagesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var clusterName, projectUID types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("cluster_name"), &clusterName)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("project_uid"), &projectUID)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	c := d.client(tenantString)
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	status, err := getHardenedImagesStatus(c, clusterName.ValueString(), projectUID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	var failed int64
	if status.Clusters != nil {
		failed = status.Clusters.Failed
	}
	resp.Diagnostics.Append(setStateFromMap(ctx, &resp.State, map[string]interface{}{
		"id":                    tenantUID,
		"cluster_name":          stringOrNil(nullIfEmpty(clusterName)),
		"project_uid":           stringOrNil(nullIfEmpty(projectUID)),
		"state":                 string(status.State),
		"failed_clusters_count": failed,
		"excluded_cluster_uids": excludedClusterUIDs(status.Items),
		"clusters":              flattenHardenedImagesClusters(status.Items),
	})...)
}

// stringOrNil returns the string of a configured value, or nil when it is null.
func stringOrNil(s types.String) interface{} {
	if s.IsNull() {
		return nil
	}
	return s.ValueString()
}
