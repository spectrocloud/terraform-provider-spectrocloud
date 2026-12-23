package spectrocloud

import (
	"context"
	"fmt"
	"log"
	"net"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"

	schemas "github.com/spectrocloud/terraform-provider-spectrocloud/spectrocloud/schemas"
	"github.com/spectrocloud/terraform-provider-spectrocloud/types"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
)

func resourceClusterEdgeNative() *schema.Resource {
	return &schema.Resource{
		CreateContext: resourceClusterEdgeNativeCreate,
		ReadContext:   resourceClusterEdgeNativeRead,
		UpdateContext: withClusterProfileRollbackOnError(resourceClusterEdgeNativeUpdate),
		DeleteContext: resourceClusterDelete,
		Importer: &schema.ResourceImporter{
			StateContext: resourceClusterEdgeNativeImport,
		},
		Description: "Resource for managing Edge Native clusters in Spectro Cloud through Palette.",

		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(60 * time.Minute),
			Update: schema.DefaultTimeout(60 * time.Minute),
			Delete: schema.DefaultTimeout(60 * time.Minute),
		},

		SchemaVersion: 4,
		StateUpgraders: []schema.StateUpgrader{
			{
				Type:    resourceClusterEdgeNativeResourceV2().CoreConfigSchema().ImpliedType(),
				Upgrade: resourceClusterEdgeNativeStateUpgradeV2,
				Version: 2,
			},
			{
				Type:    resourceClusterEdgeNativeResourceV3().CoreConfigSchema().ImpliedType(),
				Upgrade: resourceClusterEdgeNativeStateUpgradeV3,
				Version: 3,
			},
		},
		CustomizeDiff: validateClusterTemplateAttachTransition,
		Schema: map[string]*schema.Schema{
			"name": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "Name of the Edge Native cluster. Changing this forces a new resource.",
			},
			"context": {
				Type:         schema.TypeString,
				Optional:     true,
				Default:      "project",
				ValidateFunc: validation.StringInSlice([]string{"", "project", "tenant"}, false),
				Description: "The context of the Edge cluster. Allowed values are `project` or `tenant`. " +
					"Default is `project`. " + PROJECT_NAME_NUANCE,
			},
			"tags": {
				Type:     schema.TypeSet,
				Optional: true,
				Set:      schema.HashString,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
				Description: "A list of tags to be applied to the cluster. Tags must be in the form of `key:value`.",
			},
			"description": {
				Type:        schema.TypeString,
				Optional:    true,
				Default:     "",
				Description: "The description of the cluster. Default value is empty string.",
			},
			"cluster_meta_attribute": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "`cluster_meta_attribute` can be used to set additional cluster metadata information, eg `{'nic_name': 'test', 'env': 'stage'}`",
			},
			"cluster_profile":  schemas.ClusterProfileSchemaV2(),
			"cluster_template": schemas.ClusterTemplateSchema(),
			"apply_setting": {
				Type:         schema.TypeString,
				Optional:     true,
				Default:      "DownloadAndInstall",
				ValidateFunc: validation.StringInSlice([]string{"DownloadAndInstall", "DownloadAndInstallLater"}, false),
				Description: "The setting to apply the cluster profile. `DownloadAndInstall` will download and install packs in one action. " +
					"`DownloadAndInstallLater` will only download artifact and postpone install for later. " +
					"Default value is `DownloadAndInstall`.",
			},
			"cloud_account_id": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Description: "UID of the cloud account associated with this Edge Native cluster. Changing this forces a new resource.",
			},
			"cloud_config_id": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "ID of the cloud config used for the cluster. This cloud config must be of type `azure`.",
				Deprecated:  "This field is deprecated and will be removed in the future. Use `cloud_config` instead.",
			},
			"review_repave_state": {
				Type:         schema.TypeString,
				Default:      "",
				Optional:     true,
				ValidateFunc: validateReviewRepaveValue,
				Description:  "To authorize the cluster repave, set the value to `Approved` for approval and `\"\"` to decline. Default value is `\"\"`.",
			},
			"os_patch_on_boot": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Whether to apply OS patch on boot. Default is `false`.",
			},
			"os_patch_schedule": {
				Type:             schema.TypeString,
				Optional:         true,
				ValidateDiagFunc: validateOsPatchSchedule,
				Description:      "The cron schedule for OS patching. This must be in the form of cron syntax. Ex: `0 0 * * *`.",
			},
			"os_patch_after": {
				Type:             schema.TypeString,
				Optional:         true,
				ValidateDiagFunc: validateOsPatchOnDemandAfter,
				Description:      "Date and time after which to patch cluster `RFC3339: 2006-01-02T15:04:05Z07:00`",
			},
			"cluster_timezone": {
				Type:         schema.TypeString,
				Optional:     true,
				Default:      "",
				ValidateFunc: validateTimezone,
				Description:  "Defines the time zone used by this cluster to interpret scheduled operations. Maintenance tasks like upgrades will follow this time zone to ensure they run at the appropriate local time for the cluster. Must be in IANA timezone format (e.g., 'America/New_York', 'Asia/Kolkata', 'Europe/London').",
			},
			"renew_k8s_certificates_now": schemas.RenewK8sCertificatesNowSchema(),
			"update_worker_pools_in_parallel": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Controls whether worker pool updates occur in parallel or sequentially. When set to `true`, all worker pools are updated simultaneously. When set to `false` (default), worker pools are updated one at a time, reducing cluster disruption but taking longer to complete updates.",
			},
			"kubeconfig": {
				Type:        schema.TypeString,
				Computed:    true,
				Sensitive:   true,
				Description: "Kubeconfig for the cluster (credential material). Use with `kubectl` and protect like any kubeconfig secret.",
			},
			"admin_kube_config": {
				Type:        schema.TypeString,
				Computed:    true,
				Sensitive:   true,
				Description: "Admin kubeconfig (cluster-admin credential). Full cluster control; treat as a highly sensitive secret.",
			},
			"cloud_config": {
				Type:     schema.TypeList,
				Required: true,
				MinItems: 1,
				MaxItems: 1,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"ssh_keys": {
							Type:     schema.TypeSet,
							Optional: true,
							Set:      schema.HashString,
							Elem: &schema.Schema{
								Type: schema.TypeString,
							},
							Description: "List of public SSH (Secure Shell) to establish, administer, and communicate with remote clusters.",
						},
						"vip": {
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
							Description: "The `vip` can be specified as either an IP address or a fully qualified domain name (FQDN). If `overlay_cidr_range` is set, the `vip` should be within the specified `overlay_cidr_range`. By default, the `vip` is set to the first IP address within the given `overlay_cidr_range`. When not specified, Palette assigns the VIP and the assigned value is populated on read.",
						},
						"overlay_cidr_range": {
							Type:        schema.TypeString,
							Optional:    true,
							ForceNew:    true,
							Description: "The Overlay (VPN) creates a virtual network, using techniques like VxLAN. It overlays the existing network infrastructure, enhancing connectivity either at Layer 2 or Layer 3, making it flexible and adaptable for various needs. For example, `100.64.192.0/24`. If left unset, the cluster is created in DHCP mode without overlay networking, and Terraform prints a warning on creation since DHCP-assigned IP changes can cause cluster instability.",
						},
						"is_two_node_cluster": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Set to `true` to enable a two-node cluster.",
						},
						"ntp_servers": {
							Type:     schema.TypeSet,
							Optional: true,
							Set:      schema.HashString,
							Elem: &schema.Schema{
								Type: schema.TypeString,
							},
							Description: "A list of NTP servers to be used by the cluster.",
						},
						"image_registry_ref": {
							Type:        schema.TypeString,
							Optional:    true,
							Description: "UID of an OCI registry (`spectrocloud_registry_oci`, `provider_type = \"image\"`) that the Edge hosts use to pull the Edge Native provider (OS/bootstrap) image. Can be set on create or changed later without replacing the cluster.",
						},
						"update_lock": {
							Type:         schema.TypeString,
							Optional:     true,
							Default:      "disabled",
							ValidateFunc: validation.StringInSlice([]string{"enabled", "disabled"}, false),
							Description: "Profile update lock state for the edge native cluster. When `enabled`, cluster profile " +
								"updates targeting the device are held until a local operator releases the lock from the Edge Local UI - " +
								"releasing the lock is out of scope for this provider and can only be done locally on the device. Palette " +
								"re-engages the lock automatically once a held update is applied. Defaults to the value set to  `disabled`.",
						},
					},
				},
			},
			"machine_pool": {
				Type:     schema.TypeSet,
				Required: true,
				Set:      resourceMachinePoolEdgeNativeHash,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"name": {
							Type:     schema.TypeString,
							Required: true,
							//ForceNew: true,
							Description: "Name of the machine pool.",
						},
						"arch_type": schemas.MachinePoolArchTypeSchema(),
						"additional_labels": {
							Type:     schema.TypeMap,
							Optional: true,
							Elem: &schema.Schema{
								Type: schema.TypeString,
							},
							Description: "Additional labels to be applied to the machine pool. Labels must be in the form of `key:value`.",
						},
						"additional_annotations": {
							Type:     schema.TypeMap,
							Optional: true,
							Elem: &schema.Schema{
								Type: schema.TypeString,
							},
							Description: "Additional annotations to be applied to the machine pool. Annotations must be in the form of `key:value`.",
						},
						"node":   schemas.NodeSchema(),
						"taints": schemas.ClusterTaintsSchema(),
						"control_plane": {
							Type:     schema.TypeBool,
							Optional: true,
							Default:  false,
							//ForceNew: true,
							Description: "Whether this machine pool is a control plane. Defaults to `false`.",
						},
						"control_plane_as_worker": {
							Type:     schema.TypeBool,
							Optional: true,
							Default:  false,
							//ForceNew: true,
							Description: "Whether this machine pool is a control plane and a worker. Defaults to `false`.",
						},
						"node_repave_interval": {
							Type:        schema.TypeInt,
							Optional:    true,
							Default:     0,
							Description: "Minimum number of seconds node should be Ready, before the next node is selected for repave. Default value is `0`, Applicable only for worker pools.",
						},
						"skip_k8s_upgrade": {
							Type:         schema.TypeString,
							Optional:     true,
							Default:      "disabled",
							ValidateFunc: validation.StringInSlice([]string{"enabled", "disabled"}, false),
							Description:  "Skip Kubernetes version upgrade for this worker pool. Use 'enabled' to skip OS/K8s update on profile upgrade (N-3 skew allowed); 'disabled' to upgrade with profile (default). Applicable only for worker pools.",
						},
						"update_strategy": {
							Type:         schema.TypeString,
							Optional:     true,
							Default:      "RollingUpdateScaleOut",
							Description:  "Update strategy for the machine pool. Valid values are `RollingUpdateScaleOut`, `RollingUpdateScaleIn` and `OverrideScaling`. If `OverrideScaling` is used, `override_scaling` must be specified with both `max_surge` and `max_unavailable`.",
							ValidateFunc: validation.StringInSlice([]string{"RollingUpdateScaleOut", "RollingUpdateScaleIn", "OverrideScaling"}, false),
						},
						"override_scaling": schemas.OverrideScalingSchema(),
						"override_kubeadm_configuration": {
							Type:        schema.TypeString,
							Optional:    true,
							Description: "YAML config for kubeletExtraArgs, preKubeadmCommands, postKubeadmCommands. Overrides pack-level settings. Worker pools only.",
						},
						"override_health_check_configuration": schemas.OverrideHealthCheckConfigurationSchema(),
						"edge_host": {
							Type:     schema.TypeSet,
							Required: true,
							Set:      resourceEdgeHostHash,
							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"host_name": {
										Type:        schema.TypeString,
										Optional:    true,
										Default:     "",
										Description: "Name of the edge host.",
									},
									"host_uid": {
										Type:        schema.TypeString,
										Description: "UID of the edge host.",
										Required:    true,
									},
									"static_ip": {
										Type:        schema.TypeString,
										Description: "Static IP address assigned to the edge host.",
										Optional:    true,
									},
									"nic_name": {
										Type:        schema.TypeString,
										Description: "NIC Name for edge host.",
										Optional:    true,
									},
									"default_gateway": {
										Type:        schema.TypeString,
										Description: "Default gateway IP address for the edge host network interface.",
										Optional:    true,
									},
									"subnet_mask": {
										Type:        schema.TypeString,
										Description: "Subnet mask for the edge host network interface.",
										Optional:    true,
									},
									"dns_servers": {
										Type:        schema.TypeSet,
										Optional:    true,
										Set:         schema.HashString,
										Description: "Set of DNS server IP address strings for the edge host network interface.",
										Elem: &schema.Schema{
											Type: schema.TypeString,
										},
									},
									"vlan_id": {
										Type:     schema.TypeInt,
										Optional: true,
										Description: "VLAN ID (1 to 4094) for the edge host network interface. The host creates the VLAN sub-interface `<nic_name>.<vlan_id>` when it joins the cluster. " +
											"When set, `nic_name` (the physical parent NIC), `static_ip` (the IPv4 address on the VLAN) and `subnet_mask` are required. " +
											"The VLAN applies only when the host joins the cluster: changing it for a host already in the cluster has no effect on that host.",
									},
									"secondary_ips": {
										Type:        schema.TypeSet,
										Optional:    true,
										Set:         schema.HashString,
										Description: "Additional IPv4 addresses on the VLAN sub-interface, in CIDR form (for example `10.3.12.165/27`). Requires `vlan_id`.",
										Elem: &schema.Schema{
											Type: schema.TypeString,
										},
									},
									"two_node_role": {
										Type:         schema.TypeString,
										Description:  "Two node role for edge host. Valid values are `primary` and `secondary`.",
										Optional:     true,
										ValidateFunc: validation.StringInSlice([]string{"primary", "secondary"}, false),
									},
									"taints": schemas.ClusterTaintsSchema(),
									"additional_labels": {
										Type:     schema.TypeMap,
										Optional: true,
										Elem: &schema.Schema{
											Type: schema.TypeString,
										},
										Description: "Per-host labels for this edge host, merged with the machine pool's `additional_labels` " +
											"(this host's values win on key collision). Combined with `taints`, this lets a single node " +
											"within a pool be marked as a witness/arbiter node - e.g. schedulable primary nodes plus a " +
											"non-schedulable witness for etcd quorum - without splitting the pool.",
									},
								},
							},
						},
					},
				},
			},
			"pause_agent_upgrades": {
				Type:         schema.TypeString,
				Optional:     true,
				Default:      "unlock",
				ValidateFunc: validation.StringInSlice([]string{"lock", "unlock"}, false),
				Description:  "The pause agent upgrades setting allows to control the automatic upgrade of the Palette component and agent for an individual cluster. The default value is `unlock`, meaning upgrades occur automatically. Setting it to `lock` pauses automatic agent upgrades for the cluster.",
			},
			"backup_policy":        schemas.BackupPolicySchema(),
			"scan_policy":          schemas.ScanPolicySchema(),
			"cluster_rbac_binding": schemas.ClusterRbacBindingSchema(),
			"namespaces":           schemas.ClusterNamespacesSchema(),
			"host_config":          schemas.ClusterHostConfigSchema(),
			"location_config":      schemas.ClusterLocationSchema(),
			"skip_completion": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "If `true`, the cluster will be created asynchronously. Default value is `false`.",
			},
			"force_delete": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "If set to `true`, the cluster will be force deleted and user has to manually clean up the provisioned cloud resources.",
			},
			"force_delete_delay": {
				Type:             schema.TypeInt,
				Optional:         true,
				Default:          20,
				Description:      "Delay duration in minutes to before invoking cluster force delete. Default and minimum is 20.",
				ValidateDiagFunc: validation.ToDiagFunc(validation.IntAtLeast(20)),
			},
		},
	}
}

func resourceClusterEdgeNativeStateUpgradeV3(ctx context.Context, rawState map[string]interface{}, meta interface{}) (map[string]interface{}, error) {
	log.Printf("[DEBUG] Upgrading Edge Native cluster state from version 3 to 4")

	// Convert cluster_profile from TypeList (v3) to TypeSet (v4).
	//
	// Note: We keep the data as a list in rawState and let Terraform's schema processing
	// convert it to TypeSet during normal resource loading. This avoids JSON serialization
	// issues with schema.Set objects that contain hash functions.
	if clusterProfileRaw, exists := rawState["cluster_profile"]; exists {
		if clusterProfileList, ok := clusterProfileRaw.([]interface{}); ok {
			log.Printf("[DEBUG] Keeping cluster_profile as list during state upgrade with %d items", len(clusterProfileList))
			rawState["cluster_profile"] = clusterProfileList
			log.Printf("[DEBUG] Successfully prepared cluster_profile for TypeSet conversion")
		} else {
			log.Printf("[DEBUG] cluster_profile is not a list, skipping conversion")
		}
	} else {
		log.Printf("[DEBUG] No cluster_profile found in state, skipping conversion")
	}

	return rawState, nil
}

func resourceClusterEdgeNativeCreate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	resourceContext := d.Get("context").(string)
	c := getV1ClientWithResourceContext(m, resourceContext)

	// Warning or errors can be collected in a slice type
	var diags diag.Diagnostics
	appendOverrideHealthCheckConfigurationCreateWarnings(d, &diags)
	appendOverlayNetworkDisabledWarning(d, &diags)

	// Validate override_Scaling configuration
	if err := validateOverrideScaling(d, "machine_pool"); err != nil {
		return diag.FromErr(err)
	}

	cluster, err := toEdgeNativeCluster(c, d)
	if err != nil {
		return diag.FromErr(err)
	}

	uid, err := c.CreateClusterEdgeNative(cluster)
	if err != nil {
		return diag.FromErr(err)
	}

	diagnostics, isError := waitForClusterCreation(ctx, d, uid, diags, c, true)
	if len(diagnostics) > 0 {
		diags = append(diags, diagnostics...)
	}
	if isError {
		return diagnostics
	}
	resourceClusterEdgeNativeRead(ctx, d, m)

	return diags
}

//goland:noinspection GoUnhandledErrorResult
func resourceClusterEdgeNativeRead(_ context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	resourceContext := d.Get("context").(string)
	c := getV1ClientWithResourceContext(m, resourceContext)

	var diags diag.Diagnostics

	cluster, err := resourceClusterRead(d, c, diags)
	if err != nil {
		return handleReadError(d, err, diags)
	} else if cluster == nil {
		// Deleted - Terraform will recreate it
		d.SetId("")
		return diags
	}

	// verify cluster type
	err = ValidateCloudType("spectrocloud_cluster_edge_native", cluster)
	if err != nil {
		return diag.FromErr(err)
	}

	// Update the kubeconfig
	diagnostics, errorSet := readCommonFields(c, d, cluster)
	if errorSet {
		return diagnostics
	}

	// Flatten cluster_template variables using variables API
	if err := flattenClusterTemplateVariables(c, d, d.Id()); err != nil {
		return diag.FromErr(err)
	}

	diags = flattenCloudConfigEdgeNative(cluster.Spec.CloudConfigRef.UID, d, c)
	generalWarningForRepave(&diags)
	return diags
}

func flattenCloudConfigEdgeNative(configUID string, d *schema.ResourceData, c *client.V1Client) diag.Diagnostics {
	//ClusterContext := d.Get("context").(string)
	if err := d.Set("cloud_config_id", configUID); err != nil {
		return diag.FromErr(err)
	}
	if err := ReadCommonAttributes(d); err != nil {
		return diag.FromErr(err)
	}

	if config, err := c.GetCloudConfigEdgeNative(configUID); err != nil {
		return diag.FromErr(err)
	} else {
		if err := d.Set("cloud_config", flattenClusterConfigsEdgeNative(config)); err != nil {
			return diag.FromErr(err)
		}
		mp := flattenMachinePoolConfigsEdgeNative(config.Spec.MachinePoolConfig)
		mp, err := flattenNodeMaintenanceStatus(c, d, c.GetNodeStatusMapEdgeNative, mp, configUID)
		if err != nil {
			return diag.FromErr(err)
		}
		if err := d.Set("machine_pool", mp); err != nil {
			return diag.FromErr(err)
		}
	}

	return diag.Diagnostics{}
}

func flattenClusterConfigsEdgeNative(config *models.V1EdgeNativeCloudConfig) []interface{} {
	if config == nil || config.Spec == nil || config.Spec.ClusterConfig == nil {
		return make([]interface{}, 0)
	}

	m := make(map[string]interface{})
	if config.Spec.ClusterConfig.SSHKeys != nil {
		m["ssh_keys"] = config.Spec.ClusterConfig.SSHKeys
	}
	if config.Spec.ClusterConfig.ControlPlaneEndpoint != nil && config.Spec.ClusterConfig.ControlPlaneEndpoint.Host != "" {
		m["vip"] = config.Spec.ClusterConfig.ControlPlaneEndpoint.Host
	}
	if config.Spec.ClusterConfig.NtpServers != nil {
		m["ntp_servers"] = config.Spec.ClusterConfig.NtpServers
	}
	if config.Spec.ClusterConfig.OverlayNetworkConfiguration != nil && config.Spec.ClusterConfig.OverlayNetworkConfiguration.Cidr != "" {
		m["overlay_cidr_range"] = config.Spec.ClusterConfig.OverlayNetworkConfiguration.Cidr
	}
	if config.Spec.ClusterConfig != nil {
		m["is_two_node_cluster"] = config.Spec.ClusterConfig.IsTwoNodeCluster
	}
	if config.Spec.ClusterConfig.ImageRegistryRef != nil && config.Spec.ClusterConfig.ImageRegistryRef.UID != "" {
		m["image_registry_ref"] = config.Spec.ClusterConfig.ImageRegistryRef.UID
	}
	// Palette returns no lock state for clusters that never had the lock set; only "enabled"
	// holds updates, so an empty state is "disabled" - the schema default. Writing it keeps
	// plan and import clean instead of showing update_lock = "disabled" on every plan.
	m["update_lock"] = "disabled"
	if config.Spec.ClusterConfig.UpdateLock != nil && config.Spec.ClusterConfig.UpdateLock.State != "" {
		m["update_lock"] = string(config.Spec.ClusterConfig.UpdateLock.State)
	}

	return []interface{}{m}
}

// flattenEdgeNativePoolHost maps an API edge host to Terraform edge_host state.
// Static IP and NIC details may be in host.nic or the deprecated top-level fields.
func flattenEdgeNativePoolHost(host *models.V1EdgeNativeHost) map[string]interface{} {
	if host == nil || host.HostUID == nil {
		return nil
	}

	staticIP := host.StaticIP
	nicName := host.NicName
	defaultGateway := ""
	subnetMask := ""
	var dnsServers []string

	if host.Nic != nil {
		if host.Nic.IP != "" {
			staticIP = host.Nic.IP
		}
		if host.Nic.NicName != "" {
			nicName = host.Nic.NicName
		}
		defaultGateway = host.Nic.Gateway
		subnetMask = host.Nic.Subnet
		dnsServers = host.Nic.DNS
	}

	rawHost := map[string]interface{}{
		"host_name":       host.HostName,
		"host_uid":        *host.HostUID,
		"static_ip":       staticIP,
		"nic_name":        nicName,
		"default_gateway": defaultGateway,
		"subnet_mask":     subnetMask,
		"dns_servers":     dnsServers,
	}
	if host.Nic != nil && host.Nic.VlanID != nil && *host.Nic.VlanID != 0 {
		rawHost["vlan_id"] = int(*host.Nic.VlanID)
	}
	if host.Nic != nil && len(host.Nic.SecondaryIps) > 0 {
		rawHost["secondary_ips"] = host.Nic.SecondaryIps
	}
	if host.TwoNodeCandidatePriority != "" {
		rawHost["two_node_role"] = host.TwoNodeCandidatePriority
	}
	if taints := flattenClusterTaints(host.Taints); len(taints) > 0 {
		rawHost["taints"] = taints
	}
	if len(host.AdditionalLabels) > 0 {
		rawHost["additional_labels"] = host.AdditionalLabels
	}
	return rawHost
}

func flattenMachinePoolConfigsEdgeNative(machinePools []*models.V1EdgeNativeMachinePoolConfig) []interface{} {
	if machinePools == nil {
		return make([]interface{}, 0)
	}

	ois := make([]interface{}, 0)

	for _, machinePool := range machinePools {
		oi := make(map[string]interface{})

		FlattenAdditionalLabelsAnnotationsAndTaints(machinePool.AdditionalLabels, machinePool.AdditionalAnnotations, machinePool.Taints, oi)
		FlattenControlPlaneAndRepaveInterval(&machinePool.IsControlPlane, oi, machinePool.NodeRepaveInterval)
		oi["control_plane"] = machinePool.IsControlPlane
		oi["control_plane_as_worker"] = machinePool.UseControlPlaneAsWorker
		oi["name"] = machinePool.Name
		oi["arch_type"] = flattenMachinePoolArchType(machinePool.MachinePoolProperties)
		if machinePool.UpdateStrategy != nil {
			oi["update_strategy"] = machinePool.UpdateStrategy.Type
			// Flatten override_Scaling if using OverrideScaling strategy
			flattenOverrideScaling(machinePool.UpdateStrategy, oi)
		}

		// Flatten override_kubeadm_configuration (worker pools only)
		if !machinePool.IsControlPlane && machinePool.OverrideKubeadmConfiguration != "" {
			oi["override_kubeadm_configuration"] = machinePool.OverrideKubeadmConfiguration
		}
		flattenOverrideHealthCheckConfiguration(machinePool.OverrideHealthCheckConfiguration, oi)

		// Flatten skip_k8s_upgrade (worker pools only); default "disabled" when API omits field
		skipK8sUpgrade := "disabled"
		if machinePool.SkipK8sUpgrade != nil && *machinePool.SkipK8sUpgrade != "" {
			skipK8sUpgrade = *machinePool.SkipK8sUpgrade
		}
		oi["skip_k8s_upgrade"] = skipK8sUpgrade

		var hosts []interface{}
		for _, host := range machinePool.Hosts {
			if rawHost := flattenEdgeNativePoolHost(host); rawHost != nil {
				hosts = append(hosts, rawHost)
			}
		}
		oi["edge_host"] = schema.NewSet(resourceEdgeHostHash, hosts)
		flattenUpdateStrategy(machinePool.UpdateStrategy, oi)

		ois = append(ois, oi)
	}

	return ois
}

func resourceClusterEdgeNativeUpdate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	resourceContext := d.Get("context").(string)
	c := getV1ClientWithResourceContext(m, resourceContext)
	warningMessageForNodeDeletion := false

	// Warning or errors can be collected in a slice type
	var diags diag.Diagnostics
	appendOverrideHealthCheckConfigurationUpdateWarnings(d, &diags)
	err := validateSystemRepaveApproval(d, c)
	if err != nil {
		return diag.FromErr(err)
	}

	cloudConfigId := d.Get("cloud_config_id").(string)

	// update_lock is excluded here: a lock-only change must not trigger the general cloud
	// config PUT, which needs the broader cloud config update permission.
	if hasCloudConfigChangeExceptUpdateLock(d) {
		clusterConfig, err := toClusterConfigEdgeNativeUpdate(d)
		if err != nil {
			return diag.FromErr(err)
		}
		if err := c.UpdateCloudConfigEdgeNative(cloudConfigId, clusterConfig); err != nil {
			return diag.FromErr(err)
		}
	}

	// Profile update lock (PLT-2476) is patched through its own endpoint, separate from the
	// general cloud config update above, so changing it doesn't require the broader cloud
	// config update permission.
	if d.HasChange("cloud_config.0.update_lock") {
		cloudConfig := d.Get("cloud_config").([]interface{})[0].(map[string]interface{})
		if state, ok := toUpdateLockState(cloudConfig); ok {
			if err := c.UpdateLockEdgeNative(cloudConfigId, state); err != nil {
				return diag.FromErr(err)
			}
		}
	}

	if d.HasChange("machine_pool") {
		// Validate override_Scaling configuration
		if err := validateOverrideScaling(d, "machine_pool"); err != nil {
			return diag.FromErr(err)
		}

		oraw, nraw := d.GetChange("machine_pool")
		if oraw == nil {
			oraw = new(schema.Set)
		}
		if nraw == nil {
			nraw = new(schema.Set)
		}

		os := oraw.(*schema.Set)
		ns := nraw.(*schema.Set)

		osMap := make(map[string]interface{})
		for _, mp := range os.List() {
			machinePool := mp.(map[string]interface{})
			osMap[machinePool["name"].(string)] = machinePool
		}

		nsMap := make(map[string]interface{})

		for _, mp := range ns.List() {
			machinePoolResource := mp.(map[string]interface{})
			nsMap[machinePoolResource["name"].(string)] = machinePoolResource
			// since known issue in TF SDK: https://github.com/hashicorp/terraform-plugin-sdk/issues/588
			if machinePoolResource["name"].(string) != "" {
				name := machinePoolResource["name"].(string)
				if name == "" {
					continue
				}
				hash := resourceMachinePoolEdgeNativeHash(machinePoolResource)
				var err error
				machinePool, err := toMachinePoolEdgeNative(machinePoolResource)
				if err != nil {
					return diag.FromErr(err)
				}

				if oldMachinePool, ok := osMap[name]; !ok {
					log.Printf("Create machine pool %s", name)
					err = c.CreateMachinePoolEdgeNative(cloudConfigId, machinePool)
				} else if hash != resourceMachinePoolEdgeNativeHash(oldMachinePool) {
					log.Printf("Change in machine pool %s", name)

					// Logic for delete machine in node pool starts
					deletedHosts := make([]string, 0)
					var oldEdgeHostList, newEdgeHostList []interface{}
					oldMachinePoolMap := osMap[name].(map[string]interface{})
					newMachinePoolMap := nsMap[name].(map[string]interface{})
					// Extract old edge_host list
					if oldEdgeHostRaw := oldMachinePoolMap["edge_host"]; oldEdgeHostRaw != nil {
						if oldSet, ok := oldEdgeHostRaw.(*schema.Set); ok {
							oldEdgeHostList = oldSet.List()
						} else if oldList, ok := oldEdgeHostRaw.([]interface{}); ok {
							oldEdgeHostList = oldList
						}
					}
					// Extract new edge_host list
					if newEdgeHostRaw := newMachinePoolMap["edge_host"]; newEdgeHostRaw != nil {
						if newSet, ok := newEdgeHostRaw.(*schema.Set); ok {
							newEdgeHostList = newSet.List()
						} else if newList, ok := newEdgeHostRaw.([]interface{}); ok {
							newEdgeHostList = newList
						}
					}
					// Compare old vs new to find deleted hosts
					for _, oEdgeHost := range oldEdgeHostList {
						oHostName := oEdgeHost.(map[string]interface{})["host_name"].(string)
						isPresent := false
						for _, nEdgeHost := range newEdgeHostList {
							nHostName := nEdgeHost.(map[string]interface{})["host_name"].(string)
							if oHostName == nHostName {
								// Found the host, so it's not deleted
								isPresent = true
								break
							}
						}
						if !isPresent {
							deletedHosts = append(deletedHosts, oHostName)
						}
					}
					// Get actual machine list from API
					machineList, err := c.GetNodeListInEdgeNativeMachinePool(cloudConfigId, name)
					if err != nil {
						return diag.FromErr(err)
					}
					// Delete nodes for removed hosts
					for _, existingMachine := range machineList.Items {
						found := false
						for _, host := range deletedHosts {
							if existingMachine.Metadata.Name == host {
								found = true
								break
							}
						}
						if found {
							err := c.DeleteNodeInEdgeNativeMachinePool(cloudConfigId, name, existingMachine.Metadata.UID)
							if err != nil {
								return diag.FromErr(err)
							}
						}
					}
					// Logic for delete machine in node pool ends
					//  Update machine pool
					err = c.UpdateMachinePoolEdgeNative(cloudConfigId, machinePool)
					if err != nil {
						return diag.FromErr(err)
					}
					err = resourceNodeAction(c, ctx, nsMap[name], c.GetNodeMaintenanceStatusEdgeNative, "edge-native", cloudConfigId, name)
					if err != nil {
						return diag.FromErr(err)
					}
				}

				if err != nil {
					return diag.FromErr(err)
				}

				// Processed (if exists)
				delete(osMap, name)
			}
		}

		// Deleted old machine pools
		for _, mp := range osMap {
			machinePool := mp.(map[string]interface{})
			name := machinePool["name"].(string)
			log.Printf("Deleted machine pool %s", name)
			machineList, err := c.GetNodeListInEdgeNativeMachinePool(cloudConfigId, name)
			if err != nil {
				return diag.FromErr(err)
			}
			for _, existingMachine := range machineList.Items {
				err := c.DeleteNodeInEdgeNativeMachinePool(cloudConfigId, name, existingMachine.Metadata.UID)
				if err != nil {
					return diag.FromErr(err)
				}
				warningMessageForNodeDeletion = true
			}
		}
	}

	diagnostics, errorSet := updateCommonFields(d, c)
	if errorSet {
		return diagnostics
	}
	diags = append(diags, diagnostics...)

	if warningMessageForNodeDeletion {
		diags = append(diags, diag.Diagnostic{
			Severity: diag.Warning,
			Detail:   "The Machine pool node deletion has been triggered. This is an asynchronous operation and may take some time to complete.",
		})
	}
	readDiags := resourceClusterEdgeNativeRead(ctx, d, m)
	if len(readDiags) > 0 {
		diags = append(diags, readDiags...)
	}

	return diags
}

func toEdgeNativeCluster(c *client.V1Client, d *schema.ResourceData) (*models.V1SpectroEdgeNativeClusterEntity, error) {
	cloudConfig := d.Get("cloud_config").([]interface{})[0].(map[string]interface{})
	sshKeys, _ := toSSHKeys(cloudConfig)
	isTwoNodeCluster := cloudConfig["is_two_node_cluster"]

	clusterContext := d.Get("context").(string)
	profiles, err := toProfiles(c, d, clusterContext)
	if err != nil {
		return nil, err
	}

	controlPlaneEndpoint, overlayConfig, err := toOverlayNetworkConfigAndVip(cloudConfig)
	if err != nil {
		return nil, err
	}

	cluster := &models.V1SpectroEdgeNativeClusterEntity{
		Metadata: getClusterMetadata(d),
		Spec: &models.V1SpectroEdgeNativeClusterEntitySpec{
			Profiles:        profiles,
			ClusterTemplate: toClusterTemplateReference(d),
			Policies:        toPolicies(d),
			CloudConfig: &models.V1EdgeNativeClusterConfig{
				NtpServers:                  toNtpServers(cloudConfig),
				SSHKeys:                     sshKeys,
				ControlPlaneEndpoint:        controlPlaneEndpoint,
				OverlayNetworkConfiguration: overlayConfig,
				IsTwoNodeCluster:            isTwoNodeCluster.(bool),
				ImageRegistryRef:            toImageRegistryRef(cloudConfig),
				UpdateLock:                  toUpdateLock(cloudConfig),
			},
		},
	}

	machinePoolConfigs := make([]*models.V1EdgeNativeMachinePoolConfigEntity, 0)
	for _, machinePool := range d.Get("machine_pool").(*schema.Set).List() {
		mp, err := toMachinePoolEdgeNative(machinePool)
		if err != nil {
			return nil, err
		}
		machinePoolConfigs = append(machinePoolConfigs, mp)
	}
	cluster.Spec.Machinepoolconfig = machinePoolConfigs
	cluster.Spec.ClusterConfig = toClusterConfig(d)

	return cluster, nil
}

func toMachinePoolEdgeNative(machinePool interface{}) (*models.V1EdgeNativeMachinePoolConfigEntity, error) {
	m := machinePool.(map[string]interface{})

	labels := make([]string, 0)
	controlPlane := m["control_plane"].(bool)
	controlPlaneAsWorker := m["control_plane_as_worker"].(bool)
	if controlPlane {
		labels = append(labels, "control-plane")
	} else {
		labels = append(labels, "worker")
	}

	cloudConfig, err := toEdgeHosts(m)
	if err != nil {
		return nil, err
	}

	mp := &models.V1EdgeNativeMachinePoolConfigEntity{
		CloudConfig: cloudConfig,
		PoolConfig: &models.V1MachinePoolConfigEntity{
			AdditionalLabels:        toAdditionalNodePoolLabels(m),
			AdditionalAnnotations:   toAdditionalNodePoolAnnotations(m),
			Taints:                  toClusterTaints(m),
			IsControlPlane:          controlPlane,
			Labels:                  labels,
			Name:                    types.Ptr(m["name"].(string)),
			Size:                    types.Ptr(SafeInt32(len(cloudConfig.EdgeHosts))),
			UpdateStrategy:          toUpdateStrategy(m),
			UseControlPlaneAsWorker: controlPlaneAsWorker,
		},
	}

	// Handle override_kubeadm_configuration (worker pools only)
	if !controlPlane {
		if overrideKubeadm, ok := m["override_kubeadm_configuration"].(string); ok && overrideKubeadm != "" {
			mp.PoolConfig.OverrideKubeadmConfiguration = overrideKubeadm
		}
		skipK8sUpgrade := "disabled"
		if v, ok := m["skip_k8s_upgrade"].(string); ok && v != "" {
			skipK8sUpgrade = v
		}
		mp.PoolConfig.SkipK8sUpgrade = &skipK8sUpgrade
	}
	expandOverrideHealthCheckConfiguration(m, mp.PoolConfig)

	nodeRepaveInterval := 0
	if m["node_repave_interval"] != nil {
		nodeRepaveInterval = m["node_repave_interval"].(int)
	}
	if !controlPlane {
		mp.PoolConfig.NodeRepaveInterval = SafeInt32(nodeRepaveInterval)
	} else {
		err := ValidationNodeRepaveIntervalForControlPlane(nodeRepaveInterval)
		if err != nil {
			return mp, err
		}
	}

	mp.PoolConfig.MachinePoolProperties = toMachinePoolProperties(m)

	return mp, nil
}

func toEdgeHosts(m map[string]interface{}) (*models.V1EdgeNativeMachinePoolCloudConfigEntity, error) {
	edgeHosts := make([]*models.V1EdgeNativeMachinePoolHostEntity, 0)
	var edgeHostSet *schema.Set
	if edgeHostRaw, ok := m["edge_host"]; ok && edgeHostRaw != nil {
		if edgeHostSet, ok = edgeHostRaw.(*schema.Set); !ok {
			// Fallback: try to convert from list (for backward compatibility)
			if edgeHostList, ok := edgeHostRaw.([]interface{}); ok {
				edgeHostSet = schema.NewSet(schema.HashResource(resourceClusterEdgeNative().Schema["machine_pool"].Elem.(*schema.Resource).Schema["edge_host"].Elem.(*schema.Resource)), edgeHostList)
			} else {
				return nil, fmt.Errorf("edge_host must be a set or list")
			}
		}
	}

	if edgeHostSet == nil || edgeHostSet.Len() == 0 {
		return nil, nil
	}
	// if m["edge_host"] == nil || edgeHostIdsLen == 0 {
	// 	return nil, nil
	// }

	twoNodeHostRoles := make(map[string]string)
	// edgeHostSet = m["edge_host"].(*schema.Set)
	for _, host := range edgeHostSet.List() {
		hostName := ""
		if v, ok := host.(map[string]interface{})["host_name"].(string); ok {
			hostName = v
		}
		hostId := host.(map[string]interface{})["host_uid"].(string)
		edgeHost := &models.V1EdgeNativeMachinePoolHostEntity{
			HostName: hostName,
			HostUID:  &hostId,
			Nic:      &models.V1Nic{},
			// Hubble deprecated it and need to set it inside nic
			// StaticIP: host.(map[string]interface{})["static_ip"].(string),
		}
		if v, ok := host.(map[string]interface{})["dns_servers"].(*schema.Set); ok {
			if v.Len() > 0 {
				var result []string
				for _, val := range v.List() {
					result = append(result, val.(string)) // Type assertion
				}
				edgeHost.Nic.DNS = result
			}
		}
		if v, ok := host.(map[string]interface{})["default_gateway"]; ok {
			edgeHost.Nic.Gateway = v.(string)
		}
		if v, ok := host.(map[string]interface{})["static_ip"]; ok {
			edgeHost.Nic.IP = v.(string)
		}
		if v, ok := host.(map[string]interface{})["nic_name"]; ok {
			edgeHost.Nic.NicName = v.(string)
		}
		if v, ok := host.(map[string]interface{})["subnet_mask"]; ok {
			edgeHost.Nic.Subnet = v.(string)
		}
		if v, ok := host.(map[string]interface{})["vlan_id"].(int); ok && v != 0 {
			edgeHost.Nic.VlanID = types.Ptr(int32(v))
		}
		if v, ok := host.(map[string]interface{})["secondary_ips"].(*schema.Set); ok && v.Len() > 0 {
			edgeHost.Nic.SecondaryIps = convertToStringSlice(v.List())
		}

		edgeHost.Taints = toClusterTaints(host.(map[string]interface{}))
		if v, ok := host.(map[string]interface{})["additional_labels"].(map[string]interface{}); ok && len(v) > 0 {
			additionalLabels := make(map[string]string, len(v))
			for k, val := range v {
				additionalLabels[k] = val.(string)
			}
			edgeHost.AdditionalLabels = additionalLabels
		}

		if v, ok := host.(map[string]interface{})["two_node_role"].(string); ok {
			if v != "" {
				if _, ok := twoNodeHostRoles[v]; ok {
					// return nil, fmt.Errorf("two node role '%s' already assigned to edge host '%s'; roles must be unique", v, hostId)
					return nil, fmt.Errorf("two node role '%s' already assigned to edge host '%s'; roles must be unique", v, twoNodeHostRoles[v])
				}
				edgeHost.TwoNodeCandidatePriority = v
				twoNodeHostRoles[v] = hostId
			}
		}
		edgeHosts = append(edgeHosts, edgeHost)
	}

	leaderId, leaderOk := twoNodeHostRoles["primary"]
	followerId, followerOk := twoNodeHostRoles["secondary"]
	if leaderOk && !followerOk {
		return nil, fmt.Errorf("primary edge host '%s' specified, but missing secondary edge host", leaderId)
	} else if !leaderOk && followerOk {
		return nil, fmt.Errorf("secondary edge host '%s' specified, but missing primary edge host", followerId)
	}

	return &models.V1EdgeNativeMachinePoolCloudConfigEntity{
		EdgeHosts: edgeHosts,
	}, nil
}

func toOverlayNetworkConfigAndVip(cloudConfig map[string]interface{}) (*models.V1EdgeNativeControlPlaneEndPoint, *models.V1EdgeNativeOverlayNetworkConfiguration, error) {
	controlPlaneEndpoint := &models.V1EdgeNativeControlPlaneEndPoint{}
	overlayConfig := &models.V1EdgeNativeOverlayNetworkConfiguration{}
	if (cloudConfig["overlay_cidr_range"] != nil) && (cloudConfig["overlay_cidr_range"].(string) != "") {
		overlayConfig.Cidr = cloudConfig["overlay_cidr_range"].(string)
		overlayConfig.Enable = true
	} else {
		overlayConfig.Cidr = ""
		overlayConfig.Enable = false
	}

	if (cloudConfig["vip"] != nil) && (cloudConfig["vip"].(string) != "") {
		vip := cloudConfig["vip"].(string)
		controlPlaneEndpoint =
			&models.V1EdgeNativeControlPlaneEndPoint{
				Host: vip,
				Type: "VIP",
			}
	} else {
		if overlayConfig.Enable {
			autoGenVip, err := getFirstIPRange(overlayConfig.Cidr)
			if err != nil {
				return nil, nil, err
			}
			controlPlaneEndpoint =
				&models.V1EdgeNativeControlPlaneEndPoint{
					Host: autoGenVip,
					Type: "VIP",
				}
		}
	}

	return controlPlaneEndpoint, overlayConfig, nil
}

// toClusterConfigEdgeNativeUpdate builds the Day-2 cloud config update payload
// (ssh_keys, vip, ntp_servers, overlay network, two-node) sent to
// PUT /v1/cloudconfigs/edge-native/{uid}/clusterConfig. Backend enforces its own
// validation on this call (e.g. VIP format, VIP immutability post-create per PEM-10966),
// so any rejection is surfaced to the user via diag.FromErr instead of being silently dropped.
func toClusterConfigEdgeNativeUpdate(d *schema.ResourceData) (*models.V1EdgeNativeCloudClusterConfigEntity, error) {
	cloudConfig := d.Get("cloud_config").([]interface{})[0].(map[string]interface{})
	sshKeys, _ := toSSHKeys(cloudConfig)

	controlPlaneEndpoint, overlayConfig, err := toOverlayNetworkConfigAndVip(cloudConfig)
	if err != nil {
		return nil, err
	}

	return &models.V1EdgeNativeCloudClusterConfigEntity{
		ClusterConfig: &models.V1EdgeNativeClusterConfig{
			NtpServers:                  toNtpServers(cloudConfig),
			SSHKeys:                     sshKeys,
			ControlPlaneEndpoint:        controlPlaneEndpoint,
			OverlayNetworkConfiguration: overlayConfig,
			IsTwoNodeCluster:            cloudConfig["is_two_node_cluster"].(bool),
			ImageRegistryRef:            toImageRegistryRef(cloudConfig),
		},
	}, nil
}

// toImageRegistryRef builds the imageRegistryRef sent to the API from
// cloud_config's image_registry_ref UID (PLT-2484). Returns nil - the field
// is omitempty on V1EdgeNativeClusterConfig - when unset, rather than an
// empty V1ObjectReference, so Create/Update requests for clusters that don't
// use this field are unaffected.
func toImageRegistryRef(cloudConfig map[string]interface{}) *models.V1ObjectReference {
	if v, ok := cloudConfig["image_registry_ref"].(string); ok && v != "" {
		return &models.V1ObjectReference{UID: v}
	}
	return nil
}

// toUpdateLock builds the Day-1 create body's updateLock from cloud_config's update_lock
// (PLT-2476). Returns nil - the field is omitempty - when unset, so Palette applies its default.
func toUpdateLock(cloudConfig map[string]interface{}) *models.V1UpdateLock {
	if state, ok := toUpdateLockState(cloudConfig); ok {
		return &models.V1UpdateLock{State: state}
	}
	return nil
}

// hasCloudConfigChangeExceptUpdateLock reports whether any cloud_config field other than
// update_lock changed, i.e. whether the general Day-2 cloud config PUT is needed.
func hasCloudConfigChangeExceptUpdateLock(d *schema.ResourceData) bool {
	if !d.HasChange("cloud_config") {
		return false
	}
	cloudConfigElem := resourceClusterEdgeNative().Schema["cloud_config"].Elem.(*schema.Resource)
	for key := range cloudConfigElem.Schema {
		if key != "update_lock" && d.HasChange("cloud_config.0."+key) {
			return true
		}
	}
	return false
}

// toUpdateLockState reads cloud_config's update_lock (PLT-2476). On Day 2 it is sent through
// the dedicated profile-update-lock endpoint rather than the general cloud config PUT/PATCH,
// since Palette scopes the permission to change it separately from the permission to trigger
// cluster updates. Returns ok=false when left unset in config, so callers can leave the
// backend's current/auto-engaged state untouched instead of forcing a value.
func toUpdateLockState(cloudConfig map[string]interface{}) (state models.V1UpdateLockState, ok bool) {
	v, exists := cloudConfig["update_lock"].(string)
	if !exists || v == "" {
		return "", false
	}
	return models.V1UpdateLockState(v), true
}

func getFirstIPRange(cidr string) (string, error) {
	// Parse the CIDR string
	_, ipNet, err := net.ParseCIDR(cidr)
	if err != nil {
		return "", err
	}

	// Get the network address from the parsed CIDR
	networkIP := ipNet.IP

	// Ensure that the subnet mask is applied correctly
	firstIP := make(net.IP, len(networkIP))
	copy(firstIP, networkIP)
	for i := range firstIP {
		firstIP[i] &= ipNet.Mask[i]
	}

	// Increment the last octet to get the first usable IP
	firstIP[len(firstIP)-1]++

	// Convert the IP address to a string
	firstIPString := firstIP.String()

	return firstIPString, nil
}

// resourceClusterEdgeNativeStateUpgradeV2 upgrades state from version 2 to 3
// Converts edge_host from TypeList to TypeSet
func resourceClusterEdgeNativeStateUpgradeV2(ctx context.Context, rawState map[string]interface{}, meta interface{}) (map[string]interface{}, error) {
	log.Printf("[DEBUG] Upgrading cluster Edge Native state from version 2 to 3")

	// Convert edge_host from TypeList to TypeSet within machine_pool
	if machinePoolRaw, exists := rawState["machine_pool"]; exists {
		if machinePoolSet, ok := machinePoolRaw.(*schema.Set); ok {
			machinePoolList := machinePoolSet.List()
			for _, mpRaw := range machinePoolList {
				if mp, ok := mpRaw.(map[string]interface{}); ok {
					if edgeHostRaw, exists := mp["edge_host"]; exists {
						if edgeHostList, ok := edgeHostRaw.([]interface{}); ok {
							log.Printf("[DEBUG] Converting edge_host from TypeList to TypeSet with %d items", len(edgeHostList))
							// Keep as list - Terraform will convert to TypeSet when loading using schema
							mp["edge_host"] = edgeHostList
						}
					}
				}
			}
			rawState["machine_pool"] = machinePoolList
		} else if machinePoolList, ok := machinePoolRaw.([]interface{}); ok {
			// Handle case where machine_pool is still a list
			for _, mpRaw := range machinePoolList {
				if mp, ok := mpRaw.(map[string]interface{}); ok {
					if edgeHostRaw, exists := mp["edge_host"]; exists {
						if edgeHostList, ok := edgeHostRaw.([]interface{}); ok {
							log.Printf("[DEBUG] Converting edge_host from TypeList to TypeSet with %d items", len(edgeHostList))
							mp["edge_host"] = edgeHostList
						}
					}
				}
			}
			rawState["machine_pool"] = machinePoolList
		}
	}

	return rawState, nil
}
