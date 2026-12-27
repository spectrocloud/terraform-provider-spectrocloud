package spectrocloud

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                 = &filterResource{}
	_ resource.ResourceWithConfigure    = &filterResource{}
	_ resource.ResourceWithImportState  = &filterResource{}
	_ resource.ResourceWithUpgradeState = &filterResource{}
)

const (
	filterOperationTimeout = 10 * time.Minute
	// filterSchemaVersion is the schema version of SDK v2; version 3 made `filters` a set.
	filterSchemaVersion = 3
)

// NewFilterResource returns the spectrocloud_filter resource.
func NewFilterResource() resource.Resource {
	return &filterResource{}
}

type filterResource struct {
	frameworkResource
}

type filterModel struct {
	ID       types.String   `tfsdk:"id"`
	Metadata types.List     `tfsdk:"metadata"`
	Spec     types.List     `tfsdk:"spec"`
	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

type filterMetadataModel struct {
	Name types.String `tfsdk:"name"`
}

type filterSpecModel struct {
	FilterGroup types.List `tfsdk:"filter_group"`
}

type filterGroupModel struct {
	Conjunction types.String `tfsdk:"conjunction"`
	Filters     types.Set    `tfsdk:"filters"`
}

type filterItemModel struct {
	Key      types.String `tfsdk:"key"`
	Negation types.Bool   `tfsdk:"negation"`
	Operator types.String `tfsdk:"operator"`
	Values   types.List   `tfsdk:"values"`
}

var (
	filterMetadataAttrTypes = map[string]attr.Type{"name": types.StringType}
	filterItemAttrTypes     = map[string]attr.Type{
		"key":      types.StringType,
		"negation": types.BoolType,
		"operator": types.StringType,
		"values":   types.ListType{ElemType: types.StringType},
	}
	filterGroupAttrTypes = map[string]attr.Type{
		"conjunction": types.StringType,
		"filters":     types.SetType{ElemType: types.ObjectType{AttrTypes: filterItemAttrTypes}},
	}
	filterSpecAttrTypes = map[string]attr.Type{
		"filter_group": types.ListType{ElemType: types.ObjectType{AttrTypes: filterGroupAttrTypes}},
	}
)

func (r *filterResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_filter"
}

func (r *filterResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     filterSchemaVersion,
		Description: "A resource for creating and managing filters.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
		},
		Blocks: map[string]schema.Block{
			"metadata": schema.ListNestedBlock{
				Description: "Metadata of the filter.",
				Validators:  exactlyOne(),
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Required:    true,
							Description: "The name of the filter.",
						},
					},
				},
			},
			"spec": schema.ListNestedBlock{
				Description: "Specification of the filter.",
				Validators:  exactlyOne(),
				NestedObject: schema.NestedBlockObject{
					Blocks: map[string]schema.Block{
						"filter_group": schema.ListNestedBlock{
							Description: "Filter group of the filter.",
							Validators:  exactlyOne(),
							NestedObject: schema.NestedBlockObject{
								Attributes: map[string]schema.Attribute{
									"conjunction": schema.StringAttribute{
										Required:    true,
										Validators:  []validator.String{stringvalidator.OneOf("and", "or")},
										Description: "Conjunction operation of the filter group. Valid values are 'and' and 'or'.",
									},
								},
								Blocks: map[string]schema.Block{
									"filters": schema.SetNestedBlock{
										Description: "List of filters in the filter group.",
										Validators:  []validator.Set{setvalidator.SizeAtLeast(1)},
										NestedObject: schema.NestedBlockObject{
											Attributes: map[string]schema.Attribute{
												"key": schema.StringAttribute{
													Required:    true,
													Description: "Key of the filter.",
												},
												"negation": schema.BoolAttribute{
													Optional:    true,
													Computed:    true,
													Default:     booldefault.StaticBool(false),
													Description: "Negation flag of the filter condition.",
												},
												"operator": schema.StringAttribute{
													Required:    true,
													Validators:  []validator.String{stringvalidator.OneOf("eq")},
													Description: "Operator of the filter. Valid values are 'eq'.",
												},
												"values": schema.ListAttribute{
													ElementType: types.StringType,
													Required:    true,
													Description: "Values of the filter.",
												},
											},
										},
									},
								},
							},
						},
					},
				},
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *filterResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// UpgradeState upgrades state written by SDK v2 at schema version 2, where `filters` was a list.
// Both are JSON arrays in state, so the raw state is read as the current schema.
func (r *filterResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		filterSchemaVersion - 1: {
			StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
				if req.RawState == nil {
					resp.Diagnostics.AddError("Unable to upgrade the filter state", "The prior state is missing.")
					return
				}
				var schemaResp resource.SchemaResponse
				r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
				typ := schemaResp.Schema.Type().TerraformType(ctx)
				value, err := req.RawState.UnmarshalWithOpts(typ, tfprotov6.UnmarshalOpts{
					ValueFromJSONOpts: tftypes.ValueFromJSONOpts{IgnoreUndefinedAttributes: true},
				})
				if err != nil {
					resp.Diagnostics.AddError("Unable to upgrade the filter state", err.Error())
					return
				}
				dv, err := tfprotov6.NewDynamicValue(typ, value)
				if err != nil {
					resp.Diagnostics.AddError("Unable to upgrade the filter state", err.Error())
					return
				}
				resp.DynamicValue = &dv
			},
		},
	}
}

func filterEntityFromModel(ctx context.Context, m filterModel) (*models.V1TagFilter, diag.Diagnostics) {
	var diags diag.Diagnostics
	filter := &models.V1TagFilter{}
	if md, ok, d := firstElement[filterMetadataModel](ctx, m.Metadata); ok {
		filter.Metadata = &models.V1ObjectMetaInputEntity{Name: md.Name.ValueString()}
	} else {
		diags.Append(d...)
	}
	spec, ok, d := firstElement[filterSpecModel](ctx, m.Spec)
	diags.Append(d...)
	if !ok {
		return filter, diags
	}
	group, ok, d := firstElement[filterGroupModel](ctx, spec.FilterGroup)
	diags.Append(d...)
	filter.Spec = &models.V1TagFilterSpec{}
	if !ok {
		return filter, diags
	}
	var items []filterItemModel
	if !group.Filters.IsNull() && !group.Filters.IsUnknown() {
		diags.Append(group.Filters.ElementsAs(ctx, &items, false)...)
	}
	conjunction := models.V1SearchFilterConjunctionOperator(group.Conjunction.ValueString())
	filters := make([]*models.V1TagFilterItem, len(items))
	for i, item := range items {
		values, d := stringsFromList(ctx, item.Values)
		diags.Append(d...)
		filters[i] = &models.V1TagFilterItem{
			Key:      item.Key.ValueString(),
			Negation: item.Negation.ValueBool(),
			Operator: models.V1SearchFilterKeyValueOperator(item.Operator.ValueString()),
			Values:   values,
		}
	}
	filter.Spec.FilterGroup = &models.V1TagFilterGroup{Conjunction: &conjunction, Filters: filters}
	return filter, diags
}

// flattenFilterModel sets metadata and spec from Palette.
func flattenFilterModel(ctx context.Context, m *filterModel, summary *models.V1TagFilterSummary) diag.Diagnostics {
	var diags diag.Diagnostics
	var metadata []filterMetadataModel
	if summary.Metadata != nil {
		metadata = []filterMetadataModel{{Name: types.StringValue(summary.Metadata.Name)}}
	}
	m.Metadata, diags = listOf(ctx, filterMetadataAttrTypes, metadata)

	var specs []filterSpecModel
	if summary.Spec != nil {
		var groups []filterGroupModel
		if g := summary.Spec.FilterGroup; g != nil {
			conjunction := ""
			if g.Conjunction != nil {
				conjunction = string(*g.Conjunction)
			}
			items := make([]filterItemModel, len(g.Filters))
			for i, f := range g.Filters {
				values := f.Values
				if values == nil {
					values = []string{}
				}
				list, d := types.ListValueFrom(ctx, types.StringType, values)
				diags.Append(d...)
				items[i] = filterItemModel{
					Key:      types.StringValue(f.Key),
					Negation: types.BoolValue(f.Negation),
					Operator: types.StringValue(string(f.Operator)),
					Values:   list,
				}
			}
			filters, d := types.SetValueFrom(ctx, types.ObjectType{AttrTypes: filterItemAttrTypes}, items)
			diags.Append(d...)
			groups = []filterGroupModel{{Conjunction: types.StringValue(conjunction), Filters: filters}}
		}
		groupList, d := listOf(ctx, filterGroupAttrTypes, groups)
		diags.Append(d...)
		specs = []filterSpecModel{{FilterGroup: groupList}}
	}
	var d diag.Diagnostics
	m.Spec, d = listOf(ctx, filterSpecAttrTypes, specs)
	diags.Append(d...)
	return diags
}

func (r *filterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan filterModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, filterOperationTimeout)
	resp.Diagnostics.Append(diags...)

	tagFilter, diags := filterEntityFromModel(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	c := r.client("")
	uid, err := c.CreateTagFilter(tagFilter)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(*uid.UID)
	r.saveAfterWrite(ctx, plan, &resp.State, &resp.Diagnostics)
}

// saveAfterWrite saves the plan, then refreshes it from Palette like the SDK did. When the refresh
// fails the plan stays saved and the error is reported.
func (r *filterResource) saveAfterWrite(ctx context.Context, plan filterModel, state *tfsdk.State, diags *diag.Diagnostics) {
	diags.Append(state.Set(ctx, &plan)...)
	if diags.HasError() {
		return
	}
	summary, err := r.client("").GetTagFilter(plan.ID.ValueString())
	if err != nil {
		addAPIError(diags, err)
		return
	}
	diags.Append(flattenFilterModel(ctx, &plan, summary)...)
	if diags.HasError() {
		return
	}
	diags.Append(state.Set(ctx, &plan)...)
}

func (r *filterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state filterModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	summary, err := r.client("").GetTagFilter(state.ID.ValueString())
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	resp.Diagnostics.Append(flattenFilterModel(ctx, &state, summary)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *filterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state filterModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, filterOperationTimeout)
	resp.Diagnostics.Append(diags...)

	tagFilter, diags := filterEntityFromModel(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// A failed update returns without saving, so Terraform keeps the prior state.
	if err := r.client("").UpdateTagFilter(state.ID.ValueString(), tagFilter); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	r.saveAfterWrite(ctx, plan, &resp.State, &resp.Diagnostics)
}

func (r *filterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state filterModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, filterOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.client("").DeleteTagFilter(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState imports a filter by UID or by name.
func (r *filterResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	if req.ID == "" {
		resp.Diagnostics.AddError("filter import ID or name is required", "")
		return
	}
	c := r.client("")

	// Try to get by UID first
	tagFilter, err := c.GetTagFilter(req.ID)
	if err != nil {
		if !herr.IsNotFound(err) {
			resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve filter '%s': %v", req.ID, err), "")
			return
		}
		// Not found by UID — try by name
		filterByName, nameErr := c.GetTagFilterByName(req.ID)
		if nameErr != nil {
			resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve filter by name or id '%s': %v", req.ID, nameErr), "")
			return
		}
		if filterByName == nil || filterByName.Metadata == nil || filterByName.Metadata.UID == "" {
			resp.Diagnostics.AddError(fmt.Sprintf("filter '%s' not found", req.ID), "")
			return
		}
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), filterByName.Metadata.UID)...)
		return
	}
	if tagFilter == nil {
		resp.Diagnostics.AddError(fmt.Sprintf("filter '%s' not found", req.ID), "")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
