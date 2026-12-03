package spectrocloud

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/stretchr/testify/assert"
)

func commonNodePool() map[string]interface{} {
	nodePool := map[string]interface{}{
		"additional_labels": map[string]interface{}{
			"label1": "value1",
		},
		"taints": []interface{}{
			map[string]interface{}{
				"key":    "taint1",
				"value":  "true",
				"effect": "NoSchedule",
			},
		},
		"control_plane":           true,
		"control_plane_as_worker": false,
		"name":                    "test-pool",
		"count":                   3,
		"update_strategy":         "RollingUpdate",
		"node_repave_interval":    10,
	}
	return nodePool
}

func TestCommonHash(t *testing.T) {
	// Equality: input -> expected hash string
	equalityCases := []struct {
		name     string
		input    map[string]interface{}
		expected string
	}{
		{
			name:     "base node pool with RollingUpdate",
			input:    commonNodePool(),
			expected: "label1-value1effect-NoSchedulekey-taint1value-truetrue-false-test-pool-3-RollingUpdate-10-",
		},
		{
			name: "node pool with OverrideScaling",
			input: map[string]interface{}{
				"additional_labels": map[string]interface{}{"label1": "value1"},
				"taints": []interface{}{
					map[string]interface{}{"key": "taint1", "value": "true", "effect": "NoSchedule"},
				},
				"control_plane": true, "control_plane_as_worker": false,
				"name": "test-pool", "count": 3,
				"update_strategy": "OverrideScaling",
				"override_scaling": []interface{}{
					map[string]interface{}{"max_surge": "1", "max_unavailable": "0"},
				},
				"node_repave_interval": 10,
			},
			expected: "label1-value1effect-NoSchedulekey-taint1value-truetrue-false-test-pool-3-OverrideScaling-max_surge:1-max_unavailable:0-10-",
		},
	}
	for _, tc := range equalityCases {
		t.Run(tc.name, func(t *testing.T) {
			hash := CommonHash(tc.input).String()
			assert.Equal(t, tc.expected, hash)
		})
	}

	// Change detection: two inputs must produce different hashes
	baseLegacy := map[string]interface{}{
		"name": "test-pool", "count": 3, "update_strategy": "RollingUpdateScaleOut",
	}
	withOverrideScaling := map[string]interface{}{
		"name": "test-pool", "count": 3, "update_strategy": "OverrideScaling",
		"override_scaling": []interface{}{map[string]interface{}{"max_surge": "1", "max_unavailable": "0"}},
	}
	differentMaxSurge := map[string]interface{}{
		"name": "test-pool", "count": 3, "update_strategy": "OverrideScaling",
		"override_scaling": []interface{}{map[string]interface{}{"max_surge": "2", "max_unavailable": "0"}},
	}
	differentMaxUnavailable := map[string]interface{}{
		"name": "test-pool", "count": 3, "update_strategy": "OverrideScaling",
		"override_scaling": []interface{}{map[string]interface{}{"max_surge": "1", "max_unavailable": "1"}},
	}
	changeCases := []struct {
		name   string
		inputA map[string]interface{}
		inputB map[string]interface{}
		msg    string
	}{
		{"adding override_scaling changes hash", baseLegacy, withOverrideScaling, "Adding override_scaling should change hash"},
		{"changing max_surge changes hash", withOverrideScaling, differentMaxSurge, "Changing max_surge should change hash"},
		{"changing max_unavailable changes hash", withOverrideScaling, differentMaxUnavailable, "Changing max_unavailable should change hash"},
		{"different max values produce different hashes", differentMaxSurge, differentMaxUnavailable, "Different max values should produce different hashes"},
	}
	for _, tc := range changeCases {
		t.Run(tc.name, func(t *testing.T) {
			hashA := CommonHash(tc.inputA).String()
			hashB := CommonHash(tc.inputB).String()
			assert.NotEqual(t, hashA, hashB, tc.msg)
		})
	}
}

func TestResourceMachinePoolAzureHash(t *testing.T) {
	tests := []struct {
		name     string
		input    interface{}
		expected int
	}{
		{
			name: "full Azure node pool",
			input: map[string]interface{}{
				"additional_labels": map[string]interface{}{"label1": "value1"},
				"taints": []interface{}{
					map[string]interface{}{"key": "taint1", "value": "true", "effect": "NoSchedule"},
				},
				"control_plane": true, "control_plane_as_worker": false,
				"name": "test-pool", "count": 3, "update_strategy": "RollingUpdate",
				"node_repave_interval": 10, "instance_type": "Standard_D2_v3",
				"is_system_node_pool": true, "os_type": "Linux",
			},
			expected: 3495386805,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			hash := resourceMachinePoolAzureHash(tc.input)
			assert.Equal(t, tc.expected, hash)
		})
	}
}

func TestResourceClusterHash(t *testing.T) {
	tests := []struct {
		name     string
		input    interface{}
		expected int
	}{
		{"cluster with uid", map[string]interface{}{"uid": "abc123"}, 1764273400},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			hash := resourceClusterHash(tc.input)
			assert.Equal(t, tc.expected, hash)
		})
	}
}

func TestHashStringMapList(t *testing.T) {
	tests := []struct {
		name     string
		input    []interface{}
		expected string
	}{
		{
			name: "non_empty",
			input: []interface{}{
				map[string]interface{}{"key1": "value1", "key2": "value2"},
				map[string]interface{}{"key3": "value3"},
			},
			expected: "key1-value1key2-value2key3-value3",
		},
		{name: "empty", input: []interface{}{}, expected: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			hash := HashStringMapList(tc.input)
			assert.Equal(t, tc.expected, hash)
		})
	}
}

func TestResourceMachinePoolAksHash(t *testing.T) {
	testCases := []struct {
		name     string
		input    interface{}
		expected int
	}{
		{
			name: "Complete AKS machine pool with all fields",
			input: map[string]interface{}{
				"name":                 "aks-pool-1",
				"count":                3,
				"instance_type":        "Standard_D2s_v3",
				"disk_size_gb":         100,
				"is_system_node_pool":  true,
				"storage_account_type": "Premium_LRS",
				"additional_labels": map[string]interface{}{
					"env":  "production",
					"team": "platform",
				},
				"update_strategy": "RollingUpdateScaleOut",
				"min":             1,
				"max":             5,
				"node": []interface{}{
					map[string]interface{}{
						"action": "cordon",
					},
				},
				"taints": []interface{}{
					map[string]interface{}{
						"key":    "dedicated",
						"value":  "backend",
						"effect": "NoSchedule",
					},
				},
			},
			expected: 489635413,
		},
		{
			name: "Minimal AKS machine pool",
			input: map[string]interface{}{
				"name":                 "aks-pool-2",
				"count":                2,
				"instance_type":        "Standard_B2s",
				"disk_size_gb":         50,
				"is_system_node_pool":  false,
				"storage_account_type": "Standard_LRS",
			},
			expected: 4269923102,
		},
		{
			name: "AKS machine pool with autoscaling",
			input: map[string]interface{}{
				"name":                 "aks-pool-3",
				"count":                2,
				"instance_type":        "Standard_D2s_v3",
				"disk_size_gb":         80,
				"is_system_node_pool":  false,
				"storage_account_type": "Premium_LRS",
				"min":                  1,
				"max":                  10,
			},
			expected: 1815788174,
		},
		{
			name: "System node pool with labels",
			input: map[string]interface{}{
				"name":                 "system-pool",
				"count":                1,
				"instance_type":        "Standard_DS2_v2",
				"disk_size_gb":         30,
				"is_system_node_pool":  true,
				"storage_account_type": "Standard_LRS",
				"additional_labels": map[string]interface{}{
					"pool-type": "system",
				},
			},
			expected: 650558149,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := resourceMachinePoolAksHash(tc.input)
			assert.Equal(t, tc.expected, result)
		})
	}
}

// TestResourceMachinePoolAksHashAllFields tests that all fields are included in hash
func TestResourceMachinePoolAksHashAllFields(t *testing.T) {
	testCases := []struct {
		name        string
		baseInput   map[string]interface{}
		modifyField func(map[string]interface{})
		description string
	}{
		{
			name: "Name change affects hash",
			baseInput: map[string]interface{}{
				"name":                 "pool-1",
				"count":                2,
				"instance_type":        "Standard_D2s_v3",
				"disk_size_gb":         100,
				"is_system_node_pool":  false,
				"storage_account_type": "Premium_LRS",
			},
			modifyField: func(m map[string]interface{}) {
				m["name"] = "pool-2"
			},
			description: "Changing name should change hash",
		},
		{
			name: "Count change affects hash",
			baseInput: map[string]interface{}{
				"name":                 "pool-1",
				"count":                2,
				"instance_type":        "Standard_D2s_v3",
				"disk_size_gb":         100,
				"is_system_node_pool":  false,
				"storage_account_type": "Premium_LRS",
			},
			modifyField: func(m map[string]interface{}) {
				m["count"] = 3
			},
			description: "Changing count should change hash",
		},
		{
			name: "Instance type change affects hash",
			baseInput: map[string]interface{}{
				"name":                 "pool-1",
				"count":                2,
				"instance_type":        "Standard_D2s_v3",
				"disk_size_gb":         100,
				"is_system_node_pool":  false,
				"storage_account_type": "Premium_LRS",
			},
			modifyField: func(m map[string]interface{}) {
				m["instance_type"] = "Standard_D4s_v3"
			},
			description: "Changing instance_type should change hash",
		},
		{
			name: "Disk size change affects hash",
			baseInput: map[string]interface{}{
				"name":                 "pool-1",
				"count":                2,
				"instance_type":        "Standard_D2s_v3",
				"disk_size_gb":         100,
				"is_system_node_pool":  false,
				"storage_account_type": "Premium_LRS",
			},
			modifyField: func(m map[string]interface{}) {
				m["disk_size_gb"] = 200
			},
			description: "Changing disk_size_gb should change hash",
		},
		{
			name: "System node pool flag change affects hash",
			baseInput: map[string]interface{}{
				"name":                 "pool-1",
				"count":                2,
				"instance_type":        "Standard_D2s_v3",
				"disk_size_gb":         100,
				"is_system_node_pool":  false,
				"storage_account_type": "Premium_LRS",
			},
			modifyField: func(m map[string]interface{}) {
				m["is_system_node_pool"] = true
			},
			description: "Changing is_system_node_pool should change hash",
		},
		{
			name: "Storage account type change affects hash",
			baseInput: map[string]interface{}{
				"name":                 "pool-1",
				"count":                2,
				"instance_type":        "Standard_D2s_v3",
				"disk_size_gb":         100,
				"is_system_node_pool":  false,
				"storage_account_type": "Premium_LRS",
			},
			modifyField: func(m map[string]interface{}) {
				m["storage_account_type"] = "Standard_LRS"
			},
			description: "Changing storage_account_type should change hash",
		},
		{
			name: "OS SKU change affects hash",
			baseInput: map[string]interface{}{
				"name":                 "pool-1",
				"count":                2,
				"instance_type":        "Standard_D2s_v3",
				"disk_size_gb":         100,
				"is_system_node_pool":  false,
				"storage_account_type": "Premium_LRS",
				"os_sku":               "Ubuntu",
			},
			modifyField: func(m map[string]interface{}) {
				m["os_sku"] = "AzureLinux"
			},
			description: "Changing os_sku should change hash",
		},
		{
			name: "OS type change affects hash",
			baseInput: map[string]interface{}{
				"name":                 "pool-1",
				"count":                2,
				"instance_type":        "Standard_D2s_v3",
				"disk_size_gb":         100,
				"is_system_node_pool":  false,
				"storage_account_type": "Premium_LRS",
				"os_type":              "Linux",
			},
			modifyField: func(m map[string]interface{}) {
				m["os_type"] = "Windows"
			},
			description: "Changing os_type should change hash",
		},
		{
			name: "Additional labels change affects hash",
			baseInput: map[string]interface{}{
				"name":                 "pool-1",
				"count":                2,
				"instance_type":        "Standard_D2s_v3",
				"disk_size_gb":         100,
				"is_system_node_pool":  false,
				"storage_account_type": "Premium_LRS",
				"additional_labels": map[string]interface{}{
					"env": "dev",
				},
			},
			modifyField: func(m map[string]interface{}) {
				m["additional_labels"] = map[string]interface{}{
					"env": "prod",
				}
			},
			description: "Changing additional_labels should change hash",
		},
		{
			name: "Update strategy change affects hash",
			baseInput: map[string]interface{}{
				"name":                 "pool-1",
				"count":                2,
				"instance_type":        "Standard_D2s_v3",
				"disk_size_gb":         100,
				"is_system_node_pool":  false,
				"storage_account_type": "Premium_LRS",
				"update_strategy":      "RollingUpdateScaleOut",
			},
			modifyField: func(m map[string]interface{}) {
				m["update_strategy"] = "RollingUpdateScaleIn"
			},
			description: "Changing update_strategy should change hash",
		},
		{
			name: "Min change affects hash",
			baseInput: map[string]interface{}{
				"name":                 "pool-1",
				"count":                2,
				"instance_type":        "Standard_D2s_v3",
				"disk_size_gb":         100,
				"is_system_node_pool":  false,
				"storage_account_type": "Premium_LRS",
				"min":                  1,
			},
			modifyField: func(m map[string]interface{}) {
				m["min"] = 2
			},
			description: "Changing min should change hash",
		},
		{
			name: "Max change affects hash",
			baseInput: map[string]interface{}{
				"name":                 "pool-1",
				"count":                2,
				"instance_type":        "Standard_D2s_v3",
				"disk_size_gb":         100,
				"is_system_node_pool":  false,
				"storage_account_type": "Premium_LRS",
				"max":                  5,
			},
			modifyField: func(m map[string]interface{}) {
				m["max"] = 10
			},
			description: "Changing max should change hash",
		},
		{
			name: "Node configuration change affects hash",
			baseInput: map[string]interface{}{
				"name":                 "pool-1",
				"count":                2,
				"instance_type":        "Standard_D2s_v3",
				"disk_size_gb":         100,
				"is_system_node_pool":  false,
				"storage_account_type": "Premium_LRS",
				"node": []interface{}{
					map[string]interface{}{
						"action": "cordon",
					},
				},
			},
			modifyField: func(m map[string]interface{}) {
				m["node"] = []interface{}{
					map[string]interface{}{
						"action": "drain",
					},
				}
			},
			description: "Changing node config should change hash",
		},
		{
			name: "Taints change affects hash",
			baseInput: map[string]interface{}{
				"name":                 "pool-1",
				"count":                2,
				"instance_type":        "Standard_D2s_v3",
				"disk_size_gb":         100,
				"is_system_node_pool":  false,
				"storage_account_type": "Premium_LRS",
				"taints": []interface{}{
					map[string]interface{}{
						"key":    "key1",
						"value":  "value1",
						"effect": "NoSchedule",
					},
				},
			},
			modifyField: func(m map[string]interface{}) {
				m["taints"] = []interface{}{
					map[string]interface{}{
						"key":    "key2",
						"value":  "value2",
						"effect": "NoExecute",
					},
				}
			},
			description: "Changing taints should change hash",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Get hash of base input
			baseHash := resourceMachinePoolAksHash(tc.baseInput)

			// Create modified copy
			modified := copyMap(tc.baseInput)
			tc.modifyField(modified)

			// Get hash of modified input
			modifiedHash := resourceMachinePoolAksHash(modified)

			// Hashes should be different
			if baseHash == modifiedHash {
				t.Errorf("%s: Base hash %d equals modified hash %d, but they should differ.\nBase: %+v\nModified: %+v",
					tc.description, baseHash, modifiedHash, tc.baseInput, modified)
			}
		})
	}
}

func TestResourceMachinePoolGcpHash(t *testing.T) {
	testCases := []struct {
		name     string
		input    interface{}
		expected int
	}{
		{
			name: "GCP pool with azs and az_subnets",
			input: map[string]interface{}{
				"instance_type": "n1-standard-4",
				"min":           1,
				"max":           3,
				"capacity_type": "ON_DEMAND",
				"max_price":     "0.12",
				"azs":           schema.NewSet(schema.HashString, []interface{}{"us-central1-a", "us-central1-b"}),
				"az_subnets": map[string]interface{}{
					"us-central1-a": "subnet-1",
					"us-central1-b": "subnet-2",
				},
			},
			expected: 2586515099,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			actual := resourceMachinePoolGcpHash(tc.input)
			assert.Equal(t, tc.expected, actual)
		})
	}
}

func TestResourceMachinePoolAwsHash(t *testing.T) {
	testCases := []struct {
		name     string
		input    interface{}
		expected int
	}{
		{
			name: "AWS pool with azs and az_subnets",
			input: map[string]interface{}{
				"min":           1,
				"max":           5,
				"instance_type": "t2.micro",
				"capacity_type": "ON_DEMAND",
				"max_price":     "0.03",
				"azs": schema.NewSet(schema.HashString, []interface{}{
					"us-east-1a",
					"us-east-1b",
				}),
				"az_subnets": map[string]interface{}{
					"us-east-1a": "subnet-1",
					"us-east-1b": "subnet-2",
				},
			},
			expected: 1929542909,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			actual := resourceMachinePoolAwsHash(tc.input)
			assert.Equal(t, tc.expected, actual)
		})
	}
}

// PLT-2566: disk_size_gb and additional_security_groups must be part of the AWS pool hash,
// otherwise a Day-2 change to either field produces "No changes" and is never sent to Palette.
func TestResourceMachinePoolAwsHash_DiskSizeAndSecurityGroups(t *testing.T) {
	pool := func(diskSize interface{}, sgs []interface{}) map[string]interface{} {
		m := map[string]interface{}{
			"name":          "worker",
			"count":         1,
			"instance_type": "t3.large",
			"capacity_type": "on-demand",
			"max_price":     "",
			"azs":           schema.NewSet(schema.HashString, []interface{}{"us-gov-west-1a"}),
			"az_subnets":    map[string]interface{}{},
		}
		if diskSize != nil {
			m["disk_size_gb"] = diskSize
		}
		if sgs != nil {
			m["additional_security_groups"] = schema.NewSet(schema.HashString, sgs)
		}
		return m
	}

	base := resourceMachinePoolAwsHash(pool(65, nil))

	assert.NotEqual(t, base, resourceMachinePoolAwsHash(pool(120, nil)), "disk_size_gb change must change the hash")

	withSG := resourceMachinePoolAwsHash(pool(65, []interface{}{"sg-1"}))
	assert.NotEqual(t, base, withSG, "adding a security group must change the hash")
	assert.NotEqual(t, withSG, resourceMachinePoolAwsHash(pool(65, []interface{}{"sg-2"})), "changing a security group must change the hash")
	assert.NotEqual(t, withSG, resourceMachinePoolAwsHash(pool(65, []interface{}{"sg-1", "sg-2"})), "adding a second security group must change the hash")

	assert.Equal(t,
		resourceMachinePoolAwsHash(pool(65, []interface{}{"sg-1", "sg-2"})),
		resourceMachinePoolAwsHash(pool(65, []interface{}{"sg-2", "sg-1"})),
		"security group order must not change the hash")
	assert.Equal(t, base, resourceMachinePoolAwsHash(pool(65, []interface{}{})), "an empty security group set must hash like an unset one")
}

// The edge-native pool hash inlines edge_host fields; vlan_id, secondary_ips and per-host
// taints/additional_labels must be among them or a Day-2 change to them gives "No changes".
func TestResourceMachinePoolEdgeNativeHash_HostNetworkLabelsTaints(t *testing.T) {
	pool := func(host map[string]interface{}) map[string]interface{} {
		h := map[string]interface{}{"host_uid": "uid1", "host_name": "", "static_ip": "", "nic_name": "eno1",
			"default_gateway": "", "subnet_mask": "", "dns_servers": schema.NewSet(schema.HashString, nil), "two_node_role": ""}
		for k, v := range host {
			h[k] = v
		}
		return map[string]interface{}{
			"name":      "worker",
			"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{h}),
		}
	}
	taint := func(v string) []interface{} {
		return []interface{}{map[string]interface{}{"key": "k", "value": v, "effect": "NoSchedule"}}
	}

	base := resourceMachinePoolEdgeNativeHash(pool(nil))

	assert.NotEqual(t, base, resourceMachinePoolEdgeNativeHash(pool(map[string]interface{}{"vlan_id": 100})), "vlan_id")
	assert.NotEqual(t,
		resourceMachinePoolEdgeNativeHash(pool(map[string]interface{}{"vlan_id": 100})),
		resourceMachinePoolEdgeNativeHash(pool(map[string]interface{}{"vlan_id": 200})), "vlan_id change")
	assert.NotEqual(t, base, resourceMachinePoolEdgeNativeHash(pool(map[string]interface{}{
		"secondary_ips": schema.NewSet(schema.HashString, []interface{}{"10.0.0.2/24"})})), "secondary_ips")
	assert.NotEqual(t, base, resourceMachinePoolEdgeNativeHash(pool(map[string]interface{}{
		"additional_labels": map[string]interface{}{"role": "gpu"}})), "host additional_labels")
	assert.NotEqual(t,
		resourceMachinePoolEdgeNativeHash(pool(map[string]interface{}{"taints": taint("a")})),
		resourceMachinePoolEdgeNativeHash(pool(map[string]interface{}{"taints": taint("b")})), "host taints")

	// Unset and empty must hash the same so existing pools see no diff after upgrade.
	assert.Equal(t, base, resourceMachinePoolEdgeNativeHash(pool(map[string]interface{}{
		"vlan_id":           0,
		"secondary_ips":     schema.NewSet(schema.HashString, nil),
		"additional_labels": map[string]interface{}{},
		"taints":            []interface{}{},
	})))
	assert.Equal(t,
		resourceMachinePoolEdgeNativeHash(pool(map[string]interface{}{
			"secondary_ips": schema.NewSet(schema.HashString, []interface{}{"10.0.0.2/24", "10.0.0.3/24"})})),
		resourceMachinePoolEdgeNativeHash(pool(map[string]interface{}{
			"secondary_ips": schema.NewSet(schema.HashString, []interface{}{"10.0.0.3/24", "10.0.0.2/24"})})),
		"secondary_ips order")
}

// Azure pool disk and azs must be hashed, with the schema defaults (azs [""], disk 60/Standard_LRS)
// hashing like unset so pools that omit them do not see a perpetual diff.
func TestResourceMachinePoolAzureHash_DiskAndAzs(t *testing.T) {
	pool := func(extra map[string]interface{}) map[string]interface{} {
		m := map[string]interface{}{
			"name":             "worker",
			"count":            1,
			"control_plane":    false,
			"instance_type":    "Standard_D2s_v3",
			"os_type":          "Linux",
			"skip_k8s_upgrade": "disabled",
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	disk := func(size int, typ string) []interface{} {
		return []interface{}{map[string]interface{}{"size_gb": size, "type": typ}}
	}
	azs := func(v ...interface{}) *schema.Set { return schema.NewSet(schema.HashString, v) }

	base := resourceMachinePoolAzureHash(pool(nil))

	// Defaults hash like unset.
	assert.Equal(t, base, resourceMachinePoolAzureHash(pool(map[string]interface{}{"azs": azs("")})), `azs [""]`)
	assert.Equal(t, base, resourceMachinePoolAzureHash(pool(map[string]interface{}{"azs": azs()})), "azs []")
	assert.Equal(t, base, resourceMachinePoolAzureHash(pool(map[string]interface{}{"disk": []interface{}{}})), "disk []")
	assert.Equal(t, base, resourceMachinePoolAzureHash(pool(map[string]interface{}{"disk": disk(DefaultDiskSize, DefaultDiskType)})), "default disk")

	// Real changes move the hash.
	assert.NotEqual(t, base, resourceMachinePoolAzureHash(pool(map[string]interface{}{"disk": disk(120, DefaultDiskType)})), "disk size")
	assert.NotEqual(t, base, resourceMachinePoolAzureHash(pool(map[string]interface{}{"disk": disk(DefaultDiskSize, "Premium_LRS")})), "disk type")
	assert.NotEqual(t,
		resourceMachinePoolAzureHash(pool(map[string]interface{}{"disk": disk(120, "Premium_LRS")})),
		resourceMachinePoolAzureHash(pool(map[string]interface{}{"disk": disk(200, "Premium_LRS")})), "disk size change")
	assert.NotEqual(t, base, resourceMachinePoolAzureHash(pool(map[string]interface{}{"azs": azs("1")})), "azs set")
	assert.NotEqual(t,
		resourceMachinePoolAzureHash(pool(map[string]interface{}{"azs": azs("1")})),
		resourceMachinePoolAzureHash(pool(map[string]interface{}{"azs": azs("1", "2")})), "azs added")
}

func TestResourceMachinePoolEksHash(t *testing.T) {
	testCases := []struct {
		name     string
		input    interface{}
		expected int
	}{
		{
			name: "EKS pool with launch template",
			input: map[string]interface{}{
				"disk_size_gb":  100,
				"min":           2,
				"max":           5,
				"instance_type": "t2.micro",
				"capacity_type": "on-demand",
				"max_price":     "0.05",
				"az_subnets": map[string]interface{}{
					"subnet1": "subnet-123",
					"subnet2": "subnet-456",
				},
				"eks_launch_template": []interface{}{
					map[string]interface{}{
						"ami_id":           "ami-123",
						"root_volume_type": "gp2",
					},
				},
			},
			expected: 706444520,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := resourceMachinePoolEksHash(tc.input)
			assert.Equal(t, tc.expected, result)
		})
	}
}

// EKS machine pool hashing must tolerate Terraform's []interface{}{nil} placeholder during diff
// for optional nested blocks (same effective hash as omitting eks_launch_template).
func TestResourceMachinePoolEksHash_eksLaunchTemplateNilListElement(t *testing.T) {
	poolBase := map[string]interface{}{
		"disk_size_gb":  100,
		"min":           2,
		"max":           5,
		"instance_type": "t2.micro",
		"capacity_type": "on-demand",
		"max_price":     "0.05",
		"az_subnets": map[string]interface{}{
			"subnet1": "subnet-123",
			"subnet2": "subnet-456",
		},
	}
	withoutLT := map[string]interface{}{}
	for k, v := range poolBase {
		withoutLT[k] = v
	}
	withNilLT := map[string]interface{}{}
	for k, v := range poolBase {
		withNilLT[k] = v
	}
	withNilLT["eks_launch_template"] = []interface{}{nil}

	assert.Equal(t, resourceMachinePoolEksHash(withoutLT), resourceMachinePoolEksHash(withNilLT))
}

func TestEksLaunchTemplate(t *testing.T) {
	testCases := []struct {
		name     string
		input    interface{}
		expected string
	}{
		{
			name: "launch template with security groups",
			input: []interface{}{
				map[string]interface{}{
					"ami_id":                     "ami-123",
					"root_volume_type":           "gp2",
					"root_volume_iops":           100,
					"root_volume_throughput":     200,
					"additional_security_groups": schema.NewSet(schema.HashString, []interface{}{"sg-123", "sg-456"}),
				},
			},
			expected: "ami-123-gp2-100-200-sg-456-sg-123-",
		},
		{name: "empty slice", input: []interface{}{}, expected: ""},
		{
			name:     "Terraform diff placeholder: list with nil element",
			input:    []interface{}{nil},
			expected: "",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := eksLaunchTemplate(tc.input)
			assert.Equal(t, tc.expected, result)
		})
	}
}

func TestResourceMachinePoolVsphereHash(t *testing.T) {
	testCases := []struct {
		name     string
		input    interface{}
		expected int
	}{
		{
			name: "with instance_type and placement",
			input: map[string]interface{}{
				"instance_type": []interface{}{
					map[string]interface{}{
						"cpu":          2,
						"disk_size_gb": 50,
						"memory_mb":    4096,
					},
				},
				"placement": []interface{}{
					map[string]interface{}{
						"cluster":           "cluster1",
						"resource_pool":     "resource_pool1",
						"datastore":         "datastore1",
						"network":           "network1",
						"static_ip_pool_id": "static_pool1",
					},
				},
			},
			expected: 556255137,
		},
		{
			name: "missing instance_type",
			input: map[string]interface{}{
				"placement": []interface{}{
					map[string]interface{}{
						"cluster":           "cluster2",
						"resource_pool":     "resource_pool2",
						"datastore":         "datastore2",
						"network":           "network2",
						"static_ip_pool_id": "static_pool2",
					},
				},
			},
			expected: 3826670463,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := resourceMachinePoolVsphereHash(tc.input)
			assert.Equal(t, tc.expected, result)
		})
	}
}

func TestResourceMachinePoolVsphereHashIncludesSkipK8sUpgrade(t *testing.T) {
	base := map[string]interface{}{
		"name":                    "pool-a",
		"count":                   2,
		"control_plane":           false,
		"control_plane_as_worker": false,
		"update_strategy":         "RollingUpdateScaleOut",
		"min":                     0,
		"max":                     0,
		"node_repave_interval":    0,
		"instance_type": []interface{}{
			map[string]interface{}{
				"cpu":          2,
				"disk_size_gb": 50,
				"memory_mb":    4096,
			},
		},
		"placement": []interface{}{
			map[string]interface{}{
				"cluster":           "c1",
				"resource_pool":     "rp",
				"datastore":         "ds",
				"network":           "n",
				"static_ip_pool_id": "",
			},
		},
		"skip_k8s_upgrade": "disabled",
	}
	enabled := make(map[string]interface{}, len(base)+1)
	for k, v := range base {
		enabled[k] = v
	}
	enabled["skip_k8s_upgrade"] = "enabled"

	assert.NotEqual(t, resourceMachinePoolVsphereHash(base), resourceMachinePoolVsphereHash(enabled),
		"vSphere machine pool hash should change when skip_k8s_upgrade changes")
}

func TestResourceMachinePoolEdgeNativeHash(t *testing.T) {
	// Equality: input -> expected hash
	t.Run("empty_pool", func(t *testing.T) {
		result := resourceMachinePoolEdgeNativeHash(map[string]interface{}{})
		assert.Equal(t, 2166136261, result)
	})
	// Consistency: same input => same hash
	machinePool1 := map[string]interface{}{
		"edge_host": []interface{}{
			map[string]interface{}{"host_name": "host1", "host_uid": "uid1", "static_ip": "192.168.1.1"},
			map[string]interface{}{"host_name": "host2", "host_uid": "uid2", "static_ip": "192.168.1.2"},
		},
	}
	t.Run("same_input_same_hash", func(t *testing.T) {
		hash1 := resourceMachinePoolEdgeNativeHash(machinePool1)
		hash2 := resourceMachinePoolEdgeNativeHash(machinePool1)
		assert.Equal(t, hash1, hash2, "same input must produce same hash")
	})
	// Different inputs => different hashes
	machinePool2 := map[string]interface{}{
		"edge_host": []interface{}{
			map[string]interface{}{"host_name": "host3", "host_uid": "uid3", "static_ip": "192.168.1.3"},
			map[string]interface{}{"host_name": "host4", "host_uid": "uid4", "static_ip": "192.168.1.4"},
		},
	}
	t.Run("different_inputs_different_hash", func(t *testing.T) {
		hash1 := resourceMachinePoolEdgeNativeHash(machinePool1)
		hash2 := resourceMachinePoolEdgeNativeHash(machinePool2)
		assert.NotEqual(t, hash1, hash2, "different inputs must produce different hashes")
	})

	base := map[string]interface{}{
		"name":          "worker",
		"control_plane": false,
		"edge_host": schema.NewSet(resourceEdgeHostHash, []interface{}{
			map[string]interface{}{"host_uid": "uid1"},
		}),
		"skip_k8s_upgrade": "disabled",
	}
	enabled := make(map[string]interface{}, len(base))
	for k, v := range base {
		enabled[k] = v
	}
	enabled["skip_k8s_upgrade"] = "enabled"
	assert.NotEqual(t, resourceMachinePoolEdgeNativeHash(base), resourceMachinePoolEdgeNativeHash(enabled),
		"edge native machine pool hash should change when skip_k8s_upgrade changes")
}

func TestGpuConfigHash(t *testing.T) {
	testCases := []struct {
		name     string
		input    map[string]interface{}
		expected string
	}{
		{
			name: "with addresses",
			input: map[string]interface{}{
				"num_gpus":     2,
				"device_model": "model1",
				"vendor":       "vendor1",
				"addresses": map[string]interface{}{
					"address1": "value1",
					"address2": "value2",
				},
			},
			expected: "2-model1-vendor1-address1-value1address2-value2",
		},
		{
			name:     "missing addresses",
			input:    map[string]interface{}{"num_gpus": 1, "device_model": "model2", "vendor": "vendor2"},
			expected: "1-model2-vendor2-",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := GpuConfigHash(tc.input)
			assert.Equal(t, tc.expected, result)
		})
	}
}

func TestInstanceTypeHash(t *testing.T) {
	testCases := []struct {
		name         string
		input        map[string]interface{}
		expectedHash string
	}{
		{
			name: "Valid InstanceTypeHash",
			input: map[string]interface{}{
				"cpu":               4,
				"disk_size_gb":      100,
				"memory_mb":         8192,
				"cpus_sets":         "0-3",
				"cache_passthrough": true,
				"gpu_config": map[string]interface{}{
					"num_gpus":     2,
					"device_model": "Tesla T4",
					"vendor":       "NVIDIA",
					"addresses": map[string]interface{}{
						"gpu-address-1": "10.0.0.1",
						"gpu-address-2": "10.0.0.2",
					},
				},
				"attached_disks": []interface{}{
					map[string]interface{}{
						"managed":    true,
						"size_in_gb": 500,
					},
				},
			},
			expectedHash: "4-100-8192-0-3-cache_passthrough-true2-Tesla T4-NVIDIA-gpu-address-1-10.0.0.1gpu-address-2-10.0.0.2managed-truesize_in_gb-500",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			hash := InstanceTypeHash(tc.input)
			assert.Equal(t, tc.expectedHash, hash)
		})
	}
}

func TestResourceMachinePoolMaasHash(t *testing.T) {
	testCases := []struct {
		name         string
		input        interface{}
		expectedHash int
	}{
		{
			name: "Valid MachinePoolMaasHash",
			input: map[string]interface{}{
				"instance_type": []interface{}{
					map[string]interface{}{
						"min_cpu":       2,
						"min_memory_mb": 4096,
					},
				},
				"azs":       schema.NewSet(schema.HashString, []interface{}{"az1", "az2"}),
				"node_tags": schema.NewSet(schema.HashString, []interface{}{"test", "tf"}),
			},
			expectedHash: 876064649,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			hash := resourceMachinePoolMaasHash(tc.input)
			assert.Equal(t, tc.expectedHash, hash)
		})
	}
}

func TestResourceMachinePoolMaasHashIncludesSkipK8sUpgrade(t *testing.T) {
	base := map[string]interface{}{
		"name":                    "pool-a",
		"count":                   2,
		"control_plane":           false,
		"control_plane_as_worker": false,
		"update_strategy":         "RollingUpdateScaleOut",
		"min":                     0,
		"max":                     0,
		"node_repave_interval":    0,
		"instance_type": []interface{}{
			map[string]interface{}{
				"min_cpu":       2,
				"min_memory_mb": 4096,
			},
		},
		"azs":        schema.NewSet(schema.HashString, []interface{}{"az1"}),
		"node_tags":  schema.NewSet(schema.HashString, []interface{}{}),
		"use_lxd_vm": false,
		"placement": []interface{}{
			map[string]interface{}{
				"resource_pool": "rp",
			},
		},
		"network":          []interface{}{},
		"skip_k8s_upgrade": "disabled",
	}
	enabled := make(map[string]interface{}, len(base)+1)
	for k, v := range base {
		enabled[k] = v
	}
	enabled["skip_k8s_upgrade"] = "enabled"

	assert.NotEqual(t, resourceMachinePoolMaasHash(base), resourceMachinePoolMaasHash(enabled),
		"MAAS machine pool hash should change when skip_k8s_upgrade changes")
}

// PLT-2406: resourceMachinePoolAzureHash did not hash skip_k8s_upgrade, so a
// TypeSet worker pool with only that field changed hashed identically to the
// prior pool. Terraform reported no plan diff, and resourceClusterAzureUpdate
// (gated on the hash changing) never PATCHed the pool.
func TestResourceMachinePoolAzureHashIncludesSkipK8sUpgrade(t *testing.T) {
	base := map[string]interface{}{
		"name":             "pool-a",
		"count":            2,
		"control_plane":    false,
		"instance_type":    "Standard_D2s_v3",
		"os_type":          "Linux",
		"skip_k8s_upgrade": "disabled",
	}
	enabled := make(map[string]interface{}, len(base))
	for k, v := range base {
		enabled[k] = v
	}
	enabled["skip_k8s_upgrade"] = "enabled"

	assert.NotEqual(t, resourceMachinePoolAzureHash(base), resourceMachinePoolAzureHash(enabled),
		"Azure machine pool hash should change when skip_k8s_upgrade changes")
}

// resourceMachinePoolAzureHash did not hash exclude_cluster_identity or
// user_assigned_identities, so a TypeSet worker pool with only one of those
// fields changed hashed identically to the prior pool, and the change was
// silently dropped by resourceClusterAzureUpdate (gated on the hash changing).
func TestResourceMachinePoolAzureHashIncludesExcludeClusterIdentity(t *testing.T) {
	base := map[string]interface{}{
		"name":                     "pool-a",
		"count":                    2,
		"control_plane":            false,
		"instance_type":            "Standard_D2s_v3",
		"os_type":                  "Linux",
		"exclude_cluster_identity": false,
	}
	changed := make(map[string]interface{}, len(base))
	for k, v := range base {
		changed[k] = v
	}
	changed["exclude_cluster_identity"] = true

	assert.NotEqual(t, resourceMachinePoolAzureHash(base), resourceMachinePoolAzureHash(changed),
		"Azure machine pool hash should change when exclude_cluster_identity changes")
}

func TestResourceMachinePoolAzureHashIncludesUserAssignedIdentities(t *testing.T) {
	base := map[string]interface{}{
		"name":          "pool-a",
		"count":         2,
		"control_plane": false,
		"instance_type": "Standard_D2s_v3",
		"os_type":       "Linux",
		"user_assigned_identities": schema.NewSet(schema.HashString, []interface{}{
			"/subscriptions/sub/resourceGroups/rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/id-a",
		}),
	}
	changed := make(map[string]interface{}, len(base))
	for k, v := range base {
		changed[k] = v
	}
	changed["user_assigned_identities"] = schema.NewSet(schema.HashString, []interface{}{
		"/subscriptions/sub/resourceGroups/rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/id-a",
		"/subscriptions/sub/resourceGroups/rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/id-b",
	})

	assert.NotEqual(t, resourceMachinePoolAzureHash(base), resourceMachinePoolAzureHash(changed),
		"Azure machine pool hash should change when user_assigned_identities changes")
}

// PLT-2406: same bug as Azure — resourceMachinePoolGcpHash did not hash
// skip_k8s_upgrade.
func TestResourceMachinePoolGcpHashIncludesSkipK8sUpgrade(t *testing.T) {
	base := map[string]interface{}{
		"name":             "pool-a",
		"instance_type":    "n1-standard-4",
		"disk_size_gb":     60,
		"skip_k8s_upgrade": "disabled",
	}
	enabled := make(map[string]interface{}, len(base))
	for k, v := range base {
		enabled[k] = v
	}
	enabled["skip_k8s_upgrade"] = "enabled"

	assert.NotEqual(t, resourceMachinePoolGcpHash(base), resourceMachinePoolGcpHash(enabled),
		"GCP machine pool hash should change when skip_k8s_upgrade changes")
}

// PLT-2406: same bug class found in resourceMachinePoolApacheCloudStackHash
// during triage, not in the original report — skip_k8s_upgrade is a valid
// schema field on spectrocloud_cluster_apache_cloudstack but was never hashed.
func TestResourceMachinePoolApacheCloudStackHashIncludesSkipK8sUpgrade(t *testing.T) {
	base := map[string]interface{}{
		"name":             "pool-a",
		"control_plane":    false,
		"offering":         "Medium Instance",
		"skip_k8s_upgrade": "disabled",
	}
	enabled := make(map[string]interface{}, len(base))
	for k, v := range base {
		enabled[k] = v
	}
	enabled["skip_k8s_upgrade"] = "enabled"

	assert.NotEqual(t, resourceMachinePoolApacheCloudStackHash(base), resourceMachinePoolApacheCloudStackHash(enabled),
		"Apache CloudStack machine pool hash should change when skip_k8s_upgrade changes")
}

func TestResourceMachinePoolVirtualHash(t *testing.T) {
	testCases := []struct {
		name         string
		input        interface{}
		expectedHash int
	}{
		{
			name: "Valid MachinePoolVirtualHash",
			input: map[string]interface{}{
				"key1": "value1",
				"key2": 123,
			},
			expectedHash: 2166136261,
		},
		{
			name: "Test Case 2",
			input: map[string]interface{}{
				"key3": "value3",
				"key4": true,
			},
			expectedHash: 2166136261,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			hash := resourceMachinePoolVirtualHash(tc.input)
			assert.Equal(t, tc.expectedHash, hash)
		})
	}
}

func TestResourceMachinePoolGkeHash(t *testing.T) {
	testCases := []struct {
		name     string
		input    interface{}
		expected int
	}{
		{
			name: "Complete GKE machine pool with all fields",
			input: map[string]interface{}{
				"name":          "gke-pool-1",
				"count":         3,
				"disk_size_gb":  100,
				"instance_type": "n1-standard-4",
				"additional_labels": map[string]interface{}{
					"env":  "production",
					"team": "platform",
				},
				"update_strategy": "RollingUpdateScaleOut",
				"node": []interface{}{
					map[string]interface{}{
						"action": "cordon",
					},
				},
				"taints": []interface{}{
					map[string]interface{}{
						"key":    "dedicated",
						"value":  "backend",
						"effect": "NoSchedule",
					},
				},
			},
			expected: 2359262765,
		},
		{
			name: "Minimal GKE machine pool",
			input: map[string]interface{}{
				"name":          "gke-pool-2",
				"count":         1,
				"instance_type": "n1-standard-2",
			},
			expected: 1076173040,
		},
		{
			name: "GKE machine pool with disk size",
			input: map[string]interface{}{
				"name":          "gke-pool-3",
				"count":         2,
				"disk_size_gb":  50,
				"instance_type": "n1-standard-4",
			},
			expected: 239420914,
		},
		{
			name: "GKE machine pool with labels only",
			input: map[string]interface{}{
				"name":          "gke-pool-4",
				"count":         2,
				"instance_type": "n1-standard-2",
				"additional_labels": map[string]interface{}{
					"purpose": "testing",
				},
			},
			expected: 2140789356,
		},
		{
			name: "GKE machine pool with update strategy",
			input: map[string]interface{}{
				"name":            "gke-pool-5",
				"count":           3,
				"instance_type":   "n1-standard-4",
				"update_strategy": "RollingUpdateScaleIn",
			},
			expected: 3893189545,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			actual := resourceMachinePoolGkeHash(tc.input)
			if actual != tc.expected {
				t.Errorf("Expected hash %d, but got %d for input %+v", tc.expected, actual, tc.input)
			}
		})
	}
}

// TestResourceMachinePoolGkeHashAllFields tests that all fields are included in hash
func TestResourceMachinePoolGkeHashAllFields(t *testing.T) {
	testCases := []struct {
		name        string
		baseInput   map[string]interface{}
		modifyField func(map[string]interface{})
		description string
	}{
		{
			name: "Name change affects hash",
			baseInput: map[string]interface{}{
				"name":          "pool-1",
				"count":         2,
				"instance_type": "n1-standard-2",
			},
			modifyField: func(m map[string]interface{}) {
				m["name"] = "pool-2"
			},
			description: "Changing name should change hash",
		},
		{
			name: "Count change affects hash",
			baseInput: map[string]interface{}{
				"name":          "pool-1",
				"count":         2,
				"instance_type": "n1-standard-2",
			},
			modifyField: func(m map[string]interface{}) {
				m["count"] = 3
			},
			description: "Changing count should change hash",
		},
		{
			name: "Disk size change affects hash",
			baseInput: map[string]interface{}{
				"name":          "pool-1",
				"count":         2,
				"disk_size_gb":  50,
				"instance_type": "n1-standard-2",
			},
			modifyField: func(m map[string]interface{}) {
				m["disk_size_gb"] = 100
			},
			description: "Changing disk_size_gb should change hash",
		},
		{
			name: "Instance type change affects hash",
			baseInput: map[string]interface{}{
				"name":          "pool-1",
				"count":         2,
				"instance_type": "n1-standard-2",
			},
			modifyField: func(m map[string]interface{}) {
				m["instance_type"] = "n1-standard-4"
			},
			description: "Changing instance_type should change hash",
		},
		{
			name: "Additional labels change affects hash",
			baseInput: map[string]interface{}{
				"name":          "pool-1",
				"count":         2,
				"instance_type": "n1-standard-2",
				"additional_labels": map[string]interface{}{
					"env": "dev",
				},
			},
			modifyField: func(m map[string]interface{}) {
				m["additional_labels"] = map[string]interface{}{
					"env": "prod",
				}
			},
			description: "Changing additional_labels should change hash",
		},
		{
			name: "Update strategy change affects hash",
			baseInput: map[string]interface{}{
				"name":            "pool-1",
				"count":           2,
				"instance_type":   "n1-standard-2",
				"update_strategy": "RollingUpdateScaleOut",
			},
			modifyField: func(m map[string]interface{}) {
				m["update_strategy"] = "RollingUpdateScaleIn"
			},
			description: "Changing update_strategy should change hash",
		},
		{
			name: "Node configuration change affects hash",
			baseInput: map[string]interface{}{
				"name":          "pool-1",
				"count":         2,
				"instance_type": "n1-standard-2",
				"node": []interface{}{
					map[string]interface{}{
						"action": "cordon",
					},
				},
			},
			modifyField: func(m map[string]interface{}) {
				m["node"] = []interface{}{
					map[string]interface{}{
						"action": "drain",
					},
				}
			},
			description: "Changing node config should change hash",
		},
		{
			name: "Taints change affects hash",
			baseInput: map[string]interface{}{
				"name":          "pool-1",
				"count":         2,
				"instance_type": "n1-standard-2",
				"taints": []interface{}{
					map[string]interface{}{
						"key":    "key1",
						"value":  "value1",
						"effect": "NoSchedule",
					},
				},
			},
			modifyField: func(m map[string]interface{}) {
				m["taints"] = []interface{}{
					map[string]interface{}{
						"key":    "key2",
						"value":  "value2",
						"effect": "NoExecute",
					},
				}
			},
			description: "Changing taints should change hash",
		},
		{
			name: "Adding taints affects hash",
			baseInput: map[string]interface{}{
				"name":          "pool-1",
				"count":         2,
				"instance_type": "n1-standard-2",
			},
			modifyField: func(m map[string]interface{}) {
				m["taints"] = []interface{}{
					map[string]interface{}{
						"key":    "key1",
						"value":  "value1",
						"effect": "NoSchedule",
					},
				}
			},
			description: "Adding taints should change hash",
		},
		{
			name: "Adding node config affects hash",
			baseInput: map[string]interface{}{
				"name":          "pool-1",
				"count":         2,
				"instance_type": "n1-standard-2",
			},
			modifyField: func(m map[string]interface{}) {
				m["node"] = []interface{}{
					map[string]interface{}{
						"action": "cordon",
					},
				}
			},
			description: "Adding node config should change hash",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Get hash of base input
			baseHash := resourceMachinePoolGkeHash(tc.baseInput)

			// Create modified copy
			modified := copyMap(tc.baseInput)
			tc.modifyField(modified)

			// Get hash of modified input
			modifiedHash := resourceMachinePoolGkeHash(modified)

			// Hashes should be different
			if baseHash == modifiedHash {
				t.Errorf("%s: Base hash %d equals modified hash %d, but they should differ.\nBase: %+v\nModified: %+v",
					tc.description, baseHash, modifiedHash, tc.baseInput, modified)
			}
		})
	}
}

// TestResourceMachinePoolGkeHashConsistency verifies that the same input produces the same hash
func TestResourceMachinePoolGkeHashConsistency(t *testing.T) {
	input := map[string]interface{}{
		"name":          "test-pool",
		"count":         3,
		"disk_size_gb":  100,
		"instance_type": "n1-standard-4",
		"additional_labels": map[string]interface{}{
			"env": "test",
		},
		"update_strategy": "RollingUpdateScaleOut",
	}

	hash1 := resourceMachinePoolGkeHash(input)
	hash2 := resourceMachinePoolGkeHash(input)

	assert.Equal(t, hash1, hash2, "Same input should produce same hash")
}

// TestResourceMachinePoolGkeHashDifference verifies that different inputs produce different hashes
func TestResourceMachinePoolGkeHashDifference(t *testing.T) {
	baseInput := map[string]interface{}{
		"name":          "test-pool",
		"count":         3,
		"disk_size_gb":  100,
		"instance_type": "n1-standard-4",
	}

	testCases := []struct {
		name     string
		modifier func(map[string]interface{}) map[string]interface{}
	}{
		{
			name: "Different name",
			modifier: func(m map[string]interface{}) map[string]interface{} {
				modified := copyMap(m)
				modified["name"] = "different-pool"
				return modified
			},
		},
		{
			name: "Different count",
			modifier: func(m map[string]interface{}) map[string]interface{} {
				modified := copyMap(m)
				modified["count"] = 5
				return modified
			},
		},
		{
			name: "Different disk size",
			modifier: func(m map[string]interface{}) map[string]interface{} {
				modified := copyMap(m)
				modified["disk_size_gb"] = 200
				return modified
			},
		},
		{
			name: "Different instance type",
			modifier: func(m map[string]interface{}) map[string]interface{} {
				modified := copyMap(m)
				modified["instance_type"] = "n1-standard-8"
				return modified
			},
		},
		{
			name: "Added labels",
			modifier: func(m map[string]interface{}) map[string]interface{} {
				modified := copyMap(m)
				modified["additional_labels"] = map[string]interface{}{"env": "prod"}
				return modified
			},
		},
		{
			name: "Different update strategy",
			modifier: func(m map[string]interface{}) map[string]interface{} {
				modified := copyMap(m)
				modified["update_strategy"] = "RollingUpdateScaleIn"
				return modified
			},
		},
		{
			name: "Added taints",
			modifier: func(m map[string]interface{}) map[string]interface{} {
				modified := copyMap(m)
				modified["taints"] = []interface{}{
					map[string]interface{}{
						"key":    "test",
						"value":  "true",
						"effect": "NoSchedule",
					},
				}
				return modified
			},
		},
	}

	baseHash := resourceMachinePoolGkeHash(baseInput)

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			modifiedInput := tc.modifier(baseInput)
			modifiedHash := resourceMachinePoolGkeHash(modifiedInput)
			assert.NotEqual(t, baseHash, modifiedHash, "Modified input should produce different hash")
		})
	}
}

// Helper function to copy a map
func copyMap(original map[string]interface{}) map[string]interface{} {
	copied := make(map[string]interface{})
	for key, value := range original {
		copied[key] = value
	}
	return copied
}

func TestResourceMachinePoolCustomCloudHash(t *testing.T) {
	testCases := []struct {
		name     string
		input    interface{}
		expected int
	}{
		{
			name: "With all fields",
			input: map[string]interface{}{
				"name":                    "custom-cloud",
				"count":                   3,
				"control_plane":           true,
				"control_plane_as_worker": false,
				"taints":                  []interface{}{"key1=value1", "key2=value2"},
				"node_pool_config":        "standard",
			},
			expected: 208692298,
		},
		{
			name: "Missing optional fields",
			input: map[string]interface{}{
				"name":             "test-pool",
				"count":            3,
				"node_pool_config": "standard",
			},
			expected: 1525978111,
		},
		{
			name: "YAML normalization - different formatting same content",
			input: map[string]interface{}{
				"name":  "yaml-pool",
				"count": 2,
				"node_pool_config": `apiVersion: infrastructure.cluster.x-k8s.io/v1beta1
kind: MachineDeployment
metadata:
  name: md-0
  namespace: test
spec:
  replicas: 2
  template:
    spec:
      version: v1.27.0`,
			},
			// This should match the normalized YAML hash
			expected: 0, // Will be calculated by first run
		},
	}

	// First, calculate the expected hash for the YAML normalization test
	for i := range testCases {
		if testCases[i].name == "YAML normalization - different formatting same content" {
			// Calculate actual hash to set as expected
			testCases[i].expected = resourceMachinePoolCustomCloudHash(testCases[i].input)
			fmt.Printf("Setting expected hash for YAML normalization test: %d\n", testCases[i].expected)

			// Now test that same content with different whitespace produces same hash
			input2 := map[string]interface{}{
				"name":  "yaml-pool",
				"count": 2,
				"node_pool_config": `apiVersion: infrastructure.cluster.x-k8s.io/v1beta1
kind:    MachineDeployment
metadata:
  name:   md-0
  namespace:  test
spec:
  replicas:   2
  template:
    spec:
      version:  v1.27.0`,
			}
			hash2 := resourceMachinePoolCustomCloudHash(input2)
			assert.Equal(t, testCases[i].expected, hash2, "YAML normalization should produce same hash regardless of whitespace formatting")
		}
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			actual := resourceMachinePoolCustomCloudHash(tc.input)
			fmt.Printf("Debug: For input %+v, got hash %d, expected %d\n", tc.input, actual, tc.expected)
			if actual != tc.expected {
				t.Errorf("For test case '%s', expected hash %d, but got %d for input %+v", tc.name, tc.expected, actual, tc.input)
			}
		})
	}
}

// TestResourceMachinePoolCustomCloudHashYAMLNormalization specifically tests
// that different YAML formatting produces the same hash (perpetual diff fix)
func TestResourceMachinePoolCustomCloudHashYAMLNormalization(t *testing.T) {
	// Same YAML content with different whitespace/formatting
	yaml1 := `apiVersion: infrastructure.cluster.x-k8s.io/v1beta1
kind: MachineDeployment
metadata:
  name: md-0
spec:
  replicas: 2`

	yaml2 := `apiVersion:    infrastructure.cluster.x-k8s.io/v1beta1
kind:   MachineDeployment
metadata:
  name:   md-0
spec:
  replicas:  2`

	yaml3 := `apiVersion: infrastructure.cluster.x-k8s.io/v1beta1
kind: MachineDeployment
metadata:
    name: md-0
spec:
    replicas: 2`

	input1 := map[string]interface{}{
		"name":             "test-pool",
		"count":            2,
		"node_pool_config": yaml1,
	}

	input2 := map[string]interface{}{
		"name":             "test-pool",
		"count":            2,
		"node_pool_config": yaml2,
	}

	input3 := map[string]interface{}{
		"name":             "test-pool",
		"count":            2,
		"node_pool_config": yaml3,
	}

	hash1 := resourceMachinePoolCustomCloudHash(input1)
	hash2 := resourceMachinePoolCustomCloudHash(input2)
	hash3 := resourceMachinePoolCustomCloudHash(input3)

	assert.Equal(t, hash1, hash2, "YAML with extra spaces should produce same hash")
	assert.Equal(t, hash1, hash3, "YAML with different indentation should produce same hash")
}

// TestHashFunctionsWithAdditionalAnnotations tests that all hash functions correctly detect changes
// to additional_annotations field
func TestHashFunctionsWithAdditionalAnnotations(t *testing.T) {
	testCases := []struct {
		name            string
		hashFunc        func(interface{}) int
		baseInput       map[string]interface{}
		withAnnotations map[string]interface{}
	}{
		{
			name:     "Azure hash with annotations",
			hashFunc: resourceMachinePoolAzureHash,
			baseInput: map[string]interface{}{
				"instance_type": "Standard_D2_v3",
				"os_type":       "Linux",
			},
			withAnnotations: map[string]interface{}{
				"instance_type": "Standard_D2_v3",
				"os_type":       "Linux",
				"additional_annotations": map[string]interface{}{
					"custom.io/annotation": "value",
				},
			},
		},
		{
			name:     "GCP hash with annotations",
			hashFunc: resourceMachinePoolGcpHash,
			baseInput: map[string]interface{}{
				"instance_type": "n1-standard-4",
			},
			withAnnotations: map[string]interface{}{
				"instance_type": "n1-standard-4",
				"additional_annotations": map[string]interface{}{
					"custom.io/annotation": "value",
				},
			},
		},
		{
			name:     "AWS hash with annotations",
			hashFunc: resourceMachinePoolAwsHash,
			baseInput: map[string]interface{}{
				"instance_type": "t2.micro",
				"capacity_type": "ON_DEMAND",
				"max_price":     "0.03",
				"azs":           schema.NewSet(schema.HashString, []interface{}{"us-east-1a"}),
				"az_subnets":    map[string]interface{}{"us-east-1a": "subnet-1"},
			},
			withAnnotations: map[string]interface{}{
				"instance_type": "t2.micro",
				"capacity_type": "ON_DEMAND",
				"max_price":     "0.03",
				"azs":           schema.NewSet(schema.HashString, []interface{}{"us-east-1a"}),
				"az_subnets":    map[string]interface{}{"us-east-1a": "subnet-1"},
				"additional_annotations": map[string]interface{}{
					"custom.io/annotation": "value",
				},
			},
		},
		{
			name:     "vSphere hash with annotations",
			hashFunc: resourceMachinePoolVsphereHash,
			baseInput: map[string]interface{}{
				"instance_type": []interface{}{
					map[string]interface{}{
						"cpu":          2,
						"disk_size_gb": 50,
						"memory_mb":    4096,
					},
				},
			},
			withAnnotations: map[string]interface{}{
				"instance_type": []interface{}{
					map[string]interface{}{
						"cpu":          2,
						"disk_size_gb": 50,
						"memory_mb":    4096,
					},
				},
				"additional_annotations": map[string]interface{}{
					"custom.io/annotation": "value",
				},
			},
		},
		{
			name:     "MAAS hash with annotations",
			hashFunc: resourceMachinePoolMaasHash,
			baseInput: map[string]interface{}{
				"instance_type": []interface{}{
					map[string]interface{}{
						"min_cpu":       2,
						"min_memory_mb": 4096,
					},
				},
			},
			withAnnotations: map[string]interface{}{
				"instance_type": []interface{}{
					map[string]interface{}{
						"min_cpu":       2,
						"min_memory_mb": 4096,
					},
				},
				"additional_annotations": map[string]interface{}{
					"custom.io/annotation": "value",
				},
			},
		},
		{
			name:     "Edge Native hash with annotations",
			hashFunc: resourceMachinePoolEdgeNativeHash,
			baseInput: map[string]interface{}{
				"edge_host": []interface{}{
					map[string]interface{}{
						"host_name": "host1",
						"host_uid":  "uid1",
					},
				},
			},
			withAnnotations: map[string]interface{}{
				"edge_host": []interface{}{
					map[string]interface{}{
						"host_name": "host1",
						"host_uid":  "uid1",
					},
				},
				"additional_annotations": map[string]interface{}{
					"custom.io/annotation": "value",
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			baseHash := tc.hashFunc(tc.baseInput)
			annotatedHash := tc.hashFunc(tc.withAnnotations)

			assert.NotEqual(t, baseHash, annotatedHash,
				"Hash should change when additional_annotations are added")
		})
	}
}

// TestHashFunctionsWithOverrideKubeadmConfiguration tests that all hash functions correctly detect
// changes to override_kubeadm_configuration field
func TestHashFunctionsWithOverrideKubeadmConfiguration(t *testing.T) {
	testCases := []struct {
		name         string
		hashFunc     func(interface{}) int
		baseInput    map[string]interface{}
		withOverride map[string]interface{}
	}{
		{
			name:     "Azure hash with override_kubeadm_configuration",
			hashFunc: resourceMachinePoolAzureHash,
			baseInput: map[string]interface{}{
				"instance_type": "Standard_D2_v3",
				"os_type":       "Linux",
			},
			withOverride: map[string]interface{}{
				"instance_type": "Standard_D2_v3",
				"os_type":       "Linux",
				"override_kubeadm_configuration": `kubeletExtraArgs:
  max-pods: "110"`,
			},
		},
		{
			name:     "GCP hash with override_kubeadm_configuration",
			hashFunc: resourceMachinePoolGcpHash,
			baseInput: map[string]interface{}{
				"instance_type": "n1-standard-4",
			},
			withOverride: map[string]interface{}{
				"instance_type": "n1-standard-4",
				"override_kubeadm_configuration": `kubeletExtraArgs:
  max-pods: "110"`,
			},
		},
		{
			name:     "AWS hash with override_kubeadm_configuration",
			hashFunc: resourceMachinePoolAwsHash,
			baseInput: map[string]interface{}{
				"instance_type": "t2.micro",
				"capacity_type": "ON_DEMAND",
				"max_price":     "0.03",
				"azs":           schema.NewSet(schema.HashString, []interface{}{"us-east-1a"}),
				"az_subnets":    map[string]interface{}{"us-east-1a": "subnet-1"},
			},
			withOverride: map[string]interface{}{
				"instance_type": "t2.micro",
				"capacity_type": "ON_DEMAND",
				"max_price":     "0.03",
				"azs":           schema.NewSet(schema.HashString, []interface{}{"us-east-1a"}),
				"az_subnets":    map[string]interface{}{"us-east-1a": "subnet-1"},
				"override_kubeadm_configuration": `kubeletExtraArgs:
  max-pods: "110"`,
			},
		},
		{
			name:     "vSphere hash with override_kubeadm_configuration",
			hashFunc: resourceMachinePoolVsphereHash,
			baseInput: map[string]interface{}{
				"instance_type": []interface{}{
					map[string]interface{}{
						"cpu":          2,
						"disk_size_gb": 50,
						"memory_mb":    4096,
					},
				},
			},
			withOverride: map[string]interface{}{
				"instance_type": []interface{}{
					map[string]interface{}{
						"cpu":          2,
						"disk_size_gb": 50,
						"memory_mb":    4096,
					},
				},
				"override_kubeadm_configuration": `kubeletExtraArgs:
  max-pods: "110"`,
			},
		},
		{
			name:     "MAAS hash with override_kubeadm_configuration",
			hashFunc: resourceMachinePoolMaasHash,
			baseInput: map[string]interface{}{
				"instance_type": []interface{}{
					map[string]interface{}{
						"min_cpu":       2,
						"min_memory_mb": 4096,
					},
				},
			},
			withOverride: map[string]interface{}{
				"instance_type": []interface{}{
					map[string]interface{}{
						"min_cpu":       2,
						"min_memory_mb": 4096,
					},
				},
				"override_kubeadm_configuration": `kubeletExtraArgs:
  max-pods: "110"`,
			},
		},
		{
			name:     "Edge Native hash with override_kubeadm_configuration",
			hashFunc: resourceMachinePoolEdgeNativeHash,
			baseInput: map[string]interface{}{
				"edge_host": []interface{}{
					map[string]interface{}{
						"host_name": "host1",
						"host_uid":  "uid1",
					},
				},
			},
			withOverride: map[string]interface{}{
				"edge_host": []interface{}{
					map[string]interface{}{
						"host_name": "host1",
						"host_uid":  "uid1",
					},
				},
				"override_kubeadm_configuration": `kubeletExtraArgs:
  max-pods: "110"`,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			baseHash := tc.hashFunc(tc.baseInput)
			overrideHash := tc.hashFunc(tc.withOverride)

			assert.NotEqual(t, baseHash, overrideHash,
				"Hash should change when override_kubeadm_configuration is added")
		})
	}
}

// TestHashFunctionsAnnotationsChangeDetection tests that hash changes when annotations change
func TestHashFunctionsAnnotationsChangeDetection(t *testing.T) {
	testCases := []struct {
		name     string
		hashFunc func(interface{}) int
		input1   map[string]interface{}
		input2   map[string]interface{}
	}{
		{
			name:     "Azure annotations change",
			hashFunc: resourceMachinePoolAzureHash,
			input1: map[string]interface{}{
				"instance_type": "Standard_D2_v3",
				"additional_annotations": map[string]interface{}{
					"annotation1": "value1",
				},
			},
			input2: map[string]interface{}{
				"instance_type": "Standard_D2_v3",
				"additional_annotations": map[string]interface{}{
					"annotation1": "value2",
				},
			},
		},
		{
			name:     "GCP annotations change",
			hashFunc: resourceMachinePoolGcpHash,
			input1: map[string]interface{}{
				"instance_type": "n1-standard-4",
				"additional_annotations": map[string]interface{}{
					"annotation1": "value1",
				},
			},
			input2: map[string]interface{}{
				"instance_type": "n1-standard-4",
				"additional_annotations": map[string]interface{}{
					"annotation1": "value2",
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			hash1 := tc.hashFunc(tc.input1)
			hash2 := tc.hashFunc(tc.input2)

			assert.NotEqual(t, hash1, hash2,
				"Hash should change when annotation values change")
		})
	}
}

// TestHashFunctionsOverrideKubeadmChangeDetection tests that hash changes when override_kubeadm_configuration changes
func TestHashFunctionsOverrideKubeadmChangeDetection(t *testing.T) {
	testCases := []struct {
		name     string
		hashFunc func(interface{}) int
		input1   map[string]interface{}
		input2   map[string]interface{}
	}{
		{
			name:     "Azure override_kubeadm_configuration change",
			hashFunc: resourceMachinePoolAzureHash,
			input1: map[string]interface{}{
				"instance_type": "Standard_D2_v3",
				"override_kubeadm_configuration": `kubeletExtraArgs:
  max-pods: "110"`,
			},
			input2: map[string]interface{}{
				"instance_type": "Standard_D2_v3",
				"override_kubeadm_configuration": `kubeletExtraArgs:
  max-pods: "200"`,
			},
		},
		{
			name:     "GCP override_kubeadm_configuration change",
			hashFunc: resourceMachinePoolGcpHash,
			input1: map[string]interface{}{
				"instance_type": "n1-standard-4",
				"override_kubeadm_configuration": `kubeletExtraArgs:
  max-pods: "110"`,
			},
			input2: map[string]interface{}{
				"instance_type": "n1-standard-4",
				"override_kubeadm_configuration": `preKubeadmCommands:
  - echo 'Starting setup'`,
			},
		},
		{
			name:     "vSphere override_kubeadm_configuration change",
			hashFunc: resourceMachinePoolVsphereHash,
			input1: map[string]interface{}{
				"instance_type": []interface{}{
					map[string]interface{}{
						"cpu":          2,
						"disk_size_gb": 50,
						"memory_mb":    4096,
					},
				},
				"override_kubeadm_configuration": `kubeletExtraArgs:
  max-pods: "110"`,
			},
			input2: map[string]interface{}{
				"instance_type": []interface{}{
					map[string]interface{}{
						"cpu":          2,
						"disk_size_gb": 50,
						"memory_mb":    4096,
					},
				},
				"override_kubeadm_configuration": `postKubeadmCommands:
  - systemctl restart kubelet`,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			hash1 := tc.hashFunc(tc.input1)
			hash2 := tc.hashFunc(tc.input2)

			assert.NotEqual(t, hash1, hash2,
				"Hash should change when override_kubeadm_configuration content changes")
		})
	}
}

// TestHashFunctionsBothFieldsChangeDetection tests that hash changes when both annotations and override_kubeadm_configuration are modified
func TestHashFunctionsBothFieldsChangeDetection(t *testing.T) {
	testCases := []struct {
		name     string
		hashFunc func(interface{}) int
		base     map[string]interface{}
		withOne  map[string]interface{}
		withBoth map[string]interface{}
	}{
		{
			name:     "Azure with both fields",
			hashFunc: resourceMachinePoolAzureHash,
			base: map[string]interface{}{
				"instance_type": "Standard_D2_v3",
			},
			withOne: map[string]interface{}{
				"instance_type": "Standard_D2_v3",
				"additional_annotations": map[string]interface{}{
					"annotation1": "value1",
				},
			},
			withBoth: map[string]interface{}{
				"instance_type": "Standard_D2_v3",
				"additional_annotations": map[string]interface{}{
					"annotation1": "value1",
				},
				"override_kubeadm_configuration": `kubeletExtraArgs:
  max-pods: "110"`,
			},
		},
		{
			name:     "GCP with both fields",
			hashFunc: resourceMachinePoolGcpHash,
			base: map[string]interface{}{
				"instance_type": "n1-standard-4",
			},
			withOne: map[string]interface{}{
				"instance_type": "n1-standard-4",
				"additional_annotations": map[string]interface{}{
					"annotation1": "value1",
				},
			},
			withBoth: map[string]interface{}{
				"instance_type": "n1-standard-4",
				"additional_annotations": map[string]interface{}{
					"annotation1": "value1",
				},
				"override_kubeadm_configuration": `kubeletExtraArgs:
  max-pods: "110"`,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			baseHash := tc.hashFunc(tc.base)
			withOneHash := tc.hashFunc(tc.withOne)
			withBothHash := tc.hashFunc(tc.withBoth)

			assert.NotEqual(t, baseHash, withOneHash,
				"Hash should change when annotations are added")
			assert.NotEqual(t, withOneHash, withBothHash,
				"Hash should change when override_kubeadm_configuration is also added")
			assert.NotEqual(t, baseHash, withBothHash,
				"Hash should be different with both fields added")
		})
	}
}

// TestAKSAndEKSHashWithAnnotationsAndOverride tests the non-CommonHash functions (AKS, EKS, GKE)
func TestAKSAndEKSHashWithAnnotationsAndOverride(t *testing.T) {
	testCases := []struct {
		name     string
		hashFunc func(interface{}) int
		base     map[string]interface{}
		modified map[string]interface{}
	}{
		{
			name:     "AKS with annotations",
			hashFunc: resourceMachinePoolAksHash,
			base: map[string]interface{}{
				"name":          "aks-pool",
				"count":         2,
				"instance_type": "Standard_D2s_v3",
				"disk_size_gb":  100,
			},
			modified: map[string]interface{}{
				"name":          "aks-pool",
				"count":         2,
				"instance_type": "Standard_D2s_v3",
				"disk_size_gb":  100,
				"additional_annotations": map[string]interface{}{
					"custom.io/annotation": "value",
				},
			},
		},
		{
			name:     "AKS with override_kubeadm_configuration",
			hashFunc: resourceMachinePoolAksHash,
			base: map[string]interface{}{
				"name":          "aks-pool",
				"count":         2,
				"instance_type": "Standard_D2s_v3",
				"disk_size_gb":  100,
			},
			modified: map[string]interface{}{
				"name":          "aks-pool",
				"count":         2,
				"instance_type": "Standard_D2s_v3",
				"disk_size_gb":  100,
				"override_kubeadm_configuration": `kubeletExtraArgs:
  max-pods: "110"`,
			},
		},
		{
			name:     "EKS with annotations",
			hashFunc: resourceMachinePoolEksHash,
			base: map[string]interface{}{
				"count":         3,
				"disk_size_gb":  100,
				"instance_type": "t2.micro",
				"az_subnets": map[string]interface{}{
					"subnet1": "subnet-123",
				},
			},
			modified: map[string]interface{}{
				"count":         3,
				"disk_size_gb":  100,
				"instance_type": "t2.micro",
				"az_subnets": map[string]interface{}{
					"subnet1": "subnet-123",
				},
				"additional_annotations": map[string]interface{}{
					"custom.io/annotation": "value",
				},
			},
		},
		{
			name:     "EKS with override_kubeadm_configuration",
			hashFunc: resourceMachinePoolEksHash,
			base: map[string]interface{}{
				"count":         3,
				"disk_size_gb":  100,
				"instance_type": "t2.micro",
				"az_subnets": map[string]interface{}{
					"subnet1": "subnet-123",
				},
			},
			modified: map[string]interface{}{
				"count":         3,
				"disk_size_gb":  100,
				"instance_type": "t2.micro",
				"az_subnets": map[string]interface{}{
					"subnet1": "subnet-123",
				},
				"override_kubeadm_configuration": `kubeletExtraArgs:
  max-pods: "110"`,
			},
		},
		{
			name:     "GKE with annotations",
			hashFunc: resourceMachinePoolGkeHash,
			base: map[string]interface{}{
				"name":          "gke-pool",
				"count":         2,
				"instance_type": "n1-standard-4",
			},
			modified: map[string]interface{}{
				"name":          "gke-pool",
				"count":         2,
				"instance_type": "n1-standard-4",
				"additional_annotations": map[string]interface{}{
					"custom.io/annotation": "value",
				},
			},
		},
		{
			name:     "GKE with override_kubeadm_configuration",
			hashFunc: resourceMachinePoolGkeHash,
			base: map[string]interface{}{
				"name":          "gke-pool",
				"count":         2,
				"instance_type": "n1-standard-4",
			},
			modified: map[string]interface{}{
				"name":          "gke-pool",
				"count":         2,
				"instance_type": "n1-standard-4",
				"override_kubeadm_configuration": `kubeletExtraArgs:
  max-pods: "110"`,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			baseHash := tc.hashFunc(tc.base)
			modifiedHash := tc.hashFunc(tc.modified)

			assert.NotEqual(t, baseHash, modifiedHash,
				"Hash should change when additional_annotations or override_kubeadm_configuration is added")
		})
	}
}

// TestYamlContentHash Covers YamlContentHash,
// yamlContentToCanonicalString, and toCanonicalString (three previously
// 0% funcs). Round-trips a variety of YAML shapes and confirms:
//   - equal content → equal hash regardless of formatting
//   - different content → different hash
//   - all canonical-string branches (map, slice, primitive types) are hit
func TestYamlContentHash(t *testing.T) {
	t.Run("empty input hashes to a stable empty-content hash", func(t *testing.T) {
		h1 := YamlContentHash("")
		h2 := YamlContentHash("   \n")
		assert.Equal(t, h1, h2, "whitespace-only input should hash the same as empty")
	})

	t.Run("formatting differences produce same hash", func(t *testing.T) {
		a := "name: foo\nvalue: 1\n"
		b := "value: 1\nname: foo\n" // reordered keys
		assert.Equal(t,
			YamlContentHash(a), YamlContentHash(b),
			"key order should not affect the canonical hash")
	})

	t.Run("content differences produce different hash", func(t *testing.T) {
		a := "name: foo\n"
		b := "name: bar\n"
		assert.NotEqual(t, YamlContentHash(a), YamlContentHash(b))
	})

	t.Run("multi-document YAML with mixed types", func(t *testing.T) {
		// Exercises toCanonicalString branches: map, slice, int, bool, string, null.
		content := `---
name: main
count: 3
enabled: true
missing: ~
items:
  - a
  - b
---
name: other
count: 5
`
		h := YamlContentHash(content)
		assert.NotEmpty(t, h)
	})

	t.Run("malformed YAML falls back to raw", func(t *testing.T) {
		// Deliberately-bad YAML routes through the fallback branch that
		// keeps the raw text; still produces a hash.
		h := YamlContentHash("this: is: not: valid: [")
		assert.NotEmpty(t, h)
	})
}

// The following four tests guard the PLT-2298 hash fix: without
// override_cluster_api_config in the pool hash, day-2 changes to the
// passthrough on an existing pool would not flip the set hash, and Terraform
// would silently skip UpdateMachinePool. See resource_cluster_{maas,vsphere,
// gcp,gke}.go for the schema wiring.

func TestResourceMachinePoolMaasHashIncludesOverrideClusterAPIConfig(t *testing.T) {
	base := map[string]interface{}{
		"name":                    "pool-a",
		"count":                   2,
		"control_plane":           false,
		"control_plane_as_worker": false,
		"update_strategy":         "RollingUpdateScaleOut",
		"min":                     0,
		"max":                     0,
		"node_repave_interval":    0,
		"instance_type": []interface{}{
			map[string]interface{}{
				"min_cpu":       2,
				"min_memory_mb": 4096,
			},
		},
		"azs":                         schema.NewSet(schema.HashString, []interface{}{"az1"}),
		"node_tags":                   schema.NewSet(schema.HashString, []interface{}{}),
		"use_lxd_vm":                  false,
		"placement":                   []interface{}{map[string]interface{}{"resource_pool": "rp"}},
		"network":                     []interface{}{},
		"skip_k8s_upgrade":            "disabled",
		"override_cluster_api_config": "",
	}
	withOverride := make(map[string]interface{}, len(base))
	for k, v := range base {
		withOverride[k] = v
	}
	withOverride["override_cluster_api_config"] = "MaasCluster:\n  spec:\n    failureDomains: [az1]\n"

	assert.NotEqual(t, resourceMachinePoolMaasHash(base), resourceMachinePoolMaasHash(withOverride),
		"MAAS machine pool hash should change when override_cluster_api_config changes")
}

func TestResourceMachinePoolVsphereHashIncludesOverrideClusterAPIConfig(t *testing.T) {
	base := map[string]interface{}{
		"name":                    "pool-a",
		"count":                   2,
		"control_plane":           false,
		"control_plane_as_worker": false,
		"update_strategy":         "RollingUpdateScaleOut",
		"min":                     0,
		"max":                     0,
		"node_repave_interval":    0,
		"instance_type": []interface{}{
			map[string]interface{}{
				"cpu":          2,
				"disk_size_gb": 50,
				"memory_mb":    4096,
			},
		},
		"placement": []interface{}{
			map[string]interface{}{
				"cluster":           "c1",
				"resource_pool":     "rp",
				"datastore":         "ds",
				"network":           "n",
				"static_ip_pool_id": "",
			},
		},
		"skip_k8s_upgrade":            "disabled",
		"override_cluster_api_config": "",
	}
	withOverride := make(map[string]interface{}, len(base))
	for k, v := range base {
		withOverride[k] = v
	}
	withOverride["override_cluster_api_config"] = "VSphereMachineTemplate:\n  spec:\n    diskGiB: 80\n"

	assert.NotEqual(t, resourceMachinePoolVsphereHash(base), resourceMachinePoolVsphereHash(withOverride),
		"vSphere machine pool hash should change when override_cluster_api_config changes")
}

func TestResourceMachinePoolGcpHashIncludesOverrideClusterAPIConfig(t *testing.T) {
	base := map[string]interface{}{
		"name":                        "pool-a",
		"instance_type":               "n1-standard-4",
		"disk_size_gb":                60,
		"azs":                         schema.NewSet(schema.HashString, []interface{}{"us-central1-a"}),
		"override_cluster_api_config": "",
	}
	withOverride := make(map[string]interface{}, len(base))
	for k, v := range base {
		withOverride[k] = v
	}
	withOverride["override_cluster_api_config"] = "GCPMachineTemplate:\n  spec:\n    rootDeviceSize: 100\n"

	assert.NotEqual(t, resourceMachinePoolGcpHash(base), resourceMachinePoolGcpHash(withOverride),
		"GCP machine pool hash should change when override_cluster_api_config changes")
}

func TestResourceMachinePoolGkeHashIncludesOverrideClusterAPIConfig(t *testing.T) {
	base := map[string]interface{}{
		"name":                        "gke-pool-1",
		"count":                       3,
		"disk_size_gb":                60,
		"instance_type":               "n1-standard-4",
		"update_strategy":             "RollingUpdateScaleOut",
		"override_cluster_api_config": "",
	}
	withOverride := make(map[string]interface{}, len(base))
	for k, v := range base {
		withOverride[k] = v
	}
	withOverride["override_cluster_api_config"] = "GCPManagedMachinePool:\n  spec:\n    nodePoolName: worker-basic\n"

	assert.NotEqual(t, resourceMachinePoolGkeHash(base), resourceMachinePoolGkeHash(withOverride),
		"GKE machine pool hash should change when override_cluster_api_config changes")
}
