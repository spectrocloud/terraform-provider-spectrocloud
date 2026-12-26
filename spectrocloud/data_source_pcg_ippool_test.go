package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestIPPoolDataSourceRead(t *testing.T) {
	resp := readFrameworkDataSource(t, NewPCGIPPoolDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"private_cloud_gateway_id": strVal("test-pcg-id"), "name": strVal("test-name")})

	requireNoDiags(t, resp)
	assert.Equal(t, "test-pcg-id", stateString(t, resp, "private_cloud_gateway_id"))
	assert.Equal(t, "test-name", stateString(t, resp, "name"))
	assert.NotEmpty(t, stateString(t, resp, "id"))
}

// Terraform rejects a missing required attribute before Read; called directly,
// the lookup runs with empty values and the API reports an error.
func TestIPPoolDataSourceReadMissingFields(t *testing.T) {
	resp := readFrameworkDataSource(t, NewPCGIPPoolDataSource(), unitTestMockAPIClient, nil)
	assert.True(t, resp.Diagnostics.HasError())
}
