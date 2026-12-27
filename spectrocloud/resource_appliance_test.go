package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newApplianceHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewApplianceResource(), meta)
}

// applianceConfig is a configuration with every defaulted attribute resolved, like a plan.
func applianceConfig(override map[string]tftypes.Value) map[string]tftypes.Value {
	cfg := map[string]tftypes.Value{
		"uid":                         strVal("test-edge-host-id"),
		"arch_type":                   strVal("amd64"),
		"remote_shell":                strVal("enabled"),
		"temporary_shell_credentials": strVal("enabled"),
		"tags":                        mapOfStringsVal(map[string]string{"type": "test"}),
	}
	for k, v := range override {
		cfg[k] = v
	}
	return cfg
}

func applianceState(h *resourceHarness, override map[string]tftypes.Value) tftypes.Value {
	attrs := applianceConfig(nil)
	attrs["id"] = strVal("test-edge-host-id")
	for k, v := range override {
		attrs[k] = v
	}
	return h.value(attrs)
}

func TestApplianceSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewApplianceResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_appliance", meta.TypeName)

	h := newApplianceHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
	assert.True(t, h.schema.Schema.Attributes["pairing_key"].GetDeprecationMessage() != "")
	for _, name := range []string{"remote_shell", "temporary_shell_credentials"} {
		assert.True(t, h.schema.Schema.Attributes[name].IsComputed(), name)
		for value, ok := range map[string]bool{"enabled": true, "disabled": true, "on": false, "": false} {
			assert.Equal(t, ok, stringAttributeValid(t, h, name, value), name+"="+value)
		}
	}
	for value, ok := range map[string]bool{"amd64": true, "arm64": true, "x86": false} {
		assert.Equal(t, ok, stringAttributeValid(t, h, "arch_type", value), value)
	}
}

func TestApplianceModifyPlan(t *testing.T) {
	h := newApplianceHarness(t, nil)
	modify := func(remote, temp tftypes.Value) *resource.ModifyPlanResponse {
		plan := tfsdk.Plan{Schema: h.schema.Schema, Raw: h.value(applianceConfig(map[string]tftypes.Value{"remote_shell": remote, "temporary_shell_credentials": temp}))}
		resp := &resource.ModifyPlanResponse{Plan: plan}
		h.r.(resource.ResourceWithModifyPlan).ModifyPlan(context.Background(), resource.ModifyPlanRequest{Plan: plan}, resp)
		return resp
	}
	assert.False(t, modify(strVal("enabled"), strVal("enabled")).Diagnostics.HasError())
	assert.False(t, modify(strVal("disabled"), strVal("disabled")).Diagnostics.HasError())
	assert.False(t, modify(strVal("enabled"), strVal("disabled")).Diagnostics.HasError())
	resp := modify(strVal("disabled"), strVal("enabled"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "temporary_shell_credentials can only be set to 'enabled' when remote_shell is also enabled")

	t.Run("unknown values are not checked", func(t *testing.T) {
		unknown := tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
		assert.False(t, modify(unknown, strVal("enabled")).Diagnostics.HasError())
	})
	t.Run("destroy", func(t *testing.T) {
		resp := &resource.ModifyPlanResponse{}
		h.r.(resource.ResourceWithModifyPlan).ModifyPlan(context.Background(), resource.ModifyPlanRequest{
			Plan: tfsdk.Plan{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.objType, nil)},
		}, resp)
		assert.False(t, resp.Diagnostics.HasError())
	})
}

func TestReplaceWhenWaitChanges(t *testing.T) {
	h := newApplianceHarness(t, nil)
	run := func(hasState bool, state, plan types.Bool) bool {
		stateRaw := tftypes.NewValue(h.objType, nil)
		if hasState {
			stateRaw = h.value(nil)
		}
		req := planmodifier.BoolRequest{
			State:      tfsdk.State{Schema: h.schema.Schema, Raw: stateRaw},
			Plan:       tfsdk.Plan{Schema: h.schema.Schema, Raw: h.value(nil)},
			StateValue: state,
			PlanValue:  plan,
		}
		resp := &planmodifier.BoolResponse{PlanValue: plan}
		replaceWhenWaitChanges{}.PlanModifyBool(context.Background(), req, resp)
		return resp.RequiresReplace
	}
	assert.False(t, run(true, types.BoolNull(), types.BoolNull()))
	assert.False(t, run(true, types.BoolValue(false), types.BoolNull()), "an unset wait is false")
	assert.False(t, run(true, types.BoolNull(), types.BoolValue(false)))
	assert.True(t, run(true, types.BoolValue(false), types.BoolValue(true)))
	assert.True(t, run(true, types.BoolValue(true), types.BoolNull()))
	assert.False(t, run(false, types.BoolNull(), types.BoolValue(true)), "create")
	assert.False(t, run(true, types.BoolValue(false), types.BoolUnknown()), "unknown")
	assert.NotEmpty(t, replaceWhenWaitChanges{}.Description(context.Background()))
	assert.NotEmpty(t, replaceWhenWaitChanges{}.MarkdownDescription(context.Background()))
}

func TestApplianceCreate(t *testing.T) {
	h := newApplianceHarness(t, unitTestMockAPIClient)
	resp := h.create(applianceConfig(nil))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-edge-host-id", attrString(t, resp.State, "id"))
	assert.Equal(t, "enabled", attrString(t, resp.State, "remote_shell"))

	t.Run("without tags", func(t *testing.T) {
		cfg := applianceConfig(nil)
		delete(cfg, "tags")
		resp := h.create(cfg)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-edge-host-id", attrString(t, resp.State, "id"))
	})
	t.Run("API error", func(t *testing.T) {
		hn := newApplianceHarness(t, unitTestMockAPINegativeClient)
		resp := hn.create(applianceConfig(nil))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Operation not allowed")
	})
}

func TestApplianceRead(t *testing.T) {
	h := newApplianceHarness(t, unitTestMockAPIClient)
	resp := h.read(applianceState(h, map[string]tftypes.Value{
		"remote_shell": strVal("enabled"),
		"tags":         tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, nil),
	}))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.NotEmpty(t, attrString(t, resp.State, "id"))
	assert.Equal(t, attrString(t, resp.State, "id"), attrString(t, resp.State, "uid"))
	assert.Equal(t, "disabled", attrString(t, resp.State, "remote_shell"))
	assert.Equal(t, "disabled", attrString(t, resp.State, "temporary_shell_credentials"))
	assert.Equal(t, "amd64", attrString(t, resp.State, "arch_type"))
	var tags map[string]string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("tags"), &tags).HasError())
	assert.Equal(t, map[string]string{"type": "test"}, tags)

	t.Run("API error", func(t *testing.T) {
		hn := newApplianceHarness(t, unitTestMockAPINegativeClient)
		resp := hn.read(applianceState(hn, nil))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "No edge host found")
	})
	t.Run("nothing to read without an ID", func(t *testing.T) {
		resp := h.read(h.value(applianceConfig(map[string]tftypes.Value{"uid": strVal("")})))
		requireNoResourceDiags(t, resp.Diagnostics)
	})
}

func TestFlattenApplianceTags(t *testing.T) {
	ctx := context.Background()
	empty, _ := stringMapValue(ctx, map[string]string{})
	got, diags := flattenApplianceTags(ctx, types.MapNull(types.StringType), nil)
	requireNoResourceDiags(t, diags)
	assert.True(t, got.IsNull())
	got, _ = flattenApplianceTags(ctx, empty, map[string]string{})
	assert.False(t, got.IsNull(), "an empty map in the configuration is kept")
	assert.Empty(t, got.Elements())
	got, _ = flattenApplianceTags(ctx, empty, map[string]string{"a": "b"})
	assert.Len(t, got.Elements(), 1)
}

func TestApplianceUpdate(t *testing.T) {
	h := newApplianceHarness(t, unitTestMockAPIClient)
	prior := applianceState(h, map[string]tftypes.Value{
		"remote_shell":                strVal("disabled"),
		"temporary_shell_credentials": strVal("disabled"),
		"tags":                        mapOfStringsVal(map[string]string{"old": "tag"}),
	})
	resp := h.update(applianceConfig(nil), prior)
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "enabled", attrString(t, resp.State, "remote_shell"))
	assert.Equal(t, "test-edge-host-id", attrString(t, resp.State, "id"))

	t.Run("nothing changed", func(t *testing.T) {
		resp := h.update(applianceConfig(nil), applianceState(h, nil))
		requireNoResourceDiags(t, resp.Diagnostics)
	})
	t.Run("tags removed", func(t *testing.T) {
		cfg := applianceConfig(nil)
		delete(cfg, "tags")
		resp := h.update(cfg, applianceState(h, nil))
		requireNoResourceDiags(t, resp.Diagnostics)
	})
}

func TestApplianceDelete(t *testing.T) {
	h := newApplianceHarness(t, unitTestMockAPIClient)
	requireNoResourceDiags(t, h.delete(applianceState(h, nil)).Diagnostics)
	hn := newApplianceHarness(t, unitTestMockAPINegativeClient)
	resp := hn.delete(applianceState(hn, nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "No edge host found")
}

func TestApplianceImport(t *testing.T) {
	h := newApplianceHarness(t, unitTestMockAPIClient)
	t.Run("empty ID", func(t *testing.T) {
		resp := h.importState("")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "appliance import ID or name is required")
	})
	t.Run("by UID", func(t *testing.T) {
		resp := h.importState("test-appliance-id")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.NotEmpty(t, attrString(t, resp.State, "id"))
		assert.Equal(t, attrString(t, resp.State, "id"), attrString(t, resp.State, "uid"))
		assert.True(t, attrIsNull(t, resp.State, "wait"), "wait is left unset")
	})
	t.Run("API error", func(t *testing.T) {
		hn := newApplianceHarness(t, unitTestMockAPINegativeClient)
		hn2 := hn.importState("test-appliance-id")
		// The negative mock answers 404 for the UID, so the name lookup follows and fails too.
		require.True(t, hn2.Diagnostics.HasError())
	})
}

func TestApplianceStateRefreshFunc(t *testing.T) {
	c := getV1ClientWithResourceContext(unitTestMockAPIClient, "project")
	obj, state, err := applianceStateRefreshFunc(c, "test")()
	require.NoError(t, err)
	assert.NotNil(t, obj)
	assert.Equal(t, "ready_healthy", state)

	cn := getV1ClientWithResourceContext(unitTestMockAPINegativeClient, "project")
	obj, _, err = applianceStateRefreshFunc(cn, "test")()
	require.Error(t, err)
	assert.Nil(t, obj)
}

func TestFlattenApplianceTunnelConfig(t *testing.T) {
	remoteShell, tempCreds := flattenApplianceTunnelConfig(nil)
	assert.Equal(t, "disabled", remoteShell)
	assert.Equal(t, "disabled", tempCreds)

	enabled := "enabled"
	spec := &models.V1EdgeHostDeviceSpec{
		TunnelConfig: &models.V1SpectroTunnelConfig{
			RemoteSSH:         &enabled,
			RemoteSSHTempUser: &enabled,
		},
	}
	remoteShell, tempCreds = flattenApplianceTunnelConfig(spec)
	assert.Equal(t, "enabled", remoteShell)
	assert.Equal(t, "enabled", tempCreds)
}

func TestFlattenApplianceArchType(t *testing.T) {
	assert.Equal(t, "amd64", flattenApplianceArchType(nil))
	arm := "arm64"
	assert.Equal(t, "arm64", flattenApplianceArchType(&models.V1EdgeHostDevice{
		Spec: &models.V1EdgeHostDeviceSpec{Device: &models.V1DeviceSpec{ArchType: &arm}},
	}))
}

func TestApplianceTags(t *testing.T) {
	ctx := context.Background()
	got, diags := applianceTags(ctx, types.MapNull(types.StringType))
	requireNoResourceDiags(t, diags)
	assert.Empty(t, got)

	m, _ := stringMapValue(ctx, map[string]string{"a": "b", "empty": "", "keep": "spectro__tag"})
	got, diags = applianceTags(ctx, m)
	requireNoResourceDiags(t, diags)
	assert.Equal(t, map[string]string{"a": "b", "empty": "spectro__tag", "keep": "spectro__tag"}, got)

	assert.True(t, equalStringMaps(map[string]string{"a": "b"}, map[string]string{"a": "b"}))
	assert.False(t, equalStringMaps(map[string]string{"a": "b"}, map[string]string{"a": "c"}))
	assert.False(t, equalStringMaps(map[string]string{"a": "b"}, map[string]string{"c": "b"}))
	assert.False(t, equalStringMaps(map[string]string{"a": "b"}, nil))
}

func TestToApplianceEntityAndMeta(t *testing.T) {
	entity := toApplianceEntity(applianceModel{
		UID:        types.StringValue("host-1"),
		ArchType:   types.StringValue("arm64"),
		PairingKey: types.StringValue("key"),
	}, map[string]string{"a": "b"})
	assert.Equal(t, "host-1", entity.Metadata.UID)
	assert.Equal(t, "host-1", entity.Metadata.Name)
	assert.Equal(t, map[string]string{"a": "b"}, entity.Metadata.Labels)
	assert.Equal(t, models.V1ArchType("arm64"), *entity.Spec.ArchType)
	assert.Equal(t, "key", entity.Spec.HostPairingKey.String())

	entity = toApplianceEntity(applianceModel{UID: types.StringValue("host-2")}, nil)
	assert.Equal(t, models.V1ArchType("amd64"), *entity.Spec.ArchType, "amd64 is the default")

	meta := toApplianceMeta("host-1", map[string]string{"a": "b"})
	assert.Equal(t, "host-1", meta.Metadata.UID)
	assert.Equal(t, map[string]string{"a": "b"}, meta.Metadata.Labels)
	assert.Nil(t, toApplianceMeta("host-1", nil).Metadata)
}
