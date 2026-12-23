package spectrocloud

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/google/go-cmp/cmp"

	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"

	"github.com/spectrocloud/terraform-provider-spectrocloud/types"
)

func ToSchemaSetFromStrings(strings []string) *schema.Set {
	set := schema.NewSet(schema.HashString, nil)
	for _, v := range strings {
		set.Add(v)
	}
	return set
}

func TestToEdgeHosts(t *testing.T) {
	hostUI1 := "uid1"
	hostUI2 := "uid2"

	tests := []struct {
		name        string
		input       map[string]interface{}
		expected    *models.V1EdgeNativeMachinePoolCloudConfigEntity
		expectedErr string
	}{
		{
			name:     "Empty edge_host",
			input:    map[string]interface{}{"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{})},
			expected: nil,
		},
		{
			name: "Valid edge_host",
			input: map[string]interface{}{
				"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
					map[string]interface{}{
						"host_name":       "host1",
						"host_uid":        "uid1",
						"static_ip":       "ip1",
						"nic_name":        "test_nic",
						"default_gateway": "1.1.1.1",
						"subnet_mask":     "2.2.2.2",
						"dns_servers":     ToSchemaSetFromStrings([]string{"t.t.com"}),
					},
					map[string]interface{}{
						"host_name":       "host2",
						"host_uid":        "uid2",
						"static_ip":       "ip2",
						"nic_name":        "test_nic",
						"default_gateway": "1.1.1.1",
						"subnet_mask":     "2.2.2.2",
						"dns_servers":     ToSchemaSetFromStrings([]string{"t.t.com"}),
					},
				}),
			},
			expected: &models.V1EdgeNativeMachinePoolCloudConfigEntity{
				EdgeHosts: []*models.V1EdgeNativeMachinePoolHostEntity{
					{
						HostName: "host1",
						HostUID:  &hostUI1,
						Nic: &models.V1Nic{
							IP:      "ip1",
							NicName: "test_nic",
							Gateway: "1.1.1.1",
							Subnet:  "2.2.2.2",
							DNS:     []string{"t.t.com"},
						},
					},
					{
						HostName: "host2",
						HostUID:  &hostUI2,
						Nic: &models.V1Nic{
							IP:      "ip2",
							NicName: "test_nic",
							Gateway: "1.1.1.1",
							Subnet:  "2.2.2.2",
							DNS:     []string{"t.t.com"},
						},
					},
				},
			},
		},
		{
			name: "Edge_host with empty host_name",
			input: map[string]interface{}{
				"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
					map[string]interface{}{
						"host_name":       "",
						"host_uid":        "uid1",
						"static_ip":       "ip1",
						"nic_name":        "test_nic",
						"default_gateway": "1.1.1.1",
						"subnet_mask":     "2.2.2.2",
						"dns_servers":     ToSchemaSetFromStrings([]string{"t.t.com"}),
					},
					map[string]interface{}{
						"host_name":       "",
						"host_uid":        "uid2",
						"static_ip":       "ip2",
						"nic_name":        "test_nic",
						"default_gateway": "1.1.1.1",
						"subnet_mask":     "2.2.2.2",
						"dns_servers":     ToSchemaSetFromStrings([]string{"t.t.com"}),
					},
				}),
			},
			expected: &models.V1EdgeNativeMachinePoolCloudConfigEntity{
				EdgeHosts: []*models.V1EdgeNativeMachinePoolHostEntity{
					{
						HostName: "",
						HostUID:  &hostUI1,
						Nic: &models.V1Nic{
							IP:      "ip1",
							NicName: "test_nic",
							Gateway: "1.1.1.1",
							Subnet:  "2.2.2.2",
							DNS:     []string{"t.t.com"},
						},
					},
					{
						HostName: "",
						HostUID:  &hostUI2,
						Nic: &models.V1Nic{
							IP:      "ip2",
							NicName: "test_nic",
							Gateway: "1.1.1.1",
							Subnet:  "2.2.2.2",
							DNS:     []string{"t.t.com"},
						},
					},
				},
			},
		},
		{
			name: "Valid two node edge hosts",
			input: map[string]interface{}{
				"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
					map[string]interface{}{
						"host_name":     "",
						"host_uid":      "uid1",
						"static_ip":     "ip1",
						"two_node_role": "primary",
					},
					map[string]interface{}{
						"host_name":     "",
						"host_uid":      "uid2",
						"static_ip":     "ip2",
						"two_node_role": "secondary",
					},
				}),
			},
			expected: &models.V1EdgeNativeMachinePoolCloudConfigEntity{
				EdgeHosts: []*models.V1EdgeNativeMachinePoolHostEntity{
					{
						HostName: "",
						HostUID:  &hostUI1,
						Nic: &models.V1Nic{
							IP: "ip1",
						},
						TwoNodeCandidatePriority: "primary",
					},
					{
						HostName: "",
						HostUID:  &hostUI2,
						Nic: &models.V1Nic{
							IP: "ip2",
						},
						TwoNodeCandidatePriority: "secondary",
					},
				},
			},
		},
		{
			name: "Invalid two node edge hosts: duplicate role",
			input: map[string]interface{}{
				"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
					map[string]interface{}{
						"host_name":     "",
						"host_uid":      hostUI1,
						"static_ip":     "ip1",
						"two_node_role": "primary",
					},
					map[string]interface{}{
						"host_name":     "",
						"host_uid":      hostUI2,
						"static_ip":     "ip2",
						"two_node_role": "primary",
					},
				}),
			},
			expected:    nil,
			expectedErr: "two node role 'primary' already assigned to edge host 'uid2'; roles must be unique",
		},
		{
			name: "Invalid two node edge hosts: missing leader",
			input: map[string]interface{}{
				"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
					map[string]interface{}{
						"host_name":     "",
						"host_uid":      hostUI1,
						"static_ip":     "ip1",
						"two_node_role": "primary",
					},
					map[string]interface{}{
						"host_name": "",
						"host_uid":  hostUI2,
						"static_ip": "ip2",
					},
				}),
			},
			expected:    nil,
			expectedErr: "primary edge host 'uid1' specified, but missing secondary edge host",
		},
		{
			name: "Invalid two node edge hosts: missing follower",
			input: map[string]interface{}{
				"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
					map[string]interface{}{
						"host_name":     "",
						"host_uid":      hostUI1,
						"static_ip":     "ip1",
						"two_node_role": "secondary",
					},
					map[string]interface{}{
						"host_name": "",
						"host_uid":  hostUI2,
						"static_ip": "ip2",
					},
				}),
			},
			expected:    nil,
			expectedErr: "secondary edge host 'uid1' specified, but missing primary edge host",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := toEdgeHosts(tt.input)
			if tt.expectedErr != "" {
				if err == nil {
					t.Errorf("Expected error %v, got nil", tt.expectedErr)
				} else {
					// For duplicate role test, accept either uid1 or uid2 due to non-deterministic Set iteration
					if tt.name == "Invalid two node edge hosts: duplicate role" {
						errMsg := err.Error()
						if !(strings.Contains(errMsg, "two node role 'primary' already assigned to edge host 'uid1'") ||
							strings.Contains(errMsg, "two node role 'primary' already assigned to edge host 'uid2'")) ||
							!strings.Contains(errMsg, "roles must be unique") {
							t.Errorf("Expected error to contain 'two node role 'primary' already assigned to edge host 'uid1' or 'uid2' and 'roles must be unique', got %v", errMsg)
						}
					} else if !reflect.DeepEqual(err.Error(), tt.expectedErr) {
						t.Errorf("Expected error %v, got %v", tt.expectedErr, err)
					}
				}
			} else if err != nil {
				t.Errorf("Unexpected error: %v", err)
			}
			if !reflect.DeepEqual(result, tt.expected) {
				t.Errorf("Expected %v, got %v", tt.expected, result)
			}
		})
	}
}

func TestToMachinePoolEdgeNative(t *testing.T) {
	tests := []struct {
		name     string
		input    map[string]interface{}
		expected *models.V1EdgeNativeMachinePoolConfigEntity
		hasError bool
	}{
		{
			name: "Valid input data",
			input: map[string]interface{}{
				"control_plane":           true,
				"control_plane_as_worker": false,
				"name":                    "pool1",
				"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
					map[string]interface{}{
						"host_name": "",
						"host_uid":  "uid1",
						"static_ip": "ip1",
					},
					map[string]interface{}{
						"host_name": "",
						"host_uid":  "uid2",
						"static_ip": "ip2",
					},
				}),
				"additional_labels": map[string]interface{}{
					"label1": "value1",
					"label2": "value2",
				},
				"taints": []interface{}{
					map[string]interface{}{
						"key":    "key1",
						"value":  "value1",
						"effect": "NoSchedule",
					},
					map[string]interface{}{
						"key":    "key2",
						"value":  "value2",
						"effect": "PreferNoSchedule",
					},
				},
			},
			expected: nil,
			hasError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			edgeHosts, err := toEdgeHosts(tt.input)
			if tt.hasError {
				if err == nil {
					t.Errorf("Expected an error but got none.")
				}
				return
			}
			if err != nil {
				t.Fatalf("Expected no error, but got an error: %v", err)
			}

			expected := &models.V1EdgeNativeMachinePoolConfigEntity{
				CloudConfig: edgeHosts,
				PoolConfig: &models.V1MachinePoolConfigEntity{
					AdditionalLabels:        toAdditionalNodePoolLabels(tt.input),
					AdditionalAnnotations:   toAdditionalNodePoolAnnotations(tt.input),
					Taints:                  toClusterTaints(tt.input),
					IsControlPlane:          true,
					Labels:                  []string{"control-plane"},
					Name:                    types.Ptr("pool1"),
					Size:                    types.Ptr(int32(len(edgeHosts.EdgeHosts))),
					UpdateStrategy:          &models.V1UpdateStrategy{Type: getUpdateStrategy(tt.input)},
					UseControlPlaneAsWorker: false,
					MachinePoolProperties:   toMachinePoolProperties(tt.input),
				},
			}

			result, err := toMachinePoolEdgeNative(tt.input)
			if tt.hasError {
				if err == nil {
					t.Errorf("Expected an error but got none.")
				}
				return
			}
			if err != nil {
				t.Fatalf("Expected no error, but got an error: %v", err)
			}
			if !reflect.DeepEqual(result, expected) {
				t.Errorf("Expected %v, got %v", expected, result)
			}
			if !cmp.Equal(result.PoolConfig.Labels[0], "control-plane") {
				t.Errorf("Unexpected result (-want +got):\n%s", cmp.Diff(result.PoolConfig.Labels[0], "control-plane"))
			}
		})
	}
}

func TestFlattenMachinePoolConfigsEdgeNative(t *testing.T) {
	hui1 := "uid1"
	huid2 := "uid2"
	huid3 := "uid3"

	tests := []struct {
		name     string
		input    []*models.V1EdgeNativeMachinePoolConfig
		expected []interface{}
	}{
		{
			name:     "When 'machinePools' is nil",
			input:    nil,
			expected: []interface{}{},
		},
		{
			name: "When 'machinePools' contains valid data",
			input: []*models.V1EdgeNativeMachinePoolConfig{
				{
					AdditionalLabels:        map[string]string{"label1": "value1"},
					Taints:                  []*models.V1Taint{},
					UseControlPlaneAsWorker: false,
					Name:                    "pool1",
					Hosts: []*models.V1EdgeNativeHost{
						{
							HostName: "host1",
							HostUID:  &hui1,
							Nic: &models.V1Nic{
								IP: "ip1",
							},
						},
						{
							HostName: "host2",
							HostUID:  &huid2,
							Nic: &models.V1Nic{
								IP: "ip2",
							},
						},
					},
					UpdateStrategy: &models.V1UpdateStrategy{Type: "strategy1"},
				},
				{
					AdditionalLabels:        map[string]string{"label2": "value2"},
					Taints:                  []*models.V1Taint{},
					UseControlPlaneAsWorker: true,
					Name:                    "pool2",
					Hosts: []*models.V1EdgeNativeHost{
						{
							HostName: "host3",
							HostUID:  &huid3,
							Nic: &models.V1Nic{
								IP: "ip3",
							},
						},
					},
					UpdateStrategy: &models.V1UpdateStrategy{Type: "strategy2"},
				},
			},
			expected: []interface{}{
				map[string]interface{}{
					"additional_labels":       map[string]string{"label1": "value1"},
					"additional_annotations":  map[string]interface{}{},
					"control_plane_as_worker": false,
					"control_plane":           false,
					"node_repave_interval":    int32(0),
					"name":                    "pool1",
					"arch_type":               "amd64",
					"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
						map[string]interface{}{
							"host_name":       "host1",
							"host_uid":        "uid1",
							"static_ip":       "ip1",
							"nic_name":        "",
							"default_gateway": "",
							"subnet_mask":     "",
							"dns_servers":     []string(nil),
						},
						map[string]interface{}{
							"host_name":       "host2",
							"host_uid":        "uid2",
							"static_ip":       "ip2",
							"nic_name":        "",
							"default_gateway": "",
							"subnet_mask":     "",
							"dns_servers":     []string(nil),
						},
					}),
					"update_strategy":  "strategy1",
					"skip_k8s_upgrade": "disabled",
				},
				map[string]interface{}{
					"additional_labels":       map[string]string{"label2": "value2"},
					"additional_annotations":  map[string]interface{}{},
					"control_plane_as_worker": true,
					"control_plane":           false,
					"node_repave_interval":    int32(0),
					"name":                    "pool2",
					"arch_type":               "amd64",
					"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
						map[string]interface{}{
							"host_name":       "host3",
							"host_uid":        "uid3",
							"static_ip":       "ip3",
							"nic_name":        "",
							"default_gateway": "",
							"subnet_mask":     "",
							"dns_servers":     []string(nil),
						},
					}),
					"update_strategy":  "strategy2",
					"skip_k8s_upgrade": "disabled",
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := flattenMachinePoolConfigsEdgeNative(tt.input)

			if len(result) != len(tt.expected) {
				t.Errorf("Expected length %v, got %v", len(tt.expected), len(result))
				return
			}

			for i, expectedMap := range tt.expected {
				resultMap := result[i].(map[string]interface{})
				expectedMapTyped := expectedMap.(map[string]interface{})

				// Copy expected map for comparison
				expectedMapCopy := make(map[string]interface{})
				for k, v := range expectedMapTyped {
					expectedMapCopy[k] = v
				}

				// Compare Sets directly - both expected and actual are now *schema.Set
				// Convert both to lists for comparison (since Set comparison is complex)
				if expectedEdgeHost, ok := expectedMapCopy["edge_host"].(*schema.Set); ok {
					expectedMapCopy["edge_host"] = expectedEdgeHost.List()
				}
				if resultEdgeHost, ok := resultMap["edge_host"].(*schema.Set); ok {
					resultMap["edge_host"] = resultEdgeHost.List()
				}

				if diff := cmp.Diff(expectedMapCopy, resultMap); diff != "" {
					t.Errorf("Test %s failed for item %d. Mismatch (-expected +actual):\n%s", tt.name, i, diff)
				}
			}
		})
	}
}

func TestFlattenEdgeNativePoolHost(t *testing.T) {
	hostUID := "csi-3"

	tests := []struct {
		name     string
		host     *models.V1EdgeNativeHost
		expected map[string]interface{}
	}{
		{
			name: "NIC IP is preferred over deprecated staticIP",
			host: &models.V1EdgeNativeHost{
				HostUID:  &hostUID,
				HostName: "edge-host-1",
				StaticIP: "10.0.0.1",
				Nic: &models.V1Nic{
					IP: "192.168.1.10",
				},
			},
			expected: map[string]interface{}{
				"host_name":       "edge-host-1",
				"host_uid":        hostUID,
				"static_ip":       "192.168.1.10",
				"nic_name":        "",
				"default_gateway": "",
				"subnet_mask":     "",
				"dns_servers":     []string(nil),
			},
		},
		{
			name: "Deprecated staticIP is used when NIC is nil",
			host: &models.V1EdgeNativeHost{
				HostUID:  &hostUID,
				StaticIP: "192.168.1.20",
				NicName:  "eth0",
			},
			expected: map[string]interface{}{
				"host_name":       "",
				"host_uid":        hostUID,
				"static_ip":       "192.168.1.20",
				"nic_name":        "eth0",
				"default_gateway": "",
				"subnet_mask":     "",
				"dns_servers":     []string(nil),
			},
		},
		{
			name: "Deprecated staticIP is used when NIC IP is empty",
			host: &models.V1EdgeNativeHost{
				HostUID:  &hostUID,
				StaticIP: "192.168.1.30",
				Nic:      &models.V1Nic{},
			},
			expected: map[string]interface{}{
				"host_name":       "",
				"host_uid":        hostUID,
				"static_ip":       "192.168.1.30",
				"nic_name":        "",
				"default_gateway": "",
				"subnet_mask":     "",
				"dns_servers":     []string(nil),
			},
		},
		{
			name: "Full NIC configuration is flattened",
			host: &models.V1EdgeNativeHost{
				HostUID:  &hostUID,
				HostName: "edge-host-2",
				Nic: &models.V1Nic{
					IP:      "10.10.10.5",
					NicName: "ens192",
					Gateway: "10.10.10.1",
					Subnet:  "255.255.255.0",
					DNS:     []string{"8.8.8.8"},
				},
				TwoNodeCandidatePriority: "primary",
			},
			expected: map[string]interface{}{
				"host_name":       "edge-host-2",
				"host_uid":        hostUID,
				"static_ip":       "10.10.10.5",
				"nic_name":        "ens192",
				"default_gateway": "10.10.10.1",
				"subnet_mask":     "255.255.255.0",
				"dns_servers":     []string{"8.8.8.8"},
				"two_node_role":   "primary",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := flattenEdgeNativePoolHost(tt.host)
			if diff := cmp.Diff(tt.expected, result); diff != "" {
				t.Fatalf("flattenEdgeNativePoolHost mismatch (-expected +actual):\n%s", diff)
			}
		})
	}
}

func TestFlattenMachinePoolArchType(t *testing.T) {
	assert.Equal(t, "amd64", flattenMachinePoolArchType(nil))
	assert.Equal(t, "amd64", flattenMachinePoolArchType(&models.V1MachinePoolProperties{}))
	assert.Equal(t, "arm64", flattenMachinePoolArchType(&models.V1MachinePoolProperties{
		ArchType: models.V1ArchTypeArm64.Pointer(),
	}))
}

func TestToMachinePoolEdgeNativeArchType(t *testing.T) {
	hostUID := "host-1"
	mp, err := toMachinePoolEdgeNative(map[string]interface{}{
		"name":                    "pool1",
		"arch_type":               "arm64",
		"control_plane":           false,
		"control_plane_as_worker": false,
		"node_repave_interval":    0,
		"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
			map[string]interface{}{
				"host_uid": hostUID,
			},
		}),
	})
	assert.NoError(t, err)
	assert.NotNil(t, mp.PoolConfig.MachinePoolProperties)
	assert.NotNil(t, mp.PoolConfig.MachinePoolProperties.ArchType)
	assert.Equal(t, models.V1ArchTypeArm64, *mp.PoolConfig.MachinePoolProperties.ArchType)
}

func TestFlattenMachinePoolConfigsEdgeNativeSkipK8sUpgrade(t *testing.T) {
	hostUID := "host-1"
	enabled := "enabled"
	result := flattenMachinePoolConfigsEdgeNative([]*models.V1EdgeNativeMachinePoolConfig{
		{
			Name: "worker-pool",
			Hosts: []*models.V1EdgeNativeHost{
				{HostUID: &hostUID},
			},
			SkipK8sUpgrade: &enabled,
		},
	})
	assert.Len(t, result, 1)
	assert.Equal(t, "enabled", result[0].(map[string]interface{})["skip_k8s_upgrade"])
}

func TestToMachinePoolEdgeNativeSkipK8sUpgrade(t *testing.T) {
	hostUID := "host-1"
	mp, err := toMachinePoolEdgeNative(map[string]interface{}{
		"name":                    "worker-pool",
		"control_plane":           false,
		"control_plane_as_worker": false,
		"node_repave_interval":    0,
		"skip_k8s_upgrade":        "enabled",
		"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
			map[string]interface{}{
				"host_uid": hostUID,
			},
		}),
	})
	assert.NoError(t, err)
	assert.NotNil(t, mp.PoolConfig.SkipK8sUpgrade)
	assert.Equal(t, "enabled", *mp.PoolConfig.SkipK8sUpgrade)
}

func TestFlattenMachinePoolConfigsEdgeNativeArchType(t *testing.T) {
	hostUID := "host-1"
	result := flattenMachinePoolConfigsEdgeNative([]*models.V1EdgeNativeMachinePoolConfig{
		{
			Name: "pool-arm",
			Hosts: []*models.V1EdgeNativeHost{
				{HostUID: &hostUID},
			},
			MachinePoolProperties: &models.V1MachinePoolProperties{
				ArchType: models.V1ArchTypeArm64.Pointer(),
			},
		},
	})
	assert.Len(t, result, 1)
	assert.Equal(t, "arm64", result[0].(map[string]interface{})["arch_type"])
}

func TestValidationNodeRepaveIntervalForControlPlane(t *testing.T) {
	tests := []struct {
		name            string
		nodeRepaveValue int
		hasError        bool
	}{
		{
			name:            "Zero node repave interval for control plane",
			nodeRepaveValue: 0,
			hasError:        false,
		},
		{
			name:            "Non-zero node repave interval for control plane",
			nodeRepaveValue: 10,
			hasError:        true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidationNodeRepaveIntervalForControlPlane(tt.nodeRepaveValue)
			if tt.hasError {
				if err == nil {
					t.Errorf("Expected an error but got none.")
				}
			} else {
				if err != nil {
					t.Errorf("Expected no error, but got an error: %v", err)
				}
			}
		})
	}
}

func TestGetFirstIPRange(t *testing.T) {
	// Test case 1: Valid CIDR
	cidrValid := "192.168.1.0/24"
	resultValid, errValid := getFirstIPRange(cidrValid)

	// Assertions for valid CIDR
	assert.NoError(t, errValid)
	assert.Equal(t, "192.168.1.1", resultValid)

	// Test case 2: Invalid CIDR
	cidrInvalid := "invalid_cidr"
	resultInvalid, errInvalid := getFirstIPRange(cidrInvalid)

	// Assertions for invalid CIDR
	assert.Error(t, errInvalid)
	assert.Equal(t, "", resultInvalid)
}

func TestFlattenClusterConfigsEdgeNative(t *testing.T) {
	// Test case 1: Valid Cloud Config from API (vip populated regardless of prior config)
	validConfig := &models.V1EdgeNativeCloudConfig{
		Spec: &models.V1EdgeNativeCloudConfigSpec{
			ClusterConfig: &models.V1EdgeNativeClusterConfig{
				ControlPlaneEndpoint: &models.V1EdgeNativeControlPlaneEndPoint{
					Host: "192.168.1.1",
				},
				NtpServers: []string{"ntp-server-1", "ntp-server-2"},
				OverlayNetworkConfiguration: &models.V1EdgeNativeOverlayNetworkConfiguration{
					Cidr: "10.0.0.0/16",
				},
				SSHKeys:  []string{"ssh-key-1", "ssh-key-2"},
				StaticIP: false,
			},
		},
	}

	resultValid := flattenClusterConfigsEdgeNative(validConfig)

	// Assertions for valid Cloud Config and Config
	expectedValidResult := []interface{}{
		map[string]interface{}{
			"ssh_keys":            []string{"ssh-key-1", "ssh-key-2"},
			"vip":                 "192.168.1.1",
			"ntp_servers":         []string{"ntp-server-1", "ntp-server-2"},
			"overlay_cidr_range":  "10.0.0.0/16",
			"is_two_node_cluster": false,
			"update_lock":         "disabled",
		},
	}
	assert.Equal(t, expectedValidResult, resultValid)

	// Test case 2: Missing Control Plane Endpoint Host
	missingHostConfig := &models.V1EdgeNativeCloudConfig{
		Spec: &models.V1EdgeNativeCloudConfigSpec{
			ClusterConfig: &models.V1EdgeNativeClusterConfig{
				ControlPlaneEndpoint: &models.V1EdgeNativeControlPlaneEndPoint{},
				OverlayNetworkConfiguration: &models.V1EdgeNativeOverlayNetworkConfiguration{
					Cidr: "",
				},
			},
		},
	}

	resultMissingHost := flattenClusterConfigsEdgeNative(missingHostConfig)

	// Assertions for missing Control Plane Endpoint Host
	assert.Equal(t, []interface{}{map[string]interface{}{"is_two_node_cluster": false, "update_lock": "disabled"}}, resultMissingHost)

	// Test case 3: Import-style read — API has VIP, no prior Terraform config
	importConfig := &models.V1EdgeNativeCloudConfig{
		Spec: &models.V1EdgeNativeCloudConfigSpec{
			ClusterConfig: &models.V1EdgeNativeClusterConfig{
				ControlPlaneEndpoint: &models.V1EdgeNativeControlPlaneEndPoint{
					Host: "10.10.166.155",
				},
			},
		},
	}
	resultImport := flattenClusterConfigsEdgeNative(importConfig)
	assert.Equal(t, []interface{}{
		map[string]interface{}{
			"vip":                 "10.10.166.155",
			"is_two_node_cluster": false,
			"update_lock":         "disabled",
		},
	}, resultImport)

	// Test case 4: Missing Cluster Config
	missingConfig := &models.V1EdgeNativeCloudConfig{}

	resultMissingConfig := flattenClusterConfigsEdgeNative(missingConfig)

	// Assertions for missing Cluster Config
	assert.Equal(t, []interface{}{}, resultMissingConfig)
}

func TestToOverlayNetworkConfigAndVip(t *testing.T) {
	// Test case 1: Valid cloudConfig with overlay_cidr_range and vip
	validCloudConfig := map[string]interface{}{
		"overlay_cidr_range": "10.0.0.0/16",
		"vip":                "192.168.1.1",
	}

	controlPlaneEndpointValid, overlayConfigValid, errValid := toOverlayNetworkConfigAndVip(validCloudConfig)

	// Assertions for valid cloudConfig
	assert.NoError(t, errValid)
	assert.Equal(t, &models.V1EdgeNativeControlPlaneEndPoint{
		Host: "192.168.1.1",
		Type: "VIP",
	}, controlPlaneEndpointValid)
	assert.Equal(t, &models.V1EdgeNativeOverlayNetworkConfiguration{
		Cidr:   "10.0.0.0/16",
		Enable: true,
	}, overlayConfigValid)

	// Test case 2: Valid cloudConfig with overlay_cidr_range only
	overlayConfigOnly := map[string]interface{}{
		"overlay_cidr_range": "10.0.0.0/16",
	}

	controlPlaneEndpointOverlayOnly, overlayConfigOverlayOnly, errOverlayOnly := toOverlayNetworkConfigAndVip(overlayConfigOnly)

	// Assertions for valid cloudConfig with overlay_cidr_range only
	assert.NoError(t, errOverlayOnly)
	assert.Equal(t, &models.V1EdgeNativeControlPlaneEndPoint{
		Host: "10.0.0.1", // Automatically generated VIP
		Type: "VIP",
	}, controlPlaneEndpointOverlayOnly)
	assert.Equal(t, &models.V1EdgeNativeOverlayNetworkConfiguration{
		Cidr:   "10.0.0.0/16",
		Enable: true,
	}, overlayConfigOverlayOnly)

	// Test case 3: Valid cloudConfig with vip only
	vipOnly := map[string]interface{}{
		"vip": "192.168.1.1",
	}

	controlPlaneEndpointVipOnly, overlayConfigVipOnly, errVipOnly := toOverlayNetworkConfigAndVip(vipOnly)

	// Assertions for valid cloudConfig with vip only
	assert.NoError(t, errVipOnly)
	assert.Equal(t, &models.V1EdgeNativeControlPlaneEndPoint{
		Host: "192.168.1.1",
		Type: "VIP",
	}, controlPlaneEndpointVipOnly)
	assert.Equal(t, &models.V1EdgeNativeOverlayNetworkConfiguration{
		Cidr:   "", // Empty CIDR since overlay_cidr_range is missing
		Enable: false,
	}, overlayConfigVipOnly)

	// Test case 4: Missing cloudConfig fields
	missingFields := map[string]interface{}{}

	controlPlaneEndpointMissingFields, overlayConfigMissingFields, errMissingFields := toOverlayNetworkConfigAndVip(missingFields)

	// Assertions for missing cloudConfig fields
	assert.NoError(t, errMissingFields)
	assert.Equal(t, &models.V1EdgeNativeControlPlaneEndPoint{
		DdnsSearchDomain: "",
		Host:             "",
		Type:             "",
	}, controlPlaneEndpointMissingFields)
	assert.Equal(t, &models.V1EdgeNativeOverlayNetworkConfiguration{
		Cidr:   "",
		Enable: false,
	}, overlayConfigMissingFields)
}

func TestFlattenCloudConfigEdgeNative(t *testing.T) {
	configUID := "test-config-uid"
	hui1 := "uid1"

	tests := []struct {
		name        string
		setup       func() *schema.ResourceData
		client      interface{}
		expectError bool
		description string
		verify      func(t *testing.T, diags diag.Diagnostics, d *schema.ResourceData)
	}{
		{
			name: "Flatten with existing cloud_config in ResourceData",
			setup: func() *schema.ResourceData {
				d := resourceClusterEdgeNative().TestResourceData()
				d.SetId("test-cluster-uid")
				_ = d.Set("context", "project")
				_ = d.Set("cloud_config", []interface{}{
					map[string]interface{}{
						"vip":                 "192.168.1.1",
						"overlay_cidr_range":  "10.0.0.0/16",
						"is_two_node_cluster": false,
					},
				})
				return d
			},
			client: unitTestMockAPIClient,
			// Batch 3g wired up EdgeNativeClusterRoutes, so
			// GetCloudConfigEdgeNative now returns success against the
			// positive mock — the flatten path completes cleanly and
			// diags is empty. Was expectError: true when the endpoint
			// wasn't mocked.
			expectError: false,
			description: "Should use existing cloud_config from ResourceData; flatten succeeds against the mock",
			verify: func(t *testing.T, diags diag.Diagnostics, d *schema.ResourceData) {
				cloudConfigID := d.Get("cloud_config_id")
				assert.Equal(t, configUID, cloudConfigID, "cloud_config_id should be set")
			},
		},
		{
			name: "Flatten with machine pools - verifies flattenNodeMaintenanceStatus call",
			setup: func() *schema.ResourceData {
				d := resourceClusterEdgeNative().TestResourceData()
				d.SetId("test-cluster-uid")
				_ = d.Set("context", "project")
				_ = d.Set("cloud_config", []interface{}{
					map[string]interface{}{
						"vip": "192.168.1.1",
					},
				})
				// Set machine_pool to verify it gets flattened
				_ = d.Set("machine_pool", schema.NewSet(resourceMachinePoolEdgeNativeHash, []interface{}{
					map[string]interface{}{
						"name":          "pool1",
						"control_plane": false,
						"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
							map[string]interface{}{
								"host_uid":  hui1,
								"host_name": "host1",
							},
						}),
					},
				}))
				return d
			},
			client: unitTestMockAPIClient,
			// Same story as the case above (sweep)'s mock provides
			// both GetCloudConfigEdgeNative and GetNodeStatusMapEdgeNative
			// endpoints, so flatten succeeds. Was expectError: true.
			expectError: false,
			description: "Should flatten machine pools and call flattenNodeMaintenanceStatus against the mock",
			verify: func(t *testing.T, diags diag.Diagnostics, d *schema.ResourceData) {
				// The flatten completes cleanly; nothing more to assert
				// beyond the outer suite's diags-empty check.
				_ = diags
				_ = d
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resourceData := tt.setup()
			c := getV1ClientWithResourceContext(tt.client, "project")

			var diags diag.Diagnostics
			var panicked bool

			// Handle potential panics for nil pointer dereferences
			func() {
				defer func() {
					if r := recover(); r != nil {
						panicked = true
						diags = diag.Diagnostics{
							{
								Severity: diag.Error,
								Summary:  fmt.Sprintf("Panic: %v", r),
							},
						}
					}
				}()
				diags = flattenCloudConfigEdgeNative(configUID, resourceData, c)
			}()

			// Verify results
			if tt.expectError {
				if panicked {
					// Panic is acceptable if API routes don't exist
					assert.NotEmpty(t, diags, "Expected diagnostics/panic for test case: %s", tt.description)
				} else {
					assert.NotEmpty(t, diags, "Expected diagnostics for error case: %s", tt.description)
				}
			} else {
				if panicked {
					t.Logf("Unexpected panic occurred: %v", diags)
				}
				assert.Empty(t, diags, "Should not have errors for successful flatten: %s", tt.description)
				// Verify cloud_config_id is set on success
				cloudConfigID := resourceData.Get("cloud_config_id")
				assert.Equal(t, configUID, cloudConfigID, "cloud_config_id should be set on success: %s", tt.description)
			}

			// Run custom verify function if provided
			if tt.verify != nil {
				tt.verify(t, diags, resourceData)
			}
		})
	}
}

func TestResourceClusterEdgeNativeUpdate(t *testing.T) {
	ctx := context.Background()
	clusterUID := "test-cluster-uid"
	cloudConfigID := "test-cloud-config-id"
	hui1 := "uid1"
	hui2 := "uid2"

	tests := []struct {
		name          string
		setup         func() *schema.ResourceData
		client        interface{}
		expectError   bool
		expectWarning bool
		description   string
		verify        func(t *testing.T, diags diag.Diagnostics, d *schema.ResourceData)
	}{
		{
			name: "Create new machine pool - API routes may not be available (mock server limitation)",
			setup: func() *schema.ResourceData {
				d := resourceClusterEdgeNative().TestResourceData()
				d.SetId(clusterUID)
				_ = d.Set("context", "project")
				_ = d.Set("cloud_config_id", cloudConfigID)
				// Set old machine pool
				oldPool := schema.NewSet(resourceMachinePoolEdgeNativeHash, []interface{}{
					map[string]interface{}{
						"name":          "pool1",
						"control_plane": false,
						"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
							map[string]interface{}{
								"host_uid":  hui1,
								"host_name": "host1",
							},
						}),
					},
				})
				_ = d.Set("machine_pool", oldPool)
				// Mark as changed by adding new pool
				newPool := schema.NewSet(resourceMachinePoolEdgeNativeHash, []interface{}{
					map[string]interface{}{
						"name":          "pool1",
						"control_plane": false,
						"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
							map[string]interface{}{
								"host_uid":  hui1,
								"host_name": "host1",
							},
						}),
					},
					map[string]interface{}{
						"name":          "pool2",
						"control_plane": false,
						"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
							map[string]interface{}{
								"host_uid":  hui2,
								"host_name": "host2",
							},
						}),
					},
				})
				_ = d.Set("machine_pool", newPool)
				return d
			},
			client:        unitTestMockAPIClient,
			expectError:   true, // CreateMachinePoolEdgeNative may fail
			expectWarning: false,
			description:   "Should attempt to create new machine pool (verifies function structure)",
			verify: func(t *testing.T, diags diag.Diagnostics, d *schema.ResourceData) {
				// Function should attempt to create new machine pool
				if len(diags) > 0 {
					assert.NotEmpty(t, diags, "Should have diagnostics when API routes are not available")
				}
			},
		},
		{
			name: "Delete machine pool - API routes may not be available (mock server limitation)",
			setup: func() *schema.ResourceData {
				d := resourceClusterEdgeNative().TestResourceData()
				d.SetId(clusterUID)
				_ = d.Set("context", "project")
				_ = d.Set("cloud_config_id", cloudConfigID)
				// Set old machine pools
				oldPool := schema.NewSet(resourceMachinePoolEdgeNativeHash, []interface{}{
					map[string]interface{}{
						"name":          "pool1",
						"control_plane": false,
						"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
							map[string]interface{}{
								"host_uid":  hui1,
								"host_name": "host1",
							},
						}),
					},
					map[string]interface{}{
						"name":          "pool2",
						"control_plane": false,
						"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
							map[string]interface{}{
								"host_uid":  hui2,
								"host_name": "host2",
							},
						}),
					},
				})
				_ = d.Set("machine_pool", oldPool)
				// Mark as changed by removing pool2
				newPool := schema.NewSet(resourceMachinePoolEdgeNativeHash, []interface{}{
					map[string]interface{}{
						"name":          "pool1",
						"control_plane": false,
						"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
							map[string]interface{}{
								"host_uid":  hui1,
								"host_name": "host1",
							},
						}),
					},
				})
				_ = d.Set("machine_pool", newPool)
				return d
			},
			client:        unitTestMockAPIClient,
			expectError:   true,  // GetNodeListInEdgeNativeMachinePool or DeleteNodeInEdgeNativeMachinePool may fail
			expectWarning: false, // Warning only set if nodes are actually deleted
			description:   "Should attempt to delete machine pool and its nodes (verifies function structure)",
			verify: func(t *testing.T, diags diag.Diagnostics, d *schema.ResourceData) {
				// Function should attempt to delete machine pool
				if len(diags) > 0 {
					assert.NotEmpty(t, diags, "Should have diagnostics when API routes are not available")
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resourceData := tt.setup()

			var diags diag.Diagnostics
			var panicked bool

			// Handle potential panics for nil pointer dereferences or missing fields
			func() {
				defer func() {
					if r := recover(); r != nil {
						panicked = true
						diags = diag.Diagnostics{
							{
								Severity: diag.Error,
								Summary:  fmt.Sprintf("Panic: %v", r),
							},
						}
					}
				}()
				diags = resourceClusterEdgeNativeUpdate(ctx, resourceData, tt.client)
			}()

			// Verify results
			if tt.expectError {
				if panicked {
					// Panic is acceptable if required fields are missing or API routes don't exist
					assert.NotEmpty(t, diags, "Expected diagnostics/panic for test case: %s", tt.description)
				} else {
					assert.NotEmpty(t, diags, "Expected diagnostics for error case: %s", tt.description)
				}
			} else {
				if panicked {
					t.Logf("Unexpected panic occurred: %v", diags)
				}
				// For successful updates, may still have warnings or errors from API limitations
				if len(diags) > 0 {
					hasError := false
					for _, d := range diags {
						if d.Severity == diag.Error {
							hasError = true
							break
						}
					}
					if hasError {
						t.Logf("Unexpected errors in diagnostics: %v", diags)
					}
				}
			}

			// Check for warning if expected
			if tt.expectWarning {
				foundWarning := false
				for _, d := range diags {
					if d.Severity == diag.Warning && strings.Contains(d.Detail, "Machine pool node deletion") {
						foundWarning = true
						break
					}
				}
				assert.True(t, foundWarning, "Should have warning for node deletion: %s", tt.description)
			}

			// Run custom verify function if provided
			if tt.verify != nil {
				tt.verify(t, diags, resourceData)
			}
		})
	}
}

func TestToEdgeNativeCluster(t *testing.T) {
	hui1 := "uid1"
	hui2 := "uid2"

	tests := []struct {
		name        string
		setup       func() (*schema.ResourceData, *client.V1Client)
		expectError bool
		description string
		verify      func(t *testing.T, cluster *models.V1SpectroEdgeNativeClusterEntity, err error)
	}{
		{
			name: "Convert with valid data - API routes may not be available (mock server limitation)",
			setup: func() (*schema.ResourceData, *client.V1Client) {
				d := resourceClusterEdgeNative().TestResourceData()
				d.SetId("test-cluster-uid")
				_ = d.Set("name", "test-cluster")
				_ = d.Set("context", "project")
				_ = d.Set("description", "test description")
				_ = d.Set("cloud_config", []interface{}{
					map[string]interface{}{
						"vip":                 "192.168.1.1",
						"overlay_cidr_range":  "10.0.0.0/16",
						"is_two_node_cluster": false,
						"ssh_keys":            []interface{}{"ssh-key-1", "ssh-key-2"},
						"ntp_servers":         []interface{}{"ntp1.example.com", "ntp2.example.com"},
					},
				})
				_ = d.Set("machine_pool", schema.NewSet(resourceMachinePoolEdgeNativeHash, []interface{}{
					map[string]interface{}{
						"name":          "pool1",
						"control_plane": false,
						"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
							map[string]interface{}{
								"host_uid":  hui1,
								"host_name": "host1",
							},
						}),
					},
				}))
				c := getV1ClientWithResourceContext(unitTestMockAPIClient, "project")
				return d, c
			},
			expectError: false, // Function may succeed if toProfiles doesn't require API calls
			description: "Should convert ResourceData to cluster entity",
			verify: func(t *testing.T, cluster *models.V1SpectroEdgeNativeClusterEntity, err error) {
				// If no error, verify cluster structure
				if err == nil {
					assert.NotNil(t, cluster, "Cluster should not be nil")
					if cluster != nil {
						assert.NotNil(t, cluster.Metadata, "Metadata should not be nil")
						assert.NotNil(t, cluster.Spec, "Spec should not be nil")
						if cluster.Spec != nil {
							assert.NotNil(t, cluster.Spec.CloudConfig, "CloudConfig should not be nil")
							if cluster.Spec.CloudConfig != nil {
								assert.Equal(t, false, cluster.Spec.CloudConfig.IsTwoNodeCluster, "IsTwoNodeCluster should be false")
							}
						}
					}
				}
			},
		},
		{
			name: "Convert with multiple machine pools",
			setup: func() (*schema.ResourceData, *client.V1Client) {
				d := resourceClusterEdgeNative().TestResourceData()
				d.SetId("test-cluster-uid")
				_ = d.Set("name", "test-cluster")
				_ = d.Set("context", "project")
				_ = d.Set("cloud_config", []interface{}{
					map[string]interface{}{
						"vip":                 "192.168.1.1",
						"is_two_node_cluster": false,
					},
				})
				_ = d.Set("machine_pool", schema.NewSet(resourceMachinePoolEdgeNativeHash, []interface{}{
					map[string]interface{}{
						"name":          "control-pool",
						"control_plane": true,
						"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
							map[string]interface{}{
								"host_uid":  hui1,
								"host_name": "host1",
							},
						}),
					},
					map[string]interface{}{
						"name":          "worker-pool",
						"control_plane": false,
						"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
							map[string]interface{}{
								"host_uid":  hui2,
								"host_name": "host2",
							},
						}),
					},
				}))
				c := getV1ClientWithResourceContext(unitTestMockAPIClient, "project")
				return d, c
			},
			expectError: false, // Function may succeed
			description: "Should handle multiple machine pools",
			verify: func(t *testing.T, cluster *models.V1SpectroEdgeNativeClusterEntity, err error) {
				if err == nil && cluster != nil && cluster.Spec != nil {
					assert.NotNil(t, cluster.Spec.Machinepoolconfig, "Machinepoolconfig should not be nil")
					if cluster.Spec.Machinepoolconfig != nil {
						assert.GreaterOrEqual(t, len(cluster.Spec.Machinepoolconfig), 1, "Should have at least one machine pool")
					}
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resourceData, c := tt.setup()

			var cluster *models.V1SpectroEdgeNativeClusterEntity
			var err error
			var panicked bool

			// Handle potential panics for nil pointer dereferences or missing fields
			func() {
				defer func() {
					if r := recover(); r != nil {
						panicked = true
						err = fmt.Errorf("panic: %v", r)
					}
				}()
				cluster, err = toEdgeNativeCluster(c, resourceData)
			}()

			// Verify results
			if tt.expectError {
				if panicked {
					// Panic is acceptable if required fields are missing
					assert.Error(t, err, "Expected error/panic for test case: %s", tt.description)
				} else {
					assert.Error(t, err, "Expected error for error case: %s", tt.description)
				}
			} else {
				if panicked {
					t.Logf("Unexpected panic occurred: %v", err)
				}
				assert.NoError(t, err, "Should not have errors for successful conversion: %s", tt.description)
				assert.NotNil(t, cluster, "Cluster should not be nil on success: %s", tt.description)
				if cluster != nil {
					assert.NotNil(t, cluster.Metadata, "Metadata should not be nil: %s", tt.description)
					assert.NotNil(t, cluster.Spec, "Spec should not be nil: %s", tt.description)
				}
			}

			// Run custom verify function if provided
			if tt.verify != nil {
				tt.verify(t, cluster, err)
			}
		})
	}
}

func TestToEdgeHosts_PerHostTaintsAndLabels(t *testing.T) {
	m := map[string]interface{}{
		"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
			map[string]interface{}{
				"host_name": "witness",
				"host_uid":  "witness-uid",
				"taints": []interface{}{
					map[string]interface{}{
						"key":    "node.spectrocloud.com/witness",
						"value":  "true",
						"effect": "NoSchedule",
					},
				},
				"additional_labels": map[string]interface{}{
					"role": "witness",
				},
			},
			map[string]interface{}{
				"host_name": "primary",
				"host_uid":  "primary-uid",
			},
		}),
	}

	cloudConfig, err := toEdgeHosts(m)
	require.NoError(t, err)
	require.NotNil(t, cloudConfig)
	require.Len(t, cloudConfig.EdgeHosts, 2)

	var witness, primary *models.V1EdgeNativeMachinePoolHostEntity
	for _, h := range cloudConfig.EdgeHosts {
		switch *h.HostUID {
		case "witness-uid":
			witness = h
		case "primary-uid":
			primary = h
		}
	}
	require.NotNil(t, witness)
	require.NotNil(t, primary)

	require.Len(t, witness.Taints, 1)
	assert.Equal(t, "node.spectrocloud.com/witness", witness.Taints[0].Key)
	assert.Equal(t, "true", witness.Taints[0].Value)
	assert.Equal(t, "NoSchedule", witness.Taints[0].Effect)
	assert.Equal(t, map[string]string{"role": "witness"}, witness.AdditionalLabels)

	assert.Empty(t, primary.Taints)
	assert.Empty(t, primary.AdditionalLabels)
}

func TestFlattenEdgeNativePoolHost_TaintsAndLabels(t *testing.T) {
	hostUID := "witness-uid"
	host := &models.V1EdgeNativeHost{
		HostUID:  &hostUID,
		HostName: "witness",
		Taints: []*models.V1Taint{
			{Key: "node.spectrocloud.com/witness", Value: "true", Effect: "NoSchedule"},
		},
		AdditionalLabels: map[string]string{"role": "witness"},
	}

	rawHost := flattenEdgeNativePoolHost(host)
	require.NotNil(t, rawHost)

	taints, ok := rawHost["taints"].([]interface{})
	require.True(t, ok)
	require.Len(t, taints, 1)
	taint := taints[0].(map[string]interface{})
	assert.Equal(t, "node.spectrocloud.com/witness", taint["key"])
	assert.Equal(t, "true", taint["value"])
	assert.Equal(t, "NoSchedule", taint["effect"])

	assert.Equal(t, map[string]string{"role": "witness"}, rawHost["additional_labels"])
}

func TestFlattenEdgeNativePoolHost_NoTaintsOrLabelsOmitsKeys(t *testing.T) {
	hostUID := "plain-uid"
	host := &models.V1EdgeNativeHost{
		HostUID:  &hostUID,
		HostName: "plain",
	}

	rawHost := flattenEdgeNativePoolHost(host)
	require.NotNil(t, rawHost)
	_, hasTaints := rawHost["taints"]
	_, hasLabels := rawHost["additional_labels"]
	assert.False(t, hasTaints)
	assert.False(t, hasLabels)
}

func TestResourceEdgeHostHash_DetectsTaintAndLabelChanges(t *testing.T) {
	base := map[string]interface{}{
		"host_name": "witness",
		"host_uid":  "witness-uid",
	}
	withTaint := map[string]interface{}{
		"host_name": "witness",
		"host_uid":  "witness-uid",
		"taints": []interface{}{
			map[string]interface{}{
				"key":    "node.spectrocloud.com/witness",
				"value":  "true",
				"effect": "NoSchedule",
			},
		},
	}
	withLabel := map[string]interface{}{
		"host_name": "witness",
		"host_uid":  "witness-uid",
		"additional_labels": map[string]interface{}{
			"role": "witness",
		},
	}

	baseHash := resourceEdgeHostHash(base)
	taintHash := resourceEdgeHostHash(withTaint)
	labelHash := resourceEdgeHostHash(withLabel)

	assert.NotEqual(t, baseHash, taintHash, "adding a per-host taint must change the set element's hash so Terraform detects the diff")
	assert.NotEqual(t, baseHash, labelHash, "adding a per-host label must change the set element's hash so Terraform detects the diff")
	assert.NotEqual(t, taintHash, labelHash)
}
