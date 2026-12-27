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

// objectCollection builds a list or set block value from objects whose attributes that are not
// given are null.
func objectCollection(typ tftypes.Type, elems ...map[string]tftypes.Value) tftypes.Value {
	var elemType tftypes.Type
	switch t := typ.(type) {
	case tftypes.List:
		elemType = t.ElementType
	case tftypes.Set:
		elemType = t.ElementType
	default:
		panic("not a collection")
	}
	values := make([]tftypes.Value, 0, len(elems))
	for _, attrs := range elems {
		all := map[string]tftypes.Value{}
		for name, at := range elemType.(tftypes.Object).AttributeTypes {
			all[name] = tftypes.NewValue(at, nil)
		}
		for name, v := range attrs {
			all[name] = v
		}
		values = append(values, tftypes.NewValue(elemType, all))
	}
	return tftypes.NewValue(typ, values)
}

func newClusterConfigPolicyHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewClusterConfigPolicyResource(), meta)
}

func clusterConfigPolicyConfig(h *resourceHarness) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"name":        strVal("test-cluster-config-policy"),
		"context":     strVal("project"),
		"policy_type": strVal("maintenance"),
		"tags":        setOfStrings("env:production", "team:devops"),
		"schedules": objectCollection(h.objType.AttributeTypes["schedules"], map[string]tftypes.Value{
			"name":         strVal("weekly-maintenance"),
			"start_cron":   strVal("0 2 * * SUN"),
			"duration_hrs": intVal(4),
		}),
	}
}

func clusterConfigPolicyState(h *resourceHarness) tftypes.Value {
	cfg := clusterConfigPolicyConfig(h)
	cfg["id"] = strVal("test-cluster-config-policy-id")
	return h.value(cfg)
}

func TestClusterConfigPolicySchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewClusterConfigPolicyResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_cluster_config_policy", meta.TypeName)

	h := newClusterConfigPolicyHarness(t, nil)
	assert.Equal(t, int64(1), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "schedules")
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
	for value, ok := range map[string]bool{"project": true, "tenant": true, "system": false} {
		assert.Equal(t, ok, stringAttributeValid(t, h, "context", value), value)
	}
}

func TestClusterConfigPolicyCRUD(t *testing.T) {
	h := newClusterConfigPolicyHarness(t, unitTestMockAPIClient)

	created := h.create(clusterConfigPolicyConfig(h))
	requireNoResourceDiags(t, created.Diagnostics)
	assert.Equal(t, "test-cluster-config-policy-id", attrString(t, created.State, "id"))
	assert.Equal(t, "project", attrString(t, created.State, "context"))

	state := clusterConfigPolicyState(h)

	read := h.read(state)
	requireNoResourceDiags(t, read.Diagnostics)
	assert.Equal(t, "test-cluster-config-policy", attrString(t, read.State, "name"))
	assert.Equal(t, "maintenance", attrString(t, read.State, "policy_type"))
	assert.ElementsMatch(t, []string{"env:production", "team:devops"}, attrStrings(t, read.State, "tags"))
	var model clusterConfigPolicyModel
	requireNoResourceDiags(t, read.State.Get(context.Background(), &model))
	assert.Len(t, model.Schedules.Elements(), 1)

	updateCfg := clusterConfigPolicyConfig(h)
	updateCfg["id"] = strVal("test-cluster-config-policy-id")
	updated := h.update(updateCfg, state)
	requireNoResourceDiags(t, updated.Diagnostics)
	assert.Equal(t, "test-cluster-config-policy-id", attrString(t, updated.State, "id"))

	deleted := h.delete(state)
	requireNoResourceDiags(t, deleted.Diagnostics)
}

func TestClusterConfigPolicyReadError(t *testing.T) {
	// An error other than not found is reported, not turned into a removal.
	h := newClusterConfigPolicyHarness(t, unitTestMockAPINegativeClient)
	assert.True(t, h.read(clusterConfigPolicyState(h)).Diagnostics.HasError())
}

func TestClusterConfigPolicyNegative(t *testing.T) {
	h := newClusterConfigPolicyHarness(t, unitTestMockAPINegativeClient)
	assert.True(t, h.create(clusterConfigPolicyConfig(h)).Diagnostics.HasError())
	cfg := clusterConfigPolicyConfig(h)
	cfg["id"] = strVal("test-cluster-config-policy-id")
	state := clusterConfigPolicyState(h)
	assert.True(t, h.update(cfg, state).Diagnostics.HasError())
	assert.True(t, h.delete(state).Diagnostics.HasError())
}

func TestClusterConfigPolicyImport(t *testing.T) {
	h := newClusterConfigPolicyHarness(t, unitTestMockAPIClient)

	t.Run("by uid", func(t *testing.T) {
		resp := h.importState("test-cluster-config-policy-id:project")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-cluster-config-policy-id", attrString(t, resp.State, "id"))
		assert.Equal(t, "project", attrString(t, resp.State, "context"))
	})
	t.Run("by tenant uid", func(t *testing.T) {
		resp := h.importState("test-cluster-config-policy-id:tenant")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "tenant", attrString(t, resp.State, "context"))
	})
	t.Run("invalid id", func(t *testing.T) {
		assert.True(t, h.importState("no-colon").Diagnostics.HasError())
		assert.True(t, h.importState("uid:other").Diagnostics.HasError())
	})
}

func TestExpandAndFlattenClusterConfigPolicySchedules(t *testing.T) {
	ctx := context.Background()
	h := newClusterConfigPolicyHarness(t, nil)

	var m clusterConfigPolicyModel
	cfg := clusterConfigPolicyConfig(h)
	cfg["schedules"] = objectCollection(h.objType.AttributeTypes["schedules"],
		map[string]tftypes.Value{"name": strVal("daily-maintenance"), "start_cron": strVal("0 2 * * *"), "duration_hrs": intVal(2)},
		map[string]tftypes.Value{"name": strVal("weekly-maintenance"), "start_cron": strVal("0 3 * * SUN"), "duration_hrs": intVal(6)},
	)
	requireNoResourceDiags(t, h.tfState(h.value(cfg)).Get(ctx, &m))

	result, diags := expandClusterConfigPolicySchedules(ctx, m.Schedules)
	requireNoResourceDiags(t, diags)
	require.Len(t, result, 2)
	byName := map[string]*models.V1Schedule{}
	for _, s := range result {
		byName[*s.Name] = s
	}
	assert.Equal(t, "0 2 * * *", *byName["daily-maintenance"].StartCron)
	assert.Equal(t, int64(2), *byName["daily-maintenance"].DurationHrs)
	assert.Equal(t, int64(6), *byName["weekly-maintenance"].DurationHrs)

	// No schedules is nothing to send.
	empty, _ := expandClusterConfigPolicySchedules(ctx, types.SetNull(types.ObjectType{AttrTypes: clusterConfigPolicyScheduleAttrTypes}))
	assert.Nil(t, empty)

	flat, diags := flattenClusterConfigPolicySchedules(ctx, append(result, nil, &models.V1Schedule{}))
	requireNoResourceDiags(t, diags)
	assert.Len(t, flat.Elements(), 3)
}
