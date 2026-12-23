package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The mock's policy fixture is named "test-cluster-config-policy", with UID
// "test-cluster-config-policy-id" and one schedule.
func TestClusterConfigPolicyDataSourceRead(t *testing.T) {
	resp := readFrameworkDataSource(t, NewClusterConfigPolicyDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
		"name": strVal("test-cluster-config-policy"), "context": strVal("project"),
	})

	requireNoDiags(t, resp)
	assert.Equal(t, "test-cluster-config-policy-id", stateString(t, resp, "id"))
	assert.Equal(t, "test-cluster-config-policy", stateString(t, resp, "name"))
	schedules := stateList(t, resp, "schedules")
	require.Len(t, schedules, 1)
	assert.NotEmpty(t, objectAttrs(t, schedules[0])["start_cron"].String())
}

// The mock's policy list only has the policy above, so any other name is not found.
func TestClusterConfigPolicyDataSourceReadNotFound(t *testing.T) {
	resp := readFrameworkDataSource(t, NewClusterConfigPolicyDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
		"name": strVal("does-not-exist"), "context": strVal("project"),
	})
	assert.True(t, resp.Diagnostics.HasError())
}
