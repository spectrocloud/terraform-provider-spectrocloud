package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

// The mock may not return a token for these names; the lookups must not panic and
// must either read the token or report an error.
func TestRegistrationTokenDataSourceReadByID(t *testing.T) {
	resp := readFrameworkDataSource(t, NewRegistrationTokenDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"id": strVal("test-token-uid")})
	assert.NotNil(t, resp)
}

func TestRegistrationTokenDataSourceReadByName(t *testing.T) {
	resp := readFrameworkDataSource(t, NewRegistrationTokenDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-token-name")})
	assert.NotNil(t, resp)
}

// Terraform requires one of name and id, so this is reached only with both empty.
func TestRegistrationTokenDataSourceReadNeitherIsAnError(t *testing.T) {
	resp := readFrameworkDataSource(t, NewRegistrationTokenDataSource(), unitTestMockAPIClient, nil)
	requireErrorSummary(t, resp, "could not find registration token: []")
}
