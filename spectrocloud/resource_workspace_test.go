package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newWorkspaceHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewWorkspaceResource(), meta)
}

func workspaceNamespacesValue(h *resourceHarness, namespaces ...map[string]tftypes.Value) tftypes.Value {
	return objectCollection(h.objType.AttributeTypes["namespaces"], namespaces...)
}

func workspaceNamespace(h *resourceHarness, name string, attrs map[string]tftypes.Value) map[string]tftypes.Value {
	elem := h.objType.AttributeTypes["namespaces"].(tftypes.Set).ElementType.(tftypes.Object)
	ns := map[string]tftypes.Value{
		"name":                         strVal(name),
		"resource_allocation":          mapOfStringsVal(map[string]string{"cpu_cores": "2", "memory_MiB": "2048"}),
		"cluster_resource_allocations": objectCollection(elem.AttributeTypes["cluster_resource_allocations"]),
	}
	for k, v := range attrs {
		ns[k] = v
	}
	return ns
}

func workspaceConfig(h *resourceHarness, attrs map[string]tftypes.Value) map[string]tftypes.Value {
	cfg := map[string]tftypes.Value{
		"name":                 strVal("test-ws"),
		"clusters":             objectCollection(h.objType.AttributeTypes["clusters"], map[string]tftypes.Value{"uid": strVal("cluster-1")}),
		"namespaces":           workspaceNamespacesValue(h, workspaceNamespace(h, "ns-1", nil)),
		"workspace_quota":      objectCollection(h.objType.AttributeTypes["workspace_quota"]),
		"backup_policy":        objectCollection(h.objType.AttributeTypes["backup_policy"]),
		"cluster_rbac_binding": objectCollection(h.objType.AttributeTypes["cluster_rbac_binding"]),
	}
	for k, v := range attrs {
		cfg[k] = v
	}
	return cfg
}

func workspaceState(h *resourceHarness, id string, attrs map[string]tftypes.Value) tftypes.Value {
	cfg := workspaceConfig(h, attrs)
	cfg["id"] = strVal(id)
	if _, ok := attrs["clusters"]; !ok {
		cfg["clusters"] = objectCollection(h.objType.AttributeTypes["clusters"], map[string]tftypes.Value{"uid": strVal("cluster-1"), "cluster_name": strVal("")})
	}
	return h.value(cfg)
}

func workspaceBackupBlock(h *resourceHarness, attrs map[string]tftypes.Value) tftypes.Value {
	block := map[string]tftypes.Value{
		"prefix":                    strVal("backup"),
		"backup_location_id":        strVal("bsl-1"),
		"schedule":                  strVal("0 0 * * *"),
		"expiry_in_hour":            intVal(24),
		"include_disks":             boolVal(true),
		"include_cluster_resources": boolVal(true),
		"namespaces":                setOfStrings("ns-1"),
	}
	for k, v := range attrs {
		block[k] = v
	}
	return objectCollection(h.objType.AttributeTypes["backup_policy"], block)
}

func decodeWorkspace(t *testing.T, h *resourceHarness, raw tftypes.Value) workspaceModel {
	t.Helper()
	var m workspaceModel
	requireNoResourceDiags(t, h.tfState(raw).Get(context.Background(), &m))
	return m
}

func TestWorkspaceSchema(t *testing.T) {
	h := newWorkspaceHarness(t, nil)
	assert.Equal(t, int64(3), h.schema.Schema.Version)
}

func TestWorkspaceCreate(t *testing.T) {
	h := newWorkspaceHarness(t, unitTestMockAPIClient)

	t.Run("creates the workspace and saves the plan", func(t *testing.T) {
		resp := h.create(workspaceConfig(h, map[string]tftypes.Value{
			"description":     strVal("a workspace"),
			"tags":            setOfStrings("env:dev"),
			"workspace_quota": objectCollection(h.objType.AttributeTypes["workspace_quota"], map[string]tftypes.Value{"cpu": intVal(4), "memory": intVal(1024), "gpu": intVal(1)}),
			"backup_policy":   workspaceBackupBlock(h, nil),
		}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.NotEmpty(t, attrString(t, resp.State, "id"))
		assert.Equal(t, "a workspace", attrString(t, resp.State, "description"))
		m := decodeWorkspace(t, h, resp.State.Raw)
		clusters, diags := decodeSet[workspaceClusterModel](context.Background(), m.Clusters)
		requireNoResourceDiags(t, diags)
		require.Len(t, clusters, 1)
		assert.Equal(t, "cluster-1", clusters[0].UID.ValueString())
		assert.False(t, clusters[0].ClusterName.IsUnknown())
	})
	t.Run("the provider must be configured", func(t *testing.T) {
		resp := newWorkspaceHarness(t, nil).create(workspaceConfig(h, nil))
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestWorkspaceRead(t *testing.T) {
	h := newWorkspaceHarness(t, unitTestMockAPIClient)

	t.Run("refreshes the workspace; the name is kept", func(t *testing.T) {
		resp := h.read(workspaceState(h, "ws-1", map[string]tftypes.Value{"description": strVal("kept")}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-ws", attrString(t, resp.State, "name"))
		assert.Equal(t, "kept", attrString(t, resp.State, "description"))
		m := decodeWorkspace(t, h, resp.State.Raw)
		namespaces, diags := decodeSet[workspaceNamespaceModel](context.Background(), m.Namespaces)
		requireNoResourceDiags(t, diags)
		require.Len(t, namespaces, 1)
		assert.Equal(t, "Default", namespaces[0].Name.ValueString())
		policies, diags := decodeList[workspaceBackupModel](context.Background(), m.BackupPolicy)
		requireNoResourceDiags(t, diags)
		require.Len(t, policies, 1)
		assert.Equal(t, "daily", policies[0].Schedule.ValueString())
	})
	t.Run("an imported workspace gets its name, tags and description", func(t *testing.T) {
		imported := h.value(map[string]tftypes.Value{"id": strVal("ws-1")})
		resp := h.read(imported)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "Default", attrString(t, resp.State, "name"))
		assert.Equal(t, "An example workspace for testing", attrString(t, resp.State, "description"))
		assert.Equal(t, []string{"env:test"}, attrStrings(t, resp.State, "tags"))
	})
}

func TestWorkspaceUpdate(t *testing.T) {
	h := newWorkspaceHarness(t, unitTestMockAPIClient)
	state := workspaceState(h, "ws-1", map[string]tftypes.Value{"description": strVal("old")})

	t.Run("a new description updates the metadata", func(t *testing.T) {
		resp := h.update(workspaceConfig(h, map[string]tftypes.Value{"description": strVal("new")}), state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "new", attrString(t, resp.State, "description"))
		assert.Equal(t, "ws-1", attrString(t, resp.State, "id"))
	})
	t.Run("new clusters, namespaces and bindings update the allocation and the bindings", func(t *testing.T) {
		resp := h.update(workspaceConfig(h, map[string]tftypes.Value{
			"description": strVal("old"),
			"clusters":    objectCollection(h.objType.AttributeTypes["clusters"], map[string]tftypes.Value{"uid": strVal("cluster-2")}),
			"cluster_rbac_binding": objectCollection(h.objType.AttributeTypes["cluster_rbac_binding"], map[string]tftypes.Value{
				"type":      strVal("RoleBinding"),
				"namespace": strVal("ns-1"),
				"role":      mapOfStringsVal(map[string]string{"kind": "Role", "name": "admin"}),
				"subjects": objectCollection(h.objType.AttributeTypes["cluster_rbac_binding"].(tftypes.List).ElementType.(tftypes.Object).AttributeTypes["subjects"],
					map[string]tftypes.Value{"type": strVal("User"), "name": strVal("bob")}),
			}),
		}), state)
		requireNoResourceDiags(t, resp.Diagnostics)
	})
	t.Run("a new namespace is sent on its own", func(t *testing.T) {
		resp := h.update(workspaceConfig(h, map[string]tftypes.Value{
			"description": strVal("old"),
			"namespaces":  workspaceNamespacesValue(h, workspaceNamespace(h, "ns-2", nil)),
		}), state)
		requireNoResourceDiags(t, resp.Diagnostics)
	})
	t.Run("a backup policy is created", func(t *testing.T) {
		resp := h.update(workspaceConfig(h, map[string]tftypes.Value{
			"description":   strVal("old"),
			"backup_policy": workspaceBackupBlock(h, map[string]tftypes.Value{"include_cluster_resources_mode": strVal("always")}),
		}), state)
		requireNoResourceDiags(t, resp.Diagnostics)
	})
	t.Run("a backup policy is updated", func(t *testing.T) {
		withBackup := workspaceState(h, "ws-1", map[string]tftypes.Value{"description": strVal("old"), "backup_policy": workspaceBackupBlock(h, nil)})
		resp := h.update(workspaceConfig(h, map[string]tftypes.Value{
			"description":   strVal("old"),
			"backup_policy": workspaceBackupBlock(h, map[string]tftypes.Value{"schedule": strVal("1 1 * * *")}),
		}), withBackup)
		requireNoResourceDiags(t, resp.Diagnostics)
	})
	t.Run("a backup policy cannot be removed", func(t *testing.T) {
		withBackup := workspaceState(h, "ws-1", map[string]tftypes.Value{"description": strVal("old"), "backup_policy": workspaceBackupBlock(h, nil)})
		resp := h.update(workspaceConfig(h, map[string]tftypes.Value{"description": strVal("old")}), withBackup)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "backup configuration cannot be removed")
	})
	t.Run("the provider must be configured", func(t *testing.T) {
		resp := newWorkspaceHarness(t, nil).update(workspaceConfig(h, nil), state)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestWorkspaceUpdateNegative(t *testing.T) {
	h := newWorkspaceHarness(t, unitTestMockAPINegativeClient)
	resp := h.update(workspaceConfig(h, nil), workspaceState(h, "ws-1", nil))
	assert.True(t, resp.Diagnostics.HasError())

	resp2 := h.read(workspaceState(h, "ws-1", nil))
	assert.True(t, resp2.Diagnostics.HasError())

	resp3 := h.create(workspaceConfig(h, nil))
	assert.True(t, resp3.Diagnostics.HasError())

	resp4 := h.delete(workspaceState(h, "ws-1", nil))
	assert.True(t, resp4.Diagnostics.HasError())
}

func TestWorkspaceDelete(t *testing.T) {
	h := newWorkspaceHarness(t, unitTestMockAPIClient)
	resp := h.delete(workspaceState(h, "ws-1", nil))
	requireNoResourceDiags(t, resp.Diagnostics)

	assert.True(t, newWorkspaceHarness(t, nil).delete(workspaceState(h, "ws-1", nil)).Diagnostics.HasError())
}

func TestWorkspaceImportState(t *testing.T) {
	h := newWorkspaceHarness(t, unitTestMockAPIClient)

	t.Run("by uid", func(t *testing.T) {
		resp := h.importState("ws-1")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "ws-1", attrString(t, resp.State, "id"))
	})
	t.Run("an empty id", func(t *testing.T) {
		assert.True(t, h.importState("").Diagnostics.HasError())
	})
	t.Run("the provider must be configured", func(t *testing.T) {
		assert.True(t, newWorkspaceHarness(t, nil).importState("ws-1").Diagnostics.HasError())
	})
	t.Run("an error that is not a missing workspace", func(t *testing.T) {
		neg := newWorkspaceHarness(t, unitTestMockAPINegativeClient)
		assert.True(t, neg.importState("ws-1").Diagnostics.HasError())
	})
}

func TestIsWorkspaceNotFound(t *testing.T) {
	assert.False(t, isWorkspaceNotFound(nil))
	assert.True(t, isWorkspaceNotFound(assert.AnError) == false)
	assert.True(t, isWorkspaceNotFound(errString("workspace not found")))
	assert.True(t, isWorkspaceNotFound(errString("WorkspaceNotFound")))
}

type errString string

func (e errString) Error() string { return string(e) }

func TestWorkspaceUpgradeState(t *testing.T) {
	h := newWorkspaceHarness(t, nil)
	upgraders := h.r.(resource.ResourceWithUpgradeState).UpgradeState(context.Background())
	require.Contains(t, upgraders, int64(2))

	upgrade := func(raw *tfprotov6.RawState) *resource.UpgradeStateResponse {
		resp := &resource.UpgradeStateResponse{State: h.tfState(tftypes.NewValue(h.objType, nil))}
		upgraders[2].StateUpgrader(context.Background(), resource.UpgradeStateRequest{RawState: raw}, resp)
		return resp
	}
	resp := upgrade(&tfprotov6.RawState{JSON: []byte(`{
		"id": "ws-1", "name": "ws", "description": "d", "tags": ["a:b"],
		"clusters": [{"uid": "c-1", "cluster_name": "one"}],
		"namespaces": [{"name": "ns", "resource_allocation": {"cpu_cores": "1"}, "images_blacklist": [], "cluster_resource_allocations": []}],
		"cluster_rbac_binding": [], "backup_policy": [], "workspace_quota": []
	}`)})
	requireNoResourceDiags(t, resp.Diagnostics)
	m := decodeWorkspace(t, h, resp.State.Raw)
	assert.Equal(t, "ws-1", m.ID.ValueString())
	assert.Len(t, m.Clusters.Elements(), 1)

	assert.True(t, upgrade(nil).Diagnostics.HasError())
	assert.True(t, upgrade(&tfprotov6.RawState{JSON: []byte(`{`)}).Diagnostics.HasError())
}

func TestFlattenWorkspaceQuota(t *testing.T) {
	quota := func(cpu, memory float64, gpu *models.V1GpuConfig) *models.V1Workspace {
		return &models.V1Workspace{Spec: &models.V1WorkspaceSpec{Quota: &models.V1WorkspaceQuota{
			ResourceAllocation: &models.V1WorkspaceResourceAllocation{CPUCores: cpu, MemoryMiB: memory, GpuConfig: gpu},
		}}}
	}
	assert.Nil(t, flattenWorkspaceQuota(nil))
	assert.Nil(t, flattenWorkspaceQuota(&models.V1Workspace{}))
	assert.Nil(t, flattenWorkspaceQuota(&models.V1Workspace{Spec: &models.V1WorkspaceSpec{}}))
	assert.Nil(t, flattenWorkspaceQuota(&models.V1Workspace{Spec: &models.V1WorkspaceSpec{Quota: &models.V1WorkspaceQuota{}}}))
	assert.Nil(t, flattenWorkspaceQuota(quota(0, 0, nil)), "zero means no limit")

	got := flattenWorkspaceQuota(quota(4, 8192, &models.V1GpuConfig{Limit: 2}))
	require.Len(t, got, 1)
	assert.Equal(t, map[string]interface{}{"cpu": float64(4), "memory": float64(8192), "gpu": 2}, got[0])
	got = flattenWorkspaceQuota(quota(8, 16384, nil))
	assert.Equal(t, 0, got[0].(map[string]interface{})["gpu"])
}

func TestFlattenWorkspaceQuotaModel(t *testing.T) {
	ctx := context.Background()
	empty, diags := flattenWorkspaceQuotaModel(ctx, &models.V1Workspace{}, types.ListNull(types.ObjectType{AttrTypes: workspaceQuotaAttrTypes}), loadExplicitEmpty(ctx, nil))
	requireNoResourceDiags(t, diags)
	assert.Empty(t, empty.Elements())

	list, diags := flattenWorkspaceQuotaModel(ctx, &models.V1Workspace{Spec: &models.V1WorkspaceSpec{Quota: &models.V1WorkspaceQuota{
		ResourceAllocation: &models.V1WorkspaceResourceAllocation{CPUCores: 2, MemoryMiB: 512, GpuConfig: &models.V1GpuConfig{Limit: 1}},
	}}}, types.ListNull(types.ObjectType{AttrTypes: workspaceQuotaAttrTypes}), loadExplicitEmpty(ctx, nil))
	requireNoResourceDiags(t, diags)
	q, ok, _ := firstElement[workspaceQuotaModel](ctx, list)
	require.True(t, ok)
	assert.Equal(t, int64(2), q.CPU.ValueInt64())
	assert.Equal(t, int64(512), q.Memory.ValueInt64())
	assert.Equal(t, int64(1), q.GPU.ValueInt64())
}

func TestToInt64(t *testing.T) {
	assert.Equal(t, int64(1), toInt64(1))
	assert.Equal(t, int64(2), toInt64(int32(2)))
	assert.Equal(t, int64(3), toInt64(int64(3)))
	assert.Equal(t, int64(4), toInt64(4.0))
	assert.Equal(t, int64(0), toInt64("x"))
}

func TestToWorkspaceQuota(t *testing.T) {
	ctx := context.Background()
	h := newWorkspaceHarness(t, nil)
	quota := func(attrs map[string]tftypes.Value) *models.V1WorkspaceQuota {
		m := decodeWorkspace(t, h, workspaceState(h, "ws", map[string]tftypes.Value{
			"workspace_quota": objectCollection(h.objType.AttributeTypes["workspace_quota"], attrs),
		}))
		q, err := toWorkspaceQuota(ctx, m.WorkspaceQuota)
		require.NoError(t, err)
		return q
	}
	q := quota(map[string]tftypes.Value{"cpu": intVal(4), "memory": intVal(2048), "gpu": intVal(2)})
	assert.Equal(t, float64(4), q.ResourceAllocation.CPUCores)
	assert.Equal(t, float64(2048), q.ResourceAllocation.MemoryMiB)
	assert.Equal(t, int32(2), q.ResourceAllocation.GpuConfig.Limit)
	assert.Equal(t, "nvidia", *q.ResourceAllocation.GpuConfig.Provider)

	q = quota(map[string]tftypes.Value{"cpu": intVal(1), "memory": intVal(1), "gpu": intVal(0)})
	assert.Nil(t, q.ResourceAllocation.GpuConfig)

	// No quota block: no limit.
	none, err := toWorkspaceQuota(ctx, types.ListNull(types.ObjectType{AttrTypes: workspaceQuotaAttrTypes}))
	require.NoError(t, err)
	assert.Zero(t, none.ResourceAllocation.CPUCores)

	_, err = toWorkspaceQuota(ctx, quotaList(t, 1, 1, 1<<40))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "out of range")
}

func quotaList(t *testing.T, cpu, memory, gpu int64) types.List {
	list, diags := listOf(context.Background(), workspaceQuotaAttrTypes, []workspaceQuotaModel{{CPU: types.Int64Value(cpu), Memory: types.Int64Value(memory), GPU: types.Int64Value(gpu)}})
	requireNoResourceDiags(t, diags)
	return list
}

func TestToWorkspaceNamespace(t *testing.T) {
	ctx := context.Background()
	allocation := func(m map[string]string) types.Map {
		v, diags := types.MapValueFrom(ctx, types.StringType, m)
		requireNoResourceDiags(t, diags)
		return v
	}
	blacklist, diags := stringList(ctx, []string{"bad:latest"})
	requireNoResourceDiags(t, diags)
	clusterAllocs, diags := listOf(ctx, workspaceClusterAllocationAttrTypes, []workspaceClusterAllocationModel{
		{UID: types.StringValue("c-1"), ResourceAllocation: allocation(map[string]string{"cpu_cores": "1", "memory_MiB": "256"})},
		{UID: types.StringValue("c-bad"), ResourceAllocation: allocation(map[string]string{"cpu_cores": "x"})},
		{UID: types.StringValue("c-null"), ResourceAllocation: types.MapNull(types.StringType)},
	})
	requireNoResourceDiags(t, diags)

	ns := toWorkspaceNamespace(ctx, workspaceNamespaceModel{
		Name:                       types.StringValue("/^dev-.*/"),
		ResourceAllocation:         allocation(map[string]string{"cpu_cores": "2", "memory_MiB": "1024"}),
		ClusterResourceAllocations: clusterAllocs,
		ImagesBlacklist:            blacklist,
	})
	require.NotNil(t, ns)
	assert.True(t, ns.IsRegex)
	assert.Equal(t, []string{"bad:latest"}, ns.Image.BlackListedImages)
	assert.Equal(t, float64(2), ns.NamespaceResourceAllocation.DefaultResourceAllocation.CPUCores)
	require.Len(t, ns.NamespaceResourceAllocation.ClusterResourceAllocations, 1, "invalid allocations are skipped")
	assert.Equal(t, "c-1", ns.NamespaceResourceAllocation.ClusterResourceAllocations[0].ClusterUID)

	plain := toWorkspaceNamespace(ctx, workspaceNamespaceModel{
		Name:                       types.StringValue("plain"),
		ResourceAllocation:         allocation(map[string]string{"cpu_cores": "2", "memory_MiB": "1024"}),
		ClusterResourceAllocations: types.ListNull(types.ObjectType{AttrTypes: workspaceClusterAllocationAttrTypes}),
		ImagesBlacklist:            types.ListNull(types.StringType),
	})
	require.NotNil(t, plain)
	assert.False(t, plain.IsRegex)
	assert.Empty(t, plain.Image.BlackListedImages)

	// Invalid or missing allocations leave the namespace out.
	assert.Nil(t, toWorkspaceNamespace(ctx, workspaceNamespaceModel{Name: types.StringValue("n"), ResourceAllocation: allocation(map[string]string{"cpu_cores": "x"})}))
	assert.Nil(t, toWorkspaceNamespace(ctx, workspaceNamespaceModel{Name: types.StringValue("n"), ResourceAllocation: types.MapNull(types.StringType)}))
}

func TestToWorkspaceBackup(t *testing.T) {
	ctx := context.Background()
	h := newWorkspaceHarness(t, nil)
	backup := func(attrs map[string]tftypes.Value) *models.V1WorkspaceBackupConfigEntity {
		m := decodeWorkspace(t, h, workspaceState(h, "ws", map[string]tftypes.Value{"backup_policy": workspaceBackupBlock(h, attrs)}))
		b, err := toWorkspaceBackup(ctx, m.BackupPolicy)
		require.NoError(t, err)
		require.NotNil(t, b)
		return b
	}

	b := backup(map[string]tftypes.Value{"cluster_uids": setOfStrings("c-1"), "include_all_clusters": boolVal(false)})
	assert.Equal(t, "bsl-1", b.BackupConfig.BackupLocationUID)
	assert.Equal(t, "backup", b.BackupConfig.BackupPrefix)
	assert.Equal(t, int64(24), b.BackupConfig.DurationInHours)
	assert.Equal(t, []string{"ns-1"}, b.BackupConfig.Namespaces)
	assert.Equal(t, []string{"c-1"}, b.ClusterUids)
	assert.Equal(t, convertIncludeResourceMode("Always"), b.BackupConfig.IncludeClusterResourceMode)

	b = backup(map[string]tftypes.Value{"include_cluster_resources": boolVal(false)})
	assert.Equal(t, convertIncludeResourceMode("Never"), b.BackupConfig.IncludeClusterResourceMode)
	assert.Nil(t, b.ClusterUids)

	b = backup(map[string]tftypes.Value{"include_cluster_resources_mode": strVal("auto")})
	assert.Equal(t, convertIncludeResourceMode("auto"), b.BackupConfig.IncludeClusterResourceMode)

	none, err := toWorkspaceBackup(ctx, types.ListNull(types.ObjectType{AttrTypes: workspaceBackupAttrTypes}))
	require.NoError(t, err)
	assert.Nil(t, none)
}

func TestFlattenWorkspaceBackupModel(t *testing.T) {
	ctx := context.Background()
	explicit := loadExplicitEmpty(ctx, nil)
	prior := types.ListNull(types.ObjectType{AttrTypes: workspaceBackupAttrTypes})

	_, found, _ := flattenWorkspaceBackupModel(ctx, nil, prior, explicit)
	assert.False(t, found)
	_, found, _ = flattenWorkspaceBackupModel(ctx, &models.V1WorkspaceBackup{}, prior, explicit)
	assert.False(t, found)

	backup := &models.V1WorkspaceBackup{Spec: &models.V1WorkspaceBackupSpec{Config: &models.V1WorkspaceBackupConfig{
		ClusterUids:        []string{"c-1"},
		IncludeAllClusters: false,
		BackupConfig: &models.V1ClusterBackupConfig{
			BackupLocationUID: "bsl", BackupPrefix: "p", DurationInHours: 12, IncludeAllDisks: true,
			IncludeClusterResourceMode: convertIncludeResourceMode("Always"),
			Namespaces:                 []string{"ns"},
			Schedule:                   &models.V1ClusterFeatureSchedule{ScheduledRunTime: "daily"},
		},
	}}}
	list, found, diags := flattenWorkspaceBackupModel(ctx, backup, prior, explicit)
	requireNoResourceDiags(t, diags)
	require.True(t, found)
	b, _, _ := firstElement[workspaceBackupModel](ctx, list)
	assert.Equal(t, "bsl", b.BackupLocationID.ValueString())
	assert.Equal(t, "daily", b.Schedule.ValueString())
	assert.True(t, b.IncludeClusterResources.ValueBool())
	assert.True(t, b.IncludeClusterResourcesMode.IsNull())
	assert.Equal(t, int64(12), b.ExpiryInHour.ValueInt64())

	// A configuration that sets the mode keeps reporting the mode.
	modePrior, diags := listOf(ctx, workspaceBackupAttrTypes, []workspaceBackupModel{{
		IncludeClusterResourcesMode: types.StringValue("always"),
		Namespaces:                  types.SetNull(types.StringType), ClusterUIDs: types.SetNull(types.StringType),
		IncludeAllClusters: types.BoolNull(),
	}})
	requireNoResourceDiags(t, diags)
	backup.Spec.Config.BackupConfig.Schedule = nil
	list, _, diags = flattenWorkspaceBackupModel(ctx, backup, modePrior, explicit)
	requireNoResourceDiags(t, diags)
	b, _, _ = firstElement[workspaceBackupModel](ctx, list)
	assert.Equal(t, "always", b.IncludeClusterResourcesMode.ValueString())
	assert.Equal(t, "", b.Schedule.ValueString())
}

func TestFlattenWorkspaceRBACModels(t *testing.T) {
	ctx := context.Background()
	explicit := loadExplicitEmpty(ctx, nil)
	items := []*models.V1ClusterRbac{
		nil,
		{Spec: nil},
		{Spec: &models.V1ClusterRbacSpec{Bindings: []*models.V1ClusterRbacBinding{
			{
				Type: "RoleBinding", Namespace: "ns", Role: &models.V1ClusterRoleRef{Kind: "Role", Name: "admin"},
				Subjects: []*models.V1ClusterRbacSubjects{{Type: "User", Name: "bob", Namespace: ""}},
			},
			{Type: "ClusterRoleBinding"},
		}}},
	}
	list, diags := flattenWorkspaceRBACModels(ctx, items, types.ListNull(types.ObjectType{AttrTypes: workspaceRBACAttrTypes}), explicit)
	requireNoResourceDiags(t, diags)
	rbacs, diags := decodeList[workspaceRBACModel](ctx, list)
	requireNoResourceDiags(t, diags)
	require.Len(t, rbacs, 2)
	assert.Equal(t, "RoleBinding", rbacs[0].Type.ValueString())
	assert.Equal(t, "ns", rbacs[0].Namespace.ValueString())
	assert.Equal(t, map[string]string{"kind": "Role", "name": "admin"}, stringMap(ctx, rbacs[0].Role))
	assert.True(t, rbacs[1].Role.IsNull())
	subjects, _ := decodeList[workspaceSubjectModel](ctx, rbacs[0].Subjects)
	require.Len(t, subjects, 1)
	assert.Equal(t, "bob", subjects[0].Name.ValueString())
	assert.True(t, subjects[0].Namespace.IsNull(), "an empty namespace is not set")

	// And back to the request.
	out, err := toWorkspaceRBACs(ctx, list)
	require.NoError(t, err)
	assert.NotEmpty(t, out)
}

func TestFlattenWorkspaceNamespaceModels(t *testing.T) {
	ctx := context.Background()
	gpuProvider := "nvidia"
	items := []*models.V1WorkspaceClusterNamespace{
		nil,
		{
			Name:  "ns-1",
			Image: &models.V1WorkspaceNamespaceImage{BlackListedImages: []string{"bad"}},
			NamespaceResourceAllocation: &models.V1WorkspaceNamespaceResourceAllocation{
				DefaultResourceAllocation: &models.V1WorkspaceResourceAllocation{CPUCores: 2, MemoryMiB: 1024, GpuConfig: &models.V1GpuConfig{Limit: 0, Provider: &gpuProvider}},
				ClusterResourceAllocations: []*models.V1ClusterResourceAllocation{
					nil,
					{ClusterUID: "c-1", ResourceAllocation: &models.V1WorkspaceResourceAllocation{CPUCores: 1, MemoryMiB: 10}},
					{ClusterUID: "c-2"},
				},
			},
		},
		{Name: "ns-2", Image: &models.V1WorkspaceNamespaceImage{}},
	}
	explicit := explicitEmpty{"namespaces.ns-2.images_blacklist": true}
	prior, diags := modelSet(ctx, workspaceNamespaceAttrTypes, []workspaceNamespaceModel{{
		Name:                       types.StringValue("ns-2"),
		ResourceAllocation:         types.MapNull(types.StringType),
		ClusterResourceAllocations: types.ListNull(types.ObjectType{AttrTypes: workspaceClusterAllocationAttrTypes}),
		ImagesBlacklist:            types.ListValueMust(types.StringType, []attr.Value{}),
	}})
	requireNoResourceDiags(t, diags)

	set, diags := flattenWorkspaceNamespaceModels(ctx, items, prior, explicit)
	requireNoResourceDiags(t, diags)
	namespaces, diags := decodeSet[workspaceNamespaceModel](ctx, set)
	requireNoResourceDiags(t, diags)
	require.Len(t, namespaces, 2)
	byName := map[string]workspaceNamespaceModel{}
	for _, n := range namespaces {
		byName[n.Name.ValueString()] = n
	}
	one := byName["ns-1"]
	alloc := stringMap(ctx, one.ResourceAllocation)
	assert.Equal(t, "2", alloc["cpu_cores"])
	assert.NotContains(t, alloc, "gpu", "the default gpu of 0 is left out")
	assert.NotContains(t, alloc, "gpu_provider", "the default gpu provider is left out")
	assert.Len(t, one.ImagesBlacklist.Elements(), 1)
	allocs, _ := decodeList[workspaceClusterAllocationModel](ctx, one.ClusterResourceAllocations)
	require.Len(t, allocs, 2)
	assert.True(t, allocs[1].ResourceAllocation.IsNull())

	two := byName["ns-2"]
	assert.True(t, two.ResourceAllocation.IsNull())
	assert.NotNil(t, two.ImagesBlacklist.Elements())
	assert.False(t, two.ImagesBlacklist.IsNull(), "an empty list of the configuration is kept")

	// SDK v2 saved an empty list for a configuration that did not set it: that is null.
	set, diags = flattenWorkspaceNamespaceModels(ctx, items, prior, explicitEmpty{})
	requireNoResourceDiags(t, diags)
	namespaces, _ = decodeSet[workspaceNamespaceModel](ctx, set)
	for _, n := range namespaces {
		if n.Name.ValueString() == "ns-2" {
			assert.True(t, n.ImagesBlacklist.IsNull())
		}
	}
}

func TestNormalizeAllocation(t *testing.T) {
	got := normalizeAllocation(map[string]string{"cpu_cores": "1", "gpu": "0", "gpu_provider": "nvidia"}, nil)
	assert.Equal(t, map[string]string{"cpu_cores": "1"}, got)
	got = normalizeAllocation(map[string]string{"cpu_cores": "1", "gpu": "0", "gpu_provider": "nvidia"}, map[string]string{"gpu": "0", "gpu_provider": "nvidia"})
	assert.Equal(t, map[string]string{"cpu_cores": "1", "gpu": "0", "gpu_provider": "nvidia"}, got)
	got = normalizeAllocation(map[string]string{"gpu": "2", "gpu_provider": "other"}, nil)
	assert.Equal(t, map[string]string{"gpu": "2", "gpu_provider": "other"}, got)
}

func TestResolveWorkspaceClusters(t *testing.T) {
	ctx := context.Background()
	set, diags := modelSet(ctx, workspaceClusterAttrTypes, []workspaceClusterModel{
		{UID: types.StringValue("c-known"), ClusterName: types.StringValue("known")},
		{UID: types.StringValue("c-new"), ClusterName: types.StringUnknown()},
	})
	requireNoResourceDiags(t, diags)

	clusters, refs, diags := resolveWorkspaceClusters(ctx, nil, set)
	requireNoResourceDiags(t, diags)
	require.Len(t, clusters, 2)
	require.Len(t, refs, 2)
	names := map[string]string{}
	for _, c := range clusters {
		names[c.UID.ValueString()] = c.ClusterName.ValueString()
	}
	assert.Equal(t, "known", names["c-known"])
	assert.Equal(t, "", names["c-new"], "the name of a cluster that cannot be looked up is empty")
}

func TestSameSets(t *testing.T) {
	ctx := context.Background()
	set := func(v ...string) types.Set {
		s, diags := stringSet(ctx, v)
		requireNoResourceDiags(t, diags)
		return s
	}
	assert.True(t, sameStringSets(ctx, set("a", "b"), set("b", "a")))
	assert.True(t, sameStringSets(ctx, types.SetNull(types.StringType), set()))
	assert.False(t, sameStringSets(ctx, set("a"), set("b")))
	assert.False(t, sameStringSets(ctx, set("a"), set("a", "b")))

	clusters := func(uids ...string) types.Set {
		models := make([]workspaceClusterModel, 0, len(uids))
		for _, u := range uids {
			models = append(models, workspaceClusterModel{UID: types.StringValue(u), ClusterName: types.StringUnknown()})
		}
		s, diags := modelSet(ctx, workspaceClusterAttrTypes, models)
		requireNoResourceDiags(t, diags)
		return s
	}
	assert.True(t, sameClusterUIDs(ctx, clusters("a", "b"), clusters("b", "a")))
	assert.False(t, sameClusterUIDs(ctx, clusters("a"), clusters("b")))
	assert.False(t, sameClusterUIDs(ctx, clusters("a"), clusters("a", "b")))
}

func TestWorkspaceAnnotationsAndToEntity(t *testing.T) {
	ctx := context.Background()
	h := newWorkspaceHarness(t, nil)
	m := decodeWorkspace(t, h, workspaceState(h, "ws", map[string]tftypes.Value{
		"description": strVal("hello"),
		"tags":        setOfStrings("a:b"),
	}))
	assert.Equal(t, map[string]string{"description": "hello"}, workspaceAnnotations(m))
	m.Description = types.StringValue("")
	assert.Empty(t, workspaceAnnotations(m))

	entity, err := toWorkspaceEntity(ctx, m, []*models.V1WorkspaceClusterRef{{ClusterUID: "c-1"}})
	require.NoError(t, err)
	assert.Equal(t, "test-ws", entity.Metadata.Name)
	assert.Equal(t, map[string]string{"a": "b"}, entity.Metadata.Labels)
	assert.Len(t, entity.Spec.ClusterRefs, 1)
	assert.Nil(t, entity.Spec.Policies)
	assert.Len(t, entity.Spec.ClusterNamespaces, 1)

	update, err := toUpdateWorkspaceNamespaces(ctx, m, entity.Spec.ClusterRefs)
	require.NoError(t, err)
	assert.Len(t, update.ClusterNamespaces, 1)
	assert.Equal(t, entity.Spec.ClusterRefs, update.ClusterRefs)
}

func TestFlattenWorkspaceNotFoundAndBackupMissing(t *testing.T) {
	h := newWorkspaceHarness(t, unitTestMockAPIClient)
	// A workspace of which Read returns a backup the mock knows: the policy of the state is refreshed.
	resp := h.read(workspaceState(h, "ws-1", map[string]tftypes.Value{"backup_policy": workspaceBackupBlock(h, nil)}))
	requireNoResourceDiags(t, resp.Diagnostics)
	m := decodeWorkspace(t, h, resp.State.Raw)
	policies, _ := decodeList[workspaceBackupModel](context.Background(), m.BackupPolicy)
	require.Len(t, policies, 1)
	assert.Equal(t, "daily", policies[0].Schedule.ValueString())
}

func TestToWorkspaceResourceAllocation(t *testing.T) {
	got, err := toWorkspaceResourceAllocation(map[string]interface{}{"cpu_cores": "2", "memory_MiB": "512", "gpu": "2", "gpu_provider": "amd"})
	require.NoError(t, err)
	assert.Equal(t, float64(2), got.CPUCores)
	assert.Equal(t, "amd", *got.GpuConfig.Provider)
	assert.Equal(t, int32(2), got.GpuConfig.Limit)

	got, err = toWorkspaceResourceAllocation(map[string]interface{}{"cpu_cores": "2", "memory_MiB": "512", "gpu": "2"})
	require.NoError(t, err)
	assert.Equal(t, "nvidia", *got.GpuConfig.Provider)

	got, err = toWorkspaceResourceAllocation(map[string]interface{}{"cpu_cores": "2", "memory_MiB": "512", "gpu": "0"})
	require.NoError(t, err)
	assert.Nil(t, got.GpuConfig)

	for name, in := range map[string]map[string]interface{}{
		"no cpu":     {"memory_MiB": "1"},
		"nil cpu":    {"cpu_cores": nil, "memory_MiB": "1"},
		"empty cpu":  {"cpu_cores": "", "memory_MiB": "1"},
		"bad cpu":    {"cpu_cores": "x", "memory_MiB": "1"},
		"no memory":  {"cpu_cores": "1"},
		"empty mem":  {"cpu_cores": "1", "memory_MiB": ""},
		"bad memory": {"cpu_cores": "1", "memory_MiB": "x"},
		"bad gpu":    {"cpu_cores": "1", "memory_MiB": "1", "gpu": "x"},
		"huge gpu":   {"cpu_cores": "1", "memory_MiB": "1", "gpu": "99999999999"},
		"cpu nonstr": {"cpu_cores": 1, "memory_MiB": "1"},
		"mem nonstr": {"cpu_cores": "1", "memory_MiB": 1},
	} {
		_, err := toWorkspaceResourceAllocation(in)
		assert.Error(t, err, name)
	}
}

func TestIsRegex(t *testing.T) {
	assert.False(t, IsRegex(""))
	assert.False(t, IsRegex("plain"))
	assert.True(t, IsRegex("/dev-.*/"))
	assert.True(t, IsRegex("~/dev-.*/"))
	assert.False(t, IsRegex("/[/"))
}

func TestUpdateWorkspaceRBACs(t *testing.T) {
	ctx := context.Background()
	r := NewWorkspaceResource().(*workspaceResource)
	c := castV1Client(t, unitTestMockAPIClient)
	h := newWorkspaceHarness(t, nil)

	subjects := objectCollection(h.objType.AttributeTypes["cluster_rbac_binding"].(tftypes.List).ElementType.(tftypes.Object).AttributeTypes["subjects"],
		map[string]tftypes.Value{"type": strVal("User"), "name": strVal("bob")})
	binding := func(bindingType string) map[string]tftypes.Value {
		return map[string]tftypes.Value{
			"type": strVal(bindingType), "namespace": strVal("ns"),
			"role":     mapOfStringsVal(map[string]string{"kind": "Role", "name": "admin"}),
			"subjects": subjects,
		}
	}
	plan := func(types ...string) workspaceModel {
		bindings := make([]map[string]tftypes.Value, 0, len(types))
		for _, tp := range types {
			bindings = append(bindings, binding(tp))
		}
		return decodeWorkspace(t, h, workspaceState(h, "ws-1", map[string]tftypes.Value{
			"cluster_rbac_binding": objectCollection(h.objType.AttributeTypes["cluster_rbac_binding"], bindings...),
		}))
	}
	existing := func(uid string, bindingType string) *models.V1ClusterRbac {
		return &models.V1ClusterRbac{
			Metadata: &models.V1ObjectMeta{UID: uid},
			Spec:     &models.V1ClusterRbacSpec{Bindings: []*models.V1ClusterRbacBinding{{Type: bindingType}}},
		}
	}
	workspace := func(rbacs ...*models.V1ClusterRbac) *models.V1Workspace {
		return &models.V1Workspace{Spec: &models.V1WorkspaceSpec{ClusterRbacs: rbacs}}
	}

	t.Run("creates, updates and deletes", func(t *testing.T) {
		var diags diag.Diagnostics
		ok := r.updateWorkspaceRBACs(ctx, c, "ws-1", plan("RoleBinding", "ClusterRoleBinding"), workspace(existing("rb-1", "RoleBinding"), existing("rb-2", "Other")), &diags)
		assert.True(t, ok, "%v", diags)
	})
	t.Run("an existing binding without a uid", func(t *testing.T) {
		var diags diag.Diagnostics
		bad := &models.V1ClusterRbac{Spec: &models.V1ClusterRbacSpec{Bindings: []*models.V1ClusterRbacBinding{{Type: "RoleBinding"}}}}
		assert.False(t, r.updateWorkspaceRBACs(ctx, c, "ws-1", plan("RoleBinding"), workspace(bad), &diags))
		assert.True(t, diags.HasError())
	})
}
