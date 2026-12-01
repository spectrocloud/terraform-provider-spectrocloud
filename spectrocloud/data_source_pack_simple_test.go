package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestPackSimpleDataSourceReadManifestIsEmpty(t *testing.T) {
	requireNoResult(t, readFrameworkDataSource(t, NewPackSimpleDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("k8"), "type": strVal("manifest")}))
}

func TestPackSimpleDataSourceReadWithoutRegistry(t *testing.T) {
	resp := readFrameworkDataSource(t, NewPackSimpleDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("k8"), "type": strVal("helm")})
	requireErrorSummary(t, resp, "No registry uid provided.")
}

func TestPackSimpleDataSourceRead(t *testing.T) {
	resp := readFrameworkDataSource(t, NewPackSimpleDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
		"name": strVal("k8"), "type": strVal("helm"), "registry_uid": strVal("test-reg-uid"), "version": strVal("1.0"),
	})

	requireNoDiags(t, resp)
	assert.NotEmpty(t, stateString(t, resp, "id"))
	assert.NotEmpty(t, stateString(t, resp, "values"))
	assert.Equal(t, "project", stateString(t, resp, "context"), "context defaults to project")
}

func TestPackSimpleDataSourceReadNoPackFound(t *testing.T) {
	resp := readFrameworkDataSource(t, NewPackSimpleDataSource(), unitTestMockAPINegativeClient, map[string]tftypes.Value{
		"name": strVal("k8"), "type": strVal("helm"), "registry_uid": strVal("test-reg-uid"), "version": strVal("1.0"),
	})
	requireErrorSummary(t, resp, "No values for pack found.")
}

func TestPackSimpleDataSourceReadUnknownVersion(t *testing.T) {
	resp := readFrameworkDataSource(t, NewPackSimpleDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
		"name": strVal("k8"), "type": strVal("helm"), "registry_uid": strVal("test-reg-uid"), "version": strVal("99.0.0"),
	})
	requireErrorSummary(t, resp, "No version for pack found.")
}
