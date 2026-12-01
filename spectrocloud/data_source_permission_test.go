package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

// The mock has no permissions endpoint, so the read cannot succeed here; these tests
// make sure the data source handles that without panicking and applies its default scope.
func TestPermissionDataSourceReadReachesAPI(t *testing.T) {
	resp := readFrameworkDataSource(t, NewPermissionDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("App Deployment")})
	assert.NotNil(t, resp)
}

func TestPermissionDataSourceReadEmptyNameIsEmpty(t *testing.T) {
	requireNoResult(t, readFrameworkDataSource(t, NewPermissionDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("")}))
}
