package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestRoleDataSourceReadByName(t *testing.T) {
	resp := readFrameworkDataSource(t, NewRoleDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-role")})

	requireNoDiags(t, resp)
	assert.Equal(t, "test-role", stateString(t, resp, "name"))
	assert.NotEmpty(t, stateString(t, resp, "id"))
	assert.NotNil(t, stateStrings(t, resp, "permissions"), "permissions must be a known set")
}

func TestRoleDataSourceReadByID(t *testing.T) {
	byName := readFrameworkDataSource(t, NewRoleDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-role")})
	requireNoDiags(t, byName)

	resp := readFrameworkDataSource(t, NewRoleDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"id": strVal(stateString(t, byName, "id"))})
	requireNoDiags(t, resp)
	assert.Equal(t, stateString(t, byName, "name"), stateString(t, resp, "name"))
}

func TestRoleDataSourceReadNotFound(t *testing.T) {
	resp := readFrameworkDataSource(t, NewRoleDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-role-invalid")})
	requireErrorSummary(t, resp, "role 'test-role-invalid' not found")
}

func TestRoleDataSourceReadNegative(t *testing.T) {
	resp := readFrameworkDataSource(t, NewRoleDataSource(), unitTestMockAPINegativeClient,
		map[string]tftypes.Value{"name": strVal("test-role")})
	requireErrorContains(t, resp, "No roles are found")
}

func TestRoleDataSourceReadNeitherIsEmpty(t *testing.T) {
	requireNoResult(t, readFrameworkDataSource(t, NewRoleDataSource(), unitTestMockAPIClient, nil))
}
