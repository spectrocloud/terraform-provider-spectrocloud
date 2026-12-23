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
	_ datasource.DataSource              = &filterDataSource{}
	_ datasource.DataSourceWithConfigure = &filterDataSource{}
)

var (
	filterMetadataType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"name":        types.StringType,
		"annotations": types.MapType{ElemType: types.StringType},
		"labels":      types.MapType{ElemType: types.StringType},
	}}
	filterConditionType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"key":      types.StringType,
		"negation": types.BoolType,
		"operator": types.StringType,
		"values":   types.ListType{ElemType: types.StringType},
	}}
	filterGroupType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"conjunction": types.StringType,
		"filters":     types.ListType{ElemType: filterConditionType},
	}}
	filterSpecType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"filter_group": types.ListType{ElemType: filterGroupType},
	}}
)

// NewFilterDataSource returns the spectrocloud_filter data source.
func NewFilterDataSource() datasource.DataSource {
	return &filterDataSource{}
}

type filterDataSource struct {
	frameworkDataSource
}

func (d *filterDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_filter"
}

func (d *filterDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up filter definitions by name.",
		Attributes: map[string]schema.Attribute{
			// The SDK v2 provider added `id` to every schema, as optional and computed.
			"id": schema.StringAttribute{
				Optional: true,
				Computed: true,
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the filter.",
			},
			"metadata": schema.ListAttribute{
				Computed:    true,
				ElementType: filterMetadataType,
			},
			"spec": schema.ListAttribute{
				Computed:    true,
				ElementType: filterSpecType,
			},
		},
	}
}

func (d *filterDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *filterDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var name types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("name"), &name)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	c := d.client("")
	filter, err := c.GetTagFilterByName(name.ValueString())
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	summary, err := c.GetTagFilter(filter.Metadata.UID)
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}

	resp.Diagnostics.Append(setStateFromMap(ctx, &resp.State, map[string]interface{}{
		"id":   summary.Metadata.UID,
		"name": name.ValueString(),
		"metadata": []interface{}{map[string]interface{}{
			"name":        summary.Metadata.Name,
			"annotations": summary.Metadata.Annotations,
			"labels":      summary.Metadata.Labels,
		}},
		"spec": []interface{}{map[string]interface{}{
			"filter_group": flattenFilterGroup(summary.Spec.FilterGroup),
		}},
	})...)
}
