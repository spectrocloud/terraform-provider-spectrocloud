package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestRegistryDataSourcesReadByName(t *testing.T) {
	for _, tc := range []struct {
		name string
		new  func() datasource.DataSource
		look string
	}{
		{"pack", NewRegistryPackDataSource, "test-registry-name"},
		{"helm", NewRegistryHelmDataSource, "Public"},
		{"oci", NewRegistryOciDataSource, "test-registry-oci"},
		{"any type", NewRegistryDataSource, "test-registry-name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := readFrameworkDataSource(t, tc.new(), unitTestMockAPIClient,
				map[string]tftypes.Value{"name": strVal(tc.look)})

			requireNoDiags(t, resp)
			assert.Equal(t, tc.look, stateString(t, resp, "name"))
			assert.NotEmpty(t, stateString(t, resp, "id"))
		})
	}
}

func TestRegistryDataSourcesReadWithoutNameIsEmpty(t *testing.T) {
	for _, ds := range []func() datasource.DataSource{
		NewRegistryPackDataSource, NewRegistryHelmDataSource, NewRegistryOciDataSource, NewRegistryDataSource,
	} {
		requireNoResult(t, readFrameworkDataSource(t, ds(), unitTestMockAPIClient, nil))
	}
}

func TestRegistryDataSourceByType(t *testing.T) {
	for typ, name := range map[string]string{"oci": "test-registry-oci", "helm": "Public", "spectro": "test-registry-name"} {
		t.Run(typ, func(t *testing.T) {
			resp := readFrameworkDataSource(t, NewRegistryDataSource(), unitTestMockAPIClient,
				map[string]tftypes.Value{"name": strVal(name), "type": strVal(typ)})

			requireNoDiags(t, resp)
			assert.Equal(t, name, stateString(t, resp, "name"))
			assert.Equal(t, typ, stateString(t, resp, "type"))
		})
	}
}

// An OCI or Helm registry that is not found is an error, as it was with SDK v2,
// where only the default lookup treated "not found" as an empty result.
func TestRegistryDataSourceTypedNotFoundIsError(t *testing.T) {
	for _, typ := range []string{"oci", "helm"} {
		resp := readFrameworkDataSource(t, NewRegistryDataSource(), unitTestMockAPINegativeClient,
			map[string]tftypes.Value{"name": strVal("missing"), "type": strVal(typ)})
		assert.True(t, resp.Diagnostics.HasError(), typ)
	}
}
