package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestClusterProfileDataSourceReadByName(t *testing.T) {
	resp := readFrameworkDataSource(t, NewClusterProfileDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
		"name": strVal("test-cluster-profile-1"), "context": strVal("project"),
	})

	requireNoDiags(t, resp)
	assert.NotEmpty(t, stateString(t, resp, "id"))
	assert.Equal(t, "test-cluster-profile-1", stateString(t, resp, "name"))
	assert.NotEmpty(t, stateString(t, resp, "version"))
}

func TestClusterProfileDataSourceReadByNameWithDefaults(t *testing.T) {
	resp := readFrameworkDataSource(t, NewClusterProfileDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-cluster-profile-1")})
	requireNoDiags(t, resp)
	assert.NotEmpty(t, stateString(t, resp, "id"))
}

func TestClusterProfileDataSourceReadByID(t *testing.T) {
	byName := readFrameworkDataSource(t, NewClusterProfileDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-cluster-profile-1")})
	requireNoDiags(t, byName)

	resp := readFrameworkDataSource(t, NewClusterProfileDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
		"id": strVal(stateString(t, byName, "id")), "context": strVal("project"),
	})
	requireNoDiags(t, resp)
	assert.Equal(t, "test-cluster-profile-1", stateString(t, resp, "name"))
}

func TestClusterProfileDataSourceReadPacks(t *testing.T) {
	resp := readFrameworkDataSource(t, NewClusterProfileDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
		"name": strVal("test-cluster-profile-1"), "context": strVal("project"),
	})
	requireNoDiags(t, resp)
	if packs := stateList(t, resp, "pack"); len(packs) > 0 {
		first := objectAttrs(t, packs[0])
		assert.NotEmpty(t, first["name"].String())
		// A data source has no configured registry; as with SDK v2 the attribute is empty.
		assert.Equal(t, types.StringValue(""), first["registry_uid"])
	}
}

func TestClusterProfileDataSourceReadNotFound(t *testing.T) {
	// The name must not be in the mock's metadata; if it matched, the negative server
	// would return 423 on the GET by uid instead of the "not found" path.
	resp := readFrameworkDataSource(t, NewClusterProfileDataSource(), unitTestMockAPINegativeClient, map[string]tftypes.Value{
		"name": strVal("no-such-profile-negative-test"), "context": strVal("project"),
	})
	requireErrorContains(t, resp, "cluster profile not found")
}

func TestFindClusterProfileMessage(t *testing.T) {
	c := getV1ClientWithResourceContext(unitTestMockAPIClient, "project")
	_, err := findClusterProfile(nil, "", "missing", "2.0.0", "tenant", c)
	assert.EqualError(t, err, "cluster profile not found: name: missing, version: 2.0.0, context: tenant")
}
