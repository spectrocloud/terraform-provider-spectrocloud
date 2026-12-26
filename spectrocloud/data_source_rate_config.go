package spectrocloud

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &rateConfigDataSource{}
	_ datasource.DataSourceWithConfigure = &rateConfigDataSource{}
)

var (
	cloudInstanceRateType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"compute_rate_proportion": types.Float64Type,
		"memory_rate_proportion":  types.Float64Type,
	}}
	publicCloudRateType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"compute_optimized": types.ListType{ElemType: cloudInstanceRateType},
		"memory_optimized":  types.ListType{ElemType: cloudInstanceRateType},
	}}
	privateCloudRateType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"cpu_unit_price_per_hour":         types.Float64Type,
		"gpu_unit_price_per_hour":         types.Float64Type,
		"memory_unit_price_gib_per_hour":  types.Float64Type,
		"storage_unit_price_gib_per_hour": types.Float64Type,
	}}
	customCloudRateType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"cloud_type":  types.StringType,
		"rate_config": types.ListType{ElemType: privateCloudRateType},
	}}
)

func publicCloudRateDataSourceAttribute(cloudName string) schema.Attribute {
	return schema.ListAttribute{
		Computed:    true,
		ElementType: publicCloudRateType,
		Description: fmt.Sprintf("Rate proportions used to estimate the cost of %s instances.", cloudName),
	}
}

func privateCloudRateDataSourceAttribute(cloudName string) schema.Attribute {
	return schema.ListAttribute{
		Computed:    true,
		ElementType: privateCloudRateType,
		Description: fmt.Sprintf("Unit prices used to estimate the cost of %s resources.", cloudName),
	}
}

// NewRateConfigDataSource returns the spectrocloud_rate_config data source.
func NewRateConfigDataSource() datasource.DataSource {
	return &rateConfigDataSource{}
}

type rateConfigDataSource struct {
	frameworkDataSource
}

func (d *rateConfigDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_rate_config"
}

func (d *rateConfigDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Provides the tenant-level cloud rate config, the unit prices Palette uses to estimate cluster cloud cost and usage cost.",
		// `edge` and `edgeNative` are omitted to match the resource; neither
		// is surfaced by Palette.
		Attributes: map[string]schema.Attribute{
			// The SDK v2 provider added `id` to every schema, as optional and computed.
			"id": schema.StringAttribute{
				Optional: true,
				Computed: true,
			},
			"aws":               publicCloudRateDataSourceAttribute("AWS"),
			"azure":             publicCloudRateDataSourceAttribute("Azure"),
			"gcp":               publicCloudRateDataSourceAttribute("GCP"),
			"vsphere":           privateCloudRateDataSourceAttribute("VMware vSphere"),
			"maas":              privateCloudRateDataSourceAttribute("MAAS"),
			"generic":           privateCloudRateDataSourceAttribute("generic cloud"),
			"apache_cloudstack": privateCloudRateDataSourceAttribute("Apache CloudStack"),
			"custom": schema.ListAttribute{
				Computed:    true,
				ElementType: customCloudRateType,
				Description: "Unit prices applied to the custom cloud types registered in the tenant. One block per custom cloud.",
			},
		},
	}
}

func (d *rateConfigDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *rateConfigDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	c := d.client(tenantString)
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	rateConfig, err := c.GetRateConfig(tenantUID)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	values := map[string]interface{}{"id": tenantUID}
	// Without a rate config nothing but the id is set, as with SDK v2.
	if rateConfig != nil {
		values["aws"] = flattenPublicCloudRateConfig(rateConfig.Aws)
		values["azure"] = flattenPublicCloudRateConfig(rateConfig.Azure)
		values["gcp"] = flattenPublicCloudRateConfig(rateConfig.Gcp)
		values["vsphere"] = flattenPrivateCloudRateConfig(rateConfig.Vsphere)
		values["maas"] = flattenPrivateCloudRateConfig(rateConfig.Maas)
		values["generic"] = flattenPrivateCloudRateConfig(rateConfig.Generic)
		values["apache_cloudstack"] = flattenPrivateCloudRateConfig(rateConfig.ApacheCloudstack)
		values["custom"] = flattenCustomCloudRateConfigs(rateConfig.Custom)
	}
	resp.Diagnostics.Append(setStateFromMap(ctx, &resp.State, values)...)
}
