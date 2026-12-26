package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestWorkspaceDataSourceRead(t *testing.T) {
	resp := readFrameworkDataSource(t, NewWorkspaceDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-workspace")})

	requireNoDiags(t, resp)
	assert.Equal(t, "test-workspace", stateString(t, resp, "name"))
	assert.NotEmpty(t, stateString(t, resp, "id"))
}

func TestWorkspaceDataSourceReadMissingNameIsEmpty(t *testing.T) {
	requireNoResult(t, readFrameworkDataSource(t, NewWorkspaceDataSource(), unitTestMockAPIClient, nil))
}
