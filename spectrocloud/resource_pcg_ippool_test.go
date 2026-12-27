package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newPCGIPPoolHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewPCGIPPoolResource(), meta)
}

// pcgIPPoolConfig mirrors the fixture served by tests/mockApiServer/routes/mockIPpool.go.
func pcgIPPoolConfig() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"name":                       strVal("test-name"),
		"private_cloud_gateway_id":   strVal("test-pcg-id"),
		"network_type":               strVal("subnet"),
		"subnet_cidr":                strVal("test-subnet"),
		"prefix":                     intVal(0),
		"gateway":                    strVal("test-gateway"),
		"nameserver_addresses":       setOfStrings("test-address"),
		"nameserver_search_suffix":   setOfStrings("test-search"),
		"restrict_to_single_cluster": boolVal(false),
	}
}

func pcgIPPoolState(h *resourceHarness, override map[string]tftypes.Value) tftypes.Value {
	attrs := pcgIPPoolConfig()
	attrs["id"] = strVal("test-pcg-id")
	for k, v := range override {
		attrs[k] = v
	}
	return h.value(attrs)
}

func ipPoolModelFixture(networkType string) pcgIPPoolModel {
	m := pcgIPPoolModel{
		Name:                    types.StringValue("test-pool"),
		NetworkType:             types.StringValue(networkType),
		Gateway:                 types.StringValue("192.168.1.1"),
		Prefix:                  types.Int64Value(24),
		RestrictToSingleCluster: types.BoolValue(true),
		NameserverAddresses:     types.SetNull(types.StringType),
		NameserverSearchSuffix:  types.SetNull(types.StringType),
	}
	if networkType == "range" {
		m.IPStartRange = types.StringValue("192.168.1.10")
		m.IPEndRange = types.StringValue("192.168.1.100")
	} else {
		m.SubnetCIDR = types.StringValue("192.168.2.0/24")
	}
	return m
}

func TestPCGIPPoolSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewPCGIPPoolResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_privatecloudgateway_ippool", meta.TypeName)

	h := newPCGIPPoolHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
	assert.True(t, h.schema.Schema.Attributes["restrict_to_single_cluster"].IsComputed())
	for value, ok := range map[string]bool{"range": true, "subnet": true, "random": false, "": false} {
		assert.Equal(t, ok, stringAttributeValid(t, h, "network_type", value), value)
	}
}

func TestToIPPool(t *testing.T) {
	ctx := context.Background()
	t.Run("range", func(t *testing.T) {
		m := ipPoolModelFixture("range")
		m.NameserverAddresses = setOfStringsValue(t, "8.8.8.8", "8.8.4.4")
		m.NameserverSearchSuffix = setOfStringsValue(t, "example.com")
		got, diags := toIPPool(ctx, m, "1234")
		requireNoResourceDiags(t, diags)
		assert.Equal(t, "test-pool", got.Metadata.Name)
		assert.Equal(t, "1234", got.Metadata.UID)
		assert.True(t, got.Spec.RestrictToSingleCluster)
		assert.Equal(t, "192.168.1.10", got.Spec.Pool.Start)
		assert.Equal(t, "192.168.1.100", got.Spec.Pool.End)
		assert.Empty(t, got.Spec.Pool.Subnet)
		assert.Equal(t, int32(24), got.Spec.Pool.Prefix)
		assert.ElementsMatch(t, []string{"8.8.8.8", "8.8.4.4"}, got.Spec.Pool.Nameserver.Addresses)
		assert.Equal(t, []string{"example.com"}, got.Spec.Pool.Nameserver.Search)
	})
	t.Run("subnet", func(t *testing.T) {
		got, diags := toIPPool(ctx, ipPoolModelFixture("subnet"), "")
		requireNoResourceDiags(t, diags)
		assert.Equal(t, "192.168.2.0/24", got.Spec.Pool.Subnet)
		assert.Empty(t, got.Spec.Pool.Start)
		assert.NotNil(t, got.Spec.Pool.Nameserver.Addresses, "an empty list is sent, not null")
		assert.Empty(t, got.Spec.Pool.Nameserver.Addresses)
	})
	t.Run("prefix out of range falls back to 24", func(t *testing.T) {
		m := ipPoolModelFixture("subnet")
		m.Prefix = types.Int64Value(1 << 40)
		got, _ := toIPPool(ctx, m, "")
		assert.Equal(t, int32(24), got.Spec.Pool.Prefix)
	})
}

func setOfStringsValue(t *testing.T, values ...string) types.Set {
	t.Helper()
	s, diags := stringSet(context.Background(), values)
	requireNoResourceDiags(t, diags)
	return s
}

func TestFlattenIPPool(t *testing.T) {
	ctx := context.Background()
	pool := func(p *models.V1Pool) *models.V1IPPoolEntity {
		return &models.V1IPPoolEntity{
			Metadata: &models.V1ObjectMeta{Name: "pool", UID: "uid"},
			Spec:     &models.V1IPPoolEntitySpec{Pool: p, RestrictToSingleCluster: true},
		}
	}
	t.Run("range keeps the subnet and unset sets null", func(t *testing.T) {
		m := ipPoolModelFixture("range")
		requireNoResourceDiags(t, flattenIPPool(ctx, &m, explicitEmpty{}, pool(&models.V1Pool{Gateway: "gw", Prefix: 16, Start: "1.1.1.1", End: "1.1.1.9"})))
		assert.Equal(t, "pool", m.Name.ValueString())
		assert.Equal(t, int64(16), m.Prefix.ValueInt64())
		assert.True(t, m.RestrictToSingleCluster.ValueBool())
		assert.Equal(t, "1.1.1.1", m.IPStartRange.ValueString())
		assert.True(t, m.SubnetCIDR.IsNull())
		assert.True(t, m.NameserverAddresses.IsNull())
	})
	t.Run("subnet leaves the range attributes", func(t *testing.T) {
		m := ipPoolModelFixture("subnet")
		m.IPStartRange = types.StringValue("kept")
		requireNoResourceDiags(t, flattenIPPool(ctx, &m, explicitEmpty{}, pool(&models.V1Pool{Subnet: "10.0.0.0/24", Nameserver: &models.V1Nameserver{Addresses: []string{"1.1.1.1"}}})))
		assert.Equal(t, "10.0.0.0/24", m.SubnetCIDR.ValueString())
		assert.Equal(t, "kept", m.IPStartRange.ValueString())
		assert.Len(t, m.NameserverAddresses.Elements(), 1)
	})
	t.Run("explicit empty set is kept", func(t *testing.T) {
		m := ipPoolModelFixture("subnet")
		m.NameserverAddresses = setOfStringsValue(t)
		requireNoResourceDiags(t, flattenIPPool(ctx, &m, explicitEmpty{"nameserver_addresses": true}, pool(&models.V1Pool{Subnet: "10.0.0.0/24"})))
		assert.False(t, m.NameserverAddresses.IsNull())
		assert.Empty(t, m.NameserverAddresses.Elements())
	})
}

func TestPCGIPPoolCreate(t *testing.T) {
	h := newPCGIPPoolHarness(t, unitTestMockAPIClient)
	resp := h.create(pcgIPPoolConfig())
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-pcg-id", attrString(t, resp.State, "id"))
	assert.Equal(t, "subnet", attrString(t, resp.State, "network_type"))

	hn := newPCGIPPoolHarness(t, unitTestMockAPINegativeClient)
	require.True(t, hn.create(pcgIPPoolConfig()).Diagnostics.HasError())
}

func TestPCGIPPoolRead(t *testing.T) {
	h := newPCGIPPoolHarness(t, unitTestMockAPIClient)
	t.Run("refreshes from Palette", func(t *testing.T) {
		resp := h.read(pcgIPPoolState(h, map[string]tftypes.Value{"gateway": strVal("stale"), "name": strVal("stale")}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-gateway", attrString(t, resp.State, "gateway"))
		assert.Equal(t, "test-name", attrString(t, resp.State, "name"))
		assert.Equal(t, []string{"test-address"}, attrStrings(t, resp.State, "nameserver_addresses"))
	})
	t.Run("a pool that is gone is removed", func(t *testing.T) {
		resp := h.read(pcgIPPoolState(h, map[string]tftypes.Value{"id": strVal("other-pool")}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("API error", func(t *testing.T) {
		hn := newPCGIPPoolHarness(t, unitTestMockAPINegativeClient)
		require.True(t, hn.read(pcgIPPoolState(hn, nil)).Diagnostics.HasError())
	})
}

func TestPCGIPPoolUpdateAndDelete(t *testing.T) {
	h := newPCGIPPoolHarness(t, unitTestMockAPIClient)
	cfg := pcgIPPoolConfig()
	cfg["gateway"] = strVal("new-gateway")
	resp := h.update(cfg, pcgIPPoolState(h, nil))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "new-gateway", attrString(t, resp.State, "gateway"))
	assert.Equal(t, "test-pcg-id", attrString(t, resp.State, "id"))
	requireNoResourceDiags(t, h.delete(pcgIPPoolState(h, nil)).Diagnostics)

	hn := newPCGIPPoolHarness(t, unitTestMockAPINegativeClient)
	failed := hn.update(cfg, pcgIPPoolState(hn, nil))
	require.True(t, failed.Diagnostics.HasError())
	assert.Equal(t, "test-gateway", attrString(t, failed.State, "gateway"), "a failed update keeps the prior state")
	require.True(t, hn.delete(pcgIPPoolState(hn, nil)).Diagnostics.HasError())
}

func TestPCGIPPoolImport(t *testing.T) {
	h := newPCGIPPoolHarness(t, unitTestMockAPIClient)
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
	t.Run("valid ID", func(t *testing.T) {
		// The shared mock resolves every PCG to "pcg-1-id" and lists one pool.
		resp := h.importState("test-pcg-id:test-pcg-id")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-pcg-id", attrString(t, resp.State, "id"))
		assert.Equal(t, "subnet", attrString(t, resp.State, "network_type"))
		assert.Equal(t, "test-name", attrString(t, resp.State, "name"))
	})
	t.Run("by name", func(t *testing.T) {
		resp := h.importState("test-pcg-id:test-name")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-pcg-id", attrString(t, resp.State, "id"))
	})
	t.Run("unknown pool", func(t *testing.T) {
		require.True(t, h.importState("test-pcg-id:nope").Diagnostics.HasError())
	})
	t.Run("API error", func(t *testing.T) {
		hn := newPCGIPPoolHarness(t, unitTestMockAPINegativeClient)
		require.True(t, hn.importState("test-pcg-id:test-pcg-id").Diagnostics.HasError())
	})
}
