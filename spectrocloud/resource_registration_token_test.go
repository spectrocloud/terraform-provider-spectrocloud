package spectrocloud

import (
	"context"
	"testing"
	"time"

	"github.com/go-openapi/strfmt"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newRegistrationTokenHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewRegistrationTokenResource(), meta)
}

// registrationTokenConfig mirrors the fixture served by
// tests/mockApiServer/routes/mockRegistrationToken.go, so a Create → Read round trip has no drift.
func registrationTokenConfig() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"name":        strVal("test-reg-token"),
		"description": strVal("mock registration token"),
		"project_uid": strVal("test-project-uid"),
		"expiry_date": strVal("2030-01-01"),
		"status":      strVal("active"),
	}
}

func registrationTokenState(h *resourceHarness, override map[string]tftypes.Value) tftypes.Value {
	attrs := registrationTokenConfig()
	attrs["id"] = strVal("test-reg-token-uid")
	attrs["token"] = strVal("eyJfake.reg.token")
	for k, v := range override {
		attrs[k] = v
	}
	return h.value(attrs)
}

func TestRegistrationTokenSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewRegistrationTokenResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_registration_token", meta.TypeName)

	h := newRegistrationTokenHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
	assert.True(t, h.schema.Schema.Attributes["token"].IsSensitive())
	assert.True(t, h.schema.Schema.Attributes["token"].IsComputed())
	assert.True(t, h.schema.Schema.Attributes["name"].IsRequired())
	assert.True(t, h.schema.Schema.Attributes["expiry_date"].IsRequired())
}

func TestStateConvertBool(t *testing.T) {
	assert.Equal(t, "active", StateConvertBool(true))
	assert.Equal(t, "inactive", StateConvertBool(false))
}

func TestStateConvertString(t *testing.T) {
	assert.True(t, stateConvertString("active"))
	assert.False(t, stateConvertString("inactive"))
	assert.False(t, stateConvertString(""), "unknown state is not active")
	assert.False(t, stateConvertString("Active"), "match is case-sensitive")
}

func registrationTokenModelFixture() registrationTokenModel {
	return registrationTokenModel{
		Name:        types.StringValue("test-reg-token"),
		Description: types.StringValue("mock registration token"),
		ProjectUID:  types.StringValue("test-project-uid"),
		ExpiryDate:  types.StringValue("2030-01-01"),
		Status:      types.StringValue("active"),
	}
}

func TestToRegistrationTokenCreate(t *testing.T) {
	t.Run("valid input builds entity", func(t *testing.T) {
		got, err := toRegistrationTokenCreate(registrationTokenModelFixture())
		require.NoError(t, err)
		assert.Equal(t, "test-reg-token", got.Metadata.Name)
		assert.Equal(t, "mock registration token", got.Metadata.Annotations["description"])
		assert.Equal(t, "test-project-uid", got.Spec.DefaultProjectUID)

		want, err := time.Parse("2006-01-02", "2030-01-01")
		require.NoError(t, err)
		assert.Equal(t, want, time.Time(strfmt.DateTime(got.Spec.Expiry)))
	})

	t.Run("bad expiry_date propagates parse error", func(t *testing.T) {
		m := registrationTokenModelFixture()
		m.ExpiryDate = types.StringValue("not-a-date")
		_, err := toRegistrationTokenCreate(m)
		require.Error(t, err)
	})
}

func TestToRegistrationTokenUpdate(t *testing.T) {
	got, err := toRegistrationTokenUpdate(registrationTokenModelFixture(), "test-reg-token-uid")
	require.NoError(t, err)
	assert.Equal(t, "test-reg-token-uid", got.Metadata.UID)
	assert.Equal(t, "test-reg-token", got.Metadata.Name)
	assert.Equal(t, "mock registration token", got.Metadata.Annotations["description"])
	assert.Equal(t, "test-project-uid", got.Spec.DefaultProjectUID)

	m := registrationTokenModelFixture()
	m.ExpiryDate = types.StringValue("2030-13-45")
	_, err = toRegistrationTokenUpdate(m, "uid")
	require.Error(t, err)
}

func TestFlattenRegistrationToken(t *testing.T) {
	expiry, err := time.Parse("2006-01-02", "2030-01-01")
	require.NoError(t, err)
	in := &models.V1EdgeToken{
		Metadata: &models.V1ObjectMeta{Name: "flatten-name", Annotations: map[string]string{"description": "flatten-desc"}},
		Spec: &models.V1EdgeTokenSpec{
			Expiry:         models.V1Time(strfmt.DateTime(expiry)),
			Token:          "flatten-token-value",
			DefaultProject: &models.V1EdgeTokenProject{UID: "flatten-project-uid", Name: "Default"},
		},
		Status: &models.V1EdgeTokenStatus{IsActive: false},
	}

	var m registrationTokenModel
	flattenRegistrationToken(&m, in)
	assert.Equal(t, "flatten-name", m.Name.ValueString())
	assert.Equal(t, "flatten-desc", m.Description.ValueString())
	assert.Equal(t, "flatten-project-uid", m.ProjectUID.ValueString())
	assert.Equal(t, "2030-01-01", m.ExpiryDate.ValueString())
	assert.Equal(t, "flatten-token-value", m.Token.ValueString())
	assert.Equal(t, "inactive", m.Status.ValueString())

	t.Run("an unset description and project stay as they were", func(t *testing.T) {
		bare := &models.V1EdgeToken{Metadata: &models.V1ObjectMeta{Name: "n"}, Spec: &models.V1EdgeTokenSpec{}, Status: &models.V1EdgeTokenStatus{IsActive: true}}

		kept := registrationTokenModel{Description: types.StringValue("old"), ProjectUID: types.StringValue("old-project")}
		flattenRegistrationToken(&kept, bare)
		assert.Equal(t, "old", kept.Description.ValueString())
		assert.Equal(t, "old-project", kept.ProjectUID.ValueString())
		assert.Equal(t, "active", kept.Status.ValueString())

		// After an import there is nothing in state, which matches the "" default.
		var imported registrationTokenModel
		flattenRegistrationToken(&imported, bare)
		assert.Equal(t, "", imported.Description.ValueString())
		assert.False(t, imported.Description.IsNull())
		assert.Equal(t, "", imported.ProjectUID.ValueString())
		assert.False(t, imported.ProjectUID.IsNull())
	})
}

func TestRegistrationTokenCreate(t *testing.T) {
	h := newRegistrationTokenHarness(t, unitTestMockAPIClient)
	resp := h.create(registrationTokenConfig())
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-reg-token-uid", attrString(t, resp.State, "id"))
	assert.Equal(t, "test-reg-token", attrString(t, resp.State, "name"))
	assert.Equal(t, "active", attrString(t, resp.State, "status"))
}

func TestRegistrationTokenCreateErrors(t *testing.T) {
	h := newRegistrationTokenHarness(t, unitTestMockAPINegativeClient)

	t.Run("API error", func(t *testing.T) {
		resp := h.create(registrationTokenConfig())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "already exists")
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("invalid expiry date", func(t *testing.T) {
		cfg := registrationTokenConfig()
		cfg["expiry_date"] = strVal("2030-99-99")
		resp := h.create(cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
}

func TestRegistrationTokenRead(t *testing.T) {
	t.Run("refreshes the values", func(t *testing.T) {
		h := newRegistrationTokenHarness(t, unitTestMockAPIClient)
		resp := h.read(registrationTokenState(h, map[string]tftypes.Value{"description": strVal("stale"), "status": strVal("inactive")}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "mock registration token", attrString(t, resp.State, "description"))
		assert.Equal(t, "active", attrString(t, resp.State, "status"))
		assert.Equal(t, "2030-01-01", attrString(t, resp.State, "expiry_date"))
		assert.Equal(t, "eyJfake.reg.token", attrString(t, resp.State, "token"))
	})

	t.Run("not found removes the resource", func(t *testing.T) {
		h := newRegistrationTokenHarness(t, unitTestMockAPINegativeClient)
		resp := h.read(registrationTokenState(h, map[string]tftypes.Value{"id": strVal("stale-uid")}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
}

func TestRegistrationTokenUpdate(t *testing.T) {
	h := newRegistrationTokenHarness(t, unitTestMockAPIClient)
	prior := registrationTokenState(h, nil)

	t.Run("status and attributes", func(t *testing.T) {
		cfg := registrationTokenConfig()
		cfg["status"] = strVal("inactive")
		cfg["description"] = strVal("changed")
		resp := h.update(cfg, prior)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "inactive", attrString(t, resp.State, "status"))
		assert.Equal(t, "changed", attrString(t, resp.State, "description"))
		assert.Equal(t, "test-reg-token-uid", attrString(t, resp.State, "id"))
		assert.Equal(t, "eyJfake.reg.token", attrString(t, resp.State, "token"), "the token is kept")
	})

	t.Run("no change calls no API", func(t *testing.T) {
		resp := h.update(registrationTokenConfig(), prior)
		requireNoResourceDiags(t, resp.Diagnostics)
	})

	t.Run("invalid expiry date", func(t *testing.T) {
		cfg := registrationTokenConfig()
		cfg["expiry_date"] = strVal("2031-99-99")
		resp := h.update(cfg, prior)
		require.True(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.Equal(prior), "a failed update keeps the prior state")
	})
}

func TestRegistrationTokenUpdateErrors(t *testing.T) {
	h := newRegistrationTokenHarness(t, unitTestMockAPINegativeClient)
	prior := registrationTokenState(h, nil)

	t.Run("status change", func(t *testing.T) {
		cfg := registrationTokenConfig()
		cfg["status"] = strVal("inactive")
		resp := h.update(cfg, prior)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Invalid state transition")
		assert.True(t, resp.State.Raw.Equal(prior))
	})

	t.Run("attribute change", func(t *testing.T) {
		cfg := registrationTokenConfig()
		cfg["name"] = strVal("renamed")
		resp := h.update(cfg, prior)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Invalid registration token update")
		assert.True(t, resp.State.Raw.Equal(prior))
	})
}

func TestRegistrationTokenDelete(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		h := newRegistrationTokenHarness(t, unitTestMockAPIClient)
		requireNoResourceDiags(t, h.delete(registrationTokenState(h, nil)).Diagnostics)
	})

	t.Run("failure", func(t *testing.T) {
		h := newRegistrationTokenHarness(t, unitTestMockAPINegativeClient)
		resp := h.delete(registrationTokenState(h, nil))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "not found")
	})
}

func TestRegistrationTokenImport(t *testing.T) {
	t.Run("empty id errors", func(t *testing.T) {
		h := newRegistrationTokenHarness(t, unitTestMockAPIClient)
		resp := h.importState("")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "required")
	})

	t.Run("by uid", func(t *testing.T) {
		h := newRegistrationTokenHarness(t, unitTestMockAPIClient)
		resp := h.importState("test-reg-token-uid")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-reg-token-uid", attrString(t, resp.State, "id"))
	})

	// The negative API reports the UID as not found, then the list as failing.
	t.Run("name lookup error", func(t *testing.T) {
		h := newRegistrationTokenHarness(t, unitTestMockAPINegativeClient)
		resp := h.importState("some-name")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "unable to retrieve registration token by name 'some-name'")
	})
}
