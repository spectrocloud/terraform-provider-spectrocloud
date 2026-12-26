package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockTeamUIDForTest mirrors the UID in tests/mockApiServer/routes/mockTeam.go.
const mockTeamUIDForTest = "team-123"

var (
	teamRolesTfType = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"id": tftypes.String, "roles": tftypes.Set{ElementType: tftypes.String},
	}}
	teamWorkspaceTfType = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"id": tftypes.String, "workspace": tftypes.Set{ElementType: teamRolesTfType},
	}}
)

func teamRolesVal(id string, roles ...string) tftypes.Value {
	return tftypes.NewValue(teamRolesTfType, map[string]tftypes.Value{"id": strVal(id), "roles": setOfStrings(roles...)})
}

func teamRolesSet(elems ...tftypes.Value) tftypes.Value {
	return tftypes.NewValue(tftypes.Set{ElementType: teamRolesTfType}, elems)
}

func teamWorkspaceVal(id string, workspaces ...tftypes.Value) tftypes.Value {
	return tftypes.NewValue(teamWorkspaceTfType, map[string]tftypes.Value{"id": strVal(id), "workspace": teamRolesSet(workspaces...)})
}

func teamWorkspaceSet(elems ...tftypes.Value) tftypes.Value {
	return tftypes.NewValue(tftypes.Set{ElementType: teamWorkspaceTfType}, elems)
}

func newTeamHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewTeamResource(), meta)
}

func teamConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	config := map[string]tftypes.Value{
		"name":                   strVal("team-1"),
		"users":                  setOfStrings("user1", "user2"),
		"tenant_role_mapping":    setOfStrings("test-1"),
		"project_role_mapping":   teamRolesSet(teamRolesVal("test-role-id", "projectAdminTest")),
		"workspace_role_mapping": teamWorkspaceSet(teamWorkspaceVal("test-workspace-mapping-id", teamRolesVal("tw-id", "ws-test-admin"))),
	}
	for k, v := range extra {
		config[k] = v
	}
	return config
}

func teamState(h *resourceHarness) tftypes.Value {
	return h.value(map[string]tftypes.Value{
		"id": strVal(mockTeamUIDForTest), "name": strVal("old"),
		"users":                  setOfStrings("old-user"),
		"tenant_role_mapping":    setOfStrings("old-tenant"),
		"project_role_mapping":   teamRolesSet(),
		"workspace_role_mapping": teamWorkspaceSet(teamWorkspaceVal("old-project", teamRolesVal("old-workspace", "old-role"))),
	})
}

func TestTeamEntity(t *testing.T) {
	ctx := context.Background()
	users := types.SetValueMust(types.StringType, []attr.Value{types.StringValue("user1"), types.StringValue("user2")})

	team, diags := teamEntity(ctx, "", teamResourceModel{Name: types.StringValue("team-1"), Users: users})
	require.False(t, diags.HasError())
	assert.Equal(t, &models.V1Team{
		Metadata: &models.V1ObjectMeta{Name: "team-1", UID: ""},
		Spec:     &models.V1TeamSpec{Users: []string{"user1", "user2"}},
	}, team)

	team, diags = teamEntity(ctx, "uid-1", teamResourceModel{Name: types.StringValue("team-2"), Users: types.SetNull(types.StringType)})
	require.False(t, diags.HasError())
	assert.Equal(t, &models.V1Team{
		Metadata: &models.V1ObjectMeta{Name: "team-2", UID: "uid-1"},
		Spec:     &models.V1TeamSpec{Users: []string{}},
	}, team, "no users is an empty list")
}

func TestTeamProjectRolePatch(t *testing.T) {
	ctx := context.Background()
	patch, diags := teamProjectRolePatch(ctx, types.SetNull(types.ObjectType{AttrTypes: teamRolesAttrTypes}))
	require.False(t, diags.HasError())
	assert.Equal(t, &models.V1ProjectRolesPatch{Projects: []*models.V1ProjectRolesPatchProjectsItems0{}}, patch)

	roles := types.SetValueMust(types.StringType, []attr.Value{types.StringValue("r1")})
	mapping := types.SetValueMust(types.ObjectType{AttrTypes: teamRolesAttrTypes}, []attr.Value{
		types.ObjectValueMust(teamRolesAttrTypes, map[string]attr.Value{"id": types.StringValue("p1"), "roles": roles}),
	})
	patch, diags = teamProjectRolePatch(ctx, mapping)
	require.False(t, diags.HasError())
	require.Len(t, patch.Projects, 1)
	assert.Equal(t, "p1", patch.Projects[0].ProjectUID)
	assert.Equal(t, []string{"r1"}, patch.Projects[0].Roles)
}

func TestTeamWorkspaceRolePatch(t *testing.T) {
	ctx := context.Background()
	workspace := func(project string, workspaceID string, roles ...string) attr.Value {
		roleValues := make([]attr.Value, len(roles))
		for i, r := range roles {
			roleValues[i] = types.StringValue(r)
		}
		inner := types.SetValueMust(types.ObjectType{AttrTypes: teamRolesAttrTypes}, []attr.Value{
			types.ObjectValueMust(teamRolesAttrTypes, map[string]attr.Value{
				"id": types.StringValue(workspaceID), "roles": types.SetValueMust(types.StringType, roleValues),
			}),
		})
		return types.ObjectValueMust(teamWorkspaceRoleAttrTypes, map[string]attr.Value{"id": types.StringValue(project), "workspace": inner})
	}
	set := func(elems ...attr.Value) types.Set {
		return types.SetValueMust(types.ObjectType{AttrTypes: teamWorkspaceRoleAttrTypes}, elems)
	}

	old := set(workspace("p1", "ws-removed", "a"), workspace("p1", "ws-kept", "a"))
	updated := set(workspace("p1", "ws-kept", "b"), workspace("p2", "ws-new", "c"))
	patch, diags := teamWorkspaceRolePatch(ctx, old, updated)
	require.False(t, diags.HasError())
	require.Len(t, patch.Workspaces, 3)
	// Sorted by project and workspace; a workspace that is no longer mapped loses its roles.
	assert.Equal(t, "ws-kept", patch.Workspaces[0].UID)
	assert.Equal(t, []string{"b"}, patch.Workspaces[0].Roles)
	assert.Equal(t, "ws-removed", patch.Workspaces[1].UID)
	assert.Equal(t, []string{}, patch.Workspaces[1].Roles)
	assert.Equal(t, "ws-new", patch.Workspaces[2].UID)
	assert.Equal(t, []string{"c"}, patch.Workspaces[2].Roles)

	patch, diags = teamWorkspaceRolePatch(ctx, types.SetNull(types.ObjectType{AttrTypes: teamWorkspaceRoleAttrTypes}), types.SetNull(types.ObjectType{AttrTypes: teamWorkspaceRoleAttrTypes}))
	require.False(t, diags.HasError())
	assert.Empty(t, patch.Workspaces)
}

func TestTeamSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewTeamResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_team", meta.TypeName)

	h := newTeamHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version, "the schema version is kept from SDK v2")
	for _, block := range []string{"project_role_mapping", "workspace_role_mapping", "timeouts"} {
		assert.Contains(t, h.schema.Schema.Blocks, block)
	}
}

func TestTeamCreate(t *testing.T) {
	h := newTeamHarness(t, unitTestMockAPIClient)
	resp := h.create(teamConfig(nil))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, mockTeamUIDForTest, attrString(t, resp.State, "id"))
	assert.Equal(t, "team-1", attrString(t, resp.State, "name"))
	assert.ElementsMatch(t, []string{"user1", "user2"}, attrStrings(t, resp.State, "users"))
	assert.ElementsMatch(t, []string{"test-1"}, attrStrings(t, resp.State, "tenant_role_mapping"))
}

func TestTeamCreateMinimal(t *testing.T) {
	h := newTeamHarness(t, unitTestMockAPIClient)
	resp := h.create(map[string]tftypes.Value{"name": strVal("team-1")})
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, mockTeamUIDForTest, attrString(t, resp.State, "id"))
	assert.Nil(t, attrStrings(t, resp.State, "users"))
}

func TestTeamRead(t *testing.T) {
	h := newTeamHarness(t, unitTestMockAPIClient)
	resp := h.read(teamState(h))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "team-name", attrString(t, resp.State, "name"))
	assert.Equal(t, []string{"user1"}, attrStrings(t, resp.State, "users"))
	assert.Equal(t, []string{"test-tenant-id"}, attrStrings(t, resp.State, "tenant_role_mapping"))

	var projects []teamRolesModel
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("project_role_mapping"), &projects).HasError())
	require.Len(t, projects, 1)
	assert.Equal(t, "test-role-sum-id", projects[0].ID.ValueString())

	var workspaces []teamWorkspaceRoleModel
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("workspace_role_mapping"), &workspaces).HasError())
	require.Len(t, workspaces, 1)
	assert.Equal(t, "test-id1", workspaces[0].ID.ValueString())
}

func TestTeamReadNotFoundRemovesResource(t *testing.T) {
	h := newTeamHarness(t, unitTestMockAPINegativeClient)
	resp := h.read(teamState(h))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a team deleted outside Terraform is planned for creation again")
}

func TestTeamUpdateAndDelete(t *testing.T) {
	h := newTeamHarness(t, unitTestMockAPIClient)
	state := teamState(h)
	upd := h.update(teamConfig(map[string]tftypes.Value{"name": strVal("team-1")}), state)
	requireNoResourceDiags(t, upd.Diagnostics)
	assert.Equal(t, mockTeamUIDForTest, attrString(t, upd.State, "id"))
	assert.ElementsMatch(t, []string{"user1", "user2"}, attrStrings(t, upd.State, "users"))

	requireNoResourceDiags(t, h.delete(state).Diagnostics)
}

func TestTeamErrors(t *testing.T) {
	h := newTeamHarness(t, unitTestMockAPINegativeClient)

	create := h.create(teamConfig(nil))
	require.True(t, create.Diagnostics.HasError())
	assert.True(t, create.State.Raw.IsNull(), "no state is saved when the team is not created")

	state := teamState(h)
	upd := h.update(teamConfig(nil), state)
	require.True(t, upd.Diagnostics.HasError())
	assert.Equal(t, "old", attrString(t, upd.State, "name"), "a failed update keeps the prior state")

	require.True(t, h.delete(state).Diagnostics.HasError())
}

func TestTeamImport(t *testing.T) {
	h := newTeamHarness(t, unitTestMockAPIClient)
	resp := h.importState(mockTeamUIDForTest)
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, mockTeamUIDForTest, attrString(t, resp.State, "id"))
	assert.Equal(t, "team-name", attrString(t, resp.State, "name"))
}

func TestTeamImportNotFound(t *testing.T) {
	h := newTeamHarness(t, unitTestMockAPINegativeClient)
	resp := h.importState("missing")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "could not retrieve team for import")
}
