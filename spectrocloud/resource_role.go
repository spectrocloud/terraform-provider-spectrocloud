package spectrocloud

import (
	"context"
	"fmt"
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
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &roleResource{}
	_ resource.ResourceWithConfigure   = &roleResource{}
	_ resource.ResourceWithImportState = &roleResource{}
)

const roleOperationTimeout = 10 * time.Minute

// NewRoleResource returns the spectrocloud_role resource.
func NewRoleResource() resource.Resource {
	return &roleResource{}
}

type roleResource struct {
	frameworkResource
}

type roleResourceModel struct {
	ID          types.String   `tfsdk:"id"`
	Name        types.String   `tfsdk:"name"`
	Type        types.String   `tfsdk:"type"`
	Permissions types.Set      `tfsdk:"permissions"`
	Timeouts    timeouts.Value `tfsdk:"timeouts"`
}

func (r *roleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role"
}

func (r *roleResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "The role resource allows you to manage roles in Palette.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the role.",
			},
			"type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("project"),
				Validators:  []validator.String{stringvalidator.OneOf("project", "tenant", "resource")},
				Description: "The role type. Allowed values are `project` or `tenant` or `resource`",
			},
			"permissions": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Set of permission ID strings assigned to the role.",
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *roleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func (r *roleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan roleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	// The Palette client takes no context, so a timeout is only checked, not enforced.
	_, diags := plan.Timeouts.Create(ctx, roleOperationTimeout)
	resp.Diagnostics.Append(diags...)

	role, d := roleEntity(ctx, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	uid, err := r.client("tenant").CreateRole(role)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *roleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state roleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	role, err := r.client("tenant").GetRoleByID(state.ID.ValueString())
	if err != nil {
		if herr.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if role == nil || role.Metadata == nil || role.Spec == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	state.Name = types.StringValue(role.Metadata.Name)
	state.Type = types.StringValue(string(role.Spec.Scope))
	permissions, d := types.SetValueFrom(ctx, types.StringType, role.Spec.Permissions)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Permissions = permissions
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *roleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state roleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, roleOperationTimeout)
	resp.Diagnostics.Append(diags...)

	role, d := roleEntity(ctx, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client("tenant").UpdateRole(role, state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *roleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state roleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, roleOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.client("tenant").DeleteRole(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState accepts the UID or the name of a role.
func (r *roleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client("tenant")

	importID := req.ID
	if importID == "" {
		resp.Diagnostics.AddError("role import ID or name is required", "")
		return
	}

	// Try the UID first, then the name.
	role, err := c.GetRoleByID(importID)
	switch {
	case err == nil && role != nil:
		// importID is the UID.
	case err == nil:
		resp.Diagnostics.AddError(fmt.Sprintf("role '%s' not found", importID), "")
		return
	case !herr.IsNotFound(err):
		resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve role '%s': %s", importID, err), "")
		return
	default:
		role, err = c.GetRole(importID)
		if err != nil {
			resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve role by name or id '%s': %s", importID, err), "")
			return
		}
		if role == nil || role.Metadata == nil || role.Metadata.UID == "" {
			resp.Diagnostics.AddError(fmt.Sprintf("role '%s' not found", importID), "")
			return
		}
		importID = role.Metadata.UID
	}

	// Terraform reads the role after this, to fill in the rest of the state.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), importID)...)
}

func roleEntity(ctx context.Context, plan roleResourceModel) (*models.V1Role, diag.Diagnostics) {
	var permissions []string
	diags := plan.Permissions.ElementsAs(ctx, &permissions, false)
	roleType := plan.Type.ValueString()
	return &models.V1Role{
		Metadata: &models.V1ObjectMeta{
			Annotations: map[string]string{
				"scope": roleType,
			},
			LastModifiedTimestamp: models.V1Time{},
			Name:                  plan.Name.ValueString(),
		},
		Spec: &models.V1RoleSpec{
			Permissions: permissions,
			Scope:       models.V1Scope(roleType),
			Type:        "user",
		},
		Status: &models.V1RoleStatus{
			IsEnabled: true,
		},
	}, diags
}
