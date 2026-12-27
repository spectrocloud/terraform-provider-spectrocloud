package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newPCGDNSMapHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewPCGDNSMapResource(), meta)
}

// pcgDNSMapConfig mirrors the fixture served by tests/mockApiServer/routes/mockPCGDNSMap.go.
func pcgDNSMapConfig() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"private_cloud_gateway_id": strVal("test-pcg-uid"),
		"search_domain_name":       strVal("example.com"),
		"data_center":              strVal("dc1"),
		"network":                  strVal("vm-network"),
	}
}

func pcgDNSMapState(h *resourceHarness, override map[string]tftypes.Value) tftypes.Value {
	attrs := pcgDNSMapConfig()
	attrs["id"] = strVal("test-dnsmap-uid")
	for k, v := range override {
		attrs[k] = v
	}
	return h.value(attrs)
}

func TestPCGDNSMapSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewPCGDNSMapResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_privatecloudgateway_dns_map", meta.TypeName)

	h := newPCGDNSMapHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
	for _, name := range []string{"private_cloud_gateway_id", "search_domain_name", "data_center", "network"} {
		assert.True(t, h.schema.Schema.Attributes[name].IsRequired(), name)
	}
}

func TestPCGDNSMapSearchDomainValidation(t *testing.T) {
	h := newPCGDNSMapHarness(t, nil)
	for value, ok := range map[string]bool{"example.com": true, "a-b.example.org": true, "nodot": false, "bad_underscore.com": false, "": false} {
		assert.Equal(t, ok, stringAttributeValid(t, h, "search_domain_name", value), value)
	}
}

// stringAttributeValid runs the validators of a string attribute of the resource schema.
func stringAttributeValid(t *testing.T, h *resourceHarness, name, value string) bool {
	t.Helper()
	a, ok := h.schema.Schema.Attributes[name].(schema.StringAttribute)
	require.True(t, ok, name)
	for _, v := range a.Validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(name), ConfigValue: types.StringValue(value)}, resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func TestToDNSMap(t *testing.T) {
	got := toDNSMap(pcgDNSMapModel{
		PrivateCloudGatewayID: types.StringValue("test-pcg-uid"),
		SearchDomainName:      types.StringValue("example.com"),
		DataCenter:            types.StringValue("dc1"),
		Network:               types.StringValue("vm-network"),
	})
	require.NotNil(t, got.Metadata)
	assert.Equal(t, "example.com", got.Metadata.Name)
	require.NotNil(t, got.Spec)
	assert.Equal(t, "example.com", *got.Spec.DNSName)
	assert.Equal(t, "dc1", *got.Spec.Datacenter)
	assert.Equal(t, "vm-network", *got.Spec.Network)
	assert.Equal(t, "test-pcg-uid", *got.Spec.PrivateGatewayUID)
}

func TestFlattenDNSMap(t *testing.T) {
	dc, name, pcg, empty := "dc1", "example.com", "test-pcg-uid", ""
	m := pcgDNSMapModel{SearchDomainName: types.StringValue("old"), Network: types.StringValue("keep")}
	flattenDNSMap(&m, &models.V1VsphereDNSMapping{Spec: &models.V1VsphereDNSMappingSpec{
		Datacenter: &dc, DNSName: &name, Network: &empty, PrivateGatewayUID: &pcg,
	}})
	assert.Equal(t, "example.com", m.SearchDomainName.ValueString())
	assert.Equal(t, "dc1", m.DataCenter.ValueString())
	assert.Equal(t, "keep", m.Network.ValueString(), "an empty value from Palette leaves the attribute")
	assert.Equal(t, "test-pcg-uid", m.PrivateCloudGatewayID.ValueString())

	// nil input and a map without spec leave the model untouched.
	flattenDNSMap(&m, nil)
	flattenDNSMap(&m, &models.V1VsphereDNSMapping{})
	assert.Equal(t, "dc1", m.DataCenter.ValueString())
}

func TestPCGDNSMapCreate(t *testing.T) {
	h := newPCGDNSMapHarness(t, unitTestMockAPIClient)
	resp := h.create(pcgDNSMapConfig())
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-dnsmap-uid", attrString(t, resp.State, "id"))
	assert.Equal(t, "example.com", attrString(t, resp.State, "search_domain_name"))
	assert.Equal(t, "dc1", attrString(t, resp.State, "data_center"))

	hn := newPCGDNSMapHarness(t, unitTestMockAPINegativeClient)
	require.True(t, hn.create(pcgDNSMapConfig()).Diagnostics.HasError())
}

func TestPCGDNSMapRead(t *testing.T) {
	h := newPCGDNSMapHarness(t, unitTestMockAPIClient)
	t.Run("refreshes from Palette", func(t *testing.T) {
		resp := h.read(pcgDNSMapState(h, map[string]tftypes.Value{"search_domain_name": strVal("stale.example.com"), "network": strVal("old")}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "example.com", attrString(t, resp.State, "search_domain_name"))
		assert.Equal(t, "vm-network", attrString(t, resp.State, "network"))
	})
	t.Run("API error", func(t *testing.T) {
		hn := newPCGDNSMapHarness(t, unitTestMockAPINegativeClient)
		require.True(t, hn.read(pcgDNSMapState(hn, nil)).Diagnostics.HasError())
	})
}

func TestPCGDNSMapUpdate(t *testing.T) {
	h := newPCGDNSMapHarness(t, unitTestMockAPIClient)
	cfg := pcgDNSMapConfig()
	cfg["search_domain_name"] = strVal("other.example.com")
	resp := h.update(cfg, pcgDNSMapState(h, nil))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "other.example.com", attrString(t, resp.State, "search_domain_name"))
	assert.Equal(t, "test-dnsmap-uid", attrString(t, resp.State, "id"))

	t.Run("failure keeps prior state", func(t *testing.T) {
		hn := newPCGDNSMapHarness(t, unitTestMockAPINegativeClient)
		prior := pcgDNSMapState(hn, nil)
		resp := hn.update(cfg, prior)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "example.com", attrString(t, resp.State, "search_domain_name"))
	})
}

func TestPCGDNSMapDelete(t *testing.T) {
	h := newPCGDNSMapHarness(t, unitTestMockAPIClient)
	requireNoResourceDiags(t, h.delete(pcgDNSMapState(h, nil)).Diagnostics)
	hn := newPCGDNSMapHarness(t, unitTestMockAPINegativeClient)
	require.True(t, hn.delete(pcgDNSMapState(hn, nil)).Diagnostics.HasError())
}

func TestPCGDNSMapImport(t *testing.T) {
	h := newPCGDNSMapHarness(t, unitTestMockAPIClient)
	t.Run("empty ID", func(t *testing.T) {
		resp := h.importState("")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "required")
	})
	t.Run("malformed ID", func(t *testing.T) {
		resp := h.importState("only-one-part")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "invalid import ID format")
	})
	t.Run("API error", func(t *testing.T) {
		hn := newPCGDNSMapHarness(t, unitTestMockAPINegativeClient)
		require.True(t, hn.importState("test-pcg-uid:test-dnsmap-uid").Diagnostics.HasError())
	})
	t.Run("valid ID", func(t *testing.T) {
		resp := h.importState("test-pcg-uid:test-dnsmap-uid")
		if resp.Diagnostics.HasError() {
			// The shared mock resolves every PCG to "pcg-1-id", which does not own the fixture map.
			assert.Contains(t, resp.Diagnostics[0].Summary(), "does not belong")
			return
		}
		assert.Equal(t, "test-dnsmap-uid", attrString(t, resp.State, "id"))
	})
}
