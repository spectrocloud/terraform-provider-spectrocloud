package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newDeveloperSettingHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewDeveloperSettingResource(), meta)
}

func developerSettingConfig() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"virtual_clusters_limit":    intVal(10),
		"cpu":                       intVal(4),
		"memory":                    intVal(16),
		"storage":                   intVal(50),
		"hide_system_cluster_group": boolVal(true),
	}
}

func developerSettingState(h *resourceHarness, id string) tftypes.Value {
	attrs := developerSettingConfig()
	attrs["id"] = strVal(id)
	return h.value(attrs)
}

func TestDeveloperSettingSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewDeveloperSettingResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_developer_setting", meta.TypeName)

	h := newDeveloperSettingHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
	for _, name := range []string{"virtual_clusters_limit", "cpu", "memory", "storage", "hide_system_cluster_group"} {
		a := h.schema.Schema.Attributes[name]
		assert.True(t, a.IsOptional() && a.IsComputed(), name)
	}
}

func TestToDeveloperSetting(t *testing.T) {
	h := newDeveloperSettingHarness(t, nil)
	var model developerSettingModel
	state := h.tfState(developerSettingState(h, developerSettingID))
	require.False(t, state.Get(context.Background(), &model).HasError())

	devCredit, sysClusterGroupPref := toDeveloperSetting(model)
	assert.Equal(t, int32(10), devCredit.VirtualClustersLimit)
	assert.Equal(t, int32(4), devCredit.CPU)
	assert.Equal(t, int32(16), devCredit.MemoryGiB)
	assert.Equal(t, int32(50), devCredit.StorageGiB)
	assert.True(t, sysClusterGroupPref.HideSystemClusterGroups)
}

func TestToDeveloperSettingDefault(t *testing.T) {
	devCredit, sysClusterGroupPref := toDeveloperSettingDefault()
	assert.Equal(t, int32(12), devCredit.CPU)
	assert.Equal(t, int32(16), devCredit.MemoryGiB)
	assert.Equal(t, int32(20), devCredit.StorageGiB)
	assert.Equal(t, int32(2), devCredit.VirtualClustersLimit)
	assert.False(t, sysClusterGroupPref.HideSystemClusterGroups)
}

// The overflow guard falls back to the defaults. It is defensive: the schema caps the values at 100000.
func TestToDeveloperSettingOverflow(t *testing.T) {
	model := developerSettingModel{
		CPU:                  types.Int64Value(1 << 31), // MaxInt32 + 1
		Memory:               types.Int64Value(16),
		Storage:              types.Int64Value(20),
		VirtualClustersLimit: types.Int64Value(2),
	}
	devCredit, sysPref := toDeveloperSetting(model)
	assert.Equal(t, int32(12), devCredit.CPU, "overflow should fall back to default 12")
	assert.Equal(t, int32(16), devCredit.MemoryGiB)
	assert.Equal(t, int32(20), devCredit.StorageGiB)
	assert.Equal(t, int32(2), devCredit.VirtualClustersLimit)
	assert.False(t, sysPref.HideSystemClusterGroups, "overflow branch also resets pref")
}

func TestFlattenDeveloperSetting(t *testing.T) {
	var model developerSettingModel
	flattenDeveloperSetting(&model,
		&models.V1DeveloperCredit{CPU: 8, MemoryGiB: 32, StorageGiB: 100, VirtualClustersLimit: 5},
		&models.V1TenantEnableClusterGroup{HideSystemClusterGroups: true})
	assert.Equal(t, int64(8), model.CPU.ValueInt64())
	assert.Equal(t, int64(32), model.Memory.ValueInt64())
	assert.Equal(t, int64(100), model.Storage.ValueInt64())
	assert.Equal(t, int64(5), model.VirtualClustersLimit.ValueInt64())
	assert.True(t, model.HideSystemClusterGroup.ValueBool())
}

func TestDeveloperSettingCreate(t *testing.T) {
	h := newDeveloperSettingHarness(t, unitTestMockAPIClient)
	resp := h.create(developerSettingConfig())
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, developerSettingID, attrString(t, resp.State, "id"))
	assert.Equal(t, int64(50), attrInt(t, resp.State, "storage"))
}

func TestDeveloperSettingRead(t *testing.T) {
	h := newDeveloperSettingHarness(t, unitTestMockAPIClient)

	t.Run("refreshes the values", func(t *testing.T) {
		resp := h.read(developerSettingState(h, developerSettingID))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, developerSettingID, attrString(t, resp.State, "id"))
		assert.False(t, resp.State.Raw.IsNull())
	})

	// A different ID means the state belongs to another provider (cross-plane singleton).
	t.Run("non-canonical ID removes the resource", func(t *testing.T) {
		resp := h.read(developerSettingState(h, "some-random-id"))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
}

func TestDeveloperSettingUpdate(t *testing.T) {
	h := newDeveloperSettingHarness(t, unitTestMockAPIClient)
	resp := h.update(developerSettingConfig(), developerSettingState(h, developerSettingID))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, developerSettingID, attrString(t, resp.State, "id"))
}

func TestDeveloperSettingDelete(t *testing.T) {
	h := newDeveloperSettingHarness(t, unitTestMockAPIClient)
	resp := h.delete(developerSettingState(h, developerSettingID))
	requireNoResourceDiags(t, resp.Diagnostics)
}

// Read's negative path is not tested: palette-sdk-go GetDeveloperSetting and
// GetSystemClusterGroupPreference dereference resp.Payload before checking err, so a
// failing read would panic in the SDK, not the provider.
func TestDeveloperSettingErrors(t *testing.T) {
	h := newDeveloperSettingHarness(t, unitTestMockAPINegativeClient)

	t.Run("Create", func(t *testing.T) {
		resp := h.create(developerSettingConfig())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Invalid developer credit")
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("Update keeps the prior state", func(t *testing.T) {
		prior := developerSettingState(h, developerSettingID)
		resp := h.update(developerSettingConfig(), prior)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Invalid developer credit")
		assert.True(t, resp.State.Raw.Equal(prior))
	})

	t.Run("Delete", func(t *testing.T) {
		resp := h.delete(developerSettingState(h, developerSettingID))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Invalid developer credit")
	})
}

func TestDeveloperSettingImport(t *testing.T) {
	h := newDeveloperSettingHarness(t, unitTestMockAPIClient)

	t.Run("uid matches tenant", func(t *testing.T) {
		resp := h.importState("test-tenant-uid") // matches getMockUserInfoPayload().tenantUid
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, developerSettingID, attrString(t, resp.State, "id"))
	})

	t.Run("uid mismatch errors", func(t *testing.T) {
		resp := h.importState("some-other-tenant-uid")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "does not match")
	})
}
