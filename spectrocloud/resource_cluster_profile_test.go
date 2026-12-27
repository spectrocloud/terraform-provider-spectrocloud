package spectrocloud

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/spectrocloud/terraform-provider-spectrocloud/spectrocloud/schemas"
)

func newClusterProfileHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewClusterProfileResource(), meta)
}

func cpPackType(h *resourceHarness) tftypes.Object {
	return h.objType.AttributeTypes["pack"].(tftypes.List).ElementType.(tftypes.Object)
}

func cpManifests(h *resourceHarness, manifests ...map[string]tftypes.Value) tftypes.Value {
	return objectCollection(cpPackType(h).AttributeTypes["manifest"], manifests...)
}

// cpPack is a pack with the defaults of the schema applied: the harness plans only the top level
// attributes.
func cpPack(h *resourceHarness, name string, attrs map[string]tftypes.Value) map[string]tftypes.Value {
	pack := map[string]tftypes.Value{
		"name":     strVal(name),
		"type":     strVal("spectro"),
		"manifest": cpManifests(h),
		"uid":      unknownString(),
	}
	for k, v := range attrs {
		pack[k] = v
	}
	return pack
}

func cpPacks(h *resourceHarness, packs ...map[string]tftypes.Value) tftypes.Value {
	return objectCollection(h.objType.AttributeTypes["pack"], packs...)
}

func cpOptions(h *resourceHarness, options ...map[string]tftypes.Value) tftypes.Value {
	pv := h.objType.AttributeTypes["profile_variables"].(tftypes.List).ElementType.(tftypes.Object)
	variable := pv.AttributeTypes["variable"].(tftypes.List).ElementType.(tftypes.Object)
	return objectCollection(variable.AttributeTypes["options"], options...)
}

// cpVariable is a variable with the defaults of the schema applied.
func cpVariable(h *resourceHarness, name string, attrs map[string]tftypes.Value) map[string]tftypes.Value {
	v := map[string]tftypes.Value{
		"name":         strVal(name),
		"display_name": strVal(name),
		"format":       strVal("string"),
		"input_type":   strVal("text"),
		"options":      cpOptions(h),
	}
	for k, a := range attrs {
		v[k] = a
	}
	return v
}

func cpVariables(h *resourceHarness, vars ...map[string]tftypes.Value) tftypes.Value {
	pvType := h.objType.AttributeTypes["profile_variables"]
	if len(vars) == 0 {
		return objectCollection(pvType)
	}
	varType := pvType.(tftypes.List).ElementType.(tftypes.Object).AttributeTypes["variable"]
	return objectCollection(pvType, map[string]tftypes.Value{"variable": objectCollection(varType, vars...)})
}

// clusterProfileConfig mirrors the profile served by tests/mockApiServer/routes/mockClusterProfile.go.
func clusterProfileConfig(h *resourceHarness) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"name":              strVal("test-cluster-profile-1"),
		"version":           strVal("1.0.0"),
		"context":           strVal("project"),
		"cloud":             strVal("aws"),
		"type":              strVal("cluster"),
		"skip_destroy":      boolVal(false),
		"description":       strVal("a profile"),
		"tags":              setOfStrings("env:test"),
		"profile_variables": cpVariables(h),
		"pack": cpPacks(h, cpPack(h, "k8", map[string]tftypes.Value{
			"type":   strVal("manifest"),
			"tag":    strVal("1.0.0"),
			"values": strVal("{test-json:test}\n"),
		})),
	}
}

func clusterProfileState(h *resourceHarness, cfg map[string]tftypes.Value) tftypes.Value {
	attrs := map[string]tftypes.Value{}
	for k, v := range cfg {
		attrs[k] = v
	}
	attrs["id"] = strVal("cluster-profile-1")
	return h.value(attrs)
}

// settledClusterProfileConfig is the configuration with the uids filled in, as a state has them.
func settledClusterProfileConfig(h *resourceHarness) map[string]tftypes.Value {
	cfg := clusterProfileConfig(h)
	cfg["pack"] = cpPacks(h, cpPack(h, "k8", map[string]tftypes.Value{
		"uid":    strVal("k8-uid"),
		"type":   strVal("manifest"),
		"tag":    strVal("1.0.0"),
		"values": strVal("{test-json:test}\n"),
	}))
	return cfg
}

func decodeClusterProfile(t *testing.T, h *resourceHarness, raw tftypes.Value) (clusterProfileModel, []clusterProfilePackModel, []clusterProfileVariableModel) {
	t.Helper()
	var m clusterProfileModel
	requireNoResourceDiags(t, h.tfState(raw).Get(context.Background(), &m))
	packs, diags := decodeClusterProfilePacks(context.Background(), m.Pack)
	requireNoResourceDiags(t, diags)
	vars, diags := decodeClusterProfileVariables(context.Background(), m.ProfileVariables)
	requireNoResourceDiags(t, diags)
	return m, packs, vars
}

func withImmutableFlag(t *testing.T) {
	t.Helper()
	orig := ProviderFeaturePreview
	t.Cleanup(func() { ProviderFeaturePreview = orig })
	ProviderFeaturePreview = map[string]bool{immutableClusterProfilesFlag: true}
}

func TestClusterProfileSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewClusterProfileResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_cluster_profile", meta.TypeName)

	h := newClusterProfileHarness(t, nil)
	assert.Equal(t, int64(0), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "pack")
	assert.Contains(t, h.schema.Schema.Blocks, "profile_variables")
	for value, ok := range map[string]bool{"": true, "project": true, "tenant": true, "system": true, "cluster": false} {
		assert.Equal(t, ok, stringAttributeValid(t, h, "context", value), value)
	}
	for value, ok := range map[string]bool{"add-on": true, "cluster": true, "infra": true, "system": true, "other": false} {
		assert.Equal(t, ok, stringAttributeValid(t, h, "type", value), value)
	}
}

func TestClusterProfileCreate(t *testing.T) {
	h := newClusterProfileHarness(t, unitTestMockAPIClient)

	t.Run("resolves the uids Palette assigns", func(t *testing.T) {
		resp := h.create(clusterProfileConfig(h))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "cluster-profile-1", attrString(t, resp.State, "id"))
		_, packs, _ := decodeClusterProfile(t, h, resp.State.Raw)
		require.Len(t, packs, 1)
		assert.False(t, packs[0].UID.IsNull() || packs[0].UID.IsUnknown())
		// The configured values are kept, trailing newline included.
		assert.Equal(t, "{test-json:test}\n", packs[0].Values.ValueString())
	})
	t.Run("a pack Palette does not return gets no uid", func(t *testing.T) {
		cfg := clusterProfileConfig(h)
		cfg["pack"] = cpPacks(h, cpPack(h, "other", map[string]tftypes.Value{"type": strVal("manifest"), "uid": unknownString(), "tag": strVal("1.0")}))
		resp := h.create(cfg)
		requireNoResourceDiags(t, resp.Diagnostics)
		_, packs, _ := decodeClusterProfile(t, h, resp.State.Raw)
		assert.True(t, packs[0].UID.IsNull())
	})
	t.Run("resolves the default flag of the options", func(t *testing.T) {
		cfg := clusterProfileConfig(h)
		cfg["profile_variables"] = cpVariables(h, cpVariable(h, "size", map[string]tftypes.Value{
			"input_type": strVal("dropdown"),
			"options": cpOptions(h, map[string]tftypes.Value{
				"label": strVal("Small"), "value": strVal("s"), "default": unknownBool(),
			}),
		}))
		resp := h.create(cfg)
		requireNoResourceDiags(t, resp.Diagnostics)
		_, _, vars := decodeClusterProfile(t, h, resp.State.Raw)
		require.Len(t, vars, 1)
		options, _ := decodeClusterProfileOptions(context.Background(), vars[0].Options)
		require.Len(t, options, 1)
		assert.False(t, options[0].Default.IsUnknown())
	})
	t.Run("both registry_uid and registry_name", func(t *testing.T) {
		cfg := clusterProfileConfig(h)
		cfg["pack"] = cpPacks(h, cpPack(h, "k8", map[string]tftypes.Value{
			"registry_uid": strVal("a"), "registry_name": strVal("b"), "tag": strVal("1"),
		}))
		resp := h.create(cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "only one of 'registry_uid' or 'registry_name'")
	})
	t.Run("a pack without uid, tag or registry", func(t *testing.T) {
		cfg := clusterProfileConfig(h)
		cfg["pack"] = cpPacks(h, cpPack(h, "k8", nil))
		resp := h.create(cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Missing")
	})
	t.Run("api error", func(t *testing.T) {
		resp := newClusterProfileHarness(t, unitTestMockAPINegativeClient).create(clusterProfileConfig(h))
		assert.True(t, resp.Diagnostics.HasError())
		assert.True(t, attrIsNull(t, resp.State, "id"))
	})
}

func unknownBool() tftypes.Value { return tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue) }

func TestClusterProfileCreateImmutable(t *testing.T) {
	withImmutableFlag(t)
	h := newClusterProfileHarness(t, unitTestMockAPIClient)

	t.Run("adopts the version that exists", func(t *testing.T) {
		resp := h.create(clusterProfileConfig(h))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "cluster-profile-import-1", attrString(t, resp.State, "id"))
		// The state is the plan, with what Palette assigns filled in.
		_, packs, _ := decodeClusterProfile(t, h, resp.State.Raw)
		assert.Equal(t, "{test-json:test}\n", packs[0].Values.ValueString())
	})
	t.Run("clones another version of the profile for a new version", func(t *testing.T) {
		cfg := clusterProfileConfig(h)
		cfg["version"] = strVal("2.0.0")
		cfg["profile_variables"] = cpVariables(h, cpVariable(h, "v", nil))
		resp := h.create(cfg)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "cloned-profile-uid", attrString(t, resp.State, "id"))
	})
	t.Run("a new profile is created", func(t *testing.T) {
		cfg := clusterProfileConfig(h)
		cfg["name"] = strVal("brand-new-profile")
		resp := h.create(cfg)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "cluster-profile-1", attrString(t, resp.State, "id"))
	})
	t.Run("adopts the profile a conflicting create found", func(t *testing.T) {
		resp := newClusterProfileHarness(t, unitTestMockAPINegativeClient).create(clusterProfileConfig(h))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "cluster-profile-import-1", attrString(t, resp.State, "id"))
	})
	t.Run("without the flag the conflict is an error", func(t *testing.T) {
		ProviderFeaturePreview = map[string]bool{}
		resp := newClusterProfileHarness(t, unitTestMockAPINegativeClient).create(clusterProfileConfig(h))
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestClusterProfileRead(t *testing.T) {
	h := newClusterProfileHarness(t, unitTestMockAPIClient)

	t.Run("refreshes the profile from Palette", func(t *testing.T) {
		cfg := settledClusterProfileConfig(h)
		cfg["cloud"] = strVal("all")
		cfg["description"] = strVal("kept")
		resp := h.read(clusterProfileState(h, cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		m, packs, _ := decodeClusterProfile(t, h, resp.State.Raw)
		assert.Equal(t, "aws", m.Cloud.ValueString())
		assert.Equal(t, "cluster", m.Type.ValueString())
		assert.Equal(t, "1.0.0", m.Version.ValueString())
		assert.Equal(t, "kept", m.Description.ValueString(), "the description is not returned by Palette")
		require.Len(t, packs, 1)
		assert.Equal(t, "k8", packs[0].Name.ValueString())
		assert.NotEqual(t, "k8-uid", packs[0].UID.ValueString())
		// Palette's value, trimmed, is the configured one when they only differ in whitespace.
		assert.Equal(t, "{test-json:test}", strings.TrimSpace(packs[0].Values.ValueString()))
		assert.True(t, packs[0].RegistryUID.IsNull(), "the configuration used neither registry")
		assert.Equal(t, "manifest", packs[0].Type.ValueString())
	})
	t.Run("keeps the whitespace of the configured values", func(t *testing.T) {
		resp := h.read(clusterProfileState(h, settledClusterProfileConfig(h)))
		_, packs, _ := decodeClusterProfile(t, h, resp.State.Raw)
		assert.Equal(t, "{test-json:test}\n", packs[0].Values.ValueString())
	})
	t.Run("does not refresh packs SDK v2 did not refresh", func(t *testing.T) {
		cfg := settledClusterProfileConfig(h)
		cfg["pack"] = cpPacks(h, cpPack(h, "k8", map[string]tftypes.Value{
			"uid": strVal(""), "tag": strVal("9.9.9"), "values": strVal(""), "registry_uid": strVal(""),
		}))
		resp := h.read(clusterProfileState(h, cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		_, packs, _ := decodeClusterProfile(t, h, resp.State.Raw)
		assert.Equal(t, "9.9.9", packs[0].Tag.ValueString(), "the pack stays as it is")
		assert.True(t, packs[0].Values.IsNull(), "an empty string becomes null")
		assert.True(t, packs[0].RegistryUID.IsNull())
	})
	t.Run("api error", func(t *testing.T) {
		resp := newClusterProfileHarness(t, unitTestMockAPINegativeClient).read(clusterProfileState(h, settledClusterProfileConfig(h)))
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestClusterProfileUpdate(t *testing.T) {
	h := newClusterProfileHarness(t, unitTestMockAPIClient)
	state := clusterProfileState(h, settledClusterProfileConfig(h))

	t.Run("description change", func(t *testing.T) {
		cfg := settledClusterProfileConfig(h)
		cfg["description"] = strVal("new")
		resp := h.update(cfg, state)
		requireNoResourceDiags(t, resp.Diagnostics)
		m, _, _ := decodeClusterProfile(t, h, resp.State.Raw)
		assert.Equal(t, "new", m.Description.ValueString())
		assert.Equal(t, "cluster-profile-1", m.ID.ValueString())
	})
	t.Run("pack change keeps the uid of a pack that did not change", func(t *testing.T) {
		cfg := settledClusterProfileConfig(h)
		cfg["name"] = strVal("renamed")
		cfg["pack"] = cpPacks(h, cpPack(h, "k8", map[string]tftypes.Value{
			"uid": strVal("k8-uid"), "type": strVal("manifest"), "tag": strVal("1.0.0"), "values": strVal("changed"),
		}))
		resp := h.update(cfg, state)
		requireNoResourceDiags(t, resp.Diagnostics)
		_, packs, _ := decodeClusterProfile(t, h, resp.State.Raw)
		assert.Equal(t, "changed", packs[0].Values.ValueString())
	})
	t.Run("variables change", func(t *testing.T) {
		cfg := settledClusterProfileConfig(h)
		cfg["profile_variables"] = cpVariables(h, cpVariable(h, "v", map[string]tftypes.Value{"default_value": strVal("x")}))
		resp := h.update(cfg, state)
		requireNoResourceDiags(t, resp.Diagnostics)
		_, _, vars := decodeClusterProfile(t, h, resp.State.Raw)
		require.Len(t, vars, 1)
		assert.Equal(t, "x", vars[0].DefaultValue.ValueString())
	})
	t.Run("a change that is only saved in the state", func(t *testing.T) {
		cfg := settledClusterProfileConfig(h)
		cfg["skip_destroy"] = boolVal(true)
		// The negative mock would fail any call to Palette.
		resp := newClusterProfileHarness(t, unitTestMockAPINegativeClient).update(cfg, state)
		requireNoResourceDiags(t, resp.Diagnostics)
		m, _, _ := decodeClusterProfile(t, h, resp.State.Raw)
		assert.True(t, m.SkipDestroy.ValueBool())
	})
	t.Run("api error", func(t *testing.T) {
		cfg := settledClusterProfileConfig(h)
		cfg["description"] = strVal("new")
		resp := newClusterProfileHarness(t, unitTestMockAPINegativeClient).update(cfg, state)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestClusterProfileDelete(t *testing.T) {
	h := newClusterProfileHarness(t, unitTestMockAPIClient)
	state := clusterProfileState(h, settledClusterProfileConfig(h))

	requireNoResourceDiags(t, h.delete(state).Diagnostics)

	t.Run("skip_destroy does not call Palette", func(t *testing.T) {
		cfg := settledClusterProfileConfig(h)
		cfg["skip_destroy"] = boolVal(true)
		resp := newClusterProfileHarness(t, unitTestMockAPINegativeClient).delete(clusterProfileState(h, cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
	})
}

// modifyPlan runs ModifyPlan with the config as the plan and the given state.
func modifyClusterProfilePlan(t *testing.T, h *resourceHarness, cfg map[string]tftypes.Value, state tftypes.Value) *resource.ModifyPlanResponse {
	t.Helper()
	plan := h.plan(cfg)
	req := resource.ModifyPlanRequest{
		Config: tfsdk.Config{Schema: h.schema.Schema, Raw: h.value(cfg)},
		Plan:   tfsdk.Plan{Schema: h.schema.Schema, Raw: plan},
		State:  h.tfState(state),
	}
	resp := &resource.ModifyPlanResponse{Plan: req.Plan}
	h.r.(resource.ResourceWithModifyPlan).ModifyPlan(context.Background(), req, resp)
	return resp
}

func TestClusterProfileModifyPlan(t *testing.T) {
	h := newClusterProfileHarness(t, nil)
	settled := settledClusterProfileConfig(h)
	state := clusterProfileState(h, settled)
	bumped := func(skip bool) map[string]tftypes.Value {
		cfg := settledClusterProfileConfig(h)
		cfg["version"] = strVal("1.0.1")
		cfg["skip_destroy"] = boolVal(skip)
		return cfg
	}

	t.Run("without the flag nothing is checked", func(t *testing.T) {
		resp := modifyClusterProfilePlan(t, h, bumped(false), state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Empty(t, resp.RequiresReplace)
	})

	withImmutableFlag(t)

	t.Run("a new version replaces the resource", func(t *testing.T) {
		resp := modifyClusterProfilePlan(t, h, bumped(true), state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, path.Paths{path.Root("version")}, resp.RequiresReplace)
	})
	t.Run("a new version needs skip_destroy", func(t *testing.T) {
		resp := modifyClusterProfilePlan(t, h, bumped(false), state)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "require skip_destroy = true")
	})
	t.Run("a content change without a new version", func(t *testing.T) {
		cfg := settledClusterProfileConfig(h)
		cfg["description"] = strVal("changed")
		resp := modifyClusterProfilePlan(t, h, cfg, state)
		require.True(t, resp.Diagnostics.HasError())
		summary := resp.Diagnostics.Errors()[0].Summary()
		assert.Contains(t, summary, "cluster profile versions are immutable")
		assert.Contains(t, summary, "[description]")
		assert.Contains(t, summary, `"1.0.1"`)
	})
	t.Run("a change to the packs or the variables", func(t *testing.T) {
		cfg := settledClusterProfileConfig(h)
		cfg["pack"] = cpPacks(h, cpPack(h, "k8", map[string]tftypes.Value{
			"uid": strVal("k8-uid"), "type": strVal("manifest"), "tag": strVal("1.0.0"), "values": strVal("other"),
		}))
		cfg["profile_variables"] = cpVariables(h, cpVariable(h, "v", nil))
		cfg["name"] = strVal("other-name")
		cfg["tags"] = setOfStrings("a:b")
		resp := modifyClusterProfilePlan(t, h, cfg, state)
		require.True(t, resp.Diagnostics.HasError())
		summary := resp.Diagnostics.Errors()[0].Summary()
		for _, field := range []string{"name", "tags", "pack", "profile_variables"} {
			assert.Contains(t, summary, field)
		}
	})
	t.Run("surrounding whitespace and defaults are not a change", func(t *testing.T) {
		cfg := settledClusterProfileConfig(h)
		cfg["pack"] = cpPacks(h, cpPack(h, "k8", map[string]tftypes.Value{
			"uid": unknownString(), "type": strVal("manifest"), "tag": strVal("1.0.0"), "values": strVal("  {test-json:test}\n"),
		}))
		resp := modifyClusterProfilePlan(t, h, cfg, state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Empty(t, resp.RequiresReplace)
	})
	t.Run("a new resource", func(t *testing.T) {
		resp := modifyClusterProfilePlan(t, h, bumped(false), tftypes.NewValue(h.objType, nil))
		requireNoResourceDiags(t, resp.Diagnostics)
	})
	t.Run("version hint", func(t *testing.T) {
		assert.Equal(t, "1.2.4", bumpPatchHint("1.2.3"))
		assert.Equal(t, "<next-version>", bumpPatchHint("1.2.beta"))
		assert.Equal(t, "2", bumpPatchHint("1"))
	})
}

func TestClusterProfilePlanModifiers(t *testing.T) {
	h := newClusterProfileHarness(t, nil)
	ctx := context.Background()
	state := clusterProfileState(h, settledClusterProfileConfig(h))

	uid := func(cfg map[string]tftypes.Value, configValue types.String) types.String {
		req := planmodifier.StringRequest{
			Path:        path.Root("pack").AtListIndex(0).AtName("uid"),
			Plan:        tfsdk.Plan{Schema: h.schema.Schema, Raw: h.plan(cfg)},
			State:       h.tfState(state),
			ConfigValue: configValue,
			StateValue:  types.StringValue("k8-uid"), PlanValue: types.StringUnknown(),
		}
		resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}
		keepPackUIDOfSamePack{}.PlanModifyString(ctx, req, resp)
		return resp.PlanValue
	}

	unchanged := settledClusterProfileConfig(h)
	assert.Equal(t, "k8-uid", uid(unchanged, types.StringNull()).ValueString())
	assert.True(t, uid(unchanged, types.StringValue("set")).IsUnknown(), "a uid the configuration sets is not touched")

	for field, value := range map[string]string{"tag": "2.0.0", "registry_uid": "other", "type": "helm", "name": "other"} {
		changed := settledClusterProfileConfig(h)
		changed["pack"] = cpPacks(h, cpPack(h, "k8", map[string]tftypes.Value{
			"uid": unknownString(), "type": strVal("manifest"), "tag": strVal("1.0.0"), "values": strVal("v"),
		}))
		pack := cpPack(h, "k8", map[string]tftypes.Value{"uid": unknownString(), "type": strVal("manifest"), "tag": strVal("1.0.0")})
		pack[field] = strVal(value)
		changed["pack"] = cpPacks(h, pack)
		assert.True(t, uid(changed, types.StringNull()).IsUnknown(), field)
	}

	// The default flag of an option.
	cfg := settledClusterProfileConfig(h)
	option := func(value string) map[string]tftypes.Value {
		return map[string]tftypes.Value{"label": strVal("L"), "value": strVal(value), "default": unknownBool()}
	}
	cfg["profile_variables"] = cpVariables(h, cpVariable(h, "size", map[string]tftypes.Value{"options": cpOptions(h, option("s"))}))
	stateCfg := settledClusterProfileConfig(h)
	stateCfg["profile_variables"] = cpVariables(h, cpVariable(h, "size", map[string]tftypes.Value{
		"options": cpOptions(h, map[string]tftypes.Value{"label": strVal("L"), "value": strVal("s"), "default": boolVal(true)}),
	}))
	optionState := clusterProfileState(h, stateCfg)
	def := func(cfg map[string]tftypes.Value) types.Bool {
		req := planmodifier.BoolRequest{
			Path:       path.Root("profile_variables").AtListIndex(0).AtName("variable").AtListIndex(0).AtName("options").AtListIndex(0).AtName("default"),
			Plan:       tfsdk.Plan{Schema: h.schema.Schema, Raw: h.plan(cfg)},
			State:      h.tfState(optionState),
			StateValue: types.BoolValue(true), PlanValue: types.BoolUnknown(),
		}
		resp := &planmodifier.BoolResponse{PlanValue: req.PlanValue}
		keepOptionDefaultOfSameOption{}.PlanModifyBool(ctx, req, resp)
		return resp.PlanValue
	}
	assert.True(t, def(cfg).ValueBool())
	cfg["profile_variables"] = cpVariables(h, cpVariable(h, "size", map[string]tftypes.Value{"options": cpOptions(h, option("m"))}))
	assert.True(t, def(cfg).IsUnknown())
	cfg["profile_variables"] = cpVariables(h, cpVariable(h, "other", map[string]tftypes.Value{"options": cpOptions(h, option("s"))}))
	assert.True(t, def(cfg).IsUnknown())

	for _, d := range []interface {
		Description(context.Context) string
		MarkdownDescription(context.Context) string
	}{keepPackUIDOfSamePack{}, keepOptionDefaultOfSameOption{}} {
		assert.NotEmpty(t, d.Description(ctx))
		assert.NotEmpty(t, d.MarkdownDescription(ctx))
	}
}

func TestValidatePackUIDOrResolutionFields(t *testing.T) {
	tests := []struct {
		name        string
		packData    map[string]interface{}
		expectError bool
		errorMsg    string
	}{
		{
			name: "valid with uid provided",
			packData: map[string]interface{}{
				"name":         "test-pack",
				"tag":          "1.0.0",
				"registry_uid": "registry-123",
				"uid":          "pack-uid-123",
				"type":         "spectro",
			},
			expectError: false,
		},
		{
			name: "valid with all resolution fields provided",
			packData: map[string]interface{}{
				"name":         "test-pack",
				"tag":          "1.0.0",
				"registry_uid": "registry-123",
				"uid":          "",
				"type":         "spectro",
			},
			expectError: false,
		},
		{
			name: "manifest type should pass validation",
			packData: map[string]interface{}{
				"name":         "test-manifest",
				"tag":          "",
				"registry_uid": "",
				"uid":          "",
				"type":         "manifest",
			},
			expectError: false,
		},
		{
			name: "missing tag without uid should fail",
			packData: map[string]interface{}{
				"name":         "test-pack",
				"tag":          "",
				"registry_uid": "registry-123",
				"uid":          "",
				"type":         "spectro",
			},
			expectError: true,
			errorMsg:    "either 'uid' must be provided, or all of the following fields must be specified for pack resolution",
		},
		{
			name: "missing registry_uid without uid should fail",
			packData: map[string]interface{}{
				"name":         "test-pack",
				"tag":          "1.0.0",
				"registry_uid": "",
				"uid":          "",
				"type":         "spectro",
			},
			expectError: true,
			errorMsg:    "either 'uid' must be provided, or all of the following fields must be specified for pack resolution",
		},
		{
			name: "missing all resolution fields without uid should fail",
			packData: map[string]interface{}{
				"name":         "test-pack",
				"tag":          "",
				"registry_uid": "",
				"uid":          "",
				"type":         "spectro",
			},
			expectError: true,
			errorMsg:    "either 'uid' must be provided, or all of the following fields must be specified for pack resolution",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := schemas.ValidatePackUIDOrResolutionFields(tt.packData)

			if tt.expectError {
				if err == nil {
					t.Errorf("expected error but got none")
				} else if !strings.Contains(err.Error(), tt.errorMsg) {
					t.Errorf("expected error message to contain '%s', got '%s'", tt.errorMsg, err.Error())
				}
			} else {
				if err != nil {
					t.Errorf("expected no error but got: %v", err)
				}
			}
		})
	}
}

func TestResolvePackUID(t *testing.T) {
	// This test would require mocking the client
	// For now, we'll test the validation logic of the function inputs
	c := &client.V1Client{} // Mock client - in real tests this would be properly mocked

	tests := []struct {
		name        string
		packName    string
		tag         string
		registryUID string
		expectError bool
		errorMsg    string
	}{
		{
			name:        "empty name should fail",
			packName:    "",
			tag:         "1.0.0",
			registryUID: "registry-123",
			expectError: true,
			errorMsg:    "name, tag, and registry_uid are all required for pack resolution",
		},
		{
			name:        "empty tag should fail",
			packName:    "test-pack",
			tag:         "",
			registryUID: "registry-123",
			expectError: true,
			errorMsg:    "name, tag, and registry_uid are all required for pack resolution",
		},
		{
			name:        "empty registry_uid should fail",
			packName:    "test-pack",
			tag:         "1.0.0",
			registryUID: "",
			expectError: true,
			errorMsg:    "name, tag, and registry_uid are all required for pack resolution",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := resolvePackUID(c, tt.packName, tt.tag, tt.registryUID)

			if tt.expectError {
				if err == nil {
					t.Errorf("expected error but got none")
				} else if !strings.Contains(err.Error(), tt.errorMsg) {
					t.Errorf("expected error message to contain '%s', got '%s'", tt.errorMsg, err.Error())
				}
			} else {
				// Note: These tests would require proper mocking to test successful resolution
				// For now, we just test the input validation
				if err != nil && strings.Contains(err.Error(), "name, tag, and registry_uid are all required") {
					t.Errorf("unexpected validation error: %v", err)
				}
			}
		})
	}
}

// prepareClusterProfileWithVersionChange creates ResourceData with a state+diff
// so that HasChange("version") returns true. Additional field changes can be
// injected via the extraDiffAttrs map.
