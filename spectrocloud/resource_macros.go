package spectrocloud

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/apiutil/transport"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &macrosResource{}
	_ resource.ResourceWithConfigure   = &macrosResource{}
	_ resource.ResourceWithImportState = &macrosResource{}
)

const macrosOperationTimeout = 10 * time.Minute

// NewMacrosResource returns the spectrocloud_macros resource.
func NewMacrosResource() resource.Resource {
	return &macrosResource{}
}

type macrosResource struct {
	frameworkResource
}

type macrosModel struct {
	ID       types.String   `tfsdk:"id"`
	Macros   types.Map      `tfsdk:"macros"`
	Context  types.String   `tfsdk:"context"`
	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

func (r *macrosResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_macros"
}

func (r *macrosResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     1,
		Description: "A resource for creating and managing service output variables and macros.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"macros": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "The key-value mapping includes the macro name and its corresponding value, representing either a macro or a service variable output.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString("tenant"),
				Validators: []validator.String{stringvalidator.OneOf("project", "tenant")},
				Description: "The context of the cluster profile. Allowed values are `project` or `tenant`. " +
					"Default value is `project`. " + PROJECT_NAME_NUANCE,
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *macrosResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// contextUID is the UID the macros are scoped to: the provider's project, or empty for the tenant.
func (r *macrosResource) contextUID(macrosContext string) string {
	if macrosContext == "project" {
		return getProviderProjectUID(r.meta)
	}
	return ""
}

func macrosFromMap(ctx context.Context, m types.Map) (map[string]string, error) {
	values := map[string]string{}
	if m.IsNull() || m.IsUnknown() {
		return values, nil
	}
	if diags := m.ElementsAs(ctx, &values, false); diags.HasError() {
		return nil, fmt.Errorf("invalid macros: %v", diags)
	}
	return values, nil
}

func macrosAsAnyMap(values map[string]string) map[string]interface{} {
	out := make(map[string]interface{}, len(values))
	for k, v := range values {
		out[k] = v
	}
	return out
}

func (r *macrosResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan macrosModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, macrosOperationTimeout)
	resp.Diagnostics.Append(diags...)

	macros, err := macrosFromMap(ctx, plan.Macros)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	c := r.client("")
	macroUID, err := c.CreateMacros(r.contextUID(plan.Context.ValueString()), toMacros(macros))
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(macroUID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *macrosResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state macrosModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	c := r.client("")
	contextUID := r.contextUID(state.Context.ValueString())
	prior, err := macrosFromMap(ctx, state.Macros)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	macros, err := c.GetTFMacrosV2(macrosAsAnyMap(prior), contextUID)
	if err != nil {
		r.readFailed(ctx, resp, err)
		return
	}
	if len(macros) == 0 {
		// Deleted - Terraform will recreate it
		resp.State.RemoveResource(ctx)
		return
	}
	macrosID, err := GetMacrosId(c, contextUID)
	if err != nil {
		r.readFailed(ctx, resp, err)
		return
	}
	state.ID = types.StringValue(macrosID)

	values := map[string]string{}
	for _, v := range macros {
		values[v.Name] = v.Value
	}
	var d diag.Diagnostics
	state.Macros, d = stringMapValue(ctx, values)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// readFailed removes the resource when Palette no longer has it, and reports any other error.
func (r *macrosResource) readFailed(ctx context.Context, resp *resource.ReadResponse, err error) {
	if herr.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	log.Printf("[DEBUG] Received error: %#v", err)
	addAPIError(&resp.Diagnostics, err)
}

func (r *macrosResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state macrosModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, macrosOperationTimeout)
	resp.Diagnostics.Append(diags...)

	// A failed update returns without saving, so Terraform keeps the prior state.
	if !plan.Macros.Equal(state.Macros) {
		c := r.client("")
		contextUID := r.contextUID(plan.Context.ValueString())
		oldMacros, err := macrosFromMap(ctx, state.Macros)
		if err != nil {
			resp.Diagnostics.AddError(err.Error(), "")
			return
		}
		newMacros, err := macrosFromMap(ctx, plan.Macros)
		if err != nil {
			resp.Diagnostics.AddError(err.Error(), "")
			return
		}
		existMacros, _ := c.GetExistMacros(macrosAsAnyMap(oldMacros), contextUID)
		if err := c.UpdateMacros(contextUID, mergeExistingMacros(newMacros, existMacros)); err != nil {
			var e *transport.TransportError
			if errors.As(err, &e) && e.HttpCode == 422 && e.Payload != nil {
				e.Payload.Message = e.Payload.Message + "\n Kindly verify if any of the specified macro names already exist in the system."
				addAPIError(&resp.Diagnostics, e)
				return
			}
			addAPIError(&resp.Diagnostics, err)
			return
		}
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *macrosResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state macrosModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, macrosOperationTimeout)
	resp.Diagnostics.Append(diags...)

	macros, err := macrosFromMap(ctx, state.Macros)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	if err := r.client("").DeleteMacros(r.contextUID(state.Context.ValueString()), toMacros(macros)); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState reads the import ID `{UID_or_Name}:{project/tenant}`, the UID or name of the project or tenant
// and the context of the macros.
func (r *macrosResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	parts := strings.Split(req.ID, ":")
	if len(parts) != 2 {
		resp.Diagnostics.AddError("import ID must be in the format '{UID_or_Name}:{project/tenant}'", "")
		return
	}
	inputID, macrosContext := parts[0], parts[1]
	if err := ValidateContext(macrosContext); err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}

	c := r.client(macrosContext)
	// Resolve name → UID if a name was provided instead of a UID
	contextID, err := resolveUidorNameToContextID(r.meta, c, inputID, macrosContext)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}

	var macros []*models.V1Macro
	if macrosContext == "project" {
		projectUID := getProviderProjectUID(r.meta)
		if contextID != projectUID {
			resp.Diagnostics.AddError(fmt.Sprintf("invalid import: given project UID {%s} and provider project UID {%s} are different — cross-project resource imports are not allowed; project UID must match the provider configuration", contextID, projectUID), "")
			return
		}
		macros, err = c.GetMacros(projectUID)
	} else {
		actualTenantID, _ := c.GetTenantUID()
		if contextID != actualTenantID {
			resp.Diagnostics.AddError(fmt.Sprintf("invalid import: tenant UID {%s} does not match your authorized tenant UID {%s}", contextID, actualTenantID), "")
			return
		}
		macros, err = c.GetMacros("")
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	values := map[string]string{}
	for _, v := range macros {
		values[v.Name] = v.Value
	}
	macrosID, err := GetMacrosId(c, contextID)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	imported, d := stringMapValue(ctx, values)
	resp.Diagnostics.Append(d...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("context"), macrosContext)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("macros"), imported)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), macrosID)...)
}

func toMacros(values map[string]string) *models.V1Macros {
	var macro []*models.V1Macro
	for k, v := range values {
		macro = append(macro, &models.V1Macro{Name: k, Value: v})
	}
	return &models.V1Macros{Macros: macro}
}

func mergeExistingMacros(values map[string]string, existMacros []*models.V1Macro) *models.V1Macros {
	retMacros := toMacros(values)
	for _, em := range existMacros {
		retMacros.Macros = append(retMacros.Macros, &models.V1Macro{Name: em.Name, Value: em.Value})
	}
	return retMacros
}

func GetMacrosId(c *client.V1Client, uid string) (string, error) {
	hashId := ""
	if uid != "" {
		hashId = fmt.Sprintf("%s-%s-%s", "project", "macros", uid)
	} else {
		tenantID, err := c.GetTenantUID()
		if err != nil {
			return "", err
		}
		hashId = fmt.Sprintf("%s-%s-%s", "tenant", "macros", tenantID)
	}
	return hashId, nil
}

// resolveUidorNameToContextID resolves a name or UID to the actual context UID.
// macrosContext is optional — if empty or not provided, defaults to "tenant".
//
// For project context: uses a tenant-scoped client to resolve project name → UID
// via GetProjectUID (GetProjects is tenant-scoped and requires a tenant client).
//
// For tenant context: resolves org name → tenant UID via GetUsersInfo.
func resolveUidorNameToContextID(m interface{}, c *client.V1Client, inputID string, macrosContext ...string) (string, error) {
	ctx := "tenant"
	if len(macrosContext) > 0 && macrosContext[0] != "" {
		ctx = macrosContext[0]
	}

	if ctx == "project" {
		// GetProjects is tenant-scoped — must use a tenant client to list/search projects
		tc := getV1ClientWithResourceContext(m, "tenant")
		// Try as UID first
		project, err := tc.GetProject(inputID)
		if err == nil && project != nil {
			return inputID, nil
		}
		// Treat as project name — resolve to UID
		uid, err := tc.GetProjectUID(inputID)
		if err != nil {
			return "", fmt.Errorf("project %q not found: %w", inputID, err)
		}
		return uid, nil
	}

	// Tenant context: check if inputID is already the tenant UID
	actualTenantUID, err := c.GetTenantUID()
	if err != nil {
		return "", fmt.Errorf("failed to retrieve tenant UID: %w", err)
	}
	if inputID == actualTenantUID {
		return inputID, nil
	}

	// Treat as org name — resolve via GetUsersInfo
	info, err := c.GetUsersInfo()
	if err != nil {
		return "", fmt.Errorf("failed to retrieve tenant info: %w", err)
	}
	if info == nil {
		return "", fmt.Errorf("no tenant info returned from API")
	}
	if info.OrgName != inputID {
		return "", fmt.Errorf("tenant name %q does not match your authorized tenant %q", inputID, info.OrgName)
	}
	return info.TenantUID, nil
}
