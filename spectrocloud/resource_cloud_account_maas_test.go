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

func newMaasAccountHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewCloudAccountMaasResource(), meta)
}

func maasAccountConfig() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"name": strVal("maas-account"), "context": strVal("project"), "private_cloud_gateway_id": strVal("pcg-id"),
		"maas_api_endpoint": strVal("http://api.endpoint"), "maas_api_key": strVal("api-key"),
	}
}

func TestMaasAccountEntity(t *testing.T) {
	entity := maasAccountEntity("uid-1", cloudAccountMaasResourceModel{
		Name: types.StringValue("maas-account"), PrivateCloudGatewayID: types.StringValue("pcg-id"),
		MaasAPIEndpoint: types.StringValue("http://api.endpoint"), MaasAPIKey: types.StringValue("api-key"),
	})
	assert.Equal(t, "maas-account", entity.Metadata.Name)
	assert.Equal(t, "uid-1", entity.Metadata.UID)
	assert.Equal(t, map[string]string{OverlordUID: "pcg-id"}, entity.Metadata.Annotations)
	assert.Equal(t, "http://api.endpoint", *entity.Spec.APIEndpoint)
	assert.Equal(t, "api-key", *entity.Spec.APIKey)
}

func TestMaasAccountSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewCloudAccountMaasResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_cloudaccount_maas", meta.TypeName)

	h := newMaasAccountHarness(t, nil)
	assert.True(t, h.schema.Schema.Attributes["maas_api_key"].IsSensitive())
	assert.True(t, h.schema.Schema.Attributes["context"].IsComputed())
}

func TestMaasAccountCreate(t *testing.T) {
	h := newMaasAccountHarness(t, unitTestMockAPIClient)
	resp := h.create(maasAccountConfig())
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-maas-account-1", attrString(t, resp.State, "id"))
	assert.Equal(t, "maas-account", attrString(t, resp.State, "name"))
	assert.Equal(t, "api-key", attrString(t, resp.State, "maas_api_key"))
}

func TestMaasAccountCreateError(t *testing.T) {
	h := newMaasAccountHarness(t, unitTestMockAPINegativeClient)
	resp := h.create(maasAccountConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestMaasAccountRead(t *testing.T) {
	h := newMaasAccountHarness(t, unitTestMockAPIClient)
	resp := h.read(h.value(map[string]tftypes.Value{
		"id": strVal("test-maas-account-id-1"), "name": strVal("old"), "context": strVal("project"),
		"private_cloud_gateway_id": strVal("old-pcg"), "maas_api_endpoint": strVal("old-endpoint"), "maas_api_key": strVal("kept-key"),
	}))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-maas-account-1", attrString(t, resp.State, "name"))
	assert.Equal(t, "kept-key", attrString(t, resp.State, "maas_api_key"), "the API never returns the key")
	assert.NotEqual(t, "old-endpoint", attrString(t, resp.State, "maas_api_endpoint"), "the endpoint is refreshed")
}

func TestMaasAccountUpdateAndDelete(t *testing.T) {
	h := newMaasAccountHarness(t, unitTestMockAPIClient)
	state := h.value(map[string]tftypes.Value{
		"id": strVal("test-maas-account-id-1"), "name": strVal("old"), "context": strVal("project"),
		"private_cloud_gateway_id": strVal("pcg-id"), "maas_api_endpoint": strVal("e"), "maas_api_key": strVal("k"),
	})
	upd := h.update(maasAccountConfig(), state)
	requireNoResourceDiags(t, upd.Diagnostics)
	assert.Equal(t, "test-maas-account-id-1", attrString(t, upd.State, "id"))
	assert.Equal(t, "maas-account", attrString(t, upd.State, "name"))

	requireNoResourceDiags(t, h.delete(state).Diagnostics)
}

func TestMaasAccountImport(t *testing.T) {
	h := newMaasAccountHarness(t, unitTestMockAPIClient)
	ok := h.importState("test-import-acc-id:project")
	requireNoResourceDiags(t, ok.Diagnostics)
	assert.Equal(t, "test-import-acc-id", attrString(t, ok.State, "id"))
	assert.Equal(t, "project", attrString(t, ok.State, "context"))

	for _, bad := range []string{"", "no-colon", "id:staging", "a:b:c"} {
		assert.True(t, h.importState(bad).Diagnostics.HasError(), "import ID %q must be rejected", bad)
	}
}
