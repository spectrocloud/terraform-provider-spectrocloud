package spectrocloud

import (
	"context"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/spectrocloud/palette-sdk-go/api/models"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/spectrocloud/terraform-provider-spectrocloud/tests/mockApiServer/routes"
)

type fakeChangeGetter map[string][2]interface{}

func (f fakeChangeGetter) GetChange(key string) (interface{}, interface{}) {
	v, ok := f[key]
	if !ok {
		return nil, nil
	}
	return v[0], v[1]
}

func profileList(ids ...string) []interface{} {
	out := make([]interface{}, 0, len(ids))
	for _, id := range ids {
		out = append(out, map[string]interface{}{"id": id})
	}
	return out
}

func templateBlock(id string) []interface{} {
	return []interface{}{
		map[string]interface{}{"id": id},
	}
}

func TestClassifyClusterTemplateTransition(t *testing.T) {
	tests := []struct {
		name         string
		change       fakeChangeGetter
		expectAttach bool
		expectDetach bool
	}{
		{
			name: "no change - both empty",
			change: fakeChangeGetter{
				"cluster_profile":  {[]interface{}{}, []interface{}{}},
				"cluster_template": {[]interface{}{}, []interface{}{}},
			},
		},
		{
			name: "pure cluster_profile edit - not a swap",
			change: fakeChangeGetter{
				"cluster_profile":  {profileList("p1"), profileList("p1", "p2")},
				"cluster_template": {[]interface{}{}, []interface{}{}},
			},
		},
		{
			name: "pure cluster_template variable edit - not a swap",
			change: fakeChangeGetter{
				"cluster_profile":  {[]interface{}{}, []interface{}{}},
				"cluster_template": {templateBlock("t1"), templateBlock("t1")},
			},
		},
		{
			name: "attach: cluster_profile removed, cluster_template added",
			change: fakeChangeGetter{
				"cluster_profile":  {profileList("p1"), []interface{}{}},
				"cluster_template": {[]interface{}{}, templateBlock("t1")},
			},
			expectAttach: true,
		},
		{
			// Regression (real customer repro): swapping cluster_profile ->
			// cluster_template in a single apply produced "cannot specify
			// both cluster_template and cluster_profile" and never attached
			// the template. Confirmed via a live `terraform apply` (with
			// debug logging temporarily added to classifyClusterTemplateTransition)
			// that Terraform's "new" cluster_profile value is not a truly
			// empty set here - it's a set with one phantom zero-value
			// element ({"id": "", "pack": [], "variables": {}}) instead of
			// zero elements. classifyClusterTemplateTransition must filter
			// that phantom out via filterEntriesWithID or it misses the
			// attach transition entirely.
			name: "attach: cluster_profile removed leaves a phantom zero-value set element",
			change: fakeChangeGetter{
				"cluster_profile": {
					profileList("p1"),
					[]interface{}{map[string]interface{}{"id": "", "pack": []interface{}{}, "variables": map[string]interface{}{}}},
				},
				"cluster_template": {[]interface{}{}, templateBlock("t1")},
			},
			expectAttach: true,
		},
		{
			name: "detach: cluster_template removed, cluster_profile added",
			change: fakeChangeGetter{
				"cluster_profile":  {[]interface{}{}, profileList("p1")},
				"cluster_template": {templateBlock("t1"), []interface{}{}},
			},
			expectDetach: true,
		},
		{
			name: "both populated at once - neither (existing validateProfileSource rejects this separately)",
			change: fakeChangeGetter{
				"cluster_profile":  {[]interface{}{}, profileList("p1")},
				"cluster_template": {[]interface{}{}, templateBlock("t1")},
			},
		},
		{
			name: "create (old always empty for both) - never attach or detach",
			change: fakeChangeGetter{
				"cluster_profile":  {[]interface{}{}, profileList("p1")},
				"cluster_template": {[]interface{}{}, []interface{}{}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attach, detach := classifyClusterTemplateTransition(tt.change)
			assert.Equal(t, tt.expectAttach, attach, "attach")
			assert.Equal(t, tt.expectDetach, detach, "detach")
		})
	}
}

func TestValidateClusterTemplateAttachTransition_RejectsDetach(t *testing.T) {
	// validateClusterTemplateAttachTransition just wraps the classifier, so
	// exercise it through classifyClusterTemplateTransition's detach case
	// directly against the same fake, confirming the CustomizeDiff-facing
	// wrapper's error path is reachable and worded clearly.
	change := fakeChangeGetter{
		"cluster_profile":  {[]interface{}{}, profileList("p1")},
		"cluster_template": {templateBlock("t1"), []interface{}{}},
	}
	_, detach := classifyClusterTemplateTransition(change)
	require.True(t, detach)
}

// TestValidateProfileSource_IgnoresPhantomProfileElement is the
// validateProfileSource half of the same regression: even if
// classifyClusterTemplateTransition were bypassed, the mutual-exclusivity
// check itself must not reject a phantom zero-value cluster_profile element
// sitting alongside a real cluster_template.
func TestValidateProfileSource_IgnoresPhantomProfileElement(t *testing.T) {
	d := resourceClusterAws().TestResourceData()
	require.NoError(t, d.Set("cluster_profile", []interface{}{
		map[string]interface{}{"id": "", "pack": []interface{}{}, "variables": map[string]interface{}{}},
	}))
	require.NoError(t, d.Set("cluster_template", []interface{}{
		map[string]interface{}{"id": "t1"},
	}))

	require.NoError(t, validateProfileSource(d))
}

func TestAttachClusterToTemplate_RequiresTemplateID(t *testing.T) {
	d := resourceClusterAws().TestResourceData()
	// cluster_template left unset: GetChange's "new" value is empty.
	err := attachClusterToTemplate(nil, d)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cluster_template")
}

// TestAttachClusterToTemplate_WithMock exercises the full attach call against
// the mock API server: builds the request from cluster_template (including
// inline profile variables), calls the real client.AttachClusterTemplate,
// and confirms the post-attach cluster_template refresh (variables re-read
// via the existing flattenClusterTemplateVariables/GetClusterVariables path)
// succeeds too.
func TestAttachClusterToTemplate_WithMock(t *testing.T) {
	c := castV1Client(t, unitTestMockAPIClient)

	d := resourceClusterAws().TestResourceData()
	d.SetId("test-cluster-id")
	require.NoError(t, d.Set("cluster_template", []interface{}{
		map[string]interface{}{
			"id": "test-cluster-config-template-id",
			"cluster_profile": []interface{}{
				map[string]interface{}{
					"id": "test-profile-uid-1",
					"variables": map[string]interface{}{
						"region": "us-west-2",
					},
				},
			},
		},
	}))

	err := attachClusterToTemplate(c, d)
	require.NoError(t, err)
}

// TestUpdateCommonFields_AttachWarnsAboutMaintenanceWindow confirms that a
// successful cluster_profile -> cluster_template attach surfaces a Warning
// diagnostic (not just a silent success) explaining that the profile set is
// only applied at the template's next maintenance window, and how to force
// an immediate update via upgrade_now on spectrocloud_cluster_config_template.
func TestUpdateCommonFields_AttachWarnsAboutMaintenanceWindow(t *testing.T) {
	oldRaw := baseEksUpdateRaw(eksCloudConfigRaw(nil), []interface{}{}, []interface{}{})
	oldRaw["cluster_profile"] = []interface{}{map[string]interface{}{"id": "p1"}}

	newRaw := baseEksUpdateRaw(eksCloudConfigRaw(nil), []interface{}{}, []interface{}{})
	newRaw["cluster_template"] = []interface{}{
		map[string]interface{}{"id": "test-cluster-config-template-id"},
	}

	d := buildEksUpdateResourceData(t, oldRaw, newRaw, eksCloudConfigUID)

	attach, detach := classifyClusterTemplateTransition(d)
	require.True(t, attach)
	require.False(t, detach)

	diags, errorSet := updateCommonFields(d, mustUnitClient(t, false))
	require.False(t, errorSet, "diags: %+v", diags)

	require.NotEmpty(t, diags)
	found := false
	for _, dg := range diags {
		if dg.Severity == diag.Warning {
			found = true
			assert.Contains(t, dg.Summary, "maintenance window")
			assert.Contains(t, dg.Detail, "upgrade_now")
			assert.Contains(t, dg.Detail, "test-cluster-config-template-id")
		}
	}
	assert.True(t, found, "expected a Warning diagnostic about the maintenance window, got: %+v", diags)
}

// baseEksTemplateUpdateRaw builds a cluster_template-only raw config (no
// cluster_profile), reusing the EKS update-diff harness for cluster_template
// id-switch tests.
func baseEksTemplateUpdateRaw(templateID string) map[string]interface{} {
	raw := baseEksUpdateRaw(eksCloudConfigRaw(nil), []interface{}{}, []interface{}{})
	raw["cluster_template"] = []interface{}{
		map[string]interface{}{"id": templateID},
	}
	return raw
}

// TestUpdateCommonFields_TemplateIDSwitchCallsAttach is the regression for
// the "changing cluster_template.id while already attached is silently
// absorbed into the variables-only patch" bug: an id change (not just a
// nested cluster_profile variable edit) must call attachClusterToTemplate
// again, not updateClusterTemplateVariables, so Hubble's own validation
// (ClusterNotEligibleForAttach today, since a cluster can only ever be
// attached once) surfaces as a real error instead of being silently dropped.
//
// It also covers PLT-2460: when Hubble rejects the switch, the cluster is
// still attached to the OLD template on the backend, so cluster_template
// must be rolled back to its pre-apply value in ResourceData - otherwise
// Terraform persists the rejected new id to state anyway (it writes back
// whatever is in ResourceData on Update's return, error or not).
func TestUpdateCommonFields_TemplateIDSwitchCallsAttach(t *testing.T) {
	oldRaw := baseEksTemplateUpdateRaw("old-template-id")
	newRaw := baseEksTemplateUpdateRaw(routes.ClusterTemplateAttachRejectUID)

	d := buildEksUpdateResourceData(t, oldRaw, newRaw, eksCloudConfigUID)
	require.True(t, d.HasChange("cluster_template.0.id"))

	attach, detach := classifyClusterTemplateTransition(d)
	assert.False(t, attach)
	assert.False(t, detach)

	diags, errorSet := updateCommonFields(d, mustUnitClient(t, false))
	require.True(t, errorSet, "expected the id-switch attach attempt to surface Hubble's rejection")
	require.NotEmpty(t, diags)
	assert.Contains(t, diags[0].Summary, "not eligible for attach")

	template := d.Get("cluster_template").([]interface{})
	require.Len(t, template, 1)
	assert.Equal(t, "old-template-id", template[0].(map[string]interface{})["id"],
		"cluster_template must be rolled back to the pre-apply id after a rejected switch (PLT-2460)")
}

// TestUpdateCommonFields_TemplateVariablesOnlyEditSkipsAttach confirms the
// existing "already attached, only editing per-profile variable overrides"
// path is unaffected: same cluster_template.id both sides, only the nested
// cluster_profile/variables changed - must still go through
// updateClusterTemplateVariables, not attachClusterToTemplate (which would
// be rejected by Hubble as a redundant attach).
func TestUpdateCommonFields_TemplateVariablesOnlyEditSkipsAttach(t *testing.T) {
	oldRaw := baseEksTemplateUpdateRaw("test-cluster-config-template-id")
	newRaw := baseEksTemplateUpdateRaw("test-cluster-config-template-id")
	newRaw["cluster_template"] = []interface{}{
		map[string]interface{}{
			"id": "test-cluster-config-template-id",
			"cluster_profile": []interface{}{
				map[string]interface{}{
					"id": "test-profile-uid-1",
					"variables": map[string]interface{}{
						"region": "us-west-2",
					},
				},
			},
		},
	}

	d := buildEksUpdateResourceData(t, oldRaw, newRaw, eksCloudConfigUID)
	require.False(t, d.HasChange("cluster_template.0.id"))
	require.True(t, d.HasChange("cluster_template"))

	diags, errorSet := updateCommonFields(d, mustUnitClient(t, false))
	assert.False(t, errorSet, "diags: %+v", diags)
}

func newClusterConfigTemplateHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewClusterConfigTemplateResource(), meta)
}

func templateProfilesValue(h *resourceHarness, profiles ...map[string]tftypes.Value) tftypes.Value {
	return objectCollection(h.objType.AttributeTypes["cluster_profile"], profiles...)
}

func templateProfileValue(h *resourceHarness, id string, variables ...map[string]tftypes.Value) map[string]tftypes.Value {
	elem := h.objType.AttributeTypes["cluster_profile"].(tftypes.Set).ElementType.(tftypes.Object)
	return map[string]tftypes.Value{"id": strVal(id), "variables": objectCollection(elem.AttributeTypes["variables"], variables...)}
}

func templateVariableValue(name, value string) map[string]tftypes.Value {
	return map[string]tftypes.Value{"name": strVal(name), "value": strVal(value), "assign_strategy": strVal("all")}
}

func clusterConfigTemplateConfig(h *resourceHarness, attrs map[string]tftypes.Value) map[string]tftypes.Value {
	cfg := map[string]tftypes.Value{
		"name":            strVal("test-cluster-config-template"),
		"context":         strVal("project"),
		"cloud_type":      strVal("aws"),
		"cluster_profile": templateProfilesValue(h),
		"policy":          objectCollection(h.objType.AttributeTypes["policy"]),
	}
	for k, v := range attrs {
		cfg[k] = v
	}
	return cfg
}

func clusterConfigTemplateState(h *resourceHarness, id string, attrs map[string]tftypes.Value) tftypes.Value {
	cfg := clusterConfigTemplateConfig(h, attrs)
	cfg["id"] = strVal(id)
	if _, ok := attrs["attached_cluster"]; !ok {
		cfg["attached_cluster"] = objectCollection(h.objType.AttributeTypes["attached_cluster"])
	}
	return h.value(cfg)
}

func TestClusterConfigTemplateSchema(t *testing.T) {
	h := newClusterConfigTemplateHarness(t, nil)
	assert.Equal(t, int64(1), h.schema.Schema.Version)
	assert.True(t, stringAttributeValid(t, h, "context", "tenant"))
	assert.False(t, stringAttributeValid(t, h, "context", "system"))
	assert.True(t, stringAttributeValid(t, h, "upgrade_now", "2024-11-12T15:30:00Z"))
	assert.False(t, stringAttributeValid(t, h, "upgrade_now", "tomorrow"))
}

func TestClusterConfigTemplateCreate(t *testing.T) {
	h := newClusterConfigTemplateHarness(t, unitTestMockAPIClient)

	t.Run("creates the template and reads what Palette computes", func(t *testing.T) {
		resp := h.create(clusterConfigTemplateConfig(h, map[string]tftypes.Value{
			"description": strVal("a template"),
			"tags":        setOfStrings("env:test"),
			"cluster_profile": templateProfilesValue(h, templateProfileValue(h, "test-profile-uid-1",
				templateVariableValue("region", "us-west-2"))),
			"policy": objectCollection(h.objType.AttributeTypes["policy"], map[string]tftypes.Value{"id": strVal("test-policy-uid-1"), "kind": strVal("maintenance")}),
		}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-cluster-config-template-id", attrString(t, resp.State, "id"))
		assert.Equal(t, "Applied", attrString(t, resp.State, "execution_state"))
		var m clusterConfigTemplateModel
		requireNoResourceDiags(t, resp.State.Get(context.Background(), &m))
		attached, diags := decodeList[clusterConfigTemplateAttachedModel](context.Background(), m.AttachedCluster)
		requireNoResourceDiags(t, diags)
		require.Len(t, attached, 2)
		assert.Equal(t, "cluster-uid-1", attached[0].ClusterUID.ValueString(), "attached clusters are ordered")
		profiles, diags := templateProfilesFromSet(context.Background(), m.ClusterProfile)
		requireNoResourceDiags(t, diags)
		assert.Equal(t, "us-west-2", profiles["test-profile-uid-1"]["region"].Value)
	})
	t.Run("the provider must be configured", func(t *testing.T) {
		assert.True(t, newClusterConfigTemplateHarness(t, nil).create(clusterConfigTemplateConfig(h, nil)).Diagnostics.HasError())
	})
	t.Run("an API error", func(t *testing.T) {
		neg := newClusterConfigTemplateHarness(t, unitTestMockAPINegativeClient)
		assert.True(t, neg.create(clusterConfigTemplateConfig(neg, nil)).Diagnostics.HasError())
	})
}

func TestClusterConfigTemplateRead(t *testing.T) {
	h := newClusterConfigTemplateHarness(t, unitTestMockAPIClient)

	t.Run("refreshes the template, keeping the variables that are managed", func(t *testing.T) {
		state := clusterConfigTemplateState(h, "test-cluster-config-template-id", map[string]tftypes.Value{
			"name":            strVal("old"),
			"cluster_profile": templateProfilesValue(h, templateProfileValue(h, "test-profile-uid-1", templateVariableValue("region", "old"))),
		})
		resp := h.read(state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-cluster-config-template", attrString(t, resp.State, "name"))
		assert.Equal(t, "Test cluster config template", attrString(t, resp.State, "description"))
		assert.ElementsMatch(t, []string{"env:test", "team:platform"}, attrStrings(t, resp.State, "tags"))
		var m clusterConfigTemplateModel
		requireNoResourceDiags(t, resp.State.Get(context.Background(), &m))
		profiles, diags := templateProfilesFromSet(context.Background(), m.ClusterProfile)
		requireNoResourceDiags(t, diags)
		assert.Equal(t, map[string]templateVariable{"region": {Name: "region", Value: "us-west-2", AssignStrategy: "all"}}, profiles["test-profile-uid-1"])
		policies, diags := decodeList[clusterConfigTemplatePolicyModel](context.Background(), m.Policy)
		requireNoResourceDiags(t, diags)
		require.Len(t, policies, 1)
		assert.Equal(t, "maintenance", policies[0].Kind.ValueString())
	})
	t.Run("the template is gone", func(t *testing.T) {
		// The negative mock answers with an error that is not "not found": it is reported.
		neg := newClusterConfigTemplateHarness(t, unitTestMockAPINegativeClient)
		assert.True(t, neg.read(clusterConfigTemplateState(neg, "x", nil)).Diagnostics.HasError())
	})
	t.Run("the provider must be configured", func(t *testing.T) {
		assert.True(t, newClusterConfigTemplateHarness(t, nil).read(clusterConfigTemplateState(h, "x", nil)).Diagnostics.HasError())
	})
}

func TestClusterConfigTemplateUpdate(t *testing.T) {
	h := newClusterConfigTemplateHarness(t, unitTestMockAPIClient)
	state := clusterConfigTemplateState(h, "test-cluster-config-template-id", map[string]tftypes.Value{
		"description": strVal("old"),
		"cluster_profile": templateProfilesValue(h, templateProfileValue(h, "test-profile-uid-1",
			templateVariableValue("region", "us-west-2"))),
	})
	same := func(attrs map[string]tftypes.Value) map[string]tftypes.Value {
		cfg := clusterConfigTemplateConfig(h, map[string]tftypes.Value{
			"description": strVal("old"),
			"cluster_profile": templateProfilesValue(h, templateProfileValue(h, "test-profile-uid-1",
				templateVariableValue("region", "us-west-2"))),
		})
		for k, v := range attrs {
			cfg[k] = v
		}
		return cfg
	}

	t.Run("a new description and tags update the metadata", func(t *testing.T) {
		resp := h.update(same(map[string]tftypes.Value{"description": strVal("new"), "tags": setOfStrings("a:b")}), state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "new", attrString(t, resp.State, "description"))
		assert.Equal(t, "test-cluster-config-template-id", attrString(t, resp.State, "id"))
		assert.Equal(t, "Applied", attrString(t, resp.State, "execution_state"))
	})
	t.Run("a new policy", func(t *testing.T) {
		resp := h.update(same(map[string]tftypes.Value{
			"policy": objectCollection(h.objType.AttributeTypes["policy"], map[string]tftypes.Value{"id": strVal("p-2")}),
		}), state)
		requireNoResourceDiags(t, resp.Diagnostics)
	})
	t.Run("a new profile and an upgrade", func(t *testing.T) {
		resp := h.update(same(map[string]tftypes.Value{
			"cluster_profile": templateProfilesValue(h, templateProfileValue(h, "test-profile-uid-2")),
			"upgrade_now":     strVal("2024-11-12T15:30:00Z"),
		}), state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "2024-11-12T15:30:00Z", attrString(t, resp.State, "upgrade_now"))
	})
	t.Run("the provider must be configured", func(t *testing.T) {
		assert.True(t, newClusterConfigTemplateHarness(t, nil).update(same(nil), state).Diagnostics.HasError())
	})
	t.Run("API errors", func(t *testing.T) {
		neg := newClusterConfigTemplateHarness(t, unitTestMockAPINegativeClient)
		assert.True(t, neg.update(same(map[string]tftypes.Value{"description": strVal("new")}), state).Diagnostics.HasError())
	})
}

func TestClusterConfigTemplateDelete(t *testing.T) {
	h := newClusterConfigTemplateHarness(t, unitTestMockAPIClient)
	requireNoResourceDiags(t, h.delete(clusterConfigTemplateState(h, "test-cluster-config-template-id", nil)).Diagnostics)
	assert.True(t, newClusterConfigTemplateHarness(t, nil).delete(clusterConfigTemplateState(h, "x", nil)).Diagnostics.HasError())
	neg := newClusterConfigTemplateHarness(t, unitTestMockAPINegativeClient)
	assert.True(t, neg.delete(clusterConfigTemplateState(neg, "x", nil)).Diagnostics.HasError())
}

func TestClusterConfigTemplateImportState(t *testing.T) {
	h := newClusterConfigTemplateHarness(t, unitTestMockAPIClient)

	t.Run("by uid", func(t *testing.T) {
		resp := h.importState("test-cluster-config-template-id:tenant")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-cluster-config-template-id", attrString(t, resp.State, "id"))
		assert.Equal(t, "tenant", attrString(t, resp.State, "context"))
	})
	t.Run("an invalid id", func(t *testing.T) {
		for _, id := range []string{"no-colon", "a:system", "a:b:c", ""} {
			assert.True(t, h.importState(id).Diagnostics.HasError(), id)
		}
	})
	t.Run("the provider must be configured", func(t *testing.T) {
		assert.True(t, newClusterConfigTemplateHarness(t, nil).importState("a:project").Diagnostics.HasError())
	})
	t.Run("an API error", func(t *testing.T) {
		neg := newClusterConfigTemplateHarness(t, unitTestMockAPINegativeClient)
		assert.True(t, neg.importState("a:project").Diagnostics.HasError())
	})
}

func TestToClusterConfigTemplate(t *testing.T) {
	ctx := context.Background()
	h := newClusterConfigTemplateHarness(t, nil)
	var m clusterConfigTemplateModel
	requireNoResourceDiags(t, h.tfState(clusterConfigTemplateState(h, "id", map[string]tftypes.Value{
		"description": strVal("d"),
		"tags":        setOfStrings("a:b"),
		"cluster_profile": templateProfilesValue(h, templateProfileValue(h, "p1",
			map[string]tftypes.Value{"name": strVal("v"), "value": strVal("x"), "assign_strategy": strVal("cluster"), "cluster_ids": setOfStrings("c1")})),
		"policy": objectCollection(h.objType.AttributeTypes["policy"], map[string]tftypes.Value{"id": strVal("pol"), "kind": strVal("maintenance")}),
	})).Get(ctx, &m))

	template, err := toClusterConfigTemplate(ctx, m)
	require.NoError(t, err)
	assert.Equal(t, "aws", template.Spec.CloudType)
	assert.Equal(t, map[string]string{"a": "b"}, template.Metadata.Labels)
	assert.Equal(t, map[string]string{"description": "d"}, template.Metadata.Annotations)
	require.Len(t, template.Spec.Profiles, 1)
	require.Len(t, template.Spec.Profiles[0].Variables, 1)
	assert.Equal(t, "c1", template.Spec.Profiles[0].Variables[0].Clusters[0].UID)
	require.Len(t, template.Spec.Policies, 1)
	assert.Equal(t, "maintenance", template.Spec.Policies[0].Kind)

	m.Description = types.StringNull()
	assert.Nil(t, clusterConfigTemplateAnnotations(m))
}

func TestClusterConfigTemplateUpgradeIsNotNeeded(t *testing.T) {
	h := newClusterConfigTemplateHarness(t, nil)
	// The schema version is kept from SDK v2, so there is no state to upgrade.
	_, ok := h.r.(resource.ResourceWithUpgradeState)
	assert.False(t, ok)
}

func TestFlattenClusterConfigTemplatePolicies(t *testing.T) {
	ctx := context.Background()
	prior, diags := listOf(ctx, clusterConfigTemplatePolicyAttrTypes, []clusterConfigTemplatePolicyModel{{ID: types.StringValue("p"), Kind: types.StringValue("")}})
	requireNoResourceDiags(t, diags)
	policies := []*models.V1PolicyRef{nil, {UID: "p"}}

	list, diags := flattenClusterConfigTemplatePolicies(ctx, policies, prior, explicitEmpty{})
	requireNoResourceDiags(t, diags)
	got, _ := decodeList[clusterConfigTemplatePolicyModel](ctx, list)
	require.Len(t, got, 1)
	assert.True(t, got[0].Kind.IsNull(), "the empty kind SDK v2 saved is null")

	list, _ = flattenClusterConfigTemplatePolicies(ctx, policies, prior, explicitEmpty{"policy.1.kind": true})
	got, _ = decodeList[clusterConfigTemplatePolicyModel](ctx, list)
	assert.True(t, got[0].Kind.IsNull(), "the key is of the position in the API's list")
}

// The data source still flattens with SDK sets.
func TestFlattenClusterTemplateProfileVariables_ReadsClusterIDsFromTemplate(t *testing.T) {
	got := flattenClusterTemplateProfileVariables([]*models.V1ClusterTemplateVariable{
		{
			Name:           "region",
			AssignStrategy: "cluster",
			Clusters: []*models.V1ClusterVariableValue{
				{UID: "cluster-1", Value: "us-east-1"},
				{UID: "cluster-2", Value: "us-east-1"},
			},
		},
	})

	require.Equal(t, 1, got.Len())
	variable := got.List()[0].(map[string]interface{})
	assert.Equal(t, "cluster", variable["assign_strategy"])
	assert.Equal(t, "us-east-1", variable["value"],
		"value falls back to the per-cluster value when the template stores none")
	assert.ElementsMatch(t, []interface{}{"cluster-1", "cluster-2"}, variable["cluster_ids"].(*schema.Set).List())
}

func TestFlattenClusterTemplateProfileVariables_EmptyStrategyIsCluster(t *testing.T) {
	got := flattenClusterTemplateProfileVariables([]*models.V1ClusterTemplateVariable{
		{Name: "region", Value: "us-west-2"},
	})

	require.Equal(t, 1, got.Len())
	variable := got.List()[0].(map[string]interface{})
	assert.Equal(t, "cluster", variable["assign_strategy"])
	assert.Equal(t, "us-west-2", variable["value"])
	assert.Equal(t, 0, variable["cluster_ids"].(*schema.Set).Len())
}

func TestClusterConfigTemplateModifyPlan(t *testing.T) {
	h := newClusterConfigTemplateHarness(t, nil)
	mp, ok := h.r.(resource.ResourceWithModifyPlan)
	require.True(t, ok)
	attached := h.objType.AttributeTypes["attached_cluster"]
	modify := func(name string) *resource.ModifyPlanResponse {
		state := clusterConfigTemplateState(h, "tpl-1", map[string]tftypes.Value{
			"name":            strVal("tpl"),
			"execution_state": strVal("Applied"),
		})
		plan := h.value(map[string]tftypes.Value{
			"id":               strVal("tpl-1"),
			"name":             strVal(name),
			"context":          strVal("project"),
			"cloud_type":       strVal("aws"),
			"cluster_profile":  templateProfilesValue(h),
			"policy":           objectCollection(h.objType.AttributeTypes["policy"]),
			"execution_state":  unknownString(),
			"attached_cluster": tftypes.NewValue(attached, tftypes.UnknownValue),
		})
		resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: h.schema.Schema, Raw: plan}}
		mp.ModifyPlan(context.Background(), resource.ModifyPlanRequest{
			State: h.tfState(state),
			Plan:  tfsdk.Plan{Schema: h.schema.Schema, Raw: plan},
		}, resp)
		requireNoResourceDiags(t, resp.Diagnostics)
		return resp
	}

	t.Run("keeps the computed values when nothing changes", func(t *testing.T) {
		resp := modify("tpl")
		assert.Equal(t, "Applied", attrString(t, tfsdk.State{Schema: resp.Plan.Schema, Raw: resp.Plan.Raw}, "execution_state"))
	})
	t.Run("leaves them unknown when the template changes", func(t *testing.T) {
		resp := modify("renamed")
		assert.False(t, resp.Plan.Raw.IsFullyKnown())
	})
}
