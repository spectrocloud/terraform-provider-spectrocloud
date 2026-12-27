package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newFilterHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewFilterResource(), meta)
}

func tfObjectOf(attrTypes map[string]tftypes.Type, values map[string]tftypes.Value) tftypes.Value {
	return tftypes.NewValue(tftypes.Object{AttributeTypes: attrTypes}, values)
}

func filterConfig(h *resourceHarness, name, conjunction string, items ...tftypes.Value) map[string]tftypes.Value {
	itemType := h.objType.AttributeTypes["spec"].(tftypes.List).ElementType.(tftypes.Object).
		AttributeTypes["filter_group"].(tftypes.List).ElementType.(tftypes.Object).
		AttributeTypes["filters"].(tftypes.Set).ElementType
	groupType := h.objType.AttributeTypes["spec"].(tftypes.List).ElementType.(tftypes.Object).AttributeTypes["filter_group"].(tftypes.List).ElementType
	specType := h.objType.AttributeTypes["spec"].(tftypes.List).ElementType
	metaType := h.objType.AttributeTypes["metadata"].(tftypes.List).ElementType

	group := tfObjectOf(groupType.(tftypes.Object).AttributeTypes, map[string]tftypes.Value{
		"conjunction": strVal(conjunction),
		"filters":     tftypes.NewValue(tftypes.Set{ElementType: itemType}, items),
	})
	spec := tfObjectOf(specType.(tftypes.Object).AttributeTypes, map[string]tftypes.Value{
		"filter_group": tftypes.NewValue(tftypes.List{ElementType: groupType}, []tftypes.Value{group}),
	})
	meta := tfObjectOf(metaType.(tftypes.Object).AttributeTypes, map[string]tftypes.Value{"name": strVal(name)})
	return map[string]tftypes.Value{
		"metadata": tftypes.NewValue(tftypes.List{ElementType: metaType}, []tftypes.Value{meta}),
		"spec":     tftypes.NewValue(tftypes.List{ElementType: specType}, []tftypes.Value{spec}),
	}
}

func filterItem(h *resourceHarness, key string, negation bool, operator string, values ...string) tftypes.Value {
	itemType := h.objType.AttributeTypes["spec"].(tftypes.List).ElementType.(tftypes.Object).
		AttributeTypes["filter_group"].(tftypes.List).ElementType.(tftypes.Object).
		AttributeTypes["filters"].(tftypes.Set).ElementType.(tftypes.Object)
	return tfObjectOf(itemType.AttributeTypes, map[string]tftypes.Value{
		"key":      strVal(key),
		"negation": boolVal(negation),
		"operator": strVal(operator),
		"values":   stringsValue(tftypes.String, false, values...),
	})
}

func TestFilterSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewFilterResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_filter", meta.TypeName)

	h := newFilterHarness(t, nil)
	assert.Equal(t, int64(3), h.schema.Schema.Version)
	for _, name := range []string{"metadata", "spec", "timeouts"} {
		assert.Contains(t, h.schema.Schema.Blocks, name)
	}
	upgraders := NewFilterResource().(resource.ResourceWithUpgradeState).UpgradeState(context.Background())
	assert.Contains(t, upgraders, int64(2))
}

func TestFilterEntityFromModel(t *testing.T) {
	h := newFilterHarness(t, nil)
	ctx := context.Background()
	state := h.tfState(h.value(filterConfig(h, "my-filter", "and",
		filterItem(h, "name", true, "eq", "a", "b"),
		filterItem(h, "env", false, "eq", "prod"))))
	var m filterModel
	requireNoResourceDiags(t, state.Get(ctx, &m))

	got, diags := filterEntityFromModel(ctx, m)
	requireNoResourceDiags(t, diags)
	assert.Equal(t, "my-filter", got.Metadata.Name)
	require.NotNil(t, got.Spec.FilterGroup)
	assert.Equal(t, models.V1SearchFilterConjunctionOperator("and"), *got.Spec.FilterGroup.Conjunction)
	require.Len(t, got.Spec.FilterGroup.Filters, 2)
	byKey := map[string]*models.V1TagFilterItem{}
	for _, f := range got.Spec.FilterGroup.Filters {
		byKey[f.Key] = f
	}
	assert.True(t, byKey["name"].Negation)
	assert.Equal(t, []string{"a", "b"}, byKey["name"].Values)
	assert.Equal(t, models.V1SearchFilterKeyValueOperator("eq"), byKey["env"].Operator)
}

func TestFlattenFilterModel(t *testing.T) {
	ctx := context.Background()
	and := models.V1SearchFilterConjunctionOperator("and")
	t.Run("full", func(t *testing.T) {
		var m filterModel
		requireNoResourceDiags(t, flattenFilterModel(ctx, &m, &models.V1TagFilterSummary{
			Metadata: &models.V1ObjectMeta{Name: "f"},
			Spec: &models.V1TagFilterSpec{FilterGroup: &models.V1TagFilterGroup{
				Conjunction: &and,
				Filters:     []*models.V1TagFilterItem{{Key: "k", Operator: "eq"}, {Key: "k2", Negation: true, Operator: "eq", Values: []string{"v"}}},
			}},
		}))
		md, ok, _ := firstElement[filterMetadataModel](ctx, m.Metadata)
		require.True(t, ok)
		assert.Equal(t, "f", md.Name.ValueString())
		spec, _, _ := firstElement[filterSpecModel](ctx, m.Spec)
		group, ok, _ := firstElement[filterGroupModel](ctx, spec.FilterGroup)
		require.True(t, ok)
		assert.Equal(t, "and", group.Conjunction.ValueString())
		assert.Len(t, group.Filters.Elements(), 2)
	})
	t.Run("empty summary gives empty blocks", func(t *testing.T) {
		var m filterModel
		requireNoResourceDiags(t, flattenFilterModel(ctx, &m, &models.V1TagFilterSummary{}))
		assert.False(t, m.Metadata.IsNull())
		assert.Empty(t, m.Metadata.Elements())
		assert.Empty(t, m.Spec.Elements())
	})
	t.Run("spec without group", func(t *testing.T) {
		var m filterModel
		requireNoResourceDiags(t, flattenFilterModel(ctx, &m, &models.V1TagFilterSummary{Spec: &models.V1TagFilterSpec{}}))
		spec, ok, _ := firstElement[filterSpecModel](ctx, m.Spec)
		require.True(t, ok)
		assert.Empty(t, spec.FilterGroup.Elements())
	})
}

func TestFilterCreateReadUpdateDelete(t *testing.T) {
	h := newFilterHarness(t, unitTestMockAPIClient)
	cfg := filterConfig(h, "test-filter-name", "and", filterItem(h, "test-key", false, "eq", "test-value"))

	created := h.create(cfg)
	requireNoResourceDiags(t, created.Diagnostics)
	assert.Equal(t, "test-filter-id", attrString(t, created.State, "id"))

	state := h.value(func() map[string]tftypes.Value {
		c := filterConfig(h, "old", "or")
		c["id"] = strVal("test-filter-id")
		return c
	}())
	read := h.read(state)
	requireNoResourceDiags(t, read.Diagnostics)
	var m filterModel
	requireNoResourceDiags(t, read.State.Get(context.Background(), &m))
	md, _, _ := firstElement[filterMetadataModel](context.Background(), m.Metadata)
	assert.Equal(t, "test-filter-2", md.Name.ValueString(), "refreshed from Palette")

	updated := h.update(cfg, state)
	requireNoResourceDiags(t, updated.Diagnostics)
	assert.Equal(t, "test-filter-id", attrString(t, updated.State, "id"))

	requireNoResourceDiags(t, h.delete(state).Diagnostics)

	t.Run("API errors", func(t *testing.T) {
		hn := newFilterHarness(t, unitTestMockAPINegativeClient)
		require.True(t, hn.create(cfg).Diagnostics.HasError())
		require.True(t, hn.read(state).Diagnostics.HasError())
		failed := hn.update(cfg, state)
		require.True(t, failed.Diagnostics.HasError())
		require.True(t, hn.delete(state).Diagnostics.HasError())
	})
}

func TestFilterImport(t *testing.T) {
	h := newFilterHarness(t, unitTestMockAPIClient)
	t.Run("empty ID", func(t *testing.T) {
		resp := h.importState("")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "required")
	})
	t.Run("UID", func(t *testing.T) {
		resp := h.importState("filter-123")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "filter-123", attrString(t, resp.State, "id"))
	})
	t.Run("API error", func(t *testing.T) {
		hn := newFilterHarness(t, unitTestMockAPINegativeClient)
		require.True(t, hn.importState("filter-123").Diagnostics.HasError())
	})
}

func TestFilterUpgradeStateFromV2(t *testing.T) {
	// Version 2 stored `filters` as a list; it is a JSON array like the set of version 3.
	raw := `{
	  "id": "uid-1",
	  "metadata": [{"name": "f"}],
	  "spec": [{"filter_group": [{"conjunction": "and", "filters": [
	    {"key": "a", "negation": false, "operator": "eq", "values": ["x"]},
	    {"key": "b", "negation": true, "operator": "eq", "values": ["y", "z"]}
	  ]}]}],
	  "timeouts": null
	}`
	upgrader := NewFilterResource().(resource.ResourceWithUpgradeState).UpgradeState(context.Background())[2]
	resp := &resource.UpgradeStateResponse{}
	upgrader.StateUpgrader(context.Background(), resource.UpgradeStateRequest{RawState: &tfprotov6.RawState{JSON: []byte(raw)}}, resp)
	requireNoResourceDiags(t, resp.Diagnostics)
	require.NotNil(t, resp.DynamicValue)

	h := newFilterHarness(t, nil)
	value, err := resp.DynamicValue.Unmarshal(h.objType)
	require.NoError(t, err)
	var m filterModel
	requireNoResourceDiags(t, h.tfState(value).Get(context.Background(), &m))
	assert.Equal(t, "uid-1", m.ID.ValueString())
	spec, _, _ := firstElement[filterSpecModel](context.Background(), m.Spec)
	group, ok, _ := firstElement[filterGroupModel](context.Background(), spec.FilterGroup)
	require.True(t, ok)
	assert.Len(t, group.Filters.Elements(), 2)

	t.Run("missing state", func(t *testing.T) {
		bad := &resource.UpgradeStateResponse{}
		upgrader.StateUpgrader(context.Background(), resource.UpgradeStateRequest{}, bad)
		require.True(t, bad.Diagnostics.HasError())
	})
	t.Run("invalid state", func(t *testing.T) {
		bad := &resource.UpgradeStateResponse{}
		upgrader.StateUpgrader(context.Background(), resource.UpgradeStateRequest{RawState: &tfprotov6.RawState{JSON: []byte(`{"metadata": 3}`)}}, bad)
		require.True(t, bad.Diagnostics.HasError())
	})
}
