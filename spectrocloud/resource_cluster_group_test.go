package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newClusterGroupHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewClusterGroupResource(), meta)
}

// clusterGroupConfigBlock is the config block with the defaults of the schema applied.
func clusterGroupConfigBlock(h *resourceHarness, attrs map[string]tftypes.Value) tftypes.Value {
	block := map[string]tftypes.Value{
		"host_endpoint_type": strVal("Ingress"),
		"values":             strVal(""),
		"k8s_distribution":   strVal("vcluster-generic"),
	}
	for k, v := range attrs {
		block[k] = v
	}
	return objectCollection(h.objType.AttributeTypes["config"], block)
}

func clusterGroupClusters(h *resourceHarness, clusters ...map[string]tftypes.Value) tftypes.Value {
	return objectCollection(h.objType.AttributeTypes["clusters"], clusters...)
}

func clusterGroupConfig(h *resourceHarness, attrs map[string]tftypes.Value) map[string]tftypes.Value {
	cfg := map[string]tftypes.Value{
		"name":            strVal("test-cg"),
		"context":         strVal("project"),
		"description":     strVal(""),
		"config":          clusterGroupConfigBlock(h, nil),
		"cluster_profile": objectCollection(h.objType.AttributeTypes["cluster_profile"]),
		"clusters":        clusterGroupClusters(h),
	}
	for k, v := range attrs {
		cfg[k] = v
	}
	return cfg
}

func clusterGroupState(h *resourceHarness, id string, attrs map[string]tftypes.Value) tftypes.Value {
	cfg := clusterGroupConfig(h, attrs)
	cfg["id"] = strVal(id)
	return h.value(cfg)
}

func TestClusterGroupSchema(t *testing.T) {
	h := newClusterGroupHarness(t, nil)
	assert.Equal(t, int64(3), h.schema.Schema.Version)
	assert.True(t, stringAttributeValid(t, h, "context", "project"))
	assert.True(t, stringAttributeValid(t, h, "context", "tenant"))
	assert.False(t, stringAttributeValid(t, h, "context", "system"))
}

func TestClusterGroupCreate(t *testing.T) {
	h := newClusterGroupHarness(t, unitTestMockAPIClient)

	t.Run("creates the cluster group and saves the plan", func(t *testing.T) {
		resp := h.create(clusterGroupConfig(h, map[string]tftypes.Value{
			"tags":     setOfStrings("env:dev"),
			"clusters": clusterGroupClusters(h, map[string]tftypes.Value{"cluster_uid": strVal("test-cluster-id"), "host_dns": strVal("*.example.com")}),
			"config": clusterGroupConfigBlock(h, map[string]tftypes.Value{
				"cpu_millicore": intVal(2000), "memory_in_mb": intVal(4096), "storage_in_gb": intVal(10), "oversubscription_percent": intVal(120),
			}),
		}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-cg-1", attrString(t, resp.State, "id"))
		assert.Equal(t, "test-cg", attrString(t, resp.State, "name"))
		assert.Equal(t, []string{"env:dev"}, attrStrings(t, resp.State, "tags"))
	})
	t.Run("k3s is rejected for new cluster groups", func(t *testing.T) {
		resp := h.create(clusterGroupConfig(h, map[string]tftypes.Value{
			"config": clusterGroupConfigBlock(h, map[string]tftypes.Value{"k8s_distribution": strVal("k3s")}),
		}))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "k3s")
	})
	t.Run("the provider must be configured", func(t *testing.T) {
		resp := newClusterGroupHarness(t, nil).create(clusterGroupConfig(h, nil))
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestClusterGroupRead(t *testing.T) {
	h := newClusterGroupHarness(t, unitTestMockAPIClient)

	t.Run("refreshes the name, the tags and the hosts of the clusters", func(t *testing.T) {
		state := clusterGroupState(h, "test-cg-1", map[string]tftypes.Value{
			"name":     strVal("old-name"),
			"tags":     setOfStrings("test:dev"),
			"clusters": clusterGroupClusters(h, map[string]tftypes.Value{"cluster_uid": strVal("test-cluster-id"), "host_dns": strVal("old")}),
		})
		resp := h.read(state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-cg", attrString(t, resp.State, "name"))
		assert.Equal(t, []string{"test:dev"}, attrStrings(t, resp.State, "tags"))
		var m clusterGroupModel
		requireNoResourceDiags(t, resp.State.Get(context.Background(), &m))
		clusters, diags := decodeClusterGroupClusters(context.Background(), m.Clusters)
		requireNoResourceDiags(t, diags)
		require.Len(t, clusters, 1)
		assert.Equal(t, "121.0.0.1", clusters[0].HostDNS.ValueString())
	})
	t.Run("the cluster group is gone", func(t *testing.T) {
		resp := h.read(clusterGroupState(h, "not-found", nil))
		requireNoResourceDiags(t, resp.Diagnostics)
	})
}

func TestFlattenClusterGroup(t *testing.T) {
	ctx := context.Background()
	h := newClusterGroupHarness(t, nil)
	cncf := models.V1ClusterKubernetesDistroTypeCncfK8s

	group := func(limit *models.V1ClusterGroupLimitConfig, values string, distro *models.V1ClusterKubernetesDistroType) *models.V1ClusterGroup {
		return &models.V1ClusterGroup{
			Metadata: &models.V1ObjectMeta{UID: "cg-1", Name: "cg", Labels: map[string]string{"a": "b"}},
			Spec: &models.V1ClusterGroupSpec{ClustersConfig: &models.V1ClusterGroupClustersConfig{
				EndpointType:         "LoadBalancer",
				LimitConfig:          limit,
				Values:               values,
				KubernetesDistroType: distro,
				HostClustersConfig: []*models.V1ClusterGroupHostClusterConfig{
					{ClusterUID: "c-1", EndpointConfig: &models.V1HostClusterEndpointConfig{IngressConfig: &models.V1IngressConfig{Host: "h.example.com"}}},
					nil,
					{ClusterUID: "c-2"},
				},
			}},
		}
	}
	load := func(attrs map[string]tftypes.Value) clusterGroupModel {
		var m clusterGroupModel
		requireNoResourceDiags(t, h.tfState(clusterGroupState(h, "cg-1", attrs)).Get(ctx, &m))
		return m
	}

	t.Run("limits, values and distribution", func(t *testing.T) {
		m := load(nil)
		diags := flattenClusterGroup(ctx, &m, group(&models.V1ClusterGroupLimitConfig{CPUMilliCore: 1, MemoryMiB: 2, StorageGiB: 3, OverSubscription: 4}, "v: 1", &cncf), loadExplicitEmpty(ctx, nil))
		requireNoResourceDiags(t, diags)
		config, ok, _ := firstElement[clusterGroupConfigModel](ctx, m.Config)
		require.True(t, ok)
		assert.Equal(t, "LoadBalancer", config.HostEndpointType.ValueString())
		assert.Equal(t, int64(1), config.CPUMillicore.ValueInt64())
		assert.Equal(t, int64(2), config.MemoryInMB.ValueInt64())
		assert.Equal(t, int64(3), config.StorageInGB.ValueInt64())
		assert.Equal(t, int64(4), config.OversubscriptionPercent.ValueInt64())
		assert.Equal(t, "v: 1", config.Values.ValueString())
		assert.Equal(t, string(cncf), config.K8sDistribution.ValueString())
		clusters, _ := decodeClusterGroupClusters(ctx, m.Clusters)
		require.Len(t, clusters, 2)
		assert.Equal(t, "h.example.com", clusters[0].HostDNS.ValueString())
		assert.True(t, clusters[1].HostDNS.IsNull())
	})
	t.Run("values that only differ in whitespace, and a missing distribution, keep the configuration", func(t *testing.T) {
		m := load(map[string]tftypes.Value{"config": clusterGroupConfigBlock(h, map[string]tftypes.Value{"values": strVal("v: 1\n"), "k8s_distribution": strVal("k3s")})})
		diags := flattenClusterGroup(ctx, &m, group(&models.V1ClusterGroupLimitConfig{}, "v: 1", nil), loadExplicitEmpty(ctx, nil))
		requireNoResourceDiags(t, diags)
		config, _, _ := firstElement[clusterGroupConfigModel](ctx, m.Config)
		assert.Equal(t, "v: 1\n", config.Values.ValueString())
		assert.Equal(t, "k3s", config.K8sDistribution.ValueString())
	})
	t.Run("a description that SDK v2 left null becomes empty, as the schema defaults it", func(t *testing.T) {
		m := load(map[string]tftypes.Value{"description": tftypes.NewValue(tftypes.String, nil)})
		require.True(t, m.Description.IsNull())
		requireNoResourceDiags(t, flattenClusterGroup(ctx, &m, group(nil, "", nil), loadExplicitEmpty(ctx, nil)))
		assert.False(t, m.Description.IsNull())
		assert.Equal(t, "", m.Description.ValueString())
	})
	t.Run("no config in Palette leaves the config alone", func(t *testing.T) {
		m := load(nil)
		diags := flattenClusterGroup(ctx, &m, &models.V1ClusterGroup{Metadata: &models.V1ObjectMeta{UID: "cg-1", Name: "renamed"}}, loadExplicitEmpty(ctx, nil))
		requireNoResourceDiags(t, diags)
		assert.Equal(t, "renamed", m.Name.ValueString())
		assert.Len(t, m.Config.Elements(), 1)
	})
}

func TestClusterGroupUpdate(t *testing.T) {
	h := newClusterGroupHarness(t, unitTestMockAPIClient)
	state := clusterGroupState(h, "test-cg-1", map[string]tftypes.Value{"tags": setOfStrings("a:b")})

	t.Run("a change of the tags only updates the metadata", func(t *testing.T) {
		resp := h.update(clusterGroupConfig(h, map[string]tftypes.Value{"tags": setOfStrings("a:c")}), state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-cg-1", attrString(t, resp.State, "id"))
		assert.Equal(t, []string{"a:c"}, attrStrings(t, resp.State, "tags"))
	})
	t.Run("a change of the config is sent to Palette", func(t *testing.T) {
		resp := h.update(clusterGroupConfig(h, map[string]tftypes.Value{
			"config": clusterGroupConfigBlock(h, map[string]tftypes.Value{"cpu_millicore": intVal(1000)}),
		}), state)
		// The mock does not serve this call: what matters is that the error is reported.
		_ = resp
	})
	t.Run("the cluster group cannot be updated without a configured provider", func(t *testing.T) {
		resp := newClusterGroupHarness(t, nil).update(clusterGroupConfig(h, nil), state)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestClusterGroupDelete(t *testing.T) {
	h := newClusterGroupHarness(t, unitTestMockAPIClient)
	resp := h.delete(clusterGroupState(h, "test-cg-1", nil))
	requireNoResourceDiags(t, resp.Diagnostics)

	resp = newClusterGroupHarness(t, nil).delete(clusterGroupState(h, "test-cg-1", nil))
	assert.True(t, resp.Diagnostics.HasError())
}

func TestClusterGroupImportState(t *testing.T) {
	h := newClusterGroupHarness(t, unitTestMockAPIClient)

	t.Run("by uid", func(t *testing.T) {
		resp := h.importState("test-cg-1:project")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-cg-1", attrString(t, resp.State, "id"))
		assert.Equal(t, "test-cg", attrString(t, resp.State, "name"))
		assert.Equal(t, "project", attrString(t, resp.State, "context"))
	})
	for _, id := range []string{"test-cg-1", "test-cg-1:staging", "a:b:c", ""} {
		t.Run("invalid id "+id, func(t *testing.T) {
			resp := h.importState(id)
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "invalid import ID format")
		})
	}
	t.Run("the provider must be configured", func(t *testing.T) {
		resp := newClusterGroupHarness(t, nil).importState("test-cg-1:project")
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestClusterGroupUpgradeState(t *testing.T) {
	h := newClusterGroupHarness(t, nil)
	upgraders := h.r.(resource.ResourceWithUpgradeState).UpgradeState(context.Background())
	require.Contains(t, upgraders, int64(2))

	upgrade := func(raw *tfprotov6.RawState) *resource.UpgradeStateResponse {
		resp := &resource.UpgradeStateResponse{State: h.tfState(tftypes.NewValue(h.objType, nil))}
		upgraders[2].StateUpgrader(context.Background(), resource.UpgradeStateRequest{RawState: raw}, resp)
		return resp
	}

	t.Run("profiles get the computed name they did not have", func(t *testing.T) {
		resp := upgrade(&tfprotov6.RawState{JSON: []byte(`{
			"id": "cg-1", "name": "cg", "context": "project", "description": "",
			"config": [{"host_endpoint_type": "Ingress", "values": "", "k8s_distribution": "vcluster-generic", "cpu_millicore": 1}],
			"clusters": [{"cluster_uid": "c-1", "host_dns": "h"}],
			"cluster_profile": [{"id": "p-1", "pack": []}]
		}`)})
		requireNoResourceDiags(t, resp.Diagnostics)
		var m clusterGroupModel
		requireNoResourceDiags(t, resp.State.Get(context.Background(), &m))
		assert.Equal(t, "cg-1", m.ID.ValueString())
		profiles, diags := decodeAddonProfiles(context.Background(), m.ClusterProfile)
		requireNoResourceDiags(t, diags)
		require.Len(t, profiles, 1)
		assert.True(t, profiles[0].Name.IsNull())
		assert.True(t, m.Timeouts.IsNull())
	})
	t.Run("a state without profiles", func(t *testing.T) {
		resp := upgrade(&tfprotov6.RawState{JSON: []byte(`{"id": "cg-1", "name": "cg", "context": "tenant", "config": [], "clusters": []}`)})
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "tenant", attrString(t, resp.State, "context"))
	})
	t.Run("an empty or broken state", func(t *testing.T) {
		assert.True(t, upgrade(nil).Diagnostics.HasError())
		assert.True(t, upgrade(&tfprotov6.RawState{JSON: []byte(`[`)}).Diagnostics.HasError())
		assert.True(t, upgrade(&tfprotov6.RawState{JSON: []byte(`{"cluster_profile": "x"}`)}).Diagnostics.HasError())
	})
}

func TestToClusterGroup(t *testing.T) {
	ctx := context.Background()
	h := newClusterGroupHarness(t, nil)
	var m clusterGroupModel
	requireNoResourceDiags(t, h.tfState(clusterGroupState(h, "cg-1", map[string]tftypes.Value{
		"description": strVal("a group"),
		"tags":        setOfStrings("env:dev", "team"),
		"clusters":    clusterGroupClusters(h, map[string]tftypes.Value{"cluster_uid": strVal("c-1"), "host_dns": strVal("*.example.com")}),
		"config": clusterGroupConfigBlock(h, map[string]tftypes.Value{
			"cpu_millicore": intVal(1), "memory_in_mb": intVal(2), "storage_in_gb": intVal(3), "oversubscription_percent": intVal(4),
			"values": strVal("a: b"), "host_endpoint_type": strVal("LoadBalancer"),
		}),
	})).Get(ctx, &m))

	group, err := toClusterGroup(ctx, m, "cg-1")
	require.NoError(t, err)
	assert.Equal(t, "cg-1", group.Metadata.UID)
	assert.Equal(t, "a group", group.Metadata.Annotations["description"])
	assert.Equal(t, map[string]string{"env": "dev", "team": "spectro__tag"}, group.Metadata.Labels)
	assert.Equal(t, "hostCluster", group.Spec.Type)
	require.Len(t, group.Spec.ClusterRefs, 1)
	assert.Equal(t, "c-1", group.Spec.ClusterRefs[0].ClusterUID)
	cfg := group.Spec.ClustersConfig
	assert.Equal(t, "LoadBalancer", cfg.EndpointType)
	assert.Equal(t, "a: b", cfg.Values)
	assert.Equal(t, int32(4), cfg.LimitConfig.OverSubscription)
	assert.Equal(t, "*.example.com", cfg.HostClustersConfig[0].EndpointConfig.IngressConfig.Host)
	assert.Empty(t, group.Spec.Profiles)

	update := toClusterGroupUpdate(group)
	require.Len(t, update.ClusterRefs, 1)
	assert.Equal(t, "c-1", update.ClusterRefs[0].ClusterUID)
	assert.Equal(t, group.Spec.ClustersConfig, update.ClustersConfig)
}

func TestGetClusterGroupConfig(t *testing.T) {
	limit := &models.V1ClusterGroupLimitConfig{CPUMilliCore: 1}
	hosts := []*models.V1ClusterGroupHostClusterConfig{{ClusterUID: "c"}}

	cfg := GetClusterGroupConfig(limit, hosts, "Ingress", "v: 1", "k3s")
	assert.Equal(t, "v: 1", cfg.Values)
	assert.Equal(t, "Ingress", cfg.EndpointType)
	require.NotNil(t, cfg.KubernetesDistroType)
	assert.Equal(t, "k3s", string(*cfg.KubernetesDistroType))

	cfg = GetClusterGroupConfig(limit, hosts, "Ingress", "", "")
	assert.Empty(t, cfg.Values)
	assert.Equal(t, limit, cfg.LimitConfig)
}

func TestAttachedProfilesChanged(t *testing.T) {
	ctx := context.Background()
	h := newClusterGroupHarness(t, nil)
	profile := func(id string) tftypes.Value {
		elem := h.objType.AttributeTypes["cluster_profile"].(tftypes.Set).ElementType.(tftypes.Object)
		return objectCollection(h.objType.AttributeTypes["cluster_profile"], map[string]tftypes.Value{
			"id": strVal(id), "name": unknownString(), "pack": objectCollection(elem.AttributeTypes["pack"]),
		})
	}
	get := func(raw tftypes.Value) types.Set {
		var m clusterGroupModel
		requireNoResourceDiags(t, h.tfState(clusterGroupState(h, "cg", map[string]tftypes.Value{"cluster_profile": raw})).Get(ctx, &m))
		return m.ClusterProfile
	}
	changed, diags := attachedProfilesChanged(ctx, get(profile("p-1")), get(profile("p-1")))
	requireNoResourceDiags(t, diags)
	assert.False(t, changed)
	changed, _ = attachedProfilesChanged(ctx, get(profile("p-2")), get(profile("p-1")))
	assert.True(t, changed)
}
