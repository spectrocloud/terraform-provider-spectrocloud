package spectrocloud

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &userResource{}
	_ resource.ResourceWithConfigure   = &userResource{}
	_ resource.ResourceWithImportState = &userResource{}
)

const userOperationTimeout = 10 * time.Minute

var userEmailPattern = regexp.MustCompile(`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$`)

// NewUserResource returns the spectrocloud_user resource.
func NewUserResource() resource.Resource {
	return &userResource{}
}

type userResource struct {
	frameworkResource
}

type userResourceModel struct {
	ID            types.String   `tfsdk:"id"`
	FirstName     types.String   `tfsdk:"first_name"`
	LastName      types.String   `tfsdk:"last_name"`
	Email         types.String   `tfsdk:"email"`
	TeamIDs       types.List     `tfsdk:"team_ids"`
	ProjectRole   types.Set      `tfsdk:"project_role"`
	TenantRole    types.Set      `tfsdk:"tenant_role"`
	WorkspaceRole types.Set      `tfsdk:"workspace_role"`
	ResourceRole  types.Set      `tfsdk:"resource_role"`
	Timeouts      timeouts.Value `tfsdk:"timeouts"`
}

type userProjectRoleModel struct {
	ProjectID types.String `tfsdk:"project_id"`
	RoleIDs   types.Set    `tfsdk:"role_ids"`
}

type userWorkspaceModel struct {
	ID      types.String `tfsdk:"id"`
	RoleIDs types.Set    `tfsdk:"role_ids"`
}

type userWorkspaceRoleModel struct {
	ProjectID types.String `tfsdk:"project_id"`
	Workspace types.Set    `tfsdk:"workspace"`
}

type userResourceRoleModel struct {
	ProjectIDs types.Set `tfsdk:"project_ids"`
	FilterIDs  types.Set `tfsdk:"filter_ids"`
	RoleIDs    types.Set `tfsdk:"role_ids"`
}

var (
	stringSetType = types.SetType{ElemType: types.StringType}

	userProjectRoleAttrTypes = map[string]attr.Type{
		"project_id": types.StringType,
		"role_ids":   stringSetType,
	}
	userWorkspaceAttrTypes = map[string]attr.Type{
		"id":       types.StringType,
		"role_ids": stringSetType,
	}
	userWorkspaceRoleAttrTypes = map[string]attr.Type{
		"project_id": types.StringType,
		"workspace":  types.SetType{ElemType: types.ObjectType{AttrTypes: userWorkspaceAttrTypes}},
	}
	userResourceRoleAttrTypes = map[string]attr.Type{
		"project_ids": stringSetType,
		"filter_ids":  stringSetType,
		"role_ids":    stringSetType,
	}
)

func (r *userResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (r *userResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	requiredSet := func(description string) schema.SetAttribute {
		return schema.SetAttribute{Required: true, ElementType: types.StringType, Description: description}
	}

	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "Create and manage projects in Palette.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"first_name": schema.StringAttribute{
				Required:    true,
				Description: "The first name of the user.",
			},
			"last_name": schema.StringAttribute{
				Required:    true,
				Description: "The last name of the user.",
			},
			"email": schema.StringAttribute{
				Required: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(userEmailPattern, "must be a valid email address"),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "The email of the user.",
			},
			"team_ids": schema.ListAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				PlanModifiers: []planmodifier.List{
					listplanmodifier.UseStateForUnknown(),
					listplanmodifier.RequiresReplaceIf(userTeamIDsRequireReplace,
						"A configured change of the team ids replaces the user.",
						"A configured change of the team ids replaces the user."),
				},
				Description: "The team id's assigned to the user. Teams the user joins through `spectrocloud_team` are not tracked here, so membership can be managed on either resource without forcing a replacement.",
			},
			"tenant_role": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "List of tenant role ids to be associated with the user. ",
			},
		},
		Blocks: map[string]schema.Block{
			"project_role": schema.SetNestedBlock{
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"project_id": schema.StringAttribute{
							Required:    true,
							Description: "Project id to be associated with the user.",
						},
						"role_ids": requiredSet("List of project role ids to be associated with the user. "),
					},
				},
				Description: "List of project roles to be associated with the user. ",
			},
			"workspace_role": schema.SetNestedBlock{
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"project_id": schema.StringAttribute{
							Required:    true,
							Description: "Project id to be associated with the user.",
						},
					},
					Blocks: map[string]schema.Block{
						"workspace": schema.SetNestedBlock{
							NestedObject: schema.NestedBlockObject{
								Attributes: map[string]schema.Attribute{
									"id": schema.StringAttribute{
										Required:    true,
										Description: "Workspace id to be associated with the user.",
									},
									"role_ids": requiredSet("List of workspace role ids to be associated with the user."),
								},
							},
							Validators:  []validator.Set{setvalidator.SizeAtLeast(1)},
							Description: "List of workspace roles to be associated with the user. ",
						},
					},
				},
				Description: "List of workspace roles to be associated with the user. ",
			},
			"resource_role": schema.SetNestedBlock{
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"project_ids": requiredSet("Project id's to be associated with the user."),
						"filter_ids":  requiredSet("List of filter ids."),
						"role_ids":    requiredSet("List of resource role ids to be associated with the user."),
					},
				},
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

// userTeamIDsRequireReplace replaces the user when team_ids is configured and differs
// from the state. A null and an empty list are the same here, as they were in SDK v2.
func userTeamIDsRequireReplace(_ context.Context, req planmodifier.ListRequest, resp *listplanmodifier.RequiresReplaceIfFuncResponse) {
	if req.State.Raw.IsNull() || req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if len(req.PlanValue.Elements()) == 0 && len(req.StateValue.Elements()) == 0 {
		return
	}
	resp.RequiresReplace = !req.PlanValue.Equal(req.StateValue)
}

func (r *userResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func (r *userResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan userResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	// The Palette client takes no context, so a timeout is only checked, not enforced.
	_, diags := plan.Timeouts.Create(ctx, userOperationTimeout)
	resp.Diagnostics.Append(diags...)

	c := r.client("tenant")
	user, d := userEntity(ctx, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	uid, err := c.CreateUser(user)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	// If a role cannot be set, the new user is removed again and nothing is saved.
	if d := associateUserRoles(ctx, c, uid, plan); d.HasError() {
		_ = c.DeleteUser(uid)
		resp.Diagnostics.Append(d...)
		return
	}

	plan.ID = types.StringValue(uid)
	// Create does not read the user back, so the team ids Palette reports are not known.
	if plan.TeamIDs.IsUnknown() {
		plan.TeamIDs = types.ListNull(types.StringType)
	}
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// associateUserRoles sets the roles of a new user; a kind of role that is not configured is skipped.
func associateUserRoles(ctx context.Context, c *client.V1Client, uid string, plan userResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	if hasElements(plan.ProjectRole) {
		patch, d := userProjectRolePatch(ctx, plan.ProjectRole)
		diags.Append(d...)
		if diags.HasError() {
			return diags
		}
		if err := c.AssociateUserProjectRole(uid, patch); err != nil {
			diags.AddError(err.Error(), "")
			return diags
		}
	}
	if hasElements(plan.TenantRole) {
		roles, d := stringsFromSet(ctx, plan.TenantRole)
		diags.Append(d...)
		if diags.HasError() {
			return diags
		}
		if err := c.AssociateUserTenantRole(uid, &models.V1UserRoleUIDs{Roles: roles}); err != nil {
			diags.AddError(err.Error(), "")
			return diags
		}
	}
	if hasElements(plan.WorkspaceRole) {
		patch, d := userWorkspaceRolePatch(ctx, plan.WorkspaceRole)
		diags.Append(d...)
		if diags.HasError() {
			return diags
		}
		if err := c.AssociateUserWorkspaceRole(uid, patch); err != nil {
			diags.AddError(err.Error(), "")
			return diags
		}
	}
	if hasElements(plan.ResourceRole) {
		entities, d := userResourceRoleEntities(ctx, plan.ResourceRole)
		diags.Append(d...)
		if diags.HasError() {
			return diags
		}
		for _, entity := range entities {
			if err := c.CreateUserResourceRole(uid, entity); err != nil {
				diags.AddError(err.Error(), "")
				return diags
			}
		}
	}
	return diags
}

func hasElements(set types.Set) bool {
	return !set.IsNull() && !set.IsUnknown() && len(set.Elements()) > 0
}

func (r *userResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state userResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	found, d := readUser(ctx, r.client("tenant"), &state, loadExplicitEmpty(ctx, req.Private))
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// readUser refreshes the state from Palette. It returns false when the user no longer exists.
func readUser(ctx context.Context, c *client.V1Client, state *userResourceModel, explicit explicitEmpty) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics

	user, err := c.GetUserSummaryByEmail(state.Email.ValueString())
	if err != nil {
		if strings.Contains(err.Error(), "user not found for email") {
			return false, diags
		}
		diags.AddError(err.Error(), "")
		return false, diags
	}
	if user == nil || user.Spec == nil {
		return false, diags
	}

	state.FirstName = types.StringValue(user.Spec.FirstName)
	state.LastName = types.StringValue(user.Spec.LastName)
	state.Email = types.StringValue(user.Spec.EmailID)

	prior, d := stringsFromList(ctx, state.TeamIDs)
	diags.Append(d...)
	if teamIDs := flattenUserTeamIDs(prior, user.Spec.Teams); teamIDs != nil {
		list, d := types.ListValueFrom(ctx, types.StringType, teamIDs)
		diags.Append(d...)
		state.TeamIDs = list
	} else if state.TeamIDs.IsUnknown() {
		state.TeamIDs = types.ListNull(types.StringType)
	}
	if diags.HasError() {
		return false, diags
	}

	uid := state.ID.ValueString()

	projectRoles, err := c.GetUserProjectRole(uid)
	if err != nil {
		diags.AddError(err.Error(), "")
		return false, diags
	}
	projects := []userProjectRoleModel{}
	for _, p := range projectRoles.Projects {
		if len(p.Roles) == 0 {
			continue
		}
		roles := make([]string, 0, len(p.Roles))
		for _, role := range p.Roles {
			roles = append(roles, role.UID)
		}
		roleSet, d := stringSet(ctx, roles)
		diags.Append(d...)
		projects = append(projects, userProjectRoleModel{ProjectID: types.StringValue(p.UID), RoleIDs: roleSet})
	}
	state.ProjectRole, d = types.SetValueFrom(ctx, types.ObjectType{AttrTypes: userProjectRoleAttrTypes}, projects)
	diags.Append(d...)

	tenantRoles, err := c.GetUserTenantRole(uid)
	if err != nil {
		diags.AddError(err.Error(), "")
		return false, diags
	}
	tenantIDs := make([]string, 0, len(tenantRoles.Roles))
	for _, role := range tenantRoles.Roles {
		tenantIDs = append(tenantIDs, role.UID)
	}
	state.TenantRole, d = explicit.refreshStringSet(ctx, "tenant_role", state.TenantRole, tenantIDs)
	diags.Append(d...)

	workspaceRoles, err := c.GetUserWorkspaceRole(uid)
	if err != nil {
		diags.AddError(err.Error(), "")
		return false, diags
	}
	workspaceProjects := []userWorkspaceRoleModel{}
	for _, w := range workspaceRoles.Projects {
		workspaces := []userWorkspaceModel{}
		for _, ws := range w.Workspaces {
			roles := make([]string, 0, len(ws.Roles))
			for _, role := range ws.Roles {
				roles = append(roles, role.UID)
			}
			roleSet, d := stringSet(ctx, roles)
			diags.Append(d...)
			workspaces = append(workspaces, userWorkspaceModel{ID: types.StringValue(ws.UID), RoleIDs: roleSet})
		}
		workspaceSet, d := types.SetValueFrom(ctx, types.ObjectType{AttrTypes: userWorkspaceAttrTypes}, workspaces)
		diags.Append(d...)
		workspaceProjects = append(workspaceProjects, userWorkspaceRoleModel{ProjectID: types.StringValue(w.UID), Workspace: workspaceSet})
	}
	state.WorkspaceRole, d = types.SetValueFrom(ctx, types.ObjectType{AttrTypes: userWorkspaceRoleAttrTypes}, workspaceProjects)
	diags.Append(d...)

	resourceRoles, err := c.GetUserResourceRoles(uid)
	if err != nil {
		diags.AddError(err.Error(), "")
		return false, diags
	}
	resourceRoleModels := []userResourceRoleModel{}
	for _, rr := range resourceRoles {
		projectIDs, d1 := stringSet(ctx, convertSummaryToIDS(rr.ProjectUids))
		filterIDs, d2 := stringSet(ctx, convertSummaryToIDS(rr.FilterRefs))
		roleIDs, d3 := stringSet(ctx, convertSummaryToIDS(rr.Roles))
		diags.Append(d1...)
		diags.Append(d2...)
		diags.Append(d3...)
		resourceRoleModels = append(resourceRoleModels, userResourceRoleModel{ProjectIDs: projectIDs, FilterIDs: filterIDs, RoleIDs: roleIDs})
	}
	state.ResourceRole, d = types.SetValueFrom(ctx, types.ObjectType{AttrTypes: userResourceRoleAttrTypes}, resourceRoleModels)
	diags.Append(d...)

	return true, diags
}

func (r *userResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state userResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, userOperationTimeout)
	resp.Diagnostics.Append(diags...)

	c := r.client("tenant")
	uid := state.ID.ValueString()

	// A failed update returns without saving, so Terraform keeps the prior state.
	if !plan.ProjectRole.Equal(state.ProjectRole) {
		if hasElements(state.ProjectRole) {
			resp.Diagnostics.Append(deleteUserProjectRoles(ctx, c, uid, state.ProjectRole)...)
		}
		patch, d := userProjectRolePatch(ctx, plan.ProjectRole)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		if hasElements(plan.ProjectRole) {
			if err := c.AssociateUserProjectRole(uid, patch); err != nil {
				addAPIError(&resp.Diagnostics, err)
				return
			}
		}
	}
	if !plan.TenantRole.Equal(state.TenantRole) {
		roles, d := stringsFromSet(ctx, plan.TenantRole)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		if err := c.AssociateUserTenantRole(uid, &models.V1UserRoleUIDs{Roles: roles}); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
	}
	if !plan.WorkspaceRole.Equal(state.WorkspaceRole) {
		if hasElements(state.WorkspaceRole) {
			resp.Diagnostics.Append(deleteUserWorkspaceRoles(ctx, c, uid, state.WorkspaceRole)...)
		}
		patch, d := userWorkspaceRolePatch(ctx, plan.WorkspaceRole)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		if len(patch.Workspaces) > 0 {
			if err := c.AssociateUserWorkspaceRole(uid, patch); err != nil {
				addAPIError(&resp.Diagnostics, err)
				return
			}
		}
	}
	if !plan.ResourceRole.Equal(state.ResourceRole) {
		existing, _ := c.GetUserResourceRoles(uid)
		for _, role := range existing {
			if err := c.DeleteUserResourceRoles(uid, role.UID); err != nil {
				addAPIError(&resp.Diagnostics, err)
				return
			}
		}
		entities, d := userResourceRoleEntities(ctx, plan.ResourceRole)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		for _, entity := range entities {
			if err := c.CreateUserResourceRole(uid, entity); err != nil {
				addAPIError(&resp.Diagnostics, err)
				return
			}
		}
	}

	plan.ID = state.ID
	if plan.TeamIDs.IsUnknown() {
		plan.TeamIDs = state.TeamIDs
	}
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *userResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state userResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, userOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.client("tenant").DeleteUser(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState imports a user by its UID or its email address.
func (r *userResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	importID := req.ID
	if importID == "" {
		resp.Diagnostics.AddError("user import ID or name is required", "")
		return
	}
	c := r.client("tenant")

	uid, email := "", ""
	user, err := c.GetUserByID(importID)
	switch {
	case err == nil && user != nil:
		uid, email = importID, user.Spec.EmailID
		if user.Metadata != nil && user.Metadata.UID != "" {
			uid = user.Metadata.UID
		}
	case err != nil && !isUserNotFound(err):
		resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve user '%s': %s", importID, err), "")
		return
	case err == nil:
		resp.Diagnostics.AddError(fmt.Sprintf("user '%s' not found", importID), "")
		return
	default:
		// Not found by UID, so try the email address.
		user, err = c.GetUserByEmail(importID)
		if err != nil {
			if !isUserNotFound(err) {
				resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve user by id or email '%s': %s", importID, err), "")
				return
			}
			resp.Diagnostics.AddError(fmt.Sprintf("user '%s' not found", importID), "")
			return
		}
		if user == nil || user.Metadata == nil || user.Metadata.UID == "" {
			resp.Diagnostics.AddError(fmt.Sprintf("user '%s' not found", importID), "")
			return
		}
		uid, email = user.Metadata.UID, user.Spec.EmailID
	}

	// Terraform reads the user after this, to fill in the rest of the state.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), uid)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("email"), email)...)
}

// refreshedOptionals are the optional attributes that Read refreshes from Palette.
func (m userResourceModel) refreshedOptionals() map[string]attr.Value {
	return map[string]attr.Value{"tenant_role": m.TenantRole}
}

func userEntity(ctx context.Context, plan userResourceModel) (*models.V1UserEntity, diag.Diagnostics) {
	user := &models.V1UserEntity{
		Metadata: &models.V1ObjectMeta{
			Name: plan.FirstName.ValueString() + " " + plan.LastName.ValueString(),
		},
		Spec: &models.V1UserSpecEntity{
			EmailID:   plan.Email.ValueString(),
			FirstName: plan.FirstName.ValueString(),
			LastName:  plan.LastName.ValueString(),
		},
	}
	teams, diags := stringsFromList(ctx, plan.TeamIDs)
	if len(teams) > 0 {
		user.Spec.Teams = teams
	}
	return user, diags
}

func userProjectRolePatch(ctx context.Context, mapping types.Set) (*models.V1ProjectRolesPatch, diag.Diagnostics) {
	var diags diag.Diagnostics
	if !hasElements(mapping) {
		return nil, diags
	}
	var elems []userProjectRoleModel
	diags.Append(mapping.ElementsAs(ctx, &elems, false)...)
	projects := make([]*models.V1ProjectRolesPatchProjectsItems0, 0, len(elems))
	for _, e := range elems {
		roles, d := stringsFromSet(ctx, e.RoleIDs)
		diags.Append(d...)
		projects = append(projects, &models.V1ProjectRolesPatchProjectsItems0{ProjectUID: e.ProjectID.ValueString(), Roles: roles})
	}
	return &models.V1ProjectRolesPatch{Projects: projects}, diags
}

func userWorkspaceRolePatch(ctx context.Context, mapping types.Set) (*models.V1WorkspacesRolesPatch, diag.Diagnostics) {
	var diags diag.Diagnostics
	workspaces := make([]*models.V1WorkspaceRolesPatch, 0)
	if !mapping.IsNull() && !mapping.IsUnknown() {
		var projects []userWorkspaceRoleModel
		diags.Append(mapping.ElementsAs(ctx, &projects, false)...)
		for _, project := range projects {
			var elems []userWorkspaceModel
			diags.Append(project.Workspace.ElementsAs(ctx, &elems, false)...)
			for _, ws := range elems {
				roles, d := stringsFromSet(ctx, ws.RoleIDs)
				diags.Append(d...)
				workspaces = append(workspaces, &models.V1WorkspaceRolesPatch{UID: ws.ID.ValueString(), Roles: roles})
			}
		}
	}
	return &models.V1WorkspacesRolesPatch{Workspaces: workspaces}, diags
}

func userResourceRoleEntities(ctx context.Context, mapping types.Set) ([]*models.V1ResourceRolesUpdateEntity, diag.Diagnostics) {
	var diags diag.Diagnostics
	entities := make([]*models.V1ResourceRolesUpdateEntity, 0)
	if mapping.IsNull() || mapping.IsUnknown() {
		return entities, diags
	}
	var elems []userResourceRoleModel
	diags.Append(mapping.ElementsAs(ctx, &elems, false)...)
	for _, e := range elems {
		filters, d1 := stringsFromSet(ctx, e.FilterIDs)
		projectUIDs, d2 := stringsFromSet(ctx, e.ProjectIDs)
		roles, d3 := stringsFromSet(ctx, e.RoleIDs)
		diags.Append(d1...)
		diags.Append(d2...)
		diags.Append(d3...)
		entities = append(entities, &models.V1ResourceRolesUpdateEntity{FilterRefs: filters, ProjectUids: projectUIDs, Roles: roles})
	}
	return entities, diags
}

// deleteUserProjectRoles removes the roles of the projects of the old mapping. Like SDK v2,
// it does not fail when a project cannot be cleared.
func deleteUserProjectRoles(ctx context.Context, c *client.V1Client, uid string, old types.Set) diag.Diagnostics {
	var elems []userProjectRoleModel
	diags := old.ElementsAs(ctx, &elems, false)
	for _, e := range elems {
		_ = c.AssociateUserProjectRole(uid, &models.V1ProjectRolesPatch{
			Projects: []*models.V1ProjectRolesPatchProjectsItems0{{ProjectUID: e.ProjectID.ValueString(), Roles: []string{}}},
		})
	}
	return diags
}

// deleteUserWorkspaceRoles removes the roles of the workspaces of the old mapping, ignoring failures like SDK v2.
func deleteUserWorkspaceRoles(ctx context.Context, c *client.V1Client, uid string, old types.Set) diag.Diagnostics {
	var projects []userWorkspaceRoleModel
	diags := old.ElementsAs(ctx, &projects, false)
	for _, project := range projects {
		var elems []userWorkspaceModel
		diags.Append(project.Workspace.ElementsAs(ctx, &elems, false)...)
		patch := make([]*models.V1WorkspaceRolesPatch, 0, len(elems))
		for _, ws := range elems {
			patch = append(patch, &models.V1WorkspaceRolesPatch{UID: ws.ID.ValueString(), Roles: []string{}})
		}
		_ = c.AssociateUserWorkspaceRole(uid, &models.V1WorkspacesRolesPatch{Workspaces: patch})
	}
	return diags
}

func convertSummaryToIDS(sum []*models.V1UIDSummary) []string {
	out := []string{}
	for _, v := range sum {
		out = append(out, v.UID)
	}
	return out
}

// flattenUserTeamIDs returns the team_ids to store in state. With no prior
// team_ids it returns every team Palette reports (create without team_ids, import).
// Otherwise it keeps only the prior ids Palette still reports, in their prior order,
// so teams joined through spectrocloud_team do not show up as a diff on the user.
func flattenUserTeamIDs(prior []string, teams []*models.V1UIDSummary) []string {
	reported := make([]string, 0, len(teams))
	reportedSet := make(map[string]bool, len(teams))
	for _, team := range teams {
		if team == nil || team.UID == "" {
			continue
		}
		reported = append(reported, team.UID)
		reportedSet[team.UID] = true
	}
	if len(prior) == 0 {
		if len(reported) == 0 {
			return nil
		}
		return reported
	}
	kept := make([]string, 0, len(prior))
	for _, id := range prior {
		if reportedSet[id] {
			kept = append(kept, id)
		}
	}
	return kept
}

// isUserNotFound returns true if the error indicates the user was not found,
// so the importer can fall back to email lookup. The user API returns
// Code:UserNotFound which herr.IsNotFound may not recognize.
func isUserNotFound(err error) bool {
	if err == nil {
		return false
	}
	if herr.IsNotFound(err) {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "UserNotFound") || strings.Contains(s, "Specified user not found")
}
