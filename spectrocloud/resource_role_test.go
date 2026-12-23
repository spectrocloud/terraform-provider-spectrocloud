package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockRoleUIDForTest mirrors the constant defined in tests/mockApiServer/routes/mockRole.go.
const mockRoleUIDForTest = "test-role-uid"

func newRoleHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewRoleResource(), meta)
}

func roleConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	config := map[string]tftypes.Value{
		"name": strVal("test-role"), "type": strVal("project"), "permissions": setOfStrings("perm1", "perm2"),
	}
	for k, v := range extra {
		config[k] = v
	}
	return config
}

func roleState(h *resourceHarness) tftypes.Value {
	return h.value(map[string]tftypes.Value{
		"id": strVal(mockRoleUIDForTest), "name": strVal("old"), "type": strVal("tenant"), "permissions": setOfStrings("old-perm"),
	})
}

func TestRoleEntity(t *testing.T) {
	ctx := context.Background()
	role, diags := roleEntity(ctx, roleResourceModel{
		Name: types.StringValue("test-role"), Type: types.StringValue("project"),
		Permissions: types.SetValueMust(types.StringType, []attr.Value{types.StringValue("bbb")}),
	})
	require.False(t, diags.HasError())
	assert.Equal(t, &models.V1Role{
		Metadata: &models.V1ObjectMeta{Annotations: map[string]string{"scope": "project"}, Name: "test-role"},
		Spec:     &models.V1RoleSpec{Permissions: []string{"bbb"}, Scope: models.V1Scope("project"), Type: "user"},
		Status:   &models.V1RoleStatus{IsEnabled: true},
	}, role)
}

func TestRoleSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewRoleResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_role", meta.TypeName)

	h := newRoleHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version, "the schema version is kept from SDK v2")
	assert.True(t, h.schema.Schema.Attributes["type"].IsComputed(), "type defaults, so it is computed")
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
}

func TestRoleCreate(t *testing.T) {
	h := newRoleHarness(t, unitTestMockAPIClient)
	resp := h.create(roleConfig(nil))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, mockRoleUIDForTest, attrString(t, resp.State, "id"))
	assert.Equal(t, "test-role", attrString(t, resp.State, "name"))
	assert.ElementsMatch(t, []string{"perm1", "perm2"}, attrStrings(t, resp.State, "permissions"))
}

func TestRoleCreateConflict(t *testing.T) {
	h := newRoleHarness(t, unitTestMockAPINegativeClient)
	resp := h.create(roleConfig(nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "already exists")
	assert.True(t, resp.State.Raw.IsNull())
}

func TestRoleRead(t *testing.T) {
	h := newRoleHarness(t, unitTestMockAPIClient)
	resp := h.read(roleState(h))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-role", attrString(t, resp.State, "name"))
	assert.Equal(t, "project", attrString(t, resp.State, "type"))
	assert.ElementsMatch(t, []string{"perm1", "perm2"}, attrStrings(t, resp.State, "permissions"))
}

func TestRoleReadNotFoundRemovesResource(t *testing.T) {
	h := newRoleHarness(t, unitTestMockAPINegativeClient)
	resp := h.read(roleState(h))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a role deleted outside Terraform is planned for creation again")
}

func TestRoleUpdateAndDelete(t *testing.T) {
	h := newRoleHarness(t, unitTestMockAPIClient)
	state := roleState(h)
	upd := h.update(roleConfig(map[string]tftypes.Value{"permissions": setOfStrings("a", "b", "c")}), state)
	requireNoResourceDiags(t, upd.Diagnostics)
	assert.Equal(t, mockRoleUIDForTest, attrString(t, upd.State, "id"))
	assert.ElementsMatch(t, []string{"a", "b", "c"}, attrStrings(t, upd.State, "permissions"))

	requireNoResourceDiags(t, h.delete(state).Diagnostics)
}

func TestRoleUpdateAndDeleteErrors(t *testing.T) {
	h := newRoleHarness(t, unitTestMockAPINegativeClient)
	state := roleState(h)

	upd := h.update(roleConfig(nil), state)
	require.True(t, upd.Diagnostics.HasError())
	assert.Contains(t, upd.Diagnostics[0].Summary(), "Invalid role update")
	assert.Equal(t, "old", attrString(t, upd.State, "name"), "a failed update keeps the prior state")

	del := h.delete(state)
	require.True(t, del.Diagnostics.HasError())
	assert.Contains(t, del.Diagnostics[0].Summary(), "not found")
}

func TestRoleImport(t *testing.T) {
	h := newRoleHarness(t, unitTestMockAPIClient)

	empty := h.importState("")
	require.True(t, empty.Diagnostics.HasError())
	assert.Contains(t, empty.Diagnostics[0].Summary(), "required")

	byUID := h.importState(mockRoleUIDForTest)
	requireNoResourceDiags(t, byUID.Diagnostics)
	assert.Equal(t, mockRoleUIDForTest, attrString(t, byUID.State, "id"))
}

func TestRoleImportNotFound(t *testing.T) {
	h := newRoleHarness(t, unitTestMockAPINegativeClient)
	resp := h.importState("missing")
	assert.True(t, resp.Diagnostics.HasError())
}
