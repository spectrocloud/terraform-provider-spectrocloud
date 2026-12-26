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

func newCloudStackAccountHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewCloudAccountApacheCloudStackResource(), meta)
}

func cloudStackAccountConfig(pcg string) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"name": strVal("cloudstack-account"), "context": strVal("project"), "private_cloud_gateway_id": strVal(pcg),
		"api_url": strVal("https://cloudstack.example.com:8080/client/api"), "api_key": strVal("api-key"), "secret_key": strVal("secret-key"),
		"domain": strVal("ROOT"), "insecure": boolVal(true),
	}
}

func cloudStackModel(pcg string) cloudAccountApacheCloudStackResourceModel {
	return cloudAccountApacheCloudStackResourceModel{
		Name: types.StringValue("cloudstack-account"), PrivateCloudGatewayID: types.StringValue(pcg),
		APIURL: types.StringValue("https://cloudstack.example.com:8080/client/api"), APIKey: types.StringValue("api-key"),
		SecretKey: types.StringValue("secret-key"), Domain: types.StringValue("ROOT"), Insecure: types.BoolValue(true),
	}
}

func TestCloudStackAccountEntity(t *testing.T) {
	c := unitTestMockAPIClient.(*ProviderMeta).Project
	entity := apacheCloudStackAccountEntity(c, "uid-1", cloudStackModel("test-regular-pcg-id"))
	assert.Equal(t, "cloudstack-account", entity.Metadata.Name)
	assert.Equal(t, "uid-1", entity.Metadata.UID)
	assert.Equal(t, "test-regular-pcg-id", entity.Metadata.Annotations[OverlordUID])
	assert.Equal(t, "https://cloudstack.example.com:8080/client/api", *entity.Spec.APIURL)
	assert.Equal(t, "api-key", *entity.Spec.APIKey)
	assert.Equal(t, "secret-key", *entity.Spec.SecretKey)
	assert.Equal(t, "ROOT", entity.Spec.Domain)
	assert.True(t, entity.Spec.Insecure)
	assert.NotContains(t, entity.Metadata.Annotations, "overlordType", "overlordType is not set for a regular gateway")
}

func TestCloudStackAccountEntitySystemGateway(t *testing.T) {
	c := unitTestMockAPIClient.(*ProviderMeta).Project
	entity := apacheCloudStackAccountEntity(c, "", cloudStackModel("test-system-pcg-id"))
	assert.Equal(t, "test-system-pcg-id", entity.Metadata.Annotations[OverlordUID])
	assert.Equal(t, "system", entity.Metadata.Annotations["overlordType"], "the System Private Gateway marks the account as a system account")
}

func TestCloudStackAccountSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewCloudAccountApacheCloudStackResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_cloudaccount_apache_cloudstack", meta.TypeName)

	h := newCloudStackAccountHarness(t, nil)
	attrs := h.schema.Schema.Attributes
	assert.True(t, attrs["api_key"].IsSensitive())
	assert.True(t, attrs["secret_key"].IsSensitive())
	for _, name := range []string{"context", "domain", "insecure"} {
		assert.True(t, attrs[name].IsOptional() && attrs[name].IsComputed(), "%s is optional and computed so that it can default", name)
	}
}

func TestCloudStackAccountCreate(t *testing.T) {
	h := newCloudStackAccountHarness(t, unitTestMockAPIClient)
	resp := h.create(cloudStackAccountConfig("test-regular-pcg-id"))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.NotEmpty(t, attrString(t, resp.State, "id"))
	assert.Equal(t, "ROOT", attrString(t, resp.State, "domain"))
	assert.True(t, attrBool(t, resp.State, "insecure"))

	sys := h.create(cloudStackAccountConfig("test-system-pcg-id"))
	requireNoResourceDiags(t, sys.Diagnostics)
}

func TestCloudStackAccountCreateError(t *testing.T) {
	h := newCloudStackAccountHarness(t, unitTestMockAPINegativeClient)
	resp := h.create(cloudStackAccountConfig("pcg"))
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func cloudStackAccountState(h *resourceHarness) tftypes.Value {
	return h.value(map[string]tftypes.Value{
		"id": strVal("test-apache-cloudstack-account-id-1"), "name": strVal("old"), "context": strVal("project"),
		"private_cloud_gateway_id": strVal("old-pcg"), "api_url": strVal("old-url"), "api_key": strVal("kept-key"),
		"secret_key": strVal("kept-secret"), "domain": strVal("old"), "insecure": boolVal(true),
	})
}

func TestCloudStackAccountRead(t *testing.T) {
	h := newCloudStackAccountHarness(t, unitTestMockAPIClient)
	resp := h.read(cloudStackAccountState(h))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-apache-cloudstack-account-1", attrString(t, resp.State, "name"))
	assert.Equal(t, "https://test.cloudstack.com:8080/client/api", attrString(t, resp.State, "api_url"))
	assert.Equal(t, "kept-key", attrString(t, resp.State, "api_key"), "the API never returns the keys")
	assert.Equal(t, "kept-secret", attrString(t, resp.State, "secret_key"))
}

func TestCloudStackAccountUpdateAndDelete(t *testing.T) {
	h := newCloudStackAccountHarness(t, unitTestMockAPIClient)
	state := cloudStackAccountState(h)
	upd := h.update(cloudStackAccountConfig("test-regular-pcg-id"), state)
	requireNoResourceDiags(t, upd.Diagnostics)
	assert.Equal(t, "test-apache-cloudstack-account-id-1", attrString(t, upd.State, "id"))
	assert.Equal(t, "cloudstack-account", attrString(t, upd.State, "name"))

	requireNoResourceDiags(t, h.delete(state).Diagnostics)
}

func TestCloudStackAccountImport(t *testing.T) {
	h := newCloudStackAccountHarness(t, unitTestMockAPIClient)
	ok := h.importState("test-import-acc-id:project")
	requireNoResourceDiags(t, ok.Diagnostics)
	assert.Equal(t, "test-import-acc-id", attrString(t, ok.State, "id"))

	for _, bad := range []string{"", "no-colon", "id:staging"} {
		assert.True(t, h.importState(bad).Diagnostics.HasError(), "import ID %q must be rejected", bad)
	}
}
