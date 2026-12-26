package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/terraform-provider-spectrocloud/tests/mockApiServer/routes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHardenedImagesDataSourceRead(t *testing.T) {
	routes.ResetHardenedImagesState()
	resp := readFrameworkDataSource(t, NewHardenedImagesDataSource(), unitTestMockAPIClient, nil)

	requireNoDiags(t, resp)
	assert.Equal(t, "test-tenant-uid", stateString(t, resp, "id"))
	assert.Equal(t, "InProgress", stateString(t, resp, "state"))

	var failed int64
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("failed_clusters_count"), &failed).HasError())
	// Every third synthetic cluster is reported as failed.
	assert.Equal(t, int64(routes.MockHardenedImagesClusterCount/3), failed)

	clusters := stateList(t, resp, "clusters")
	assert.Len(t, clusters, routes.MockHardenedImagesClusterCount)
	assert.Empty(t, stateStrings(t, resp, "excluded_cluster_uids"))

	first := objectAttrs(t, clusters[0])
	assert.Equal(t, types.StringValue(routes.MockHardenedImagesClusterUID(1)), first["uid"])
	assert.Equal(t, types.StringValue("Default"), first["project_name"])
}

// The data source must report the clusters that have been opted out.
func TestHardenedImagesDataSourceReadReportsExclusions(t *testing.T) {
	routes.ResetHardenedImagesState()
	defer routes.ResetHardenedImagesState()
	c := getV1ClientWithResourceContext(unitTestMockAPIClient, tenantString)
	require.NoError(t, c.UpdateImagePullSecretClusterExclusion([]string{routes.MockHardenedImagesClusterUID(4)}, true))

	resp := readFrameworkDataSource(t, NewHardenedImagesDataSource(), unitTestMockAPIClient, nil)

	requireNoDiags(t, resp)
	assert.Equal(t, []string{routes.MockHardenedImagesClusterUID(4)}, stateStrings(t, resp, "excluded_cluster_uids"))
}

func TestHardenedImagesDataSourceReadWithFilters(t *testing.T) {
	routes.ResetHardenedImagesState()
	resp := readFrameworkDataSource(t, NewHardenedImagesDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
		"cluster_name": strVal("hardened-cluster-1"), "project_uid": strVal("test-project-uid"),
	})

	requireNoDiags(t, resp)
	assert.Equal(t, "test-tenant-uid", stateString(t, resp, "id"))
	assert.Equal(t, "hardened-cluster-1", stateString(t, resp, "cluster_name"), "filters are echoed")
}

func TestHardenedImagesDataSourceReadNegative(t *testing.T) {
	resp := readFrameworkDataSource(t, NewHardenedImagesDataSource(), unitTestMockAPINegativeClient, nil)
	requireErrorContains(t, resp, "Invalid hardened images status request")
}
