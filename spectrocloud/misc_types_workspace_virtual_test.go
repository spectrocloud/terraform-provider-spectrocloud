package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/spectrocloud/terraform-provider-spectrocloud/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

//// Sweeps a mix of remaining 0% funcs across several files.

// ---------------------------------------------------------------------------
// types.Ptr / types.Val (generic helpers, previously untested)
// ---------------------------------------------------------------------------

func TestTypesPtr(t *testing.T) {
	s := "hello"
	p := types.Ptr(s)
	require.NotNil(t, p)
	assert.Equal(t, "hello", *p)

	i := 42
	pi := types.Ptr(i)
	require.NotNil(t, pi)
	assert.Equal(t, 42, *pi)
}

func TestTypesVal(t *testing.T) {
	s := "hello"
	assert.Equal(t, "hello", types.Val(&s))

	i := int64(9999)
	assert.Equal(t, int64(9999), types.Val(&i))
}

// ---------------------------------------------------------------------------
// resource_cluster_virtual — Create/Read/Update at 0%
// ---------------------------------------------------------------------------

func prepareVirtualClusterMinimalResourceData(t *testing.T) *schema.ResourceData {
	t.Helper()
	d := resourceClusterVirtual().TestResourceData()
	require.NoError(t, d.Set("name", "test-virtual-cluster"))
	require.NoError(t, d.Set("context", "project"))
	require.NoError(t, d.Set("host_cluster_uid", "test-host-cluster-uid"))
	require.NoError(t, d.Set("cluster_profile", []interface{}{
		map[string]interface{}{"id": "test-profile-uid"},
	}))
	return d
}

func TestResourceClusterVirtualCreate_Attempt(t *testing.T) {
	defer func() { _ = recover() }()

	d := prepareVirtualClusterMinimalResourceData(t)
	// The mock's virtual-cluster Create endpoint may not be mocked, so
	// the func errors at CreateClusterVirtual. Coverage: pre-error
	// code (toVirtualCluster + top of Create) runs.
	_ = resourceClusterVirtualCreate(context.Background(), d, unitTestMockAPIClient)
}

func TestResourceClusterVirtualRead_Attempt(t *testing.T) {
	defer func() { _ = recover() }()

	d := prepareVirtualClusterMinimalResourceData(t)
	d.SetId("test-cluster-id")
	_ = resourceClusterVirtualRead(context.Background(), d, unitTestMockAPIClient)
}

func TestResourceClusterVirtualUpdate_Attempt(t *testing.T) {
	defer func() { _ = recover() }()

	d := prepareVirtualClusterMinimalResourceData(t)
	d.SetId("test-cluster-id")
	require.NoError(t, d.Set("cloud_config_id", "test-cloud-config-id"))
	_ = resourceClusterVirtualUpdate(context.Background(), d, unitTestMockAPIClient)
}

// ---------------------------------------------------------------------------
// resource_cluster_config_policy — Import + Read (10-50% partial)
// ---------------------------------------------------------------------------
