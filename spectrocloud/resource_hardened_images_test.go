package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/terraform-provider-spectrocloud/tests/mockApiServer/routes"
)

func newHardenedImagesHarness(t *testing.T, meta any) *resourceHarness {
	routes.ResetHardenedImagesState()
	return newResourceHarness(t, NewHardenedImagesResource(), meta)
}

func hardenedImagesConfig(uids ...string) map[string]tftypes.Value {
	return map[string]tftypes.Value{"excluded_cluster_uids": setOfStrings(uids...)}
}

func hardenedImagesState(h *resourceHarness, id string, excluded ...string) tftypes.Value {
	attrs := hardenedImagesConfig(excluded...)
	attrs["id"] = strVal(id)
	return h.value(attrs)
}

func TestHardenedImagesSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewHardenedImagesResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_hardened_images", meta.TypeName)

	h := newHardenedImagesHarness(t, nil)
	assert.Equal(t, int64(1), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
	assert.True(t, h.schema.Schema.Attributes["excluded_cluster_uids"].IsOptional())
	for _, name := range []string{"state", "failed_clusters_count", "clusters"} {
		assert.True(t, h.schema.Schema.Attributes[name].IsComputed(), name)
	}
}

func TestFlattenHardenedImagesClusters(t *testing.T) {
	items := []*models.V1ImagePullSecretTenantPropagationClusterStatus{
		{
			Cluster: &models.V1ObjectReference{UID: "cluster-1", Name: "prod"},
			Project: &models.V1ObjectReference{UID: "project-1", Name: "Default"},
			Exclude: true,
			State:   models.V1ImagePullSecretPropagationStateFailed,
			Reason:  "ConnectivityIssue",
			Message: "agent unreachable",
		},
		// A tenant-scoped cluster has no project, and a nil entry must be skipped outright.
		{
			Cluster: &models.V1ObjectReference{UID: "cluster-2", Name: "staging"},
			State:   models.V1ImagePullSecretPropagationStateCompleted,
		},
		nil,
	}

	got := flattenHardenedImagesClusters(items)
	require.Len(t, got, 2)

	first := got[0].(map[string]interface{})
	assert.Equal(t, "cluster-1", first["uid"])
	assert.Equal(t, "prod", first["name"])
	assert.Equal(t, "project-1", first["project_uid"])
	assert.Equal(t, "Default", first["project_name"])
	assert.Equal(t, true, first["exclude"])
	assert.Equal(t, "Failed", first["state"])
	assert.Equal(t, "ConnectivityIssue", first["reason"])
	assert.Equal(t, "agent unreachable", first["message"])

	second := got[1].(map[string]interface{})
	assert.Equal(t, "cluster-2", second["uid"])
	assert.NotContains(t, second, "project_uid")
	assert.Equal(t, false, second["exclude"])
}

func TestExcludedClusterUIDs(t *testing.T) {
	items := []*models.V1ImagePullSecretTenantPropagationClusterStatus{
		{Cluster: &models.V1ObjectReference{UID: "cluster-1"}, Exclude: true},
		{Cluster: &models.V1ObjectReference{UID: "cluster-2"}, Exclude: false},
		// Excluded but missing the cluster reference — nothing usable to record.
		{Exclude: true},
		nil,
	}

	assert.Equal(t, []string{"cluster-1"}, excludedClusterUIDs(items))
}

func TestFlattenHardenedImagesStatus(t *testing.T) {
	status := &models.V1ImagePullSecretTenantPropagationStatus{
		State:    models.V1ImagePullSecretPropagationStateInProgress,
		Clusters: &models.V1ImagePullSecretTenantPropagationClusterCounts{Failed: 3},
		Items: []*models.V1ImagePullSecretTenantPropagationClusterStatus{
			{Cluster: &models.V1ObjectReference{UID: "cluster-1"}, Exclude: true},
		},
	}

	var m hardenedImagesModel
	require.False(t, flattenHardenedImagesStatus(&m, status).HasError())
	assert.Equal(t, "InProgress", m.State.ValueString())
	assert.Equal(t, int64(3), m.FailedClustersCount.ValueInt64())
	assert.Len(t, m.Clusters.Elements(), 1)
}

// A status payload with no cluster counts must flatten to a zero failure count rather than panic.
func TestFlattenHardenedImagesWithoutCounts(t *testing.T) {
	var m hardenedImagesModel
	require.False(t, flattenHardenedImagesStatus(&m, &models.V1ImagePullSecretTenantPropagationStatus{
		State: models.V1ImagePullSecretPropagationStateCompleted,
	}).HasError())
	assert.Equal(t, "Completed", m.State.ValueString())
	assert.Equal(t, int64(0), m.FailedClustersCount.ValueInt64())
	assert.False(t, m.Clusters.IsNull())
	assert.Empty(t, m.Clusters.Elements())
}

func TestClearHardenedImagesStatus(t *testing.T) {
	m := hardenedImagesModel{State: types.StringValue("x")}
	clearHardenedImagesStatus(&m)
	assert.True(t, m.State.IsNull())
	assert.True(t, m.FailedClustersCount.IsNull())
	assert.True(t, m.Clusters.IsNull())
}

// ---------------------------------------------------------------------------
// Paging
// ---------------------------------------------------------------------------

// The mock tenant holds more clusters than one page can carry, so a correct Read has to follow
// the offset until the API runs out of rows.
func TestGetHardenedImagesStatusPagesThroughEveryCluster(t *testing.T) {
	routes.ResetHardenedImagesState()
	c := getV1ClientWithResourceContext(unitTestMockAPIClient, tenantString)

	status, err := getHardenedImagesStatus(c, "", "")

	require.NoError(t, err)
	require.Len(t, status.Items, routes.MockHardenedImagesClusterCount)
	assert.Equal(t, routes.MockHardenedImagesClusterUID(1), status.Items[0].Cluster.UID)
	assert.Equal(t,
		routes.MockHardenedImagesClusterUID(routes.MockHardenedImagesClusterCount),
		status.Items[routes.MockHardenedImagesClusterCount-1].Cluster.UID)
}

// ---------------------------------------------------------------------------
// CRUD
// ---------------------------------------------------------------------------

// Create must push the configured exclusions, and the state must hold the rollout report.
func TestHardenedImagesCreateAppliesExclusions(t *testing.T) {
	h := newHardenedImagesHarness(t, unitTestMockAPIClient)
	uids := []string{routes.MockHardenedImagesClusterUID(1), routes.MockHardenedImagesClusterUID(2)}

	resp := h.create(hardenedImagesConfig(uids...))

	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, hardenedImagesID, attrString(t, resp.State, "id"))
	assert.ElementsMatch(t, uids, attrStrings(t, resp.State, "excluded_cluster_uids"))
	assert.Equal(t, "InProgress", attrString(t, resp.State, "state"))
	var clusters types.List
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("clusters"), &clusters).HasError())
	assert.Len(t, clusters.Elements(), routes.MockHardenedImagesClusterCount)

	// Palette has them excluded now.
	c := getV1ClientWithResourceContext(unitTestMockAPIClient, tenantString)
	status, err := getHardenedImagesStatus(c, "", "")
	require.NoError(t, err)
	assert.ElementsMatch(t, uids, excludedClusterUIDs(status.Items))
}

func TestHardenedImagesCreateWithoutExclusions(t *testing.T) {
	h := newHardenedImagesHarness(t, unitTestMockAPIClient)
	resp := h.create(map[string]tftypes.Value{})
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, hardenedImagesID, attrString(t, resp.State, "id"))
	assert.True(t, attrIsNull(t, resp.State, "excluded_cluster_uids"))
}

func TestHardenedImagesRead(t *testing.T) {
	t.Run("refreshes the exclusions", func(t *testing.T) {
		h := newHardenedImagesHarness(t, unitTestMockAPIClient)
		require.False(t, h.create(hardenedImagesConfig(routes.MockHardenedImagesClusterUID(1))).Diagnostics.HasError())

		resp := h.read(hardenedImagesState(h, hardenedImagesID))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, []string{routes.MockHardenedImagesClusterUID(1)}, attrStrings(t, resp.State, "excluded_cluster_uids"))
		assert.Equal(t, "InProgress", attrString(t, resp.State, "state"))
	})

	t.Run("nothing excluded stays null", func(t *testing.T) {
		h := newHardenedImagesHarness(t, unitTestMockAPIClient)
		// State written by SDK v2 held an empty set.
		resp := h.read(hardenedImagesState(h, hardenedImagesID))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, attrIsNull(t, resp.State, "excluded_cluster_uids"))
	})

	// A state entry that does not carry the singleton ID is dropped rather than refreshed.
	t.Run("non-canonical ID removes the resource", func(t *testing.T) {
		h := newHardenedImagesHarness(t, unitTestMockAPIClient)
		resp := h.read(hardenedImagesState(h, "some-other-id"))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
}

// Dropping a UID from the set must re-enroll that cluster on the next apply.
func TestHardenedImagesUpdateReenrollsDroppedCluster(t *testing.T) {
	h := newHardenedImagesHarness(t, unitTestMockAPIClient)
	first, second := routes.MockHardenedImagesClusterUID(1), routes.MockHardenedImagesClusterUID(2)
	created := h.create(hardenedImagesConfig(first, second))
	require.False(t, created.Diagnostics.HasError())

	resp := h.update(hardenedImagesConfig(second), hardenedImagesState(h, hardenedImagesID, first, second))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, []string{second}, attrStrings(t, resp.State, "excluded_cluster_uids"))
	assert.Equal(t, hardenedImagesID, attrString(t, resp.State, "id"))
}

// Destroying the resource drops it from state and deliberately leaves the tenant untouched.
func TestHardenedImagesDeleteLeavesExclusionsInPlace(t *testing.T) {
	h := newHardenedImagesHarness(t, unitTestMockAPIClient)
	first, second := routes.MockHardenedImagesClusterUID(1), routes.MockHardenedImagesClusterUID(2)
	require.False(t, h.create(hardenedImagesConfig(first, second)).Diagnostics.HasError())

	resp := h.delete(hardenedImagesState(h, hardenedImagesID, first, second))
	requireNoResourceDiags(t, resp.Diagnostics)

	// The clusters excluded before the destroy are still excluded afterwards.
	c := getV1ClientWithResourceContext(unitTestMockAPIClient, tenantString)
	status, err := getHardenedImagesStatus(c, "", "")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{first, second}, excludedClusterUIDs(status.Items))
}

func TestHardenedImagesErrors(t *testing.T) {
	h := newHardenedImagesHarness(t, unitTestMockAPINegativeClient)
	const apiError = "Invalid hardened images status request"
	uid := routes.MockHardenedImagesClusterUID(1)

	t.Run("Create", func(t *testing.T) {
		resp := h.create(hardenedImagesConfig(uid))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), apiError)
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("Read", func(t *testing.T) {
		resp := h.read(hardenedImagesState(h, hardenedImagesID))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), apiError)
	})

	t.Run("Update keeps the prior state", func(t *testing.T) {
		prior := hardenedImagesState(h, hardenedImagesID)
		resp := h.update(hardenedImagesConfig(uid), prior)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), apiError)
		assert.True(t, resp.State.Raw.Equal(prior))
	})
}

// ---------------------------------------------------------------------------
// Import
// ---------------------------------------------------------------------------

func TestHardenedImagesImport(t *testing.T) {
	h := newHardenedImagesHarness(t, unitTestMockAPIClient)

	t.Run("uid matches tenant", func(t *testing.T) {
		resp := h.importState("test-tenant-uid") // matches getMockUserInfoPayload().tenantUid
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, hardenedImagesID, attrString(t, resp.State, "id"))
	})

	t.Run("uid mismatch errors", func(t *testing.T) {
		resp := h.importState("some-other-tenant-uid")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "does not match")
	})
}
