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

func newApplicationHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewApplicationResource(), meta)
}

// applicationConfigBlock builds the config block with the given attributes and a limits block.
func applicationConfigBlock(h *resourceHarness, attrs map[string]tftypes.Value, withLimits bool) tftypes.Value {
	configType := h.objType.AttributeTypes["config"]
	limitsType := configType.(tftypes.List).ElementType.(tftypes.Object).AttributeTypes["limits"]
	limits := objectCollection(limitsType)
	if withLimits {
		limits = objectCollection(limitsType, map[string]tftypes.Value{"cpu": intVal(2), "memory": intVal(1000), "storage": intVal(100)})
	}
	all := map[string]tftypes.Value{"limits": limits}
	for k, v := range attrs {
		all[k] = v
	}
	return objectCollection(configType, all)
}

func applicationConfig(h *resourceHarness, target map[string]tftypes.Value) map[string]tftypes.Value {
	cfg := map[string]string{}
	_ = cfg
	attrs := map[string]tftypes.Value{"cluster_context": strVal("project")}
	for k, v := range target {
		attrs[k] = v
	}
	return map[string]tftypes.Value{
		"name":                    strVal("test-application"),
		"tags":                    setOfStrings("test:dev"),
		"application_profile_uid": strVal("test-app-profile-id"),
		"config":                  applicationConfigBlock(h, attrs, true),
	}
}

func applicationClusterGroupConfig(h *resourceHarness) map[string]tftypes.Value {
	return applicationConfig(h, map[string]tftypes.Value{"cluster_group_uid": strVal("test-cluster-group-id"), "cluster_name": strVal("test-cluster")})
}

func applicationState(h *resourceHarness, cfg map[string]tftypes.Value) tftypes.Value {
	attrs := map[string]tftypes.Value{}
	for k, v := range cfg {
		attrs[k] = v
	}
	attrs["id"] = strVal("test-app-id")
	return h.value(attrs)
}

func TestApplicationSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewApplicationResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_application", meta.TypeName)

	h := newApplicationHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "config")
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
}

func TestApplicationCreate(t *testing.T) {
	h := newApplicationHarness(t, unitTestMockAPIClient)

	t.Run("new sandbox cluster in a cluster group", func(t *testing.T) {
		resp := h.create(applicationClusterGroupConfig(h))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-application-id", attrString(t, resp.State, "id"))
		assert.Equal(t, "test-application", attrString(t, resp.State, "name"))
	})
	t.Run("existing sandbox cluster", func(t *testing.T) {
		cfg := applicationConfig(h, map[string]tftypes.Value{"cluster_uid": strVal("test-cluster-id")})
		resp := h.create(cfg)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-application-id", attrString(t, resp.State, "id"))
	})
	t.Run("no target", func(t *testing.T) {
		resp := h.create(applicationConfig(h, nil))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "either 'cluster_uid' or 'cluster_group_uid'")
	})
	t.Run("no config block", func(t *testing.T) {
		cfg := applicationClusterGroupConfig(h)
		delete(cfg, "config")
		cfg["config"] = objectCollection(h.objType.AttributeTypes["config"])
		resp := h.create(cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "either 'cluster_uid' or 'cluster_group_uid'")
	})
	t.Run("api error", func(t *testing.T) {
		hn := newApplicationHarness(t, unitTestMockAPINegativeClient)
		assert.True(t, hn.create(applicationClusterGroupConfig(hn)).Diagnostics.HasError())
		assert.True(t, hn.create(applicationConfig(hn, map[string]tftypes.Value{"cluster_uid": strVal("x")})).Diagnostics.HasError())
	})
}

func TestApplicationRead(t *testing.T) {
	h := newApplicationHarness(t, unitTestMockAPIClient)
	state := applicationState(h, applicationClusterGroupConfig(h))

	resp := h.read(state)
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-app-deployment", attrString(t, resp.State, "name"))
	assert.Equal(t, "test-app-profile-id", attrString(t, resp.State, "application_profile_uid"))

	var model applicationModel
	requireNoResourceDiags(t, resp.State.Get(context.Background(), &model))
	config, ok, diags := firstElement[applicationConfigModel](context.Background(), model.Config)
	requireNoResourceDiags(t, diags)
	require.True(t, ok)
	assert.Equal(t, "project", config.ClusterContext.ValueString())
	assert.Equal(t, "test-clsuterref-uid", config.ClusterUID.ValueString())
	assert.Equal(t, "test-cluster-ref", config.ClusterName.ValueString())
	assert.Equal(t, "test-envref-id", config.ClusterGroupUID.ValueString())
	// The limits are not returned by Palette: they stay as they are in the state.
	limits, ok, _ := firstElement[applicationLimitsModel](context.Background(), config.Limits)
	require.True(t, ok)
	assert.Equal(t, int64(1000), limits.Memory.ValueInt64())

	t.Run("tenant context", func(t *testing.T) {
		cfg := applicationConfig(h, map[string]tftypes.Value{"cluster_context": strVal("tenant"), "cluster_group_uid": strVal("g")})
		resp := h.read(applicationState(h, cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		var m applicationModel
		requireNoResourceDiags(t, resp.State.Get(context.Background(), &m))
		c, _, _ := firstElement[applicationConfigModel](context.Background(), m.Config)
		assert.Equal(t, "tenant", c.ClusterContext.ValueString())
	})
	t.Run("no config in the state defaults to project", func(t *testing.T) {
		cfg := applicationClusterGroupConfig(h)
		cfg["config"] = objectCollection(h.objType.AttributeTypes["config"])
		resp := h.read(applicationState(h, cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		var m applicationModel
		requireNoResourceDiags(t, resp.State.Get(context.Background(), &m))
		c, ok, _ := firstElement[applicationConfigModel](context.Background(), m.Config)
		require.True(t, ok)
		assert.Equal(t, "project", c.ClusterContext.ValueString())
	})
	t.Run("an application Palette does not have is removed", func(t *testing.T) {
		hn := newApplicationHarness(t, unitTestMockAPINegativeClient)
		resp := hn.read(applicationState(hn, applicationClusterGroupConfig(hn)))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
}

func TestApplicationUpdate(t *testing.T) {
	h := newApplicationHarness(t, unitTestMockAPIClient)
	cfg := applicationConfig(h, map[string]tftypes.Value{"cluster_uid": strVal("old-cluster-uid")})
	state := applicationState(h, cfg)

	t.Run("no change of the cluster saves the plan", func(t *testing.T) {
		upd := applicationConfig(h, map[string]tftypes.Value{"cluster_uid": strVal("old-cluster-uid")})
		upd["tags"] = setOfStrings("test:prod")
		resp := h.update(upd, state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-app-id", attrString(t, resp.State, "id"))
		assert.Equal(t, []string{"test:prod"}, attrStrings(t, resp.State, "tags"))
	})
	t.Run("a new cluster is not supported", func(t *testing.T) {
		upd := applicationConfig(h, map[string]tftypes.Value{"cluster_uid": strVal("new-cluster-uid")})
		resp := h.update(upd, state)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "cannot be moved")
	})
}

func TestApplicationDelete(t *testing.T) {
	h := newApplicationHarness(t, unitTestMockAPIClient)
	state := applicationState(h, applicationClusterGroupConfig(h))
	requireNoResourceDiags(t, h.delete(state).Diagnostics)

	hn := newApplicationHarness(t, unitTestMockAPINegativeClient)
	assert.True(t, hn.delete(applicationState(hn, applicationClusterGroupConfig(hn))).Diagnostics.HasError())
}

func TestApplicationImport(t *testing.T) {
	h := newApplicationHarness(t, unitTestMockAPIClient)

	t.Run("by uid", func(t *testing.T) {
		resp := h.importState("test-app-id")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-app-id", attrString(t, resp.State, "id"))
		assert.Equal(t, "test-app-deployment", attrString(t, resp.State, "name"))
		assert.Equal(t, "test-app-profile-id", attrString(t, resp.State, "application_profile_uid"))
		var m applicationModel
		requireNoResourceDiags(t, resp.State.Get(context.Background(), &m))
		c, ok, _ := firstElement[applicationConfigModel](context.Background(), m.Config)
		require.True(t, ok)
		assert.Equal(t, "project", c.ClusterContext.ValueString())
		assert.True(t, c.ClusterUID.IsNull())
	})
	t.Run("empty id", func(t *testing.T) {
		assert.True(t, h.importState("").Diagnostics.HasError())
	})
	t.Run("not found", func(t *testing.T) {
		hn := newApplicationHarness(t, unitTestMockAPINegativeClient)
		resp := hn.importState("missing")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found in project or tenant context")
	})
}

func TestGetApplicationByName(t *testing.T) {
	c := getV1ClientWithResourceContext(unitTestMockAPIClient, "project")
	app, err := getApplicationByName(c, "test-app-deployment")
	require.NoError(t, err)
	require.NotNil(t, app)
	assert.Equal(t, "test-app-id", app.Metadata.UID)

	app, err = getApplicationByName(c, "definitely-not-a-real-app-name-xyz")
	require.NoError(t, err)
	assert.Nil(t, app)
}

func TestToAppDeploymentEntities(t *testing.T) {
	ctx := context.Background()
	h := newApplicationHarness(t, nil)
	cfg := applicationClusterGroupConfig(h)
	var plan applicationModel
	requireNoResourceDiags(t, h.tfState(h.value(cfg)).Get(ctx, &plan))
	config, _, _ := firstElement[applicationConfigModel](ctx, plan.Config)
	labels := map[string]string{"env": "test"}

	group, diags := toAppDeploymentClusterGroupEntity(ctx, plan, config, labels)
	requireNoResourceDiags(t, diags)
	assert.Equal(t, "test-application", group.Metadata.Name)
	assert.Equal(t, labels, group.Metadata.Labels)
	assert.Equal(t, "test-cluster-group-id", *group.Spec.Config.TargetSpec.ClusterGroupUID)
	assert.Equal(t, "test-cluster", *group.Spec.Config.TargetSpec.ClusterName)
	assert.Equal(t, int32(2), group.Spec.Config.TargetSpec.ClusterLimits.CPU)
	assert.Equal(t, int32(1000), group.Spec.Config.TargetSpec.ClusterLimits.MemoryMiB)
	assert.Equal(t, int32(100), group.Spec.Config.TargetSpec.ClusterLimits.StorageGiB)
	assert.Equal(t, "test-app-profile-id", *group.Spec.Profile.AppProfileUID)

	config.ClusterUID = types.StringValue("test-cluster-id")
	virtual := toAppDeploymentVirtualClusterEntity(plan, config, labels)
	assert.Equal(t, "test-cluster-id", *virtual.Spec.Config.TargetSpec.ClusterUID)
	assert.Equal(t, "test-app-profile-id", *virtual.Spec.Profile.AppProfileUID)

	// Without limits the request carries empty limits.
	empty, _ := listOf(ctx, applicationLimitsAttrTypes, []applicationLimitsModel{})
	limits, _ := toAppDeploymentTargetClusterLimits(ctx, empty)
	assert.Equal(t, &models.V1AppDeploymentTargetClusterLimits{}, limits)
}

func TestFlattenApplicationKeepsPriorWhenAPIIsSilent(t *testing.T) {
	ctx := context.Background()
	prior, _ := listOf(ctx, applicationConfigAttrTypes, []applicationConfigModel{{
		ClusterUID:      types.StringValue("kept"),
		ClusterGroupUID: types.StringNull(),
		ClusterContext:  types.StringValue("project"),
		ClusterName:     types.StringNull(),
		Limits:          types.ListNull(types.ObjectType{AttrTypes: applicationLimitsAttrTypes}),
	}})
	state := applicationModel{Config: prior, Tags: types.SetNull(types.StringType)}
	app := &models.V1AppDeployment{
		Metadata: &models.V1ObjectMeta{Name: "a"},
		Spec:     &models.V1AppDeploymentSpec{Config: &models.V1AppDeploymentConfig{Target: &models.V1AppDeploymentTargetConfig{}}},
	}
	requireNoResourceDiags(t, flattenApplication(ctx, &state, app, "tenant"))
	config, _, _ := firstElement[applicationConfigModel](ctx, state.Config)
	assert.Equal(t, "kept", config.ClusterUID.ValueString())
	assert.Equal(t, "tenant", config.ClusterContext.ValueString())
	assert.False(t, config.Limits.IsNull())
	assert.True(t, state.Tags.IsNull())
}
