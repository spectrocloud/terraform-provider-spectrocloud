package spectrocloud

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// addonReadyClusterUID and addonProfileUID are served by tests/mockApiServer/routes/mockCluster.go: a
// cluster whose nodes are ready, with the packs of profile addonProfileUID installed.
const (
	addonReadyClusterUID = "cluster-uid-addon-ready"
	addonProfileUID      = "test-addon-profile-uid"
)

func newAddonDeploymentHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewAddonDeploymentResource(), meta)
}

func addonProfileSet(h *resourceHarness, profiles ...map[string]tftypes.Value) tftypes.Value {
	return objectCollection(h.objType.AttributeTypes["cluster_profile"], profiles...)
}

func addonProfile(h *resourceHarness, id string, attrs map[string]tftypes.Value) map[string]tftypes.Value {
	elem := h.objType.AttributeTypes["cluster_profile"].(tftypes.Set).ElementType.(tftypes.Object)
	p := map[string]tftypes.Value{
		"id":   strVal(id),
		"name": unknownString(),
		"pack": objectCollection(elem.AttributeTypes["pack"]),
	}
	for k, v := range attrs {
		p[k] = v
	}
	return p
}

// cpPackFor is a pack of a cluster profile of the addon deployment, with the defaults of the schema applied.
func cpPackFor(packType tftypes.Type, name string, attrs map[string]tftypes.Value) map[string]tftypes.Value {
	elem := packType.(tftypes.List).ElementType.(tftypes.Object)
	pack := map[string]tftypes.Value{
		"name":     strVal(name),
		"type":     strVal("spectro"),
		"manifest": objectCollection(elem.AttributeTypes["manifest"]),
		"uid":      unknownString(),
	}
	for k, v := range attrs {
		pack[k] = v
	}
	return pack
}

func addonConfig(h *resourceHarness, clusterUID string, profiles ...map[string]tftypes.Value) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"cluster_uid":     strVal(clusterUID),
		"context":         strVal("project"),
		"apply_setting":   strVal("DownloadAndInstall"),
		"cluster_profile": addonProfileSet(h, profiles...),
	}
}

func withAddonDeploymentDisabled(t *testing.T) {
	t.Helper()
	orig := disableAddonDeploymentResource
	t.Cleanup(func() { disableAddonDeploymentResource = orig })
	disableAddonDeploymentResource = true
}

func decodeAddon(t *testing.T, h *resourceHarness, raw tftypes.Value) (addonDeploymentModel, []addonClusterProfileModel) {
	t.Helper()
	var m addonDeploymentModel
	requireNoResourceDiags(t, h.tfState(raw).Get(context.Background(), &m))
	profiles, diags := decodeAddonProfiles(context.Background(), m.ClusterProfile)
	requireNoResourceDiags(t, diags)
	return m, profiles
}

func TestAddonDeploymentSchema(t *testing.T) {
	h := newAddonDeploymentHarness(t, nil)
	assert.Equal(t, int64(3), h.schema.Schema.Version)
	assert.True(t, stringAttributeValid(t, h, "context", "project"))
	assert.True(t, stringAttributeValid(t, h, "context", "tenant"))
	assert.False(t, stringAttributeValid(t, h, "context", "system"))
	assert.True(t, stringAttributeValid(t, h, "apply_setting", "DownloadAndInstall"))
	assert.False(t, stringAttributeValid(t, h, "apply_setting", "Other"))
}

func TestAddonDeploymentCreate(t *testing.T) {
	h := newAddonDeploymentHarness(t, unitTestMockAPIClient)

	t.Run("attaches the profile and saves the id", func(t *testing.T) {
		resp := h.create(addonConfig(h, addonReadyClusterUID, addonProfile(h, addonProfileUID, nil)))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, addonReadyClusterUID+"_cluster-profile-import-1", attrString(t, resp.State, "id"))
		_, profiles := decodeAddon(t, h, resp.State.Raw)
		require.Len(t, profiles, 1)
		assert.Equal(t, addonProfileUID, profiles[0].ID.ValueString())
		// The name is not saved: Palette names the profile, the resource only tracks its id.
		assert.True(t, profiles[0].Name.IsNull())
	})
	t.Run("a cluster that cannot be found", func(t *testing.T) {
		resp := h.create(addonConfig(h, "cluster-uid-not-found", addonProfile(h, addonProfileUID, nil)))
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("exactly one profile is required", func(t *testing.T) {
		resp := h.create(addonConfig(h, addonReadyClusterUID))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "exactly one cluster_profile is required")

		resp = h.create(addonConfig(h, addonReadyClusterUID, addonProfile(h, "cp-1", nil), addonProfile(h, "cp-2", nil)))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "exactly one cluster_profile is allowed")
	})
	t.Run("an invalid context", func(t *testing.T) {
		cfg := addonConfig(h, addonReadyClusterUID, addonProfile(h, addonProfileUID, nil))
		cfg["context"] = strVal("not-a-context")
		resp := h.create(cfg)
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("the feature flag disables the resource", func(t *testing.T) {
		withAddonDeploymentDisabled(t)
		resp := h.create(addonConfig(h, addonReadyClusterUID, addonProfile(h, addonProfileUID, nil)))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), featureFlagDisableAddonDeploymentResource)
	})
	t.Run("the provider is not configured", func(t *testing.T) {
		unconfigured := newAddonDeploymentHarness(t, nil)
		resp := unconfigured.create(addonConfig(unconfigured, addonReadyClusterUID, addonProfile(unconfigured, addonProfileUID, nil)))
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func addonState(h *resourceHarness, id string, cfg map[string]tftypes.Value) tftypes.Value {
	attrs := map[string]tftypes.Value{}
	for k, v := range cfg {
		attrs[k] = v
	}
	attrs["id"] = strVal(id)
	return h.value(attrs)
}

func TestAddonDeploymentRead(t *testing.T) {
	h := newAddonDeploymentHarness(t, unitTestMockAPIClient)
	// The profile that the cluster fixture has attached is test-cluster-profile-1.
	cfg := addonConfig(h, addonReadyClusterUID, addonProfile(h, "old-profile-uid", map[string]tftypes.Value{"name": strVal("test-cluster-profile-1")}))

	t.Run("refreshes the profile attached to the cluster", func(t *testing.T) {
		resp := h.read(addonState(h, addonReadyClusterUID+"_cluster-profile-import-1", cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		_, profiles := decodeAddon(t, h, resp.State.Raw)
		require.Len(t, profiles, 1)
		assert.Equal(t, "cluster-profile-import-1", profiles[0].ID.ValueString())
	})
	t.Run("the resource is removed when the profile is no longer attached", func(t *testing.T) {
		// The profile fixture is not attached to this cluster.
		resp := h.read(addonState(h, "cluster-uid-addon-profile-not-attached_x", addonConfig(h, "cluster-uid-addon-profile-not-attached", addonProfile(h, "p", nil))))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("an id of another cluster removes the resource", func(t *testing.T) {
		resp := h.read(addonState(h, "no-underscore-in-this-id", cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("an id without a profile keeps the state", func(t *testing.T) {
		resp := h.read(addonState(h, addonReadyClusterUID, cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.False(t, resp.State.Raw.IsNull())
	})
	t.Run("a cluster that cannot be read", func(t *testing.T) {
		resp := h.read(addonState(h, "cluster-uid-server-error_p", addonConfig(h, "cluster-uid-server-error", addonProfile(h, "p", nil))))
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("the feature flag disables the resource", func(t *testing.T) {
		withAddonDeploymentDisabled(t)
		resp := h.read(addonState(h, addonReadyClusterUID+"_p", cfg))
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestAddonDeploymentUpdate(t *testing.T) {
	h := newAddonDeploymentHarness(t, unitTestMockAPIClient)
	oldCfg := addonConfig(h, addonReadyClusterUID, addonProfile(h, "old-profile-uid", map[string]tftypes.Value{"name": strVal("old-name")}))
	state := addonState(h, addonReadyClusterUID+"_old-profile-uid", oldCfg)

	t.Run("swaps the profile and saves the new id", func(t *testing.T) {
		resp := h.update(addonConfig(h, addonReadyClusterUID, addonProfile(h, addonProfileUID, nil)), state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, addonReadyClusterUID+"_cluster-profile-import-1", attrString(t, resp.State, "id"))
	})
	t.Run("a changed apply setting is only saved", func(t *testing.T) {
		cfg := addonConfig(h, addonReadyClusterUID, addonProfile(h, "old-profile-uid", map[string]tftypes.Value{"name": strVal("old-name")}))
		cfg["apply_setting"] = strVal("DownloadAndInstallLater")
		resp := h.update(cfg, state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, addonReadyClusterUID+"_old-profile-uid", attrString(t, resp.State, "id"))
		assert.Equal(t, "DownloadAndInstallLater", attrString(t, resp.State, "apply_setting"))
	})
	t.Run("exactly one profile is required", func(t *testing.T) {
		resp := h.update(addonConfig(h, addonReadyClusterUID), state)
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("a cluster that cannot be found", func(t *testing.T) {
		resp := h.update(addonConfig(h, "cluster-uid-not-found", addonProfile(h, addonProfileUID, nil)), state)
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("the feature flag disables the resource", func(t *testing.T) {
		withAddonDeploymentDisabled(t)
		resp := h.update(oldCfg, state)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestAddonDeploymentDelete(t *testing.T) {
	h := newAddonDeploymentHarness(t, unitTestMockAPIClient)
	cfg := addonConfig(h, addonReadyClusterUID, addonProfile(h, "p", nil))

	t.Run("detaches the profile", func(t *testing.T) {
		resp := h.delete(addonState(h, addonReadyClusterUID+"_profile-1", cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
	})
	t.Run("an id without a profile does nothing", func(t *testing.T) {
		resp := h.delete(addonState(h, addonReadyClusterUID, cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
	})
	t.Run("a cluster that cannot be read", func(t *testing.T) {
		resp := h.delete(addonState(h, "cluster-uid-server-error_p", addonConfig(h, "cluster-uid-server-error", addonProfile(h, "p", nil))))
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("the feature flag disables the resource", func(t *testing.T) {
		withAddonDeploymentDisabled(t)
		resp := h.delete(addonState(h, addonReadyClusterUID+"_profile-1", cfg))
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestAddonDeploymentModifyPlan(t *testing.T) {
	h := newAddonDeploymentHarness(t, nil)
	r := h.r.(resource.ResourceWithModifyPlan)

	state := addonState(h, "cluster-1_profile-1", addonConfig(h, "cluster-1", addonProfile(h, "profile-1", map[string]tftypes.Value{"name": strVal("p")})))
	modify := func(t *testing.T, state, plan tftypes.Value) *resource.ModifyPlanResponse {
		t.Helper()
		resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: h.schema.Schema, Raw: plan}}
		r.ModifyPlan(context.Background(), resource.ModifyPlanRequest{
			State: h.tfState(state), Plan: tfsdk.Plan{Schema: h.schema.Schema, Raw: plan},
		}, resp)
		return resp
	}
	planOf := func(cfg map[string]tftypes.Value) tftypes.Value {
		attrs := map[string]tftypes.Value{"id": unknownString()}
		for k, v := range cfg {
			attrs[k] = v
		}
		return h.value(attrs)
	}
	planID := func(t *testing.T, resp *resource.ModifyPlanResponse) types.String {
		t.Helper()
		var id types.String
		require.False(t, resp.Plan.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
		return id
	}

	t.Run("keeps the id while the cluster and the profile stay", func(t *testing.T) {
		cfg := addonConfig(h, "cluster-1", addonProfile(h, "profile-1", nil))
		cfg["apply_setting"] = strVal("DownloadAndInstallLater")
		resp := modify(t, state, planOf(cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "cluster-1_profile-1", planID(t, resp).ValueString())
	})
	t.Run("the id is unknown when the profile changes", func(t *testing.T) {
		resp := modify(t, state, planOf(addonConfig(h, "cluster-1", addonProfile(h, "profile-2", nil))))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, planID(t, resp).IsUnknown())
	})
	t.Run("the id is unknown when the cluster changes", func(t *testing.T) {
		resp := modify(t, state, planOf(addonConfig(h, "cluster-2", addonProfile(h, "profile-1", nil))))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, planID(t, resp).IsUnknown())
	})
	t.Run("a new resource is left as planned", func(t *testing.T) {
		resp := modify(t, tftypes.NewValue(h.objType, nil), planOf(addonConfig(h, "cluster-1", addonProfile(h, "profile-1", nil))))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, planID(t, resp).IsUnknown())
	})
	t.Run("the feature flag disables the resource", func(t *testing.T) {
		withAddonDeploymentDisabled(t)
		resp := modify(t, state, planOf(addonConfig(h, "cluster-1", addonProfile(h, "profile-1", nil))))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), featureFlagDisableAddonDeploymentResource)
	})
}

func TestAddonDeploymentUpgradeState(t *testing.T) {
	h := newAddonDeploymentHarness(t, nil)
	upgraders := h.r.(resource.ResourceWithUpgradeState).UpgradeState(context.Background())
	for _, version := range []int64{0, 1, 2} {
		require.Contains(t, upgraders, version)
	}

	upgrade := func(t *testing.T, version int64, json string) *resource.UpgradeStateResponse {
		t.Helper()
		resp := &resource.UpgradeStateResponse{State: h.tfState(tftypes.NewValue(h.objType, nil))}
		upgraders[version].StateUpgrader(context.Background(), resource.UpgradeStateRequest{
			RawState: &tfprotov6.RawState{JSON: []byte(json)},
		}, resp)
		return resp
	}

	t.Run("a state of version 2 with the profiles in a list", func(t *testing.T) {
		resp := upgrade(t, 2, `{
			"id": "cluster-1_profile-1", "cluster_uid": "cluster-1", "context": "project", "apply_setting": "DownloadAndInstall",
			"cluster_profile": [{"id": "profile-1", "variables": {"a": "b"}, "pack": []}]
		}`)
		requireNoResourceDiags(t, resp.Diagnostics)
		m, profiles := decodeAddon(t, h, resp.State.Raw)
		assert.Equal(t, "cluster-1_profile-1", m.ID.ValueString())
		require.Len(t, profiles, 1)
		assert.Equal(t, "profile-1", profiles[0].ID.ValueString())
		assert.True(t, profiles[0].Name.IsNull())
		assert.Equal(t, map[string]attr.Value{"a": types.StringValue("b")}, profiles[0].Variables.Elements())
		assert.True(t, m.Timeouts.IsNull())
	})
	t.Run("an older state upgrades the same way", func(t *testing.T) {
		resp := upgrade(t, 0, `{"id": "c_p", "cluster_uid": "c", "context": "project", "cluster_profile": [{"id": "p", "name": "known"}]}`)
		requireNoResourceDiags(t, resp.Diagnostics)
		_, profiles := decodeAddon(t, h, resp.State.Raw)
		require.Len(t, profiles, 1)
		assert.Equal(t, "known", profiles[0].Name.ValueString())
	})
	t.Run("a state without profiles", func(t *testing.T) {
		resp := upgrade(t, 2, `{"id": "c_p", "cluster_uid": "c", "context": "project", "cluster_profile": null}`)
		requireNoResourceDiags(t, resp.Diagnostics)
	})
	t.Run("a state that is not JSON", func(t *testing.T) {
		resp := upgrade(t, 2, `not json`)
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("profiles that are not a list", func(t *testing.T) {
		resp := upgrade(t, 2, `{"cluster_profile": "not-a-list"}`)
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("an empty state", func(t *testing.T) {
		resp := &resource.UpgradeStateResponse{State: h.tfState(tftypes.NewValue(h.objType, nil))}
		upgraders[2].StateUpgrader(context.Background(), resource.UpgradeStateRequest{}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("the feature flag disables the resource", func(t *testing.T) {
		withAddonDeploymentDisabled(t)
		resp := upgrade(t, 2, `{"id": "c_p"}`)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestValidateSingleClusterProfile(t *testing.T) {
	profile := func(id string) addonClusterProfileModel { return addonClusterProfileModel{ID: types.StringValue(id)} }

	err := validateSingleClusterProfile(nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "exactly one cluster_profile is required")

	assert.NoError(t, validateSingleClusterProfile([]addonClusterProfileModel{profile("cp-1")}))

	err = validateSingleClusterProfile([]addonClusterProfileModel{profile("cp-1"), profile("cp-2")})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "exactly one cluster_profile is allowed")

	// PLT-2503: the phantom entry with an empty id that a set diff can leave is not a second profile.
	assert.NoError(t, validateSingleClusterProfile([]addonClusterProfileModel{profile("cp-new"), profile("")}))
}

func TestAddonDeploymentIDHelpers(t *testing.T) {
	assert.Equal(t, "cluster-abc", getClusterUID("cluster-abc_profile-def"))
	got, err := getClusterProfileUID("cluster-abc_profile-def")
	require.NoError(t, err)
	assert.Equal(t, "profile-def", got)
	_, err = getClusterProfileUID("no-separator")
	require.Error(t, err)

	assert.Equal(t, "c_p", getAddonDeploymentId("c", &models.V1ClusterProfile{Metadata: &models.V1ObjectMeta{UID: "p"}}))
}

func TestIsProfileAttached(t *testing.T) {
	cluster := &models.V1SpectroCluster{Spec: &models.V1SpectroClusterSpec{ClusterProfileTemplates: []*models.V1ClusterProfileTemplate{{UID: "a"}, nil}}}
	assert.True(t, isProfileAttached(cluster, "a"))
	assert.False(t, isProfileAttached(cluster, "b"))
	assert.False(t, isProfileAttached(&models.V1SpectroCluster{}, "a"))
}

func TestToAddonDeployment(t *testing.T) {
	ctx := context.Background()
	h := newAddonDeploymentHarness(t, unitTestMockAPIClient)
	c := castV1Client(t, unitTestMockAPIClient)

	build := func(t *testing.T, cfg map[string]tftypes.Value) addonDeploymentModel {
		t.Helper()
		m, _ := decodeAddon(t, h, h.plan(cfg))
		return m
	}

	t.Run("builds the profiles, the variables and the apply setting", func(t *testing.T) {
		packType := h.objType.AttributeTypes["cluster_profile"].(tftypes.Set).ElementType.(tftypes.Object).AttributeTypes["pack"]
		pack := cpPackFor(packType, "kubernetes", map[string]tftypes.Value{"values": strVal("a: b"), "tag": strVal("1.0")})
		cfg := addonConfig(h, addonReadyClusterUID, addonProfile(h, addonProfileUID, map[string]tftypes.Value{
			"variables": mapOfStringsVal(map[string]string{"b": "2", "a": "1"}),
			"pack":      objectCollection(packType, pack),
		}))
		got, err := toAddonDeployment(ctx, c, build(t, cfg))
		require.NoError(t, err)
		require.Len(t, got.Profiles, 1)
		assert.Equal(t, addonProfileUID, got.Profiles[0].UID)
		require.Len(t, got.Profiles[0].Variables, 2)
		assert.Equal(t, "a", *got.Profiles[0].Variables[0].Name)
		assert.Equal(t, "2", got.Profiles[0].Variables[1].Value)
		require.Len(t, got.Profiles[0].PackValues, 1)
		assert.Equal(t, "kubernetes", *got.Profiles[0].PackValues[0].Name)
		assert.Equal(t, "a: b", got.Profiles[0].PackValues[0].Values)
		assert.Equal(t, "1.0", got.Profiles[0].PackValues[0].Tag)
		require.NotNil(t, got.SpcApplySettings)
		assert.Equal(t, "DownloadAndInstall", got.SpcApplySettings.ActionType)
	})
	t.Run("no profile gives no entities", func(t *testing.T) {
		got, err := toAddonDeployment(ctx, c, build(t, addonConfig(h, addonReadyClusterUID)))
		require.NoError(t, err)
		assert.Empty(t, got.Profiles)
	})
	t.Run("no apply setting", func(t *testing.T) {
		cfg := addonConfig(h, addonReadyClusterUID)
		cfg["apply_setting"] = strVal("")
		got, err := toAddonDeployment(ctx, c, build(t, cfg))
		require.NoError(t, err)
		assert.Nil(t, got.SpcApplySettings)
	})
	t.Run("a bad context", func(t *testing.T) {
		cfg := addonConfig(h, addonReadyClusterUID)
		cfg["context"] = strVal("not-a-real-context")
		_, err := toAddonDeployment(ctx, c, build(t, cfg))
		assert.Error(t, err)
	})
	t.Run("a cluster that cannot be retrieved", func(t *testing.T) {
		_, err := toAddonDeployment(ctx, c, build(t, addonConfig(h, "cluster-uid-not-found")))
		assert.Error(t, err)
	})
}

func TestWaitForAddonDeploymentReady(t *testing.T) {
	c := castV1Client(t, unitTestMockAPIClient)

	t.Run("a ready cluster returns at once", func(t *testing.T) {
		assert.NoError(t, waitForAddonDeploymentReady(context.Background(), c, addonReadyClusterUID, addonProfileUID, time.Minute))
	})
	t.Run("a cluster that cannot be read is not waited for", func(t *testing.T) {
		assert.NoError(t, waitForAddonDeploymentReady(context.Background(), c, "cluster-uid-server-error", addonProfileUID, time.Minute))
		assert.NoError(t, waitForAddonDeploymentReady(context.Background(), c, "cluster-uid-not-found", addonProfileUID, time.Minute))
	})
	t.Run("a cancelled context stops the wait", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		assert.Error(t, waitForAddonDeploymentReady(ctx, c, addonReadyClusterUID, addonProfileUID, time.Minute))
	})
}

func TestResourceAddonDeploymentStateRefreshFunc(t *testing.T) {
	c := castV1Client(t, unitTestMockAPIClient)

	for name, tc := range map[string]struct {
		clusterUID string
		state      string
		wantErr    bool
	}{
		"packs ready":                {"cluster-uid-addon-ready", "True", false},
		"node not ready":             {"cluster-uid-addon-node-not-ready", "Node:NotReady", false},
		"profile not yet attached":   {"cluster-uid-addon-profile-not-attached", "Profile:NotAttached", false},
		"cluster deleted mid-poll":   {"cluster-uid-not-found", "Deleted", false},
		"server error is propagated": {"cluster-uid-server-error", "", true},
	} {
		t.Run(name, func(t *testing.T) {
			_, state, err := resourceAddonDeploymentStateRefreshFunc(c, tc.clusterUID, addonProfileUID)()
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.state, state)
		})
	}
}

func TestFlattenAddonPacks(t *testing.T) {
	ctx := context.Background()
	c := castV1Client(t, unitTestMockAPIClient)
	noManifests, _ := listOf(ctx, clusterProfileManifestAttrTypes, []clusterProfileManifestModel{})
	profile := &models.V1ClusterProfileTemplate{
		UID: "profile-1",
		Packs: []*models.V1PackRef{
			nil,
			{Name: strPtr("kubernetes"), PackUID: "pack-uid-1", Tag: "1.30", Values: "a: b\n", Type: "spectro"},
		},
	}

	t.Run("a pack of the configuration is refreshed, its values keep the configured whitespace", func(t *testing.T) {
		prior := []clusterProfilePackModel{{
			UID: types.StringValue("pack-uid-1"), Type: types.StringValue("spectro"), Name: types.StringValue("kubernetes"),
			RegistryUID: types.StringNull(), RegistryName: types.StringNull(), Tag: types.StringValue("1.30"),
			Values: types.StringValue("a: b"), Manifest: noManifests,
		}}
		list, diags := flattenAddonPacks(ctx, c, profile, prior, explicitEmpty{})
		requireNoResourceDiags(t, diags)
		packs, diags := decodeClusterProfilePacks(ctx, list)
		requireNoResourceDiags(t, diags)
		require.Len(t, packs, 1)
		assert.Equal(t, "pack-uid-1", packs[0].UID.ValueString())
		assert.Equal(t, "a: b", packs[0].Values.ValueString())
		assert.Equal(t, "1.30", packs[0].Tag.ValueString())
	})
	t.Run("a pack that cannot be converted to a request is not refreshed", func(t *testing.T) {
		// A spectro pack without a uid, a tag and a registry: SDK v2 kept the packs as they were.
		prior := []clusterProfilePackModel{{
			UID: types.StringNull(), Type: types.StringValue("spectro"), Name: types.StringValue("kubernetes"),
			RegistryUID: types.StringNull(), RegistryName: types.StringNull(), Tag: types.StringNull(),
			Values: types.StringValue("x"), Manifest: noManifests,
		}}
		list, diags := flattenAddonPacks(ctx, c, profile, prior, explicitEmpty{})
		requireNoResourceDiags(t, diags)
		packs, _ := decodeClusterProfilePacks(ctx, list)
		require.Len(t, packs, 1)
		assert.Equal(t, "x", packs[0].Values.ValueString())
		assert.True(t, packs[0].UID.IsNull())
	})
}

func TestAddonVariablesFromAPI(t *testing.T) {
	ctx := context.Background()
	api := func(name, value string, sensitive bool) *models.V1SpectroClusterVariableResponse {
		return &models.V1SpectroClusterVariableResponse{Name: &name, Value: value, IsSensitive: sensitive}
	}
	prior, _ := types.MapValueFrom(ctx, types.StringType, map[string]string{"secret": "mine"})

	t.Run("variables of the API", func(t *testing.T) {
		got, diags := addonVariablesFromAPI(ctx, types.MapNull(types.StringType), []*models.V1SpectroClusterVariableResponse{api("a", "1", false), {Value: "ignored"}})
		requireNoResourceDiags(t, diags)
		assert.Equal(t, map[string]attr.Value{"a": types.StringValue("1")}, got.Elements())
	})
	t.Run("a sensitive value that the API masks keeps the configured one", func(t *testing.T) {
		got, diags := addonVariablesFromAPI(ctx, prior, []*models.V1SpectroClusterVariableResponse{api("secret", "****", true)})
		requireNoResourceDiags(t, diags)
		assert.Equal(t, "mine", got.Elements()["secret"].(types.String).ValueString())
	})
	t.Run("a masked variable is listed after an import", func(t *testing.T) {
		got, _ := addonVariablesFromAPI(ctx, types.MapNull(types.StringType), []*models.V1SpectroClusterVariableResponse{api("secret", "****", true)})
		assert.Contains(t, got.Elements(), "secret")
	})
	t.Run("nothing to report", func(t *testing.T) {
		got, _ := addonVariablesFromAPI(ctx, types.MapNull(types.StringType), nil)
		assert.True(t, got.IsNull())
		empty, _ := types.MapValue(types.StringType, map[string]attr.Value{})
		got, _ = addonVariablesFromAPI(ctx, empty, nil)
		assert.False(t, got.IsNull())
		assert.Empty(t, got.Elements())
	})
}

func TestResolveAddonComputed(t *testing.T) {
	ctx := context.Background()
	c := castV1Client(t, unitTestMockAPIClient)
	h := newAddonDeploymentHarness(t, unitTestMockAPIClient)

	// The cluster fixture has profile cluster-profile-import-1 attached, without packs: the uids
	// that Palette does not report become null.
	packType := h.objType.AttributeTypes["cluster_profile"].(tftypes.Set).ElementType.(tftypes.Object).AttributeTypes["pack"]
	manifestType := packType.(tftypes.List).ElementType.(tftypes.Object).AttributeTypes["manifest"]
	pack := cpPackFor(packType, "kubernetes", map[string]tftypes.Value{
		"manifest": objectCollection(manifestType, map[string]tftypes.Value{"name": strVal("m"), "content": strVal("c"), "uid": unknownString()}),
	})
	cfg := addonConfig(h, addonReadyClusterUID, addonProfile(h, "cluster-profile-import-1", map[string]tftypes.Value{
		"pack": objectCollection(packType, pack),
	}))
	m, _ := decodeAddon(t, h, h.plan(cfg))

	requireNoResourceDiags(t, resolveAddonComputed(ctx, c, &m))
	profiles, diags := decodeAddonProfiles(ctx, m.ClusterProfile)
	requireNoResourceDiags(t, diags)
	packs, diags := decodeClusterProfilePacks(ctx, profiles[0].Pack)
	requireNoResourceDiags(t, diags)
	require.Len(t, packs, 1)
	assert.True(t, packs[0].UID.IsNull())
	manifests, _ := decodeClusterProfileManifests(ctx, packs[0].Manifest)
	require.Len(t, manifests, 1)
	assert.True(t, manifests[0].UID.IsNull())
	assert.True(t, profiles[0].Name.IsNull())

	t.Run("a cluster that cannot be read only warns", func(t *testing.T) {
		m, _ := decodeAddon(t, h, h.plan(addonConfig(h, "cluster-uid-not-found", addonProfile(h, "p", map[string]tftypes.Value{"pack": objectCollection(packType, pack)}))))
		diags := resolveAddonComputed(ctx, c, &m)
		assert.False(t, diags.HasError())
		assert.NotEmpty(t, diags.Warnings())
	})
}
