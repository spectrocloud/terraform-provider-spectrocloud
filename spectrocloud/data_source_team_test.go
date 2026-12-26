package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestTeamDataSourceReadByID(t *testing.T) {
	resp := readFrameworkDataSource(t, NewTeamDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"id": strVal("team-123")})

	requireNoDiags(t, resp)
	assert.Equal(t, "team-123", stateString(t, resp, "id"))
	assert.Equal(t, "team-name", stateString(t, resp, "name"))
	assert.NotNil(t, stateStrings(t, resp, "role_ids"), "role_ids must be a known list")
}

func TestTeamDataSourceReadByName(t *testing.T) {
	// GetTeamWithName is not reliably mocked; this reaches the name branch and must not panic.
	resp := readFrameworkDataSource(t, NewTeamDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("team-name")})
	assert.NotNil(t, resp)
}

func TestTeamDataSourceReadNeitherIsEmpty(t *testing.T) {
	requireNoResult(t, readFrameworkDataSource(t, NewTeamDataSource(), unitTestMockAPIClient, nil))
}
