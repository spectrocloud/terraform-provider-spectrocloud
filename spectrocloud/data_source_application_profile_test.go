package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestApplicationProfileDataSourceRead(t *testing.T) {
	resp := readFrameworkDataSource(t, NewApplicationProfileDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-application-profile")})

	requireNoDiags(t, resp)
	assert.Equal(t, "test-application-profile", stateString(t, resp, "name"))
	assert.NotEmpty(t, stateString(t, resp, "id"))
	assert.NotEmpty(t, stateString(t, resp, "version"))
}

func TestApplicationProfileDataSourceReadWithVersion(t *testing.T) {
	resp := readFrameworkDataSource(t, NewApplicationProfileDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-application-profile"), "version": strVal("1.0.0")})
	requireNoDiags(t, resp)
	assert.Equal(t, "1.0.0", stateString(t, resp, "version"))
}

func TestApplicationProfileDataSourceReadWithoutNameIsEmpty(t *testing.T) {
	requireNoResult(t, readFrameworkDataSource(t, NewApplicationProfileDataSource(), unitTestMockAPIClient, nil))
}
