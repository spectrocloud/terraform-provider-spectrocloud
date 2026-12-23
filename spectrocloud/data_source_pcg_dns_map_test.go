package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestPCGDNSMapDataSourceRead(t *testing.T) {
	// The mock fixture uses "example.com" as the DNS name.
	resp := readFrameworkDataSource(t, NewPCGDNSMapDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
		"private_cloud_gateway_id": strVal("test-pcg-uid"), "search_domain_name": strVal("example.com"),
	})

	requireNoDiags(t, resp)
	assert.NotEmpty(t, stateString(t, resp, "id"))
	assert.Equal(t, "example.com", stateString(t, resp, "search_domain_name"))
	assert.NotEmpty(t, stateString(t, resp, "data_center"))
}

func TestPCGDNSMapDataSourceReadNoMatch(t *testing.T) {
	resp := readFrameworkDataSource(t, NewPCGDNSMapDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
		"private_cloud_gateway_id": strVal("test-pcg-uid"), "search_domain_name": strVal("no-such-domain"), "network": strVal("no-such-network"),
	})
	requireErrorContains(t, resp, "No DNS Map identified for name `no-such-domain` and network `no-such-network`")
}
