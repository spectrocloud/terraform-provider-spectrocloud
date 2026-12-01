package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRateConfigDataSourceRead(t *testing.T) {
	resp := readFrameworkDataSource(t, NewRateConfigDataSource(), unitTestMockAPIClient, nil)

	requireNoDiags(t, resp)
	assert.Equal(t, "test-tenant-uid", stateString(t, resp, "id"))

	aws := stateList(t, resp, "aws")
	require.Len(t, aws, 1)
	computeOptimized, ok := objectAttrs(t, aws[0])["compute_optimized"].(types.List)
	require.True(t, ok)
	require.Len(t, computeOptimized.Elements(), 1)
	assert.Equal(t, types.Float64Value(65), objectAttrs(t, computeOptimized.Elements()[0])["compute_rate_proportion"])

	vsphere := stateList(t, resp, "vsphere")
	require.Len(t, vsphere, 1)
	assert.Equal(t, types.Float64Value(0.021811), objectAttrs(t, vsphere[0])["cpu_unit_price_per_hour"])

	custom := stateList(t, resp, "custom")
	require.Len(t, custom, 1)
	assert.Equal(t, types.StringValue("test-custom-cloud"), objectAttrs(t, custom[0])["cloud_type"])
}

func TestRateConfigDataSourceReadNegative(t *testing.T) {
	resp := readFrameworkDataSource(t, NewRateConfigDataSource(), unitTestMockAPINegativeClient, nil)
	requireErrorContains(t, resp, "Invalid rate config")
}
