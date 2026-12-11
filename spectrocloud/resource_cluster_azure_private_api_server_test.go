package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/terraform-provider-spectrocloud/types"
)

// PLT-2574: Palette returns the default Public API server load balancer for a static-placement
// cluster that never set private_api_server. Read must not map it to private_api_server, or every
// plan proposes removing the block and apply never converges.

func azureStaticCloudConfigWithLB(lb *models.V1LoadBalancerSpec) *models.V1AzureCloudConfig {
	return &models.V1AzureCloudConfig{
		Spec: &models.V1AzureCloudConfigSpec{
			ClusterConfig: &models.V1AzureClusterConfig{
				SubscriptionID:     types.Ptr("sub"),
				ResourceGroup:      "rg",
				Location:           types.Ptr("eastus"),
				SSHKey:             types.Ptr("ssh"),
				VnetResourceGroup:  "net-rg",
				VnetName:           "vnet",
				VnetCidrBlock:      "10.0.0.0/16",
				ControlPlaneSubnet: &models.V1Subnet{Name: "cp", CidrBlock: "10.0.1.0/24", SecurityGroupName: "cp-sg"},
				WorkerSubnet:       &models.V1Subnet{Name: "wk", CidrBlock: "10.0.2.0/24", SecurityGroupName: "wk-sg"},
				InfraLBConfig:      &models.V1InfraLBConfig{APIServerLB: lb},
			},
		},
	}
}

func TestFlattenClusterConfigsAzure_PrivateAPIServer(t *testing.T) {
	cases := []struct {
		name    string
		lb      *models.V1LoadBalancerSpec
		present bool
	}{
		{"public LB (default, private_api_server not configured)", &models.V1LoadBalancerSpec{
			Type: types.Ptr("Public"), IPAllocationMethod: types.Ptr("Dynamic")}, false},
		{"public LB, lowercase type", &models.V1LoadBalancerSpec{Type: types.Ptr("public")}, false},
		{"no type and no private DNS resource group", &models.V1LoadBalancerSpec{}, false},
		{"nil LB", nil, false},
		{"internal LB", &models.V1LoadBalancerSpec{Type: types.Ptr("Internal"),
			PrivateDNSZoneResourceGroup: "dns-rg", PrivateDNSName: "zone.local", APIServerLBStaticIP: "10.0.1.10"}, true},
		{"no type but private DNS resource group set", &models.V1LoadBalancerSpec{PrivateDNSZoneResourceGroup: "dns-rg"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := flattenClusterConfigsAzure(azureStaticCloudConfigWithLB(tc.lb))[0].(map[string]interface{})
			v, ok := m["private_api_server"]
			assert.Equal(t, tc.present, ok)
			if tc.present {
				block := v.([]interface{})[0].(map[string]interface{})
				assert.Equal(t, tc.lb.PrivateDNSZoneResourceGroup, block["resource_group"])
				assert.Equal(t, tc.lb.PrivateDNSName, block["private_dns_zone"])
				assert.Equal(t, tc.lb.APIServerLBStaticIP, block["static_ip"])
			}
		})
	}
}

// Plan-level guard: state read from a static cluster with the default Public LB, against a
// config that omits private_api_server, must not plan any private_api_server change.
func TestResourceClusterAzure_PublicAPIServerLBPlansClean(t *testing.T) {
	r := resourceClusterAzure()
	cc := flattenClusterConfigsAzure(azureStaticCloudConfigWithLB(&models.V1LoadBalancerSpec{
		Type: types.Ptr("Public"), IPAllocationMethod: types.Ptr("Dynamic")}))

	d := r.TestResourceData()
	d.SetId("cluster-uid")
	require.NoError(t, d.Set("cloud_config", cc))

	subnet := func(name, cidr, sg string) []interface{} {
		return []interface{}{map[string]interface{}{"name": name, "cidr_block": cidr, "security_group_name": sg}}
	}
	cfg := terraform.NewResourceConfigRaw(map[string]interface{}{
		"cloud_config": []interface{}{map[string]interface{}{
			"subscription_id":            "sub",
			"resource_group":             "rg",
			"region":                     "eastus",
			"ssh_key":                    "ssh",
			"network_resource_group":     "net-rg",
			"virtual_network_name":       "vnet",
			"virtual_network_cidr_block": "10.0.0.0/16",
			"control_plane_subnet":       subnet("cp", "10.0.1.0/24", "cp-sg"),
			"worker_node_subnet":         subnet("wk", "10.0.2.0/24", "wk-sg"),
		}},
	})
	diff, err := r.Diff(context.Background(), d.State(), cfg, nil)
	require.NoError(t, err)
	if diff != nil {
		for k, a := range diff.Attributes {
			if len(k) >= len("cloud_config.0.private_api_server") && k[:len("cloud_config.0.private_api_server")] == "cloud_config.0.private_api_server" {
				t.Errorf("unexpected private_api_server diff %s: %q -> %q", k, a.Old, a.New)
			}
		}
	}
}
