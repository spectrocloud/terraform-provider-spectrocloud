package spectrocloud

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

var (
	_ datasource.DataSource              = &macrosDataSource{}
	_ datasource.DataSourceWithConfigure = &macrosDataSource{}
)

// defaultMacrosContext is the context used when none is configured. Data source
// schemas in the Framework have no Default, so it is applied in Read.
const defaultMacrosContext = "tenant"

// NewMacrosDataSource returns the spectrocloud_macros data source.
func NewMacrosDataSource() datasource.DataSource {
	return &macrosDataSource{}
}

type macrosDataSource struct {
	frameworkDataSource
}

type macrosDataSourceModel struct {
	Context    types.String `tfsdk:"context"`
	MacrosMap  types.Map    `tfsdk:"macros_map"`
	MacroName  types.String `tfsdk:"macro_name"`
	MacroValue types.String `tfsdk:"macro_value"`
	ID         types.String `tfsdk:"id"`
}

func (d *macrosDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_macros"
}

func (d *macrosDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to get the ID of a macros resource for use with terraform import.",
		Attributes: map[string]schema.Attribute{
			"context": schema.StringAttribute{
				Optional:    true,
				Description: "The context to retrieve macros from. Valid values are `project` or `tenant`. Defaults to `tenant`.",
				Validators:  []validator.String{stringvalidator.OneOf("project", "tenant")},
			},
			"macros_map": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Map of macros where the key is the macro name and the value is the macro value. ",
			},
			"macro_name": schema.StringAttribute{
				Optional:    true,
				Description: "The name of the macros resource. If specified, the data source will return the macros with this name.",
			},
			"macro_value": schema.StringAttribute{
				Computed:    true,
				Description: "The value of the macros resource. This will be set if `macro_name` is specified.",
			},
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "unique identifier for the macros resource, which is the UID of the project or tenant.",
			},
		},
	}
}

func (d *macrosDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *macrosDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg macrosDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	macroContext := defaultMacrosContext
	if !cfg.Context.IsNull() {
		macroContext = cfg.Context.ValueString()
	}
	c := d.client("")

	var uid string
	var macros []*models.V1Macro
	var err error
	if macroContext == "project" {
		uid = d.meta.ProjectUID
		macros, err = c.GetMacros(uid)
	} else {
		uid, _ = c.GetTenantUID()
		macros, err = c.GetMacros("")
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if len(macros) == 0 {
		resp.Diagnostics.AddError(fmt.Sprintf("no macros found for context '%s'", macroContext), "")
		return
	}

	macroName := cfg.MacroName.ValueString()
	macroMap := make(map[string]string, len(macros))
	macroValue := types.StringNull()
	for _, macro := range macros {
		macroMap[macro.Name] = macro.Value
		if macroName != "" && macro.Name == macroName {
			macroValue = types.StringValue(macro.Value)
		}
	}
	if _, found := macroMap[macroName]; macroName != "" && !found {
		resp.Diagnostics.AddError(fmt.Sprintf("macro with name '%s' not found", macroName), "")
		return
	}
	macrosMap, diags := types.MapValueFrom(ctx, types.StringType, macroMap)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The id is the UID of the macros resource; without one nothing is returned.
	id, _ := c.GetMacrosID(uid)
	if id == "" {
		noResult(ctx, resp)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &macrosDataSourceModel{
		Context:    types.StringValue(macroContext),
		MacrosMap:  macrosMap,
		MacroName:  nullIfEmpty(cfg.MacroName),
		MacroValue: macroValue,
		ID:         types.StringValue(id),
	})...)
}
