package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestClusterDataSourceRead(t *testing.T) {
	resp := readFrameworkDataSource(t, NewClusterDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
		"name": strVal("test-cluster"), "context": strVal("project"), "virtual": tftypes.NewValue(tftypes.Bool, false),
	})

	requireNoDiags(t, resp)
	assert.Equal(t, "test-cluster-id", stateString(t, resp, "id"))
	assert.Equal(t, "test-cluster", stateString(t, resp, "name"))
	assert.Equal(t, "UTC", stateString(t, resp, "cluster_timezone"))
	assert.Equal(t, "project", stateString(t, resp, "context"))
}

func TestClusterDataSourceReadDefaultContext(t *testing.T) {
	resp := readFrameworkDataSource(t, NewClusterDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-cluster")})
	requireNoDiags(t, resp)
	assert.Equal(t, "project", stateString(t, resp, "context"))
}

func TestClusterDataSourceReadNotFound(t *testing.T) {
	resp := readFrameworkDataSource(t, NewClusterDataSource(), unitTestMockAPINegativeClient,
		map[string]tftypes.Value{"name": strVal("missing-cluster"), "context": strVal("project")})
	assert.True(t, resp.Diagnostics.HasError())
}

func TestClusterDataSourceReadWithoutNameIsEmpty(t *testing.T) {
	requireNoResult(t, readFrameworkDataSource(t, NewClusterDataSource(), unitTestMockAPIClient, nil))
}
