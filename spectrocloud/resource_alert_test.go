package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newAlertHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewAlertResource(), meta)
}

func alertHTTPValue(h *resourceHarness, method, url, body string, headers map[string]string) tftypes.Value {
	elem := h.objType.AttributeTypes["http"].(tftypes.List).ElementType
	hdrs := map[string]tftypes.Value{}
	for k, v := range headers {
		hdrs[k] = strVal(v)
	}
	headerValue := tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, nil)
	if headers != nil {
		headerValue = tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, hdrs)
	}
	return tftypes.NewValue(tftypes.List{ElementType: elem}, []tftypes.Value{
		tfObjectOf(elem.(tftypes.Object).AttributeTypes, map[string]tftypes.Value{
			"method": strVal(method), "url": strVal(url), "body": strVal(body), "headers": headerValue,
		}),
	})
}

// alertConfig mirrors the project served by tests/mockApiServer/routes/mockProjects.go: an email
// and an http channel, which Palette reports as an alert of the empty (auto-detect) type.
func alertConfig(h *resourceHarness) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"project":         strVal("Default"),
		"component":       strVal("ClusterHealth"),
		"type":            strVal(""),
		"is_active":       boolVal(true),
		"alert_all_users": boolVal(false),
		"identifiers":     setOfStrings("testuser1@spectrocloud.com", "testuser2@spectrocloud.com"),
		"http":            alertHTTPValue(h, "POST", "https://www.openhook.com/spc/notify", "{ \"text\": \"{{message}}\" }", map[string]string{"tag": "Health"}),
	}
}

func alertState(h *resourceHarness, override map[string]tftypes.Value) tftypes.Value {
	attrs := alertConfig(h)
	attrs["id"] = strVal("testprojectuid:ClusterHealth")
	for k, v := range override {
		attrs[k] = v
	}
	return h.value(attrs)
}

func alertModelFrom(t *testing.T, h *resourceHarness, config map[string]tftypes.Value) alertModel {
	t.Helper()
	var m alertModel
	requireNoResourceDiags(t, h.tfState(h.value(config)).Get(context.Background(), &m))
	return m
}

func TestAlertSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewAlertResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_alert", meta.TypeName)

	h := newAlertHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version)
	for _, name := range []string{"status", "http", "timeouts"} {
		assert.Contains(t, h.schema.Schema.Blocks, name)
	}
	for value, ok := range map[string]bool{"ClusterHealth": true, "Other": false} {
		assert.Equal(t, ok, stringAttributeValid(t, h, "component", value), value)
	}
	for value, ok := range map[string]bool{"": true, "email": true, "http": true, "sms": false} {
		assert.Equal(t, ok, stringAttributeValid(t, h, "type", value), value)
	}
}

func TestEmailAddressValidator(t *testing.T) {
	for value, ok := range map[string]bool{"good@example.com": true, "not-an-email": false} {
		resp := &validator.StringResponse{}
		emailAddressValidator{}.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("identifiers"), ConfigValue: types.StringValue(value)}, resp)
		assert.Equal(t, ok, !resp.Diagnostics.HasError(), value)
	}
	// Null and unknown values are not validated.
	for _, v := range []types.String{types.StringNull(), types.StringUnknown()} {
		resp := &validator.StringResponse{}
		emailAddressValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: v}, resp)
		assert.False(t, resp.Diagnostics.HasError())
	}
	v := emailAddressValidator{}
	assert.NotEmpty(t, v.Description(context.Background()))
	assert.NotEmpty(t, v.MarkdownDescription(context.Background()))
}

func TestToAlertChannels(t *testing.T) {
	ctx := context.Background()
	h := newAlertHarness(t, nil)

	t.Run("auto-detect creates email and http", func(t *testing.T) {
		channels, diags := toAlertChannels(ctx, alertModelFrom(t, h, alertConfig(h)))
		requireNoResourceDiags(t, diags)
		require.Len(t, channels, 2)
		assert.Equal(t, "email", channels[0].Type)
		assert.True(t, channels[0].IsActive)
		assert.ElementsMatch(t, []string{"testuser1@spectrocloud.com", "testuser2@spectrocloud.com"}, channels[0].Identifiers)
		assert.Equal(t, "http", channels[1].Type)
		assert.Equal(t, "POST", channels[1].HTTP.Method)
		assert.Equal(t, map[string]string{"tag": "Health"}, channels[1].HTTP.Headers)
	})
	t.Run("email only", func(t *testing.T) {
		cfg := alertConfig(h)
		cfg["type"] = strVal("email")
		channels, _ := toAlertChannels(ctx, alertModelFrom(t, h, cfg))
		require.Len(t, channels, 1)
		assert.Equal(t, "email", channels[0].Type)
	})
	t.Run("http only without headers", func(t *testing.T) {
		cfg := alertConfig(h)
		cfg["type"] = strVal("http")
		cfg["http"] = alertHTTPValue(h, "GET", "https://x", "b", nil)
		channels, _ := toAlertChannels(ctx, alertModelFrom(t, h, cfg))
		require.Len(t, channels, 1)
		assert.Empty(t, channels[0].HTTP.Headers)
		assert.NotNil(t, channels[0].HTTP.Headers)
	})
	t.Run("alert all users without identifiers", func(t *testing.T) {
		cfg := alertConfig(h)
		delete(cfg, "identifiers")
		delete(cfg, "http")
		cfg["alert_all_users"] = boolVal(true)
		channels, _ := toAlertChannels(ctx, alertModelFrom(t, h, cfg))
		require.Len(t, channels, 1)
		assert.True(t, channels[0].AlertAllUsers)
		assert.Nil(t, channels[0].Identifiers)
	})
	t.Run("nothing configured", func(t *testing.T) {
		cfg := alertConfig(h)
		delete(cfg, "identifiers")
		delete(cfg, "http")
		channels, _ := toAlertChannels(ctx, alertModelFrom(t, h, cfg))
		assert.Empty(t, channels)
	})
}

func TestAlertCreate(t *testing.T) {
	h := newAlertHarness(t, unitTestMockAPIClient)
	resp := h.create(alertConfig(h))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "testprojectuid:ClusterHealth", attrString(t, resp.State, "id"))

	t.Run("nothing to alert", func(t *testing.T) {
		cfg := alertConfig(h)
		delete(cfg, "identifiers")
		delete(cfg, "http")
		resp := h.create(cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "at least one of")
	})
	t.Run("project name is required", func(t *testing.T) {
		cfg := alertConfig(h)
		cfg["project"] = strVal("")
		require.True(t, h.create(cfg).Diagnostics.HasError())
	})
	t.Run("API error", func(t *testing.T) {
		hn := newAlertHarness(t, unitTestMockAPINegativeClient)
		require.True(t, hn.create(alertConfig(hn)).Diagnostics.HasError())
	})
}

func TestAlertRead(t *testing.T) {
	h := newAlertHarness(t, unitTestMockAPIClient)
	t.Run("refreshes from Palette", func(t *testing.T) {
		resp := h.read(alertState(h, map[string]tftypes.Value{
			"is_active":   boolVal(false),
			"identifiers": setOfStrings("old@example.com"),
		}))
		requireNoResourceDiags(t, resp.Diagnostics)
		var m alertModel
		requireNoResourceDiags(t, resp.State.Get(context.Background(), &m))
		assert.True(t, m.IsActive.ValueBool())
		assert.Equal(t, "", m.Type.ValueString(), "email and http together are the auto-detect type")
		assert.ElementsMatch(t, []string{"testuser1@spectrocloud.com", "testuser2@spectrocloud.com"}, attrStrings(t, resp.State, "identifiers"))
		httpElem, ok, _ := firstElement[alertHTTPModel](context.Background(), m.HTTP)
		require.True(t, ok)
		assert.Equal(t, "https://www.openhook.com/spc/notify", httpElem.URL.ValueString())
		assert.Len(t, httpElem.Headers.Elements(), 1)
	})
	t.Run("an empty project keeps the state", func(t *testing.T) {
		resp := h.read(alertState(h, map[string]tftypes.Value{"project": strVal("")}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "testprojectuid:ClusterHealth", attrString(t, resp.State, "id"))
	})
	t.Run("an unknown project keeps the state", func(t *testing.T) {
		resp := h.read(alertState(h, map[string]tftypes.Value{"project": strVal("no-such-project")}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "testprojectuid:ClusterHealth", attrString(t, resp.State, "id"))
	})
	t.Run("another component is gone", func(t *testing.T) {
		resp := h.read(alertState(h, map[string]tftypes.Value{"component": strVal("Other")}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("API error keeps the state", func(t *testing.T) {
		hn := newAlertHarness(t, unitTestMockAPINegativeClient)
		resp := hn.read(alertState(hn, nil))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "testprojectuid:ClusterHealth", attrString(t, resp.State, "id"))
	})
}

func TestAlertUpdateAndDelete(t *testing.T) {
	h := newAlertHarness(t, unitTestMockAPIClient)
	cfg := alertConfig(h)
	cfg["is_active"] = boolVal(false)
	resp := h.update(cfg, alertState(h, nil))
	requireNoResourceDiags(t, resp.Diagnostics)
	var m alertModel
	requireNoResourceDiags(t, resp.State.Get(context.Background(), &m))
	assert.False(t, m.IsActive.ValueBool())
	assert.Equal(t, "testprojectuid:ClusterHealth", m.ID.ValueString())

	requireNoResourceDiags(t, h.delete(alertState(h, nil)).Diagnostics)

	t.Run("failure", func(t *testing.T) {
		hn := newAlertHarness(t, unitTestMockAPINegativeClient)
		failed := hn.update(cfg, alertState(hn, nil))
		require.True(t, failed.Diagnostics.HasError())
		var kept alertModel
		requireNoResourceDiags(t, failed.State.Get(context.Background(), &kept))
		assert.True(t, kept.IsActive.ValueBool(), "a failed update keeps the prior state")
		require.True(t, hn.delete(alertState(hn, nil)).Diagnostics.HasError())
	})
}

func TestAlertImport(t *testing.T) {
	h := newAlertHarness(t, unitTestMockAPIClient)
	t.Run("invalid ID", func(t *testing.T) {
		resp := h.importState("missing-component")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "invalid import ID format")
	})
	t.Run("unsupported component", func(t *testing.T) {
		resp := h.importState("testprojectuid:NodeHealth")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Only 'ClusterHealth' is supported")
	})
	t.Run("project UID", func(t *testing.T) {
		resp := h.importState("testprojectuid:ClusterHealth")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "Default", attrString(t, resp.State, "project"))
		assert.Equal(t, "ClusterHealth", attrString(t, resp.State, "component"))
		assert.Equal(t, "testprojectuid:ClusterHealth", attrString(t, resp.State, "id"))
	})
	t.Run("project name", func(t *testing.T) {
		resp := h.importState("Default:ClusterHealth")
		if !resp.Diagnostics.HasError() {
			assert.Equal(t, "Default", attrString(t, resp.State, "project"))
		}
	})
	t.Run("API error", func(t *testing.T) {
		hn := newAlertHarness(t, unitTestMockAPINegativeClient)
		require.True(t, hn.importState("testprojectuid:ClusterHealth").Diagnostics.HasError())
	})
}
