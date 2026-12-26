package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/spectrocloud/terraform-provider-spectrocloud/tests/mockApiServer/routes"
)

// The mock API (tests/mockApiServer/routes/mockPlatformSetting.go) serves a session timeout of 240, an enabled
// cluster role binding, the login banner "Welcome" and unlocked agent upgrades.

const (
	reapplyT1 = "2026-12-01T10:00:00Z"
	reapplyT2 = "2026-12-01T11:00:00Z"
)

var loginBannerTf = tftypes.Object{AttributeTypes: map[string]tftypes.Type{"title": tftypes.String, "message": tftypes.String}}

func bannerTf(title, message string) tftypes.Value {
	return tfList(loginBannerTf, tfObj(loginBannerTf, map[string]tftypes.Value{"title": strVal(title), "message": strVal(message)}))
}

func newPlatformSettingHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewPlatformSettingResource(), meta)
}

// platformSettingConfig is a configuration with the defaults, plus the given attributes.
func platformSettingConfig(context string, extra map[string]tftypes.Value) map[string]tftypes.Value {
	cfg := map[string]tftypes.Value{
		"context":                        strVal(context),
		"pause_agent_upgrades":           strVal("unlock"),
		"enable_auto_remediation":        boolVal(true),
		"cluster_auto_remediation":       boolVal(false),
		"automatic_cluster_role_binding": boolVal(true),
		"login_banner":                   tfList(loginBannerTf),
	}
	for k, v := range extra {
		cfg[k] = v
	}
	return cfg
}

func platformSettingState(h *resourceHarness, id string, cfg map[string]tftypes.Value) tftypes.Value {
	attrs := map[string]tftypes.Value{"id": strVal(id)}
	if _, ok := cfg["session_timeout"]; !ok && cfg["context"].Equal(strVal("tenant")) {
		attrs["session_timeout"] = intVal(240)
	}
	for k, v := range cfg {
		attrs[k] = v
	}
	return h.value(attrs)
}

const tenantSettingID = "platformsetting-test-tenant-uid"

// projectSettingID is the ID of the settings of the provider's project; the mock client exists once TestMain ran.
func projectSettingID() string {
	return "platformsetting-" + getProviderProjectUID(unitTestMockAPIClient)
}

func TestPlatformSettingSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewPlatformSettingResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_platform_setting", meta.TypeName)

	h := newPlatformSettingHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
	assert.Contains(t, h.schema.Schema.Blocks, "login_banner")
	for _, name := range []string{"context", "session_timeout", "pause_agent_upgrades", "enable_auto_remediation", "cluster_auto_remediation", "automatic_cluster_role_binding"} {
		a := h.schema.Schema.Attributes[name]
		assert.True(t, a.IsOptional() && a.IsComputed(), name)
	}
	for _, name := range []string{"non_fips_addon_pack", "non_fips_features", "non_fips_cluster_import", "pause_agent_upgrades_reapply_trigger"} {
		a := h.schema.Schema.Attributes[name]
		assert.True(t, a.IsOptional() && !a.IsComputed(), name)
	}
}

func TestFIPSConversions(t *testing.T) {
	assert.Equal(t, "nonFipsEnabled", convertFIPSBool(true))
	assert.Equal(t, "nonFipsDisabled", convertFIPSBool(false))
	assert.True(t, convertFIPSString("nonFipsEnabled"))
	assert.False(t, convertFIPSString("nonFipsDisabled"))
	assert.False(t, convertFIPSString("garbage"), "unknown values must not silently equal true")
	assert.False(t, fipsConfigEnabled(nil))
	assert.False(t, fipsConfigEnabled(&models.V1NonFipsConfig{}))
}

func TestValidatePlatformSetting(t *testing.T) {
	noBanner := types.ListValueMust(types.ObjectType{AttrTypes: loginBannerAttrTypes}, nil)
	banner := types.ListValueMust(types.ObjectType{AttrTypes: loginBannerAttrTypes}, []attr.Value{
		types.ObjectValueMust(loginBannerAttrTypes, map[string]attr.Value{"title": types.StringValue("t"), "message": types.StringValue("m")}),
	})
	model := func(ctx, pause, trigger string) platformSettingModel {
		m := platformSettingModel{
			Context:                          types.StringValue(ctx),
			PauseAgentUpgrades:               types.StringValue(pause),
			PauseAgentUpgradesReapplyTrigger: types.StringNull(),
			LoginBanner:                      noBanner,
		}
		if trigger != "" {
			m.PauseAgentUpgradesReapplyTrigger = types.StringValue(trigger)
		}
		return m
	}

	t.Run("project rejects the tenant attributes", func(t *testing.T) {
		withBanner := model("project", "unlock", "")
		withBanner.LoginBanner = banner
		withFIPS := model("project", "unlock", "")
		withFIPS.NonFipsFeatures = types.BoolValue(true)
		for name, tc := range map[string]struct {
			plan       platformSettingModel
			session    bool
			attributes string
		}{
			"session_timeout":                      {model("project", "unlock", ""), true, "session_timeout"},
			"login_banner":                         {withBanner, false, "login_banner"},
			"non_fips_features":                    {withFIPS, false, "non_fips_features"},
			"pause_agent_upgrades_reapply_trigger": {model("project", "lock", reapplyT1), false, "pause_agent_upgrades_reapply_trigger"},
		} {
			err := validatePlatformSetting(tc.plan, platformSettingModel{}, tc.session, true)
			require.Error(t, err, name)
			assert.Contains(t, err.Error(), `"`+tc.attributes+`" is not allowed when context is set to 'project'`, name)
		}
	})

	t.Run("project allows a FIPS attribute set to false", func(t *testing.T) {
		m := model("project", "unlock", "")
		m.NonFipsAddonPack = types.BoolValue(false)
		require.NoError(t, validatePlatformSetting(m, platformSettingModel{}, false, true))
	})

	t.Run("a changed trigger needs lock", func(t *testing.T) {
		err := validatePlatformSetting(model("tenant", "unlock", reapplyT1), model("tenant", "unlock", ""), false, false)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `can only be changed when pause_agent_upgrades is "lock"`)
		require.Error(t, validatePlatformSetting(model("tenant", "unlock", reapplyT1), platformSettingModel{}, false, true), "a new resource")
		require.Error(t, validatePlatformSetting(model("tenant", "unlock", reapplyT2), model("tenant", "lock", reapplyT1), false, false))
		require.NoError(t, validatePlatformSetting(model("tenant", "lock", reapplyT2), model("tenant", "lock", reapplyT1), false, false))
	})

	t.Run("an unchanged leftover trigger is ignored when switching to unlock", func(t *testing.T) {
		require.NoError(t, validatePlatformSetting(model("tenant", "unlock", reapplyT1), model("tenant", "lock", reapplyT1), false, false))
	})

	t.Run("a removed trigger is fine", func(t *testing.T) {
		require.NoError(t, validatePlatformSetting(model("tenant", "unlock", ""), model("tenant", "lock", reapplyT1), false, false))
	})

	t.Run("unknown values are skipped", func(t *testing.T) {
		m := model("tenant", "unlock", "")
		m.PauseAgentUpgradesReapplyTrigger = types.StringUnknown()
		require.NoError(t, validatePlatformSetting(m, platformSettingModel{}, false, true))
	})
}

func modifyPlatformSettingPlan(t *testing.T, h *resourceHarness, config map[string]tftypes.Value, state tftypes.Value) *resource.ModifyPlanResponse {
	t.Helper()
	req := resource.ModifyPlanRequest{
		Config: tfsdk.Config{Schema: h.schema.Schema, Raw: h.value(config)},
		Plan:   tfsdk.Plan{Schema: h.schema.Schema, Raw: h.plan(config)},
		State:  h.tfState(state),
	}
	resp := &resource.ModifyPlanResponse{Plan: req.Plan}
	h.r.(resource.ResourceWithModifyPlan).ModifyPlan(context.Background(), req, resp)
	return resp
}

func TestPlatformSettingModifyPlan(t *testing.T) {
	h := newPlatformSettingHarness(t, nil)
	none := tftypes.NewValue(h.objType, nil)

	t.Run("tenant settings are valid", func(t *testing.T) {
		requireNoResourceDiags(t, modifyPlatformSettingPlan(t, h, platformSettingConfig("tenant", map[string]tftypes.Value{"session_timeout": intVal(60)}), none).Diagnostics)
	})
	t.Run("project with a session timeout", func(t *testing.T) {
		resp := modifyPlatformSettingPlan(t, h, platformSettingConfig("project", map[string]tftypes.Value{"session_timeout": intVal(60)}), none)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), `"session_timeout" is not allowed`)
	})
	t.Run("a session timeout left in state by the tenant context is not an error for a project", func(t *testing.T) {
		// session_timeout is computed: a value Palette reported must not trip the check, only a configured one does.
		state := platformSettingState(h, tenantSettingID, platformSettingConfig("tenant", nil))
		requireNoResourceDiags(t, modifyPlatformSettingPlan(t, h, platformSettingConfig("project", nil), state).Diagnostics)
	})
	t.Run("trigger while unlock", func(t *testing.T) {
		resp := modifyPlatformSettingPlan(t, h, platformSettingConfig("tenant", map[string]tftypes.Value{"pause_agent_upgrades_reapply_trigger": strVal(reapplyT1)}), none)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), `can only be changed when pause_agent_upgrades is "lock"`)
	})
	t.Run("destroy", func(t *testing.T) {
		resp := &resource.ModifyPlanResponse{}
		h.r.(resource.ResourceWithModifyPlan).ModifyPlan(context.Background(), resource.ModifyPlanRequest{
			Plan: tfsdk.Plan{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.objType, nil)},
		}, resp)
		requireNoResourceDiags(t, resp.Diagnostics)
	})
}

func TestPlatformSettingTriggerValidator(t *testing.T) {
	invalid := func(value types.String) bool {
		resp := &validator.StringResponse{}
		rfc3339Validator{}.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("pause_agent_upgrades_reapply_trigger"), ConfigValue: value}, resp)
		return resp.Diagnostics.HasError()
	}
	assert.False(t, invalid(types.StringValue(reapplyT1)))
	assert.False(t, invalid(types.StringNull()))
	assert.False(t, invalid(types.StringUnknown()))
	assert.True(t, invalid(types.StringValue("now")))
	assert.NotEmpty(t, rfc3339Validator{}.Description(context.Background()))
	assert.NotEmpty(t, rfc3339Validator{}.MarkdownDescription(context.Background()))
}

func TestPlatformSettingCreate(t *testing.T) {
	h := newPlatformSettingHarness(t, unitTestMockAPIClient)

	t.Run("tenant", func(t *testing.T) {
		routes.ResetUpgradeSettingsCalls()
		resp := h.create(platformSettingConfig("tenant", map[string]tftypes.Value{
			"session_timeout":         intVal(60),
			"non_fips_addon_pack":     boolVal(true),
			"login_banner":            bannerTf("Welcome", "Login banner message"),
			"pause_agent_upgrades":    strVal("lock"),
			"non_fips_features":       boolVal(false),
			"non_fips_cluster_import": boolVal(true),
		}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, tenantSettingID, attrString(t, resp.State, "id"))
		assert.Equal(t, int64(60), attrInt(t, resp.State, "session_timeout"))
		assert.Equal(t, []string{"lock"}, routes.UpgradeSettingsCalls())
	})

	t.Run("tenant without a session timeout takes the one from Palette", func(t *testing.T) {
		resp := h.create(platformSettingConfig("tenant", nil))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, int64(240), attrInt(t, resp.State, "session_timeout"))
	})

	t.Run("project", func(t *testing.T) {
		routes.ResetUpgradeSettingsCalls()
		resp := h.create(platformSettingConfig("project", nil))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, projectSettingID(), attrString(t, resp.State, "id"))
		assert.True(t, attrIsNull(t, resp.State, "session_timeout"))
		assert.Equal(t, []string{"unlock"}, routes.UpgradeSettingsCalls())
	})

	t.Run("a session timeout out of range", func(t *testing.T) {
		resp := h.create(platformSettingConfig("tenant", map[string]tftypes.Value{"session_timeout": intVal(1 << 40)}))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "out of range for int32")
		assert.True(t, resp.State.Raw.IsNull(), "nothing was created")
	})

	t.Run("API error creates nothing", func(t *testing.T) {
		hn := newPlatformSettingHarness(t, unitTestMockAPINegativeClient)
		for _, ctx := range []string{"tenant", "project"} {
			resp := hn.create(platformSettingConfig(ctx, nil))
			require.True(t, resp.Diagnostics.HasError(), ctx)
			assert.True(t, resp.State.Raw.IsNull(), ctx)
		}
	})
}

func TestPlatformSettingRead(t *testing.T) {
	h := newPlatformSettingHarness(t, unitTestMockAPIClient)

	t.Run("tenant", func(t *testing.T) {
		// Palette reports other values than the state holds: they are refreshed.
		cfg := platformSettingConfig("tenant", map[string]tftypes.Value{
			"session_timeout":                intVal(10),
			"automatic_cluster_role_binding": boolVal(false),
			"pause_agent_upgrades":           strVal("lock"),
			"login_banner":                   bannerTf("Old", "Old message"),
		})
		resp := h.read(platformSettingState(h, tenantSettingID, cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, int64(240), attrInt(t, resp.State, "session_timeout"))
		assert.Equal(t, "unlock", attrString(t, resp.State, "pause_agent_upgrades"))
		var binding, enable types.Bool
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("automatic_cluster_role_binding"), &binding).HasError())
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("enable_auto_remediation"), &enable).HasError())
		assert.True(t, binding.ValueBool())
		assert.True(t, enable.ValueBool())
		var banner types.List
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("login_banner"), &banner).HasError())
		got, ok, _ := firstElement[loginBannerModel](context.Background(), banner)
		require.True(t, ok)
		assert.Equal(t, "Welcome", got.Title.ValueString())
		assert.Equal(t, "Login banner message", got.Message.ValueString())
	})

	t.Run("FIPS settings are only refreshed when enabled in state", func(t *testing.T) {
		cfg := platformSettingConfig("tenant", map[string]tftypes.Value{
			"non_fips_addon_pack": boolVal(true), // Palette reports it disabled
			"non_fips_features":   boolVal(false),
		})
		resp := h.read(platformSettingState(h, tenantSettingID, cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		var pack, features, imports types.Bool
		for name, v := range map[string]*types.Bool{"non_fips_addon_pack": &pack, "non_fips_features": &features, "non_fips_cluster_import": &imports} {
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root(name), v).HasError())
		}
		assert.False(t, pack.IsNull() || pack.ValueBool(), "refreshed to disabled")
		assert.False(t, features.IsNull())
		assert.False(t, features.ValueBool())
		assert.True(t, imports.IsNull(), "not configured, not refreshed")
	})

	t.Run("the trigger is not read from Palette", func(t *testing.T) {
		cfg := platformSettingConfig("tenant", map[string]tftypes.Value{"pause_agent_upgrades": strVal("lock"), "pause_agent_upgrades_reapply_trigger": strVal(reapplyT1)})
		resp := h.read(platformSettingState(h, tenantSettingID, cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, reapplyT1, attrString(t, resp.State, "pause_agent_upgrades_reapply_trigger"))
	})

	t.Run("project", func(t *testing.T) {
		cfg := platformSettingConfig("project", map[string]tftypes.Value{"cluster_auto_remediation": boolVal(true), "enable_auto_remediation": boolVal(false), "automatic_cluster_role_binding": tftypes.NewValue(tftypes.Bool, nil)})
		resp := h.read(platformSettingState(h, projectSettingID(), cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		var enable, cluster types.Bool
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("enable_auto_remediation"), &enable).HasError())
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("cluster_auto_remediation"), &cluster).HasError())
		assert.True(t, enable.ValueBool())
		assert.False(t, cluster.ValueBool())
		assert.True(t, attrIsNull(t, resp.State, "session_timeout"))
		// An imported project has no value for it: the attribute default is used so no change is planned.
		var binding types.Bool
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("automatic_cluster_role_binding"), &binding).HasError())
		assert.False(t, binding.IsNull())
		assert.False(t, binding.ValueBool())
	})

	t.Run("a state without ID is removed", func(t *testing.T) {
		resp := h.read(platformSettingState(h, "", platformSettingConfig("tenant", nil)))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("a null login banner becomes an empty list", func(t *testing.T) {
		cfg := platformSettingConfig("project", nil)
		delete(cfg, "login_banner")
		resp := h.read(platformSettingState(h, projectSettingID(), cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		var banner types.List
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("login_banner"), &banner).HasError())
		assert.False(t, banner.IsNull())
		assert.Empty(t, banner.Elements())
	})
}

func TestPlatformSettingUpdate(t *testing.T) {
	h := newPlatformSettingHarness(t, unitTestMockAPIClient)

	// update plans cfg against the state of old, and returns the pause values sent to Palette.
	update := func(t *testing.T, old, cfg map[string]tftypes.Value) (*resource.UpdateResponse, []string) {
		t.Helper()
		routes.ResetUpgradeSettingsCalls()
		resp := h.update(cfg, platformSettingState(h, tenantSettingID, old))
		requireNoResourceDiags(t, resp.Diagnostics)
		return resp, routes.UpgradeSettingsCalls()
	}
	with := func(pause, trigger string, extra map[string]tftypes.Value) map[string]tftypes.Value {
		cfg := platformSettingConfig("tenant", map[string]tftypes.Value{"pause_agent_upgrades": strVal(pause)})
		if trigger != "" {
			cfg["pause_agent_upgrades_reapply_trigger"] = strVal(trigger)
		}
		for k, v := range extra {
			cfg[k] = v
		}
		return cfg
	}

	t.Run("only the trigger changes: one lock, no unlock", func(t *testing.T) {
		resp, calls := update(t, with("lock", "", nil), with("lock", reapplyT1, nil))
		assert.Equal(t, []string{"lock"}, calls)
		assert.Equal(t, reapplyT1, attrString(t, resp.State, "pause_agent_upgrades_reapply_trigger"))
		assert.Equal(t, tenantSettingID, attrString(t, resp.State, "id"))
	})
	t.Run("trigger changes again: one lock", func(t *testing.T) {
		_, calls := update(t, with("lock", reapplyT1, nil), with("lock", reapplyT2, nil))
		assert.Equal(t, []string{"lock"}, calls)
	})
	t.Run("trigger and unlock to lock together: a single lock", func(t *testing.T) {
		_, calls := update(t, with("unlock", "", nil), with("lock", reapplyT1, nil))
		assert.Equal(t, []string{"lock"}, calls)
	})
	t.Run("other fields change: pause is not re-applied", func(t *testing.T) {
		resp, calls := update(t, with("lock", reapplyT1, nil), with("lock", reapplyT1, map[string]tftypes.Value{"session_timeout": intVal(120)}))
		assert.Empty(t, calls)
		assert.Equal(t, int64(120), attrInt(t, resp.State, "session_timeout"))
	})
	t.Run("same trigger value: no request", func(t *testing.T) {
		_, calls := update(t, with("lock", reapplyT1, nil), with("lock", reapplyT1, nil))
		assert.Empty(t, calls)
	})
	t.Run("trigger removed: no request", func(t *testing.T) {
		_, calls := update(t, with("lock", reapplyT1, nil), with("lock", "", nil))
		assert.Empty(t, calls)
	})
	t.Run("unlock with an unchanged leftover trigger: only the unlock is sent", func(t *testing.T) {
		_, calls := update(t, with("lock", reapplyT1, nil), with("unlock", reapplyT1, nil))
		assert.Equal(t, []string{"unlock"}, calls)
	})
	t.Run("every tenant setting changes", func(t *testing.T) {
		old := with("unlock", "", map[string]tftypes.Value{"automatic_cluster_role_binding": boolVal(false)})
		resp, calls := update(t, old, with("lock", "", map[string]tftypes.Value{
			"session_timeout":                intVal(30),
			"automatic_cluster_role_binding": boolVal(true),
			"login_banner":                   bannerTf("Hi", "There"),
			"cluster_auto_remediation":       boolVal(true),
			"non_fips_addon_pack":            boolVal(true),
			"non_fips_features":              boolVal(true),
			"non_fips_cluster_import":        boolVal(true),
		}))
		assert.Equal(t, []string{"lock"}, calls)
		assert.Equal(t, int64(30), attrInt(t, resp.State, "session_timeout"))
	})
	t.Run("the login banner is removed", func(t *testing.T) {
		_, _ = update(t, with("unlock", "", map[string]tftypes.Value{"login_banner": bannerTf("Hi", "There")}), with("unlock", "", nil))
	})
	t.Run("project", func(t *testing.T) {
		routes.ResetUpgradeSettingsCalls()
		resp := h.update(platformSettingConfig("project", map[string]tftypes.Value{"cluster_auto_remediation": boolVal(true), "pause_agent_upgrades": strVal("lock")}),
			platformSettingState(h, projectSettingID(), platformSettingConfig("project", nil)))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, []string{"lock"}, routes.UpgradeSettingsCalls())
		assert.Equal(t, projectSettingID(), attrString(t, resp.State, "id"))
	})
	t.Run("a session timeout out of range keeps the prior state", func(t *testing.T) {
		state := platformSettingState(h, tenantSettingID, with("unlock", "", nil))
		resp := h.update(with("unlock", "", map[string]tftypes.Value{"session_timeout": intVal(1 << 40)}), state)
		require.True(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.Equal(state), "the prior state is kept")
	})
}

func TestPlatformSettingUpdateFailedKeepsPriorState(t *testing.T) {
	h := newPlatformSettingHarness(t, unitTestMockAPINegativeClient)
	cfg := platformSettingConfig("tenant", map[string]tftypes.Value{"pause_agent_upgrades": strVal("lock"), "pause_agent_upgrades_reapply_trigger": strVal(reapplyT2)})
	oldCfg := platformSettingConfig("tenant", map[string]tftypes.Value{"pause_agent_upgrades": strVal("lock"), "pause_agent_upgrades_reapply_trigger": strVal(reapplyT1)})
	state := platformSettingState(h, tenantSettingID, oldCfg)

	resp := h.update(cfg, state)
	require.True(t, resp.Diagnostics.HasError(), "the negative server rejects the request")
	// What Terraform saves after the failed apply: the old trigger, so the next plan retries.
	assert.True(t, resp.State.Raw.Equal(state))
	assert.Equal(t, reapplyT1, attrString(t, resp.State, "pause_agent_upgrades_reapply_trigger"))
}

func TestPlatformSettingDelete(t *testing.T) {
	h := newPlatformSettingHarness(t, unitTestMockAPIClient)

	t.Run("tenant resets to the defaults", func(t *testing.T) {
		routes.ResetUpgradeSettingsCalls()
		cfg := platformSettingConfig("tenant", map[string]tftypes.Value{"non_fips_features": boolVal(true), "pause_agent_upgrades": strVal("lock")})
		resp := h.delete(platformSettingState(h, tenantSettingID, cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, []string{"unlock"}, routes.UpgradeSettingsCalls())
	})
	t.Run("project resets to the defaults", func(t *testing.T) {
		routes.ResetUpgradeSettingsCalls()
		resp := h.delete(platformSettingState(h, projectSettingID(), platformSettingConfig("project", nil)))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, []string{"unlock"}, routes.UpgradeSettingsCalls())
	})
	t.Run("API error", func(t *testing.T) {
		hn := newPlatformSettingHarness(t, unitTestMockAPINegativeClient)
		for _, ctx := range []string{"tenant", "project"} {
			require.True(t, hn.delete(platformSettingState(hn, tenantSettingID, platformSettingConfig(ctx, nil))).Diagnostics.HasError(), ctx)
		}
	})
}

func TestPlatformSettingImport(t *testing.T) {
	h := newPlatformSettingHarness(t, unitTestMockAPIClient)

	t.Run("invalid ID", func(t *testing.T) {
		require.True(t, h.importState("no-separator").Diagnostics.HasError(), "the import ID is <id>:<tenant|project>")
	})
	t.Run("tenant", func(t *testing.T) {
		resp := h.importState("test-tenant-uid:tenant")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "tenant", attrString(t, resp.State, "context"))
		assert.Equal(t, tenantSettingID, attrString(t, resp.State, "id"))
	})
	t.Run("tenant with the prefixed ID", func(t *testing.T) {
		requireNoResourceDiags(t, h.importState(tenantSettingID+":tenant").Diagnostics)
	})
	t.Run("another tenant", func(t *testing.T) {
		require.True(t, h.importState("not-the-tenant:tenant").Diagnostics.HasError())
	})
	t.Run("project", func(t *testing.T) {
		resp := h.importState(getProviderProjectUID(unitTestMockAPIClient) + ":project")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "project", attrString(t, resp.State, "context"))
		assert.Equal(t, "platformsetting-"+getProviderProjectUID(unitTestMockAPIClient), attrString(t, resp.State, "id"))
	})
	t.Run("another project than the provider's", func(t *testing.T) {
		require.True(t, h.importState("other-project-uid:project").Diagnostics.HasError())
	})
	t.Run("API error", func(t *testing.T) {
		hn := newPlatformSettingHarness(t, unitTestMockAPINegativeClient)
		require.True(t, hn.importState(getProviderProjectUID(unitTestMockAPINegativeClient)+":project").Diagnostics.HasError())
	})
}
