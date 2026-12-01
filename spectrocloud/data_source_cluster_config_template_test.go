package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestClusterConfigTemplateDataSourceRead(t *testing.T) {
	resp := readFrameworkDataSource(t, NewClusterConfigTemplateDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
		"name": strVal("test-cluster-config-template"), "context": strVal("project"),
	})

	requireNoDiags(t, resp)
	assert.Equal(t, "test-cluster-config-template-id", stateString(t, resp, "id"))
	assert.Equal(t, "test-cluster-config-template", stateString(t, resp, "name"))
	assert.Equal(t, "aws", stateString(t, resp, "cloud_type"))
	assert.Equal(t, "Test cluster config template", stateString(t, resp, "description"))
	assert.Contains(t, []string{"Pending", "Applied", "Failed", "PartiallyApplied"}, stateString(t, resp, "execution_state"))
	assert.NotNil(t, stateList(t, resp, "attached_cluster"))
	assert.NotNil(t, stateList(t, resp, "policy"))
}

func TestClusterConfigTemplateDataSourceReadDefaultContext(t *testing.T) {
	resp := readFrameworkDataSource(t, NewClusterConfigTemplateDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-cluster-config-template")})
	requireNoDiags(t, resp)
	assert.Equal(t, "project", stateString(t, resp, "context"))
}
