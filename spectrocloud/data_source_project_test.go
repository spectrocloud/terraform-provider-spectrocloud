package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestProjectDataSourceMetadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewProjectDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &resp)
	assert.Equal(t, "spectrocloud_project", resp.TypeName)
}

func TestProjectDataSourceReadByName(t *testing.T) {
	resp := readFrameworkDataSource(t, NewProjectDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("Default")})

	requireNoDiags(t, resp)
	assert.Equal(t, "Default", stateString(t, resp, "name"))
	assert.NotEmpty(t, stateString(t, resp, "id"))
}

func TestProjectDataSourceReadByNameNotFound(t *testing.T) {
	resp := readFrameworkDataSource(t, NewProjectDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("no-such-project")})

	requireErrorSummary(t, resp, "project 'no-such-project' not found")
}

// Without a name nothing is looked up and the API is not called: the result is
// empty (a null object), as with the SDK v2 data source. This includes the case of only an id.
func TestProjectDataSourceReadWithoutNameIsNull(t *testing.T) {
	for name, config := range map[string]map[string]tftypes.Value{
		"only id": {"id": strVal("proj-123")},
		"neither": nil,
	} {
		t.Run(name, func(t *testing.T) {
			resp := readFrameworkDataSource(t, NewProjectDataSource(), unitTestMockAPINegativeClient, config)
			requireNoResult(t, resp)
		})
	}
}

func TestProjectDataSourceReadProviderNotConfigured(t *testing.T) {
	resp := readFrameworkDataSource(t, NewProjectDataSource(), nil, map[string]tftypes.Value{"name": strVal("Default")})
	requireErrorSummary(t, resp, "Provider not configured")
}
