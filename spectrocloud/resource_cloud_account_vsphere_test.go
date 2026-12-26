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

func newVsphereAccountHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewCloudAccountVsphereResource(), meta)
}

func vsphereAccountConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	config := map[string]tftypes.Value{
		"name": strVal("vsphere-account"), "context": strVal("project"), "private_cloud_gateway_id": strVal("pcg-id"),
		"vsphere_vcenter": strVal("vcenter.example.com"), "vsphere_username": strVal("user"), "vsphere_password": strVal("pass"),
		"vsphere_ignore_insecure_error": boolVal(false),
	}
	for k, v := range extra {
		config[k] = v
	}
	return config
}

func TestVsphereAccountEntity(t *testing.T) {
	entity := vsphereAccountEntity("uid-1", cloudAccountVsphereResourceModel{
		Name: types.StringValue("vsphere-account"), Context: types.StringValue("tenant"), PrivateCloudGatewayID: types.StringValue("pcg-id"),
		VsphereVcenter: types.StringValue("vcenter.example.com"), VsphereUsername: types.StringValue("user"),
		VspherePassword: types.StringValue("pass"), VsphereIgnoreInsecureError: types.BoolValue(true),
	})
	assert.Equal(t, "vsphere-account", entity.Metadata.Name)
	assert.Equal(t, "uid-1", entity.Metadata.UID)
	assert.Equal(t, map[string]string{"scope": "tenant", OverlordUID: "pcg-id"}, entity.Metadata.Annotations)
	assert.Equal(t, "vcenter.example.com", *entity.Spec.VcenterServer)
	assert.Equal(t, "user", *entity.Spec.Username)
	assert.Equal(t, "pass", *entity.Spec.Password)
	assert.True(t, entity.Spec.Insecure)
}

func TestVsphereAccountSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewCloudAccountVsphereResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_cloudaccount_vsphere", meta.TypeName)

	h := newVsphereAccountHarness(t, nil)
	attrs := h.schema.Schema.Attributes
	assert.True(t, attrs["vsphere_password"].IsSensitive())
	assert.True(t, attrs["context"].IsComputed())
	assert.True(t, attrs["vsphere_ignore_insecure_error"].IsComputed(), "it defaults to false")
}

func TestVsphereAccountCreate(t *testing.T) {
	h := newVsphereAccountHarness(t, unitTestMockAPIClient)
	resp := h.create(vsphereAccountConfig(nil))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.NotEmpty(t, attrString(t, resp.State, "id"))
	assert.Equal(t, "pass", attrString(t, resp.State, "vsphere_password"))
}

func TestVsphereAccountCreateError(t *testing.T) {
	h := newVsphereAccountHarness(t, unitTestMockAPINegativeClient)
	resp := h.create(vsphereAccountConfig(nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func vsphereAccountState(h *resourceHarness) tftypes.Value {
	return h.value(map[string]tftypes.Value{
		"id": strVal("test-vsphere-account-id-1"), "name": strVal("old"), "context": strVal("project"),
		"private_cloud_gateway_id": strVal("old-pcg"), "vsphere_vcenter": strVal("old-vc"), "vsphere_username": strVal("old-user"),
		"vsphere_password": strVal("kept-pass"), "vsphere_ignore_insecure_error": boolVal(false),
	})
}

func TestVsphereAccountRead(t *testing.T) {
	h := newVsphereAccountHarness(t, unitTestMockAPIClient)
	resp := h.read(vsphereAccountState(h))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-vsphere-account-1", attrString(t, resp.State, "name"))
	assert.Equal(t, "kept-pass", attrString(t, resp.State, "vsphere_password"), "the API never returns the password")
}

func TestVsphereAccountUpdateAndDelete(t *testing.T) {
	h := newVsphereAccountHarness(t, unitTestMockAPIClient)
	state := vsphereAccountState(h)
	upd := h.update(vsphereAccountConfig(nil), state)
	requireNoResourceDiags(t, upd.Diagnostics)
	assert.Equal(t, "test-vsphere-account-id-1", attrString(t, upd.State, "id"))
	assert.Equal(t, "vsphere-account", attrString(t, upd.State, "name"))

	requireNoResourceDiags(t, h.delete(state).Diagnostics)
}

func TestVsphereAccountImport(t *testing.T) {
	h := newVsphereAccountHarness(t, unitTestMockAPIClient)
	ok := h.importState("test-import-acc-id:project")
	requireNoResourceDiags(t, ok.Diagnostics)
	assert.Equal(t, "test-import-acc-id", attrString(t, ok.State, "id"))

	for _, bad := range []string{"", "no-colon", "id:staging"} {
		assert.True(t, h.importState(bad).Diagnostics.HasError(), "import ID %q must be rejected", bad)
	}
}
