package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestClusterGroupDataSourceRead(t *testing.T) {
	// Without a context the group is looked up in the tenant context.
	for _, groupContext := range []string{"", "system", "tenant", "project"} {
		t.Run("context "+groupContext, func(t *testing.T) {
			config := map[string]tftypes.Value{"name": strVal("test-cluster-group")}
			want := groupContext
			if groupContext == "" {
				want = "tenant"
			} else {
				config["context"] = strVal(groupContext)
			}
			resp := readFrameworkDataSource(t, NewClusterGroupDataSource(), unitTestMockAPIClient, config)

			requireNoDiags(t, resp)
			assert.Equal(t, "test-cluster-group", stateString(t, resp, "name"))
			assert.NotEmpty(t, stateString(t, resp, "id"))
			assert.Equal(t, want, stateString(t, resp, "context"))
		})
	}
}

// An empty or unknown context looks nothing up.
func TestClusterGroupDataSourceReadOtherContextIsEmpty(t *testing.T) {
	for _, groupContext := range []string{"", "other"} {
		resp := readFrameworkDataSource(t, NewClusterGroupDataSource(), unitTestMockAPIClient,
			map[string]tftypes.Value{"name": strVal("test-cluster-group"), "context": strVal(groupContext)})
		requireNoResult(t, resp)
	}
}

func TestClusterGroupDataSourceReadWithoutNameIsEmpty(t *testing.T) {
	requireNoResult(t, readFrameworkDataSource(t, NewClusterGroupDataSource(), unitTestMockAPIClient, nil))
}
