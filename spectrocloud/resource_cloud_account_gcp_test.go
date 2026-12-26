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

func newGcpAccountHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewCloudAccountGcpResource(), meta)
}

func gcpAccountConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	config := map[string]tftypes.Value{"name": strVal("gcp-account"), "gcp_json_credentials": strVal("credentials-json")}
	for k, v := range extra {
		config[k] = v
	}
	return config
}

func TestGcpAccountEntity(t *testing.T) {
	entity := gcpAccountEntity("", cloudAccountGcpResourceModel{
		Name: types.StringValue("gcp-account"), GcpJSONCredentials: types.StringValue("credentials-json"),
	})
	assert.Equal(t, "gcp-account", entity.Metadata.Name)
	assert.Equal(t, "", entity.Metadata.UID)
	assert.Equal(t, "credentials-json", entity.Spec.JSONCredentials)
	assert.Equal(t, "uid-1", gcpAccountEntity("uid-1", cloudAccountGcpResourceModel{}).Metadata.UID)
}

func TestGcpAccountSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewCloudAccountGcpResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_cloudaccount_gcp", meta.TypeName)

	h := newGcpAccountHarness(t, nil)
	assert.True(t, h.schema.Schema.Attributes["gcp_json_credentials"].IsSensitive(), "credentials are sensitive")
	assert.True(t, h.schema.Schema.Attributes["context"].IsComputed(), "context is computed so that it can default")
}

func TestGcpAccountCreate(t *testing.T) {
	h := newGcpAccountHarness(t, unitTestMockAPIClient)
	resp := h.create(gcpAccountConfig(map[string]tftypes.Value{"context": strVal("project")}))

	requireNoResourceDiags(t, resp.Diagnostics)
	assert.NotEmpty(t, attrString(t, resp.State, "id"))
	assert.Equal(t, "gcp-account", attrString(t, resp.State, "name"))
	assert.Equal(t, "project", attrString(t, resp.State, "context"))
	assert.Equal(t, "credentials-json", attrString(t, resp.State, "gcp_json_credentials"))
}

func TestGcpAccountCreateError(t *testing.T) {
	h := newGcpAccountHarness(t, unitTestMockAPINegativeClient)
	resp := h.create(gcpAccountConfig(nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestGcpAccountRead(t *testing.T) {
	h := newGcpAccountHarness(t, unitTestMockAPIClient)
	state := h.value(map[string]tftypes.Value{
		"id": strVal("test-gcp-account-id-1"), "name": strVal("old"), "context": strVal("project"), "gcp_json_credentials": strVal("kept"),
	})
	resp := h.read(state)

	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-gcp-account-1", attrString(t, resp.State, "name"), "the name is refreshed from the API")
	assert.Equal(t, "kept", attrString(t, resp.State, "gcp_json_credentials"), "the API never returns the credentials")
}

func TestGcpAccountUpdateAndDelete(t *testing.T) {
	h := newGcpAccountHarness(t, unitTestMockAPIClient)
	state := h.value(map[string]tftypes.Value{
		"id": strVal("test-gcp-account-id-1"), "name": strVal("old"), "context": strVal("project"), "gcp_json_credentials": strVal("c"),
	})
	upd := h.update(gcpAccountConfig(map[string]tftypes.Value{"context": strVal("project")}), state)
	requireNoResourceDiags(t, upd.Diagnostics)
	assert.Equal(t, "test-gcp-account-id-1", attrString(t, upd.State, "id"), "the id does not change on update")
	assert.Equal(t, "gcp-account", attrString(t, upd.State, "name"))

	del := h.delete(state)
	requireNoResourceDiags(t, del.Diagnostics)
}

func TestGcpAccountImport(t *testing.T) {
	h := newGcpAccountHarness(t, unitTestMockAPIClient)

	ok := h.importState("test-import-acc-id:project")
	requireNoResourceDiags(t, ok.Diagnostics)
	assert.Equal(t, "test-import-acc-id", attrString(t, ok.State, "id"))
	assert.Equal(t, "project", attrString(t, ok.State, "context"))

	for _, bad := range []string{"", "only-an-id", "id:staging", "a:b:c"} {
		resp := h.importState(bad)
		assert.True(t, resp.Diagnostics.HasError(), "import ID %q must be rejected", bad)
	}
}

func TestParseAccountImportID(t *testing.T) {
	scope, id, err := parseAccountImportID("my-account:tenant")
	require.NoError(t, err)
	assert.Equal(t, "tenant", scope)
	assert.Equal(t, "my-account", id)

	_, _, err = parseAccountImportID("my-account")
	assert.Error(t, err)
}

func TestAccountContext(t *testing.T) {
	assert.Equal(t, "project", accountContext(types.StringNull()))
	assert.Equal(t, "project", accountContext(types.StringValue("")))
	assert.Equal(t, "project", accountContext(types.StringUnknown()))
	assert.Equal(t, "tenant", accountContext(types.StringValue("tenant")))
}
