package spectrocloud

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &teamResource{}
	_ resource.ResourceWithConfigure   = &teamResource{}
	_ resource.ResourceWithImportState = &teamResource{}
)

const teamOperationTimeout = 10 * time.Minute

// NewTeamResource returns the spectrocloud_team resource.
func NewTeamResource() resource.Resource {
	return &teamResource{}
}

type teamResource struct {
	frameworkResource
}

type teamResourceModel struct {
	ID                   types.String   `tfsdk:"id"`
	Name                 types.String   `tfsdk:"name"`
	Users                types.Set      `tfsdk:"users"`
	ProjectRoleMapping   types.Set      `tfsdk:"project_role_mapping"`
	TenantRoleMapping    types.Set      `tfsdk:"tenant_role_mapping"`
	WorkspaceRoleMapping types.Set      `tfsdk:"workspace_role_mapping"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

// A project role mapping and a workspace of a workspace role mapping have the same shape.
type teamRolesModel struct {
	ID    types.String `tfsdk:"id"`
	Roles types.Set    `tfsdk:"roles"`
}

type teamWorkspaceRoleModel struct {
	ID        types.String `tfsdk:"id"`
	Workspace types.Set    `tfsdk:"workspace"`
}

var (
	teamRolesAttrTypes = map[string]attr.Type{
		"id":    types.StringType,
		"roles": types.SetType{ElemType: types.StringType},
	}
	teamWorkspaceRoleAttrTypes = map[string]attr.Type{
		"id":        types.StringType,
		"workspace": types.SetType{ElemType: types.ObjectType{AttrTypes: teamRolesAttrTypes}},
	}
)

func (r *teamResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team"
}

func (r *teamResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	rolesBlock := func(idDescription, rolesDescription string) schema.NestedBlockObject {
		return schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"id": schema.StringAttribute{
					Required:    true,
					Description: idDescription,
				},
				"roles": schema.SetAttribute{
					Required:    true,
					ElementType: types.StringType,
					Description: rolesDescription,
				},
			},
		}
	}

	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "Resource for managing teams and role mappings in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "Name of the team. ",
			},
			"users": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "List of user ids to be associated with the team. ",
			},
			"tenant_role_mapping": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "List of tenant role ids to be associated with the team. ",
			},
		},
		Blocks: map[string]schema.Block{
			"project_role_mapping": schema.SetNestedBlock{
				NestedObject: rolesBlock("Project id to be associated with the team.", "List of project roles to be associated with the team. "),
				Description:  "List of project roles to be associated with the team. ",
			},
			"workspace_role_mapping": schema.SetNestedBlock{
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Required:    true,
							Description: "Project id to be associated with the team.",
						},
					},
					Blocks: map[string]schema.Block{
						"workspace": schema.SetNestedBlock{
							NestedObject: rolesBlock("Workspace id to be associated with the team.", "List of workspace roles to be associated with the team."),
							Description:  "List of workspace roles to be associated with the team. ",
						},
					},
				},
				Description: "List of workspace roles to be associated with the team. ",
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *teamResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func (r *teamResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan teamResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	// The Palette client takes no context, so a timeout is only checked, not enforced.
	_, diags := plan.Timeouts.Create(ctx, teamOperationTimeout)
	resp.Diagnostics.Append(diags...)

	c := r.client("tenant")
	team, d := teamEntity(ctx, "", plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	uid, err := c.CreateTeam(team)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)

	// The team exists from here on. If a role mapping fails, the resource is saved so that
	// Terraform marks it tainted, as SDK v2 did.
	d = associateTeamRoles(ctx, c, uid, plan, types.SetNull(types.ObjectType{AttrTypes: teamWorkspaceRoleAttrTypes}))
	resp.Diagnostics.Append(d...)
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *teamResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state teamResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	resp.Diagnostics.Append(readTeam(ctx, r.client("tenant"), &state, loadExplicitEmpty(ctx, req.Private))...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state.ID.IsNull() {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// readTeam refreshes the state from Palette. It sets the ID to null when the team no longer exists.
func readTeam(ctx context.Context, c *client.V1Client, state *teamResourceModel, explicit explicitEmpty) diag.Diagnostics {
	var diags diag.Diagnostics
	uid := state.ID.ValueString()

	team, err := c.GetTeam(uid)
	if err != nil {
		if herr.IsNotFound(err) {
			state.ID = types.StringNull()
			return diags
		}
		diags.AddError(err.Error(), "")
		return diags
	}
	if team == nil || team.Metadata == nil || team.Spec == nil {
		state.ID = types.StringNull()
		return diags
	}

	state.Name = types.StringValue(team.Metadata.Name)
	users, d := explicit.refreshStringSet(ctx, "users", state.Users, team.Spec.Users)
	diags.Append(d...)
	state.Users = users

	// Like SDK v2, the project and workspace role mappings are only refreshed when Palette
	// reports some.
	projectRoles, err := c.GetTeamProjectRoleAssociation(uid)
	if err != nil {
		diags.AddError(err.Error(), "")
		return diags
	}
	if projectRoles != nil && len(projectRoles.Projects) > 0 {
		mappings := make([]teamRolesModel, 0, len(projectRoles.Projects))
		for _, project := range projectRoles.Projects {
			roles := make([]string, 0, len(project.Roles))
			for _, role := range project.Roles {
				roles = append(roles, role.UID)
			}
			rolesSet, d := stringSet(ctx, roles)
			diags.Append(d...)
			mappings = append(mappings, teamRolesModel{ID: types.StringValue(project.UID), Roles: rolesSet})
		}
		set, d := types.SetValueFrom(ctx, types.ObjectType{AttrTypes: teamRolesAttrTypes}, mappings)
		diags.Append(d...)
		state.ProjectRoleMapping = set
	}

	tenantRoles, err := c.GetTeamTenantRoleAssociation(uid)
	if err != nil {
		diags.AddError(err.Error(), "")
		return diags
	}
	tenantIDs := []string{}
	if tenantRoles != nil {
		for _, role := range tenantRoles.Roles {
			tenantIDs = append(tenantIDs, role.UID)
		}
	}
	tenantSet, d := explicit.refreshStringSet(ctx, "tenant_role_mapping", state.TenantRoleMapping, tenantIDs)
	diags.Append(d...)
	state.TenantRoleMapping = tenantSet

	workspaceRoles, err := c.GetTeamWorkspaceRoleAssociation(uid)
	if err != nil {
		diags.AddError(err.Error(), "")
		return diags
	}
	if workspaceRoles != nil && len(workspaceRoles.Projects) > 0 {
		projects := []teamWorkspaceRoleModel{}
		for _, project := range workspaceRoles.Projects {
			workspaces := []teamRolesModel{}
			for _, workspace := range project.Workspaces {
				roles := make([]string, 0, len(workspace.Roles))
				for _, role := range workspace.Roles {
					roles = append(roles, role.UID)
				}
				if len(roles) > 0 {
					rolesSet, d := stringSet(ctx, roles)
					diags.Append(d...)
					workspaces = append(workspaces, teamRolesModel{ID: types.StringValue(workspace.UID), Roles: rolesSet})
				}
			}
			if len(workspaces) > 0 {
				workspaceSet, d := types.SetValueFrom(ctx, types.ObjectType{AttrTypes: teamRolesAttrTypes}, workspaces)
				diags.Append(d...)
				projects = append(projects, teamWorkspaceRoleModel{ID: types.StringValue(project.UID), Workspace: workspaceSet})
			}
		}
		set, d := types.SetValueFrom(ctx, types.ObjectType{AttrTypes: teamWorkspaceRoleAttrTypes}, projects)
		diags.Append(d...)
		state.WorkspaceRoleMapping = set
	}

	// An unset set block is an empty set, never null.
	if state.ProjectRoleMapping.IsNull() {
		state.ProjectRoleMapping = types.SetValueMust(types.ObjectType{AttrTypes: teamRolesAttrTypes}, []attr.Value{})
	}
	if state.WorkspaceRoleMapping.IsNull() {
		state.WorkspaceRoleMapping = types.SetValueMust(types.ObjectType{AttrTypes: teamWorkspaceRoleAttrTypes}, []attr.Value{})
	}
	return diags
}

func (r *teamResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state teamResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, teamOperationTimeout)
	resp.Diagnostics.Append(diags...)

	c := r.client("tenant")
	uid := state.ID.ValueString()
	team, d := teamEntity(ctx, uid, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := c.UpdateTeam(uid, team); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	d = associateTeamRoles(ctx, c, uid, plan, state.WorkspaceRoleMapping)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.ID = state.ID
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *teamResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state teamResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, teamOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.client("tenant").DeleteTeam(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState imports a team by its UID.
func (r *teamResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	// Validate that the team exists and we can access it.
	team, err := r.client("tenant").GetTeam(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("could not retrieve team for import: %s", err), "")
		return
	}
	if team == nil {
		resp.Diagnostics.AddError(fmt.Sprintf("team with ID %s not found", req.ID), "")
		return
	}

	// Terraform reads the team after this, to fill in the rest of the state.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), team.Metadata.Name)...)
}

// refreshedOptionals are the optional attributes that Read refreshes from Palette.
func (m teamResourceModel) refreshedOptionals() map[string]attr.Value {
	return map[string]attr.Value{"users": m.Users, "tenant_role_mapping": m.TenantRoleMapping}
}

func teamEntity(ctx context.Context, uid string, plan teamResourceModel) (*models.V1Team, diag.Diagnostics) {
	users, diags := stringsFromSet(ctx, plan.Users)
	return &models.V1Team{
		Metadata: &models.V1ObjectMeta{
			Name: plan.Name.ValueString(),
			UID:  uid,
		},
		Spec: &models.V1TeamSpec{
			Users: users,
		},
	}, diags
}

// associateTeamRoles sets the project, tenant and workspace roles of a team. oldWorkspaces is
// the workspace role mapping from before the change.
func associateTeamRoles(ctx context.Context, c *client.V1Client, uid string, plan teamResourceModel, oldWorkspaces types.Set) diag.Diagnostics {
	var diags diag.Diagnostics

	projectPatch, d := teamProjectRolePatch(ctx, plan.ProjectRoleMapping)
	diags.Append(d...)
	tenantRoles, d := stringsFromSet(ctx, plan.TenantRoleMapping)
	diags.Append(d...)
	workspacePatch, d := teamWorkspaceRolePatch(ctx, oldWorkspaces, plan.WorkspaceRoleMapping)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}

	if err := c.AssociateTeamProjectRole(uid, projectPatch); err != nil {
		diags.AddError(err.Error(), "")
		return diags
	}
	if err := c.AssociateTeamTenantRole(uid, &models.V1TeamTenantRolesUpdate{Roles: tenantRoles}); err != nil {
		diags.AddError(err.Error(), "")
		return diags
	}
	if err := c.AssociateTeamWorkspaceRole(uid, workspacePatch); err != nil {
		diags.AddError(err.Error(), "")
	}
	return diags
}

func teamProjectRolePatch(ctx context.Context, mapping types.Set) (*models.V1ProjectRolesPatch, diag.Diagnostics) {
	var diags diag.Diagnostics
	projects := make([]*models.V1ProjectRolesPatchProjectsItems0, 0)
	if !mapping.IsNull() && !mapping.IsUnknown() {
		var elems []teamRolesModel
		diags.Append(mapping.ElementsAs(ctx, &elems, false)...)
		for _, e := range elems {
			roles, d := stringsFromSet(ctx, e.Roles)
			diags.Append(d...)
			projects = append(projects, &models.V1ProjectRolesPatchProjectsItems0{ProjectUID: e.ID.ValueString(), Roles: roles})
		}
	}
	return &models.V1ProjectRolesPatch{Projects: projects}, diags
}

// teamWorkspaceRolePatch builds the workspace role patch. A workspace that was mapped before
// and no longer is gets an empty list of roles, which removes its roles.
func teamWorkspaceRolePatch(ctx context.Context, oldMapping, newMapping types.Set) (*models.V1WorkspacesRolesPatch, diag.Diagnostics) {
	var diags diag.Diagnostics
	byKey := map[string]*models.V1WorkspaceRolesPatch{}

	collect := func(mapping types.Set, keepRoles bool) {
		if mapping.IsNull() || mapping.IsUnknown() {
			return
		}
		var projects []teamWorkspaceRoleModel
		diags.Append(mapping.ElementsAs(ctx, &projects, false)...)
		for _, project := range projects {
			var workspaces []teamRolesModel
			diags.Append(project.Workspace.ElementsAs(ctx, &workspaces, false)...)
			for _, workspace := range workspaces {
				roles := []string{}
				if keepRoles {
					r, d := stringsFromSet(ctx, workspace.Roles)
					diags.Append(d...)
					roles = r
				}
				key := project.ID.ValueString() + "::" + workspace.ID.ValueString()
				byKey[key] = &models.V1WorkspaceRolesPatch{UID: workspace.ID.ValueString(), Roles: roles}
			}
		}
	}
	collect(oldMapping, false)
	collect(newMapping, true)

	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	workspaces := make([]*models.V1WorkspaceRolesPatch, 0, len(keys))
	for _, k := range keys {
		workspaces = append(workspaces, byKey[k])
	}
	return &models.V1WorkspacesRolesPatch{Workspaces: workspaces}, diags
}
