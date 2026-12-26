package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newCustomAccountHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewCloudAccountCustomResource(), meta)
}

func customAccountConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	config := map[string]tftypes.Value{
		"name": strVal("test-name"), "cloud": strVal("test-cloud"), "context": strVal("project"),
		"private_cloud_gateway_id": strVal("test-pcg-id"),
		"credentials":              mapOfStringsVal(map[string]string{"username": "test-username", "password": "test-password"}),
	}
	for k, v := range extra {
		config[k] = v
	}
	return config
}

func customAccountState(h *resourceHarness) tftypes.Value {
	return h.value(map[string]tftypes.Value{
		"id": strVal("test-uid"), "name": strVal("old"), "cloud": strVal("test-cloud"), "context": strVal("project"),
		"private_cloud_gateway_id": strVal("test-pcg-id"),
		"credentials":              mapOfStringsVal(map[string]string{"username": "old"}),
	})
}

func TestCustomAccountSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewCloudAccountCustomResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_cloudaccount_custom", meta.TypeName)

	h := newCustomAccountHarness(t, nil)
	attrs := h.schema.Schema.Attributes
	assert.True(t, attrs["credentials"].IsSensitive())
	assert.True(t, attrs["credentials"].IsOptional())
	assert.True(t, attrs["context"].IsComputed())
}

func TestCustomAccountEntity(t *testing.T) {
	ctx := context.Background()
	h := newCustomAccountHarness(t, nil)
	plan := func(config map[string]tftypes.Value) cloudAccountCustomResourceModel {
		var m cloudAccountCustomResourceModel
		require.False(t, h.tfState(h.value(config)).Get(ctx, &m).HasError())
		return m
	}

	t.Run("credentials", func(t *testing.T) {
		account, err := customCloudAccountEntity(ctx, plan(customAccountConfig(nil)))
		require.NoError(t, err)
		assert.Equal(t, "test-name", account.Metadata.Name)
		assert.Equal(t, "test-pcg-id", account.Metadata.Annotations[OverlordUID])
		assert.Equal(t, map[string]string{"username": "test-username", "password": "test-password"}, account.Spec.Credentials)
	})

	t.Run("single credential", func(t *testing.T) {
		account, err := customCloudAccountEntity(ctx, plan(customAccountConfig(map[string]tftypes.Value{
			"credentials": mapOfStringsVal(map[string]string{"api_key": "single-key"}),
		})))
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"api_key": "single-key"}, account.Spec.Credentials)
	})

	t.Run("credentials missing", func(t *testing.T) {
		_, err := customCloudAccountEntity(ctx, cloudAccountCustomResourceModel{Credentials: types.MapNull(types.StringType)})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "credentials are required")
	})

	t.Run("credentials empty", func(t *testing.T) {
		_, err := customCloudAccountEntity(ctx, plan(customAccountConfig(map[string]tftypes.Value{
			"credentials": mapOfStringsVal(map[string]string{}),
		})))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "credentials cannot be empty")
	})
}

func TestCustomAccountCreate(t *testing.T) {
	h := newCustomAccountHarness(t, unitTestMockAPIClient)
	resp := h.create(customAccountConfig(nil))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "mock-uid", attrString(t, resp.State, "id"))
	assert.Equal(t, "test-name", attrString(t, resp.State, "name"))
}

func TestCustomAccountCreateErrors(t *testing.T) {
	neg := newCustomAccountHarness(t, unitTestMockAPINegativeClient)
	resp := neg.create(customAccountConfig(nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())

	h := newCustomAccountHarness(t, unitTestMockAPIClient)
	missing := h.create(customAccountConfig(map[string]tftypes.Value{"credentials": tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, nil)}))
	require.True(t, missing.Diagnostics.HasError())
	assert.Contains(t, missing.Diagnostics[0].Summary(), "credentials are required")

	notCustom := h.create(customAccountConfig(map[string]tftypes.Value{"cloud": strVal("not-a-custom-cloud")}))
	assert.True(t, notCustom.Diagnostics.HasError(), "the cloud must be a custom cloud type")
}

func TestCustomAccountRead(t *testing.T) {
	h := newCustomAccountHarness(t, unitTestMockAPIClient)
	resp := h.read(customAccountState(h))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-name", attrString(t, resp.State, "name"), "the name is refreshed from the API")
}

func TestCustomAccountUpdateAndDelete(t *testing.T) {
	h := newCustomAccountHarness(t, unitTestMockAPIClient)
	state := customAccountState(h)
	upd := h.update(customAccountConfig(nil), state)
	requireNoResourceDiags(t, upd.Diagnostics)
	assert.Equal(t, "test-uid", attrString(t, upd.State, "id"))

	noCreds := h.update(customAccountConfig(map[string]tftypes.Value{"credentials": tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, nil)}), state)
	assert.True(t, noCreds.Diagnostics.HasError())

	requireNoResourceDiags(t, h.delete(state).Diagnostics)
}

func TestCustomAccountImport(t *testing.T) {
	h := newCustomAccountHarness(t, unitTestMockAPIClient)
	for _, scope := range []string{"project", "tenant"} {
		resp := h.importState("test-import-acc-id:" + scope + ":nutanix")
		if scope == "project" {
			requireNoResourceDiags(t, resp.Diagnostics)
			assert.Equal(t, "test-import-acc-id", attrString(t, resp.State, "id"))
			assert.Equal(t, "nutanix", attrString(t, resp.State, "cloud"))
			assert.Equal(t, "project", attrString(t, resp.State, "context"))
		}
	}

	for _, bad := range []string{"", "only:two", "id:staging:nutanix", "a:b:c:d"} {
		resp := h.importState(bad)
		require.True(t, resp.Diagnostics.HasError(), "import ID %q must be rejected", bad)
	}
	resp := h.importState("only:two")
	assert.Contains(t, resp.Diagnostics[0].Summary(), "invalid cluster ID format specified for import custom cloud")
}
