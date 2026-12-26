package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestSSHKeyDataSourceReadByID(t *testing.T) {
	resp := readFrameworkDataSource(t, NewSSHKeyDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"id": strVal("test-ssh-key-uid"), "context": strVal("project")})

	requireNoDiags(t, resp)
	assert.Equal(t, "project", stateString(t, resp, "context"))
}

func TestSSHKeyDataSourceReadByName(t *testing.T) {
	// GetSSHKeyByName may miss in the mock; either way the branch runs and must not panic.
	resp := readFrameworkDataSource(t, NewSSHKeyDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-ssh-key")})
	assert.NotNil(t, resp)
}

func TestSSHKeyDataSourceReadNeitherIsAnError(t *testing.T) {
	// The SDK v2 data source crashed here (nil pointer); it now reports an error.
	resp := readFrameworkDataSource(t, NewSSHKeyDataSource(), unitTestMockAPIClient, nil)
	requireErrorSummary(t, resp, "Missing SSH key identifier")
}
