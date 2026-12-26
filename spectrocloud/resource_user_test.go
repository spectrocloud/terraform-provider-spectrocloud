package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These mirror the fixtures in tests/mockApiServer/routes/mockUserRoles.go.
const (
	mockUserUIDForTest   = "test-user-uid"
	mockUserEmailForTest = "test@spectrocloud.com"
)

var (
	userProjectRoleTfType = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"project_id": tftypes.String, "role_ids": tftypes.Set{ElementType: tftypes.String},
	}}
	userWorkspaceTfType = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"id": tftypes.String, "role_ids": tftypes.Set{ElementType: tftypes.String},
	}}
	userWorkspaceRoleTfType = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"project_id": tftypes.String, "workspace": tftypes.Set{ElementType: userWorkspaceTfType},
	}}
	userResourceRoleTfType = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"project_ids": tftypes.Set{ElementType: tftypes.String},
		"filter_ids":  tftypes.Set{ElementType: tftypes.String},
		"role_ids":    tftypes.Set{ElementType: tftypes.String},
	}}
)

func objectSet(elem tftypes.Object, elems ...tftypes.Value) tftypes.Value {
	return tftypes.NewValue(tftypes.Set{ElementType: elem}, elems)
}

func newUserHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewUserResource(), meta)
}

func userConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	config := map[string]tftypes.Value{
		"first_name": strVal("test"), "last_name": strVal("spectro"), "email": strVal(mockUserEmailForTest),
	}
	for k, v := range extra {
		config[k] = v
	}
	return config
}

func userWithRolesConfig() map[string]tftypes.Value {
	return userConfig(map[string]tftypes.Value{
		"team_ids":    stringsValue(tftypes.String, false, "team-a"),
		"tenant_role": setOfStrings("tenant-role"),
		"project_role": objectSet(userProjectRoleTfType, tftypes.NewValue(userProjectRoleTfType, map[string]tftypes.Value{
			"project_id": strVal("project-1"), "role_ids": setOfStrings("admin"),
		})),
		"workspace_role": objectSet(userWorkspaceRoleTfType, tftypes.NewValue(userWorkspaceRoleTfType, map[string]tftypes.Value{
			"project_id": strVal("project-1"),
			"workspace": objectSet(userWorkspaceTfType, tftypes.NewValue(userWorkspaceTfType, map[string]tftypes.Value{
				"id": strVal("ws-1"), "role_ids": setOfStrings("ws-admin"),
			})),
		})),
		"resource_role": objectSet(userResourceRoleTfType, tftypes.NewValue(userResourceRoleTfType, map[string]tftypes.Value{
			"project_ids": setOfStrings("project-1"), "filter_ids": setOfStrings("filter-1"), "role_ids": setOfStrings("res-admin"),
		})),
	})
}

func userState(h *resourceHarness) tftypes.Value {
	return h.value(map[string]tftypes.Value{
		"id": strVal(mockUserUIDForTest), "first_name": strVal("old"), "last_name": strVal("name"), "email": strVal(mockUserEmailForTest),
		"team_ids":       stringsValue(tftypes.String, false, "team-a"),
		"tenant_role":    setOfStrings("old-tenant"),
		"project_role":   objectSet(userProjectRoleTfType),
		"workspace_role": objectSet(userWorkspaceRoleTfType),
		"resource_role":  objectSet(userResourceRoleTfType),
	})
}

func TestUserSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewUserResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_user", meta.TypeName)

	h := newUserHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version, "the schema version is kept from SDK v2")
	assert.True(t, h.schema.Schema.Attributes["team_ids"].IsComputed(), "team_ids is optional and computed, as in SDK v2")
	for _, block := range []string{"project_role", "workspace_role", "resource_role", "timeouts"} {
		assert.Contains(t, h.schema.Schema.Blocks, block)
	}
}

func TestUserEntity(t *testing.T) {
	ctx := context.Background()
	teams := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("a"), types.StringValue("b")})

	user, diags := userEntity(ctx, userResourceModel{
		FirstName: types.StringValue("John"), LastName: types.StringValue("Doe"), Email: types.StringValue("john@example.com"), TeamIDs: teams,
	})
	require.False(t, diags.HasError())
	assert.Equal(t, &models.V1UserEntity{
		Metadata: &models.V1ObjectMeta{Name: "John Doe"},
		Spec:     &models.V1UserSpecEntity{EmailID: "john@example.com", FirstName: "John", LastName: "Doe", Teams: []string{"a", "b"}},
	}, user)

	user, diags = userEntity(ctx, userResourceModel{
		FirstName: types.StringValue("John"), LastName: types.StringValue("Doe"), Email: types.StringValue("john@example.com"),
		TeamIDs: types.ListUnknown(types.StringType),
	})
	require.False(t, diags.HasError())
	assert.Nil(t, user.Spec.Teams, "no team ids are sent when none are configured")
}

func TestUserRolePatches(t *testing.T) {
	ctx := context.Background()
	roles := func(values ...string) types.Set {
		elems := make([]attr.Value, len(values))
		for i, v := range values {
			elems[i] = types.StringValue(v)
		}
		return types.SetValueMust(types.StringType, elems)
	}

	patch, diags := userProjectRolePatch(ctx, types.SetNull(types.ObjectType{AttrTypes: userProjectRoleAttrTypes}))
	require.False(t, diags.HasError())
	assert.Nil(t, patch, "no project roles configured")

	projects := types.SetValueMust(types.ObjectType{AttrTypes: userProjectRoleAttrTypes}, []attr.Value{
		types.ObjectValueMust(userProjectRoleAttrTypes, map[string]attr.Value{"project_id": types.StringValue("p1"), "role_ids": roles("r1", "r2")}),
	})
	patch, diags = userProjectRolePatch(ctx, projects)
	require.False(t, diags.HasError())
	require.Len(t, patch.Projects, 1)
	assert.Equal(t, "p1", patch.Projects[0].ProjectUID)
	assert.ElementsMatch(t, []string{"r1", "r2"}, patch.Projects[0].Roles)

	workspaces := types.SetValueMust(types.ObjectType{AttrTypes: userWorkspaceRoleAttrTypes}, []attr.Value{
		types.ObjectValueMust(userWorkspaceRoleAttrTypes, map[string]attr.Value{
			"project_id": types.StringValue("p1"),
			"workspace": types.SetValueMust(types.ObjectType{AttrTypes: userWorkspaceAttrTypes}, []attr.Value{
				types.ObjectValueMust(userWorkspaceAttrTypes, map[string]attr.Value{"id": types.StringValue("ws1"), "role_ids": roles("wr")}),
			}),
		}),
	})
	wsPatch, diags := userWorkspaceRolePatch(ctx, workspaces)
	require.False(t, diags.HasError())
	require.Len(t, wsPatch.Workspaces, 1)
	assert.Equal(t, &models.V1WorkspaceRolesPatch{UID: "ws1", Roles: []string{"wr"}}, wsPatch.Workspaces[0])

	wsPatch, diags = userWorkspaceRolePatch(ctx, types.SetNull(types.ObjectType{AttrTypes: userWorkspaceRoleAttrTypes}))
	require.False(t, diags.HasError())
	assert.Empty(t, wsPatch.Workspaces)

	resourceRoles := types.SetValueMust(types.ObjectType{AttrTypes: userResourceRoleAttrTypes}, []attr.Value{
		types.ObjectValueMust(userResourceRoleAttrTypes, map[string]attr.Value{
			"project_ids": roles("p1"), "filter_ids": roles("f1"), "role_ids": roles("r1"),
		}),
	})
	entities, diags := userResourceRoleEntities(ctx, resourceRoles)
	require.False(t, diags.HasError())
	assert.Equal(t, []*models.V1ResourceRolesUpdateEntity{{FilterRefs: []string{"f1"}, ProjectUids: []string{"p1"}, Roles: []string{"r1"}}}, entities)
}

func TestFlattenUserTeamIDs(t *testing.T) {
	uidSummaries := func(uids ...string) []*models.V1UIDSummary {
		out := make([]*models.V1UIDSummary, 0, len(uids))
		for _, u := range uids {
			out = append(out, &models.V1UIDSummary{UID: u})
		}
		return out
	}
	tests := []struct {
		name     string
		prior    []string
		teams    []*models.V1UIDSummary
		expected []string
	}{
		{"no prior, no teams", nil, nil, nil},
		{"no prior, teams from spectrocloud_team", nil, uidSummaries("a", "b"), []string{"a", "b"}},
		{"prior kept, extra team ignored", []string{"a"}, uidSummaries("b", "a"), []string{"a"}},
		{"prior order preserved", []string{"b", "a"}, uidSummaries("a", "b"), []string{"b", "a"}},
		{"prior team removed outside terraform", []string{"a", "b"}, uidSummaries("a"), []string{"a"}},
		{"all prior teams removed", []string{"a"}, nil, []string{}},
		{"teams without a UID are skipped", nil, append(uidSummaries("a"), nil, &models.V1UIDSummary{}), []string{"a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, flattenUserTeamIDs(tt.prior, tt.teams))
		})
	}
}

// Changing configured team_ids replaces the user; membership managed on spectrocloud_team does not.
func TestUserTeamIDsRequireReplace(t *testing.T) {
	list := func(values ...string) types.List {
		elems := make([]attr.Value, len(values))
		for i, v := range values {
			elems[i] = types.StringValue(v)
		}
		return types.ListValueMust(types.StringType, elems)
	}
	h := newUserHarness(t, nil)
	existing := h.tfState(userState(h)).Raw
	created := tftypes.NewValue(h.objType, nil)

	tests := []struct {
		name            string
		stateRaw        tftypes.Value
		config, plan    types.List
		state           types.List
		requiresReplace bool
	}{
		{"not configured", existing, types.ListNull(types.StringType), list("a"), list("a"), false},
		{"unchanged", existing, list("a"), list("a"), list("a"), false},
		{"changed", existing, list("b"), list("b"), list("a"), true},
		{"empty configured over nothing", existing, list(), list(), types.ListNull(types.StringType), false},
		{"new resource", created, list("a"), list("a"), types.ListNull(types.StringType), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := &listplanmodifier.RequiresReplaceIfFuncResponse{}
			userTeamIDsRequireReplace(context.Background(), planmodifier.ListRequest{
				State:       h.tfState(tt.stateRaw),
				ConfigValue: tt.config, PlanValue: tt.plan, StateValue: tt.state,
			}, resp)
			assert.Equal(t, tt.requiresReplace, resp.RequiresReplace)
		})
	}
}

func TestUserCreate(t *testing.T) {
	h := newUserHarness(t, unitTestMockAPIClient)
	resp := h.create(userConfig(nil))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, mockUserUIDForTest, attrString(t, resp.State, "id"))
	assert.Equal(t, "test", attrString(t, resp.State, "first_name"))
	assert.Nil(t, attrStrings(t, resp.State, "team_ids"), "the team ids Palette reports are not known after create")
}

func TestUserCreateWithRoles(t *testing.T) {
	h := newUserHarness(t, unitTestMockAPIClient)
	resp := h.create(userWithRolesConfig())
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, mockUserUIDForTest, attrString(t, resp.State, "id"))
	assert.Equal(t, []string{"team-a"}, attrStrings(t, resp.State, "team_ids"))
	assert.Equal(t, []string{"tenant-role"}, attrStrings(t, resp.State, "tenant_role"))
}

func TestUserCreateConflict(t *testing.T) {
	h := newUserHarness(t, unitTestMockAPINegativeClient)
	resp := h.create(userConfig(nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "already exists")
	assert.True(t, resp.State.Raw.IsNull())
}

func TestUserRead(t *testing.T) {
	h := newUserHarness(t, unitTestMockAPIClient)
	resp := h.read(userState(h))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test", attrString(t, resp.State, "first_name"))
	assert.Equal(t, "spectro", attrString(t, resp.State, "last_name"))
	assert.Equal(t, mockUserEmailForTest, attrString(t, resp.State, "email"))
	assert.Nil(t, attrStrings(t, resp.State, "tenant_role"), "no tenant roles is null, as the config has none")

	for _, name := range []string{"project_role", "workspace_role", "resource_role"} {
		var set types.Set
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root(name), &set).HasError())
		assert.False(t, set.IsNull(), "%s is an empty set, not null", name)
		assert.Empty(t, set.Elements())
	}
	// The team Palette reports is not one of the prior team ids, so it is dropped.
	assert.Equal(t, []string{}, attrStrings(t, resp.State, "team_ids"))
}

func TestUserReadNotFoundRemovesResource(t *testing.T) {
	h := newUserHarness(t, unitTestMockAPINegativeClient)
	resp := h.read(userState(h))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a user deleted outside Terraform is planned for creation again")
}

func TestUserUpdateAndDelete(t *testing.T) {
	h := newUserHarness(t, unitTestMockAPIClient)
	state := userState(h)

	// Changing every kind of role exercises all the update calls.
	upd := h.update(userWithRolesConfig(), state)
	requireNoResourceDiags(t, upd.Diagnostics)
	assert.Equal(t, mockUserUIDForTest, attrString(t, upd.State, "id"))
	assert.Equal(t, []string{"tenant-role"}, attrStrings(t, upd.State, "tenant_role"))

	// A user without team ids in the config keeps the team ids of the state.
	noTeams := userConfig(nil)
	upd = h.update(noTeams, state)
	requireNoResourceDiags(t, upd.Diagnostics)
	assert.Equal(t, []string{"team-a"}, attrStrings(t, upd.State, "team_ids"))

	requireNoResourceDiags(t, h.delete(state).Diagnostics)
}

func TestUserUpdateClearsRoles(t *testing.T) {
	h := newUserHarness(t, unitTestMockAPIClient)
	populated := h.value(map[string]tftypes.Value{
		"id": strVal(mockUserUIDForTest), "first_name": strVal("test"), "last_name": strVal("spectro"), "email": strVal(mockUserEmailForTest),
		"project_role": objectSet(userProjectRoleTfType, tftypes.NewValue(userProjectRoleTfType, map[string]tftypes.Value{
			"project_id": strVal("project-1"), "role_ids": setOfStrings("admin"),
		})),
		"workspace_role": objectSet(userWorkspaceRoleTfType, tftypes.NewValue(userWorkspaceRoleTfType, map[string]tftypes.Value{
			"project_id": strVal("project-1"),
			"workspace": objectSet(userWorkspaceTfType, tftypes.NewValue(userWorkspaceTfType, map[string]tftypes.Value{
				"id": strVal("ws-1"), "role_ids": setOfStrings("ws-admin"),
			})),
		})),
		"resource_role": objectSet(userResourceRoleTfType),
	})
	upd := h.update(userConfig(map[string]tftypes.Value{
		"project_role":   objectSet(userProjectRoleTfType),
		"workspace_role": objectSet(userWorkspaceRoleTfType),
		"resource_role":  objectSet(userResourceRoleTfType),
	}), populated)
	requireNoResourceDiags(t, upd.Diagnostics)
}

func TestUserDeleteError(t *testing.T) {
	h := newUserHarness(t, unitTestMockAPINegativeClient)
	del := h.delete(userState(h))
	require.True(t, del.Diagnostics.HasError())
}

func TestUserImport(t *testing.T) {
	h := newUserHarness(t, unitTestMockAPIClient)

	empty := h.importState("")
	require.True(t, empty.Diagnostics.HasError())
	assert.Contains(t, empty.Diagnostics[0].Summary(), "required")

	byUID := h.importState("12345")
	requireNoResourceDiags(t, byUID.Diagnostics)
	assert.Equal(t, "12345", attrString(t, byUID.State, "id"))
	assert.Equal(t, mockUserEmailForTest, attrString(t, byUID.State, "email"))
}

func TestUserImportNotFound(t *testing.T) {
	h := newUserHarness(t, unitTestMockAPINegativeClient)
	resp := h.importState("missing")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "missing")
}
