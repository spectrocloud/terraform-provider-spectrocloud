package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

func TestBackupStorageLocationDataSourceNotFound(t *testing.T) {
	for name, config := range map[string]map[string]tftypes.Value{
		"by id":   {"id": strVal("non-existent-uid")},
		"by name": {"name": strVal("non-existent-name")},
	} {
		t.Run(name, func(t *testing.T) {
			resp := readFrameworkDataSource(t, NewBackupStorageLocationDataSource(), unitTestMockAPIClient, config)

			require.True(t, resp.Diagnostics.HasError())
			err := resp.Diagnostics.Errors()[0]
			require.Equal(t, "Unable to find backup storage location", err.Summary())
			require.Equal(t, "Unable to find the specified backup storage location", err.Detail())
		})
	}
}
