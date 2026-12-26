package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFilterDataSourceRead(t *testing.T) {
	resp := readFrameworkDataSource(t, NewFilterDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-filter-1")})

	requireNoDiags(t, resp)
	assert.NotEmpty(t, stateString(t, resp, "id"))
	assert.Equal(t, "test-filter-1", stateString(t, resp, "name"))

	metadata := stateList(t, resp, "metadata")
	require.Len(t, metadata, 1)
	assert.Contains(t, objectAttrs(t, metadata[0]), "annotations")

	spec := stateList(t, resp, "spec")
	require.Len(t, spec, 1)
	assert.Contains(t, objectAttrs(t, spec[0]), "filter_group")
}

func TestFilterDataSourceReadNotFound(t *testing.T) {
	resp := readFrameworkDataSource(t, NewFilterDataSource(), unitTestMockAPINegativeClient,
		map[string]tftypes.Value{"name": strVal("test-filter-1")})
	requireErrorContains(t, resp, "filter not found")
}
