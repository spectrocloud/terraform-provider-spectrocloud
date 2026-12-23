package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestAppliancesDataSourceRead(t *testing.T) {
	tags := tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{"test": strVal("true")})
	resp := readFrameworkDataSource(t, NewAppliancesDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
		"context": strVal("project"), "tags": tags, "status": strVal("ready"), "health": strVal("healthy"), "architecture": strVal("amd"),
	})

	requireNoDiags(t, resp)
	assert.Equal(t, "project", stateString(t, resp, "context"))
	assert.Equal(t, "appliance-test-true", stateString(t, resp, "id"))
	assert.NotNil(t, stateStrings(t, resp, "ids"), "ids must be a known list")
}

func TestAppliancesDataSourceReadDefaults(t *testing.T) {
	resp := readFrameworkDataSource(t, NewAppliancesDataSource(), unitTestMockAPIClient, nil)

	requireNoDiags(t, resp)
	assert.Equal(t, "project", stateString(t, resp, "context"), "context defaults to project")
	assert.Equal(t, "appliance", stateString(t, resp, "id"))
}

func TestAppliancesDataSourceReadNegative(t *testing.T) {
	resp := readFrameworkDataSource(t, NewAppliancesDataSource(), unitTestMockAPINegativeClient, nil)
	requireErrorContains(t, resp, "No edge host found")
}
