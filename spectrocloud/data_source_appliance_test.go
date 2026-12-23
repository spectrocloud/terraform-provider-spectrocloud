package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestApplianceDataSourceReadByName(t *testing.T) {
	resp := readFrameworkDataSource(t, NewApplianceDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-edge-01")})

	requireNoDiags(t, resp)
	assert.NotEmpty(t, stateString(t, resp, "id"))
	assert.NotEmpty(t, stateString(t, resp, "name"))
}

func TestApplianceDataSourceReadByID(t *testing.T) {
	resp := readFrameworkDataSource(t, NewApplianceDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"id": strVal("test123")})
	requireNoDiags(t, resp)
	assert.NotEmpty(t, stateString(t, resp, "id"))
}

func TestApplianceDataSourceReadNotFound(t *testing.T) {
	resp := readFrameworkDataSource(t, NewApplianceDataSource(), unitTestMockAPINegativeClient,
		map[string]tftypes.Value{"name": strVal("test-edge-01")})
	requireErrorContains(t, resp, "No edge host found")
}
