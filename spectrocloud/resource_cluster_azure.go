package spectrocloud

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"

	"github.com/spectrocloud/terraform-provider-spectrocloud/spectrocloud/schemas"
	"github.com/spectrocloud/terraform-provider-spectrocloud/types"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
)

func resourceClusterAzure() *schema.Resource {
	return &schema.Resource{
		CreateContext: resourceClusterAzureCreate,
		ReadContext:   resourceClusterAzureRead,
		UpdateContext: withClusterProfileRollbackOnError(resourceClusterAzureUpdate),
		DeleteContext: resourceClusterDelete,
		Importer: &schema.ResourceImporter{
			StateContext: resourceClusterAzureImport,
		},
		Description: "Resource for managing Azure clusters in Spectro Cloud through Palette.",

		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(60 * time.Minute),
			Update: schema.DefaultTimeout(60 * time.Minute),
			Delete: schema.DefaultTimeout(60 * time.Minute),
		},

		SchemaVersion: 1,
		StateUpgraders: []schema.StateUpgrader{
			{
				Type:    resourceClusterAzureResourceV0().CoreConfigSchema().ImpliedType(),
				Upgrade: resourceClusterAzureStateUpgradeV0,
				Version: 0,
			},
		},
		CustomizeDiff: validateClusterTemplateAttachTransition,
		Schema: map[string]*schema.Schema{
			"name": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "Name of the cluster. This name will be used to create the cluster in Azure.",
			},
			"context": {
				Type:         schema.TypeString,
				Optional:     true,
				Default:      "project",
				ValidateFunc: validation.StringInSlice([]string{"", "project", "tenant"}, false),
				Description: "The context of the Azure cluster. Allowed values are `project` or `tenant`. " +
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
				Required:    true,
				ForceNew:    true,
				Description: "ID of the cloud account to be used for the cluster. This cloud account must be of type `azure`.",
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
			"pause_agent_upgrades": {
				Type:         schema.TypeString,
				Optional:     true,
				Default:      "unlock",
				ValidateFunc: validation.StringInSlice([]string{"lock", "unlock"}, false),
				Description:  "The pause agent upgrades setting allows to control the automatic upgrade of the Palette component and agent for an individual cluster. The default value is `unlock`, meaning upgrades occur automatically. Setting it to `lock` pauses automatic agent upgrades for the cluster.",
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
				Description:      "Cron schedule for OS patching. This must be in the form of `0 0 * * *`.",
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
				MaxItems: 1,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"subscription_id": {
							Type:        schema.TypeString,
							Required:    true,
							Description: "Azure subscription ID. This can be found in the Azure portal under `Subscriptions`.",
						},
						"resource_group": {
							Type:        schema.TypeString,
							Required:    true,
							Description: "Azure resource group. This can be found in the Azure portal under `Resource groups`.",
						},
						"region": {
							Type:        schema.TypeString,
							Required:    true,
							Description: "Azure region. This can be found in the Azure portal under `Resource groups`.",
						},
						"ssh_key": {
							Type:        schema.TypeString,
							Required:    true,
							Description: "Public SSH key to be used for the cluster nodes.",
						},
						"storage_account_name": {
							Type:        schema.TypeString,
							Optional:    true,
							Default:     "",
							Description: "Azure storage account name.",
						},
						"container_name": {
							Type:        schema.TypeString,
							Optional:    true,
							Default:     "",
							Description: "Container name within your azure storage account.",
						},
						"network_resource_group": {
							Type:         schema.TypeString,
							Optional:     true,
							RequiredWith: []string{"cloud_config.0.virtual_network_name", "cloud_config.0.virtual_network_cidr_block", "cloud_config.0.control_plane_subnet", "cloud_config.0.worker_node_subnet"},
							Description:  "Azure network resource group in which the cluster is to be provisioned.",
						},
						"virtual_network_name": {
							Type:         schema.TypeString,
							Optional:     true,
							RequiredWith: []string{"cloud_config.0.network_resource_group", "cloud_config.0.virtual_network_cidr_block", "cloud_config.0.control_plane_subnet", "cloud_config.0.worker_node_subnet"},
							Description:  "Azure virtual network in which the cluster is to be provisioned.",
						},
						"virtual_network_cidr_block": {
							Type:         schema.TypeString,
							Optional:     true,
							RequiredWith: []string{"cloud_config.0.network_resource_group", "cloud_config.0.virtual_network_name", "cloud_config.0.control_plane_subnet", "cloud_config.0.worker_node_subnet"},
							Description:  "Azure virtual network cidr block in which the cluster is to be provisioned.",
						},
						"control_plane_subnet": schemas.SubnetSchema(),
						"worker_node_subnet":   schemas.SubnetSchema(),
						"private_api_server": {
							Type:         schema.TypeList,
							Optional:     true,
							MaxItems:     1,
							RequiredWith: []string{"cloud_config.0.network_resource_group", "cloud_config.0.virtual_network_name", "cloud_config.0.virtual_network_cidr_block"},
							Description:  "Custom private DNS zone for your cluster's API server. For more details, refer to the https://docs.spectrocloud.com/clusters/public-cloud/azure/create-azure-cluster/#private-api-server-lb-settings",
							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"resource_group": {
										Type:        schema.TypeString,
										Required:    true,
										Description: "The resource group of the private DNS zone.",
									},
									"private_dns_zone": {
										Type:        schema.TypeString,
										Optional:    true,
										Description: "The private DNS zone for the cluster. This is optional. If not provided, a new private DNS zone will be created.",
									},
									"static_ip": {
										Type:        schema.TypeString,
										Optional:    true,
										Description: "Static IP address for the private API server load balancer. This is optional. If not provided, Dynamic IP allocation will be used.",
									},
								},
							},
						},
						"override_cluster_api_config": schemas.OverrideClusterAPIConfigSchema(),
						"managed_identity": {
							Type:        schema.TypeList,
							Optional:    true,
							ForceNew:    true,
							MaxItems:    1,
							Description: "User-assigned managed identity used to authenticate to Azure. Immutable after cluster creation.",
							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"cluster_identity_resource_id": {
										Type:        schema.TypeString,
										Required:    true,
										Description: "Azure resource ID of the user-assigned managed identity Palette authenticates to Azure with, attached to every node of the cluster by default. A worker pool can leave it off with `exclude_cluster_identity`.",
									},
								},
							},
						},
					},
				},
			},
			"machine_pool": {
				Type:     schema.TypeSet,
				Required: true,
				Set:      resourceMachinePoolAzureHash,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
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
						"name": {
							Type:     schema.TypeString,
							Required: true,
							//ForceNew: true,
							Description: "Name of the machine pool. This must be unique within the cluster.",
						},
						"count": {
							Type:        schema.TypeInt,
							Required:    true,
							Description: "Number of nodes in the machine pool.",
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
						"instance_type": {
							Type:        schema.TypeString,
							Required:    true,
							Description: "Azure instance type from the Azure portal.",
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
						"override_cluster_api_config":         schemas.OverrideClusterAPIConfigMachinePoolSchema(),
						"override_health_check_configuration": schemas.OverrideHealthCheckConfigurationSchema(),
						"disk": {
							Type:     schema.TypeList,
							Optional: true,
							Computed: true,
							// Unfortunately can't do any defaulting
							// https://github.com/hashicorp/terraform-plugin-sdk/issues/142
							//DefaultFunc: func() (interface{}, error) {
							//	disk := map[string]interface{}{
							//		"size_gb": 55,
							//		"type" : "Standard_LRS",
							//	}
							//	//return "us-west", nil
							//	return []interface{}{disk}, nil
							//},
							MaxItems: 1,
							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"size_gb": {
										Type:        schema.TypeInt,
										Required:    true,
										Description: "Size of the disk in GB.",
									},
									"type": {
										Type:        schema.TypeString,
										Required:    true,
										Description: "Type of the disk. Valid values are `Standard_LRS`, `StandardSSD_LRS`, `Premium_LRS`.",
									},
								},
							},
							Description: "Disk configuration for the machine pool.",
						},
						"azs": {
							Type:     schema.TypeSet,
							Optional: true,
							Set:      schema.HashString,
							Elem: &schema.Schema{
								Type: schema.TypeString,
							},
							Description: "Availability zones for the machine pool. Check if your region provides availability zones on [the Azure documentation](https://learn.microsoft.com/en-us/azure/reliability/availability-zones-service-support#azure-regions-with-availability-zone-support). Default value is `[\"\"]`.",
							DefaultFunc: func() (any, error) {
								return []string{""}, nil
							},
						},
						"is_system_node_pool": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Whether this machine pool is a system node pool. Default value is `false'.",
						},
						"os_type": {
							Type:     schema.TypeString,
							Optional: true,
							DiffSuppressFunc: func(k, old, new string, d *schema.ResourceData) bool {
								return false
							},
							Default:      "Linux",
							ValidateFunc: validation.StringInSlice([]string{"Linux", "Windows"}, false),
							Description:  "Operating system type for the machine pool. Valid values are `Linux` and `Windows`. Defaults to `Linux`.",
						},
						"user_assigned_identities": {
							Type:     schema.TypeSet,
							Optional: true,
							// ForceNew: true,
							Set: schema.HashString,
							Elem: &schema.Schema{
								Type: schema.TypeString,
							},
							Description: "Azure resource IDs of additional user-assigned managed identities attached to the nodes of this pool, alongside `cloud_config.managed_identity`'s cluster identity (unless `exclude_cluster_identity` is set).",
						},
						"exclude_cluster_identity": {
							Type:     schema.TypeBool,
							Optional: true,
							// ForceNew:    true,
							Default:     false,
							Description: "Leaves `cloud_config.managed_identity`'s cluster identity off the machines of this pool. Default value is `false`.",
						},
					},
				},
			},
			"backup_policy":        schemas.BackupPolicySchema(),
			"scan_policy":          schemas.ScanPolicySchema(),
			"cluster_rbac_binding": schemas.ClusterRbacBindingSchema(),
			"namespaces":           schemas.ClusterNamespacesSchema(),
			"host_config":          schemas.ClusterHostConfigSchema(),
			"location_config":      schemas.ClusterLocationSchemaComputed(),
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

func resourceClusterAzureStateUpgradeV0(ctx context.Context, rawState map[string]interface{}, meta interface{}) (map[string]interface{}, error) {
	log.Printf("[DEBUG] Upgrading Azure cluster state from version 0 to 1")

	// Convert cluster_profile from TypeList (v0) to TypeSet (v1).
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

func resourceClusterAzureCreate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	resourceContext := d.Get("context").(string)
	c := getV1ClientWithResourceContext(m, resourceContext)

	// Warning or errors can be collected in a slice type
	var diags diag.Diagnostics
	appendOverrideHealthCheckConfigurationCreateWarnings(d, &diags)

	// Validate override_Scaling configuration
	if err := validateOverrideScaling(d, "machine_pool"); err != nil {
		return diag.FromErr(err)
	}

	cluster, err := toAzureCluster(c, d)
	if err != nil {
		return diag.FromErr(err)
	}
	diags = validateCPPoolCount(cluster.Spec.Machinepoolconfig)
	if diags != nil {
		return diags
	}

	uid, err := c.CreateClusterAzure(cluster)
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

	resourceClusterAzureRead(ctx, d, m)

	return diags
}

//goland:noinspection GoUnhandledErrorResult
func resourceClusterAzureRead(_ context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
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
	err = ValidateCloudType("spectrocloud_cluster_azure", cluster)
	if err != nil {
		return diag.FromErr(err)
	}
	diagnostics, done := readCommonFields(c, d, cluster)
	if done {
		return diagnostics
	}

	// Flatten cluster_template variables using variables API
	if err := flattenClusterTemplateVariables(c, d, d.Id()); err != nil {
		return diag.FromErr(err)
	}

	return flattenCloudConfigAzure(cluster.Spec.CloudConfigRef.UID, d, c)
}
func flattenClusterConfigsAzure(config *models.V1AzureCloudConfig) []interface{} {
	if config == nil || config.Spec == nil || config.Spec.ClusterConfig == nil {
		return make([]interface{}, 0)
	}
	m := make(map[string]interface{})
	if config.Spec.ClusterConfig.SubscriptionID != nil {
		m["subscription_id"] = config.Spec.ClusterConfig.SubscriptionID
	}
	if config.Spec.ClusterConfig.ResourceGroup != "" {
		m["resource_group"] = config.Spec.ClusterConfig.ResourceGroup
	}
	if config.Spec.ClusterConfig.Location != nil {
		m["region"] = config.Spec.ClusterConfig.Location
	}
	if config.Spec.ClusterConfig.SSHKey != nil {
		m["ssh_key"] = config.Spec.ClusterConfig.SSHKey
	}
	if config.Spec.ClusterConfig.StorageAccountName != "" {
		m["storage_account_name"] = config.Spec.ClusterConfig.StorageAccountName
	}
	if config.Spec.ClusterConfig.ContainerName != "" {
		m["container_name"] = config.Spec.ClusterConfig.ContainerName
	}
	if config.Spec.ClusterConfig.OverrideClusterAPIConfig != "" {
		m["override_cluster_api_config"] = config.Spec.ClusterConfig.OverrideClusterAPIConfig
	}
	if config.Spec.ClusterConfig.VnetResourceGroup != "" {
		m["network_resource_group"] = config.Spec.ClusterConfig.VnetResourceGroup
	}
	if config.Spec.ClusterConfig.VnetName != "" {
		m["virtual_network_name"] = config.Spec.ClusterConfig.VnetName
	}
	if config.Spec.ClusterConfig.VnetCidrBlock != "" {
		m["virtual_network_cidr_block"] = config.Spec.ClusterConfig.VnetCidrBlock
	}
	if config.Spec.ClusterConfig.VnetResourceGroup != "" && config.Spec.ClusterConfig.VnetName != "" && config.Spec.ClusterConfig.VnetCidrBlock != "" {
		if config.Spec.ClusterConfig.ControlPlaneSubnet != nil {
			cpSubnet := map[string]interface{}{
				"name":                config.Spec.ClusterConfig.ControlPlaneSubnet.Name,
				"cidr_block":          config.Spec.ClusterConfig.ControlPlaneSubnet.CidrBlock,
				"security_group_name": config.Spec.ClusterConfig.ControlPlaneSubnet.SecurityGroupName,
			}
			m["control_plane_subnet"] = []interface{}{cpSubnet}
		}
		if config.Spec.ClusterConfig.WorkerSubnet != nil {
			workerSubnet := map[string]interface{}{
				"name":                config.Spec.ClusterConfig.WorkerSubnet.Name,
				"cidr_block":          config.Spec.ClusterConfig.WorkerSubnet.CidrBlock,
				"security_group_name": config.Spec.ClusterConfig.WorkerSubnet.SecurityGroupName,
			}
			m["worker_node_subnet"] = []interface{}{workerSubnet}
		}
		if config.Spec.ClusterConfig.InfraLBConfig != nil {
			if lb := config.Spec.ClusterConfig.InfraLBConfig.APIServerLB; isPrivateAPIServerLB(lb) {
				m["private_api_server"] = []interface{}{map[string]interface{}{
					"resource_group":   lb.PrivateDNSZoneResourceGroup,
					"private_dns_zone": lb.PrivateDNSName,
					"static_ip":        lb.APIServerLBStaticIP,
				}}
			}
		}
	}
	if config.Spec.ClusterConfig.ManagedIdentity != nil && config.Spec.ClusterConfig.ManagedIdentity.ClusterIdentity != nil &&
		config.Spec.ClusterConfig.ManagedIdentity.ClusterIdentity.ResourceID != nil {
		m["managed_identity"] = []interface{}{map[string]interface{}{
			"cluster_identity_resource_id": *config.Spec.ClusterConfig.ManagedIdentity.ClusterIdentity.ResourceID,
		}}
	}

	return []interface{}{m}
}
func flattenCloudConfigAzure(configUID string, d *schema.ResourceData, c *client.V1Client) diag.Diagnostics {
	var diags diag.Diagnostics
	if err := d.Set("cloud_config_id", configUID); err != nil {
		return diag.FromErr(err)
	}
	if config, err := c.GetCloudConfigAzure(configUID); err != nil {
		return diag.FromErr(err)
	} else {
		if err := d.Set("cloud_account_id", config.Spec.CloudAccountRef.UID); err != nil {
			return diag.FromErr(err)
		}
		if err := d.Set("cloud_config", flattenClusterConfigsAzure(config)); err != nil {
			return diag.FromErr(err)
		}
		mp := flattenMachinePoolConfigsAzure(config.Spec.MachinePoolConfig)
		mp, err := flattenNodeMaintenanceStatus(c, d, c.GetNodeStatusMapAzure, mp, configUID)
		if err != nil {
			return diag.FromErr(err)
		}
		if err := d.Set("machine_pool", mp); err != nil {
			return diag.FromErr(err)
		}
	}

	generalWarningForRepave(&diags)
	return diags
}

func flattenMachinePoolConfigsAzure(machinePools []*models.V1AzureMachinePoolConfig) []interface{} {
	if machinePools == nil {
		return make([]interface{}, 0)
	}

	ois := make([]interface{}, len(machinePools))

	for i, machinePool := range machinePools {
		oi := make(map[string]interface{})

		FlattenAdditionalLabelsAnnotationsAndTaints(machinePool.AdditionalLabels, machinePool.AdditionalAnnotations, machinePool.Taints, oi)
		FlattenControlPlaneAndRepaveInterval(machinePool.IsControlPlane, oi, machinePool.NodeRepaveInterval)

		oi["control_plane_as_worker"] = machinePool.UseControlPlaneAsWorker
		oi["name"] = machinePool.Name
		oi["count"] = machinePool.Size
		if machinePool.UpdateStrategy != nil {
			oi["update_strategy"] = machinePool.UpdateStrategy.Type
			// Flatten override_Scaling if using OverrideScaling strategy
			flattenOverrideScaling(machinePool.UpdateStrategy, oi)
		}

		// Flatten override_kubeadm_configuration (worker pools only)
		if machinePool.IsControlPlane != nil && !*machinePool.IsControlPlane && machinePool.OverrideKubeadmConfiguration != "" {
			oi["override_kubeadm_configuration"] = machinePool.OverrideKubeadmConfiguration
		}
		if machinePool.OverrideClusterAPIConfig != "" {
			oi["override_cluster_api_config"] = machinePool.OverrideClusterAPIConfig
		}
		flattenOverrideHealthCheckConfiguration(machinePool.OverrideHealthCheckConfiguration, oi)

		// Flatten skip_k8s_upgrade (worker pools only); default "disabled" for backward compat when API omits field
		skipK8sUpgrade := "disabled"
		if machinePool.SkipK8sUpgrade != nil && *machinePool.SkipK8sUpgrade != "" {
			skipK8sUpgrade = *machinePool.SkipK8sUpgrade
		}
		oi["skip_k8s_upgrade"] = skipK8sUpgrade

		oi["instance_type"] = machinePool.InstanceType
		oi["is_system_node_pool"] = machinePool.IsSystemNodePool

		oi["azs"] = machinePool.Azs
		oi["os_type"] = machinePool.OsType
		if machinePool.ExcludeClusterIdentity != nil {
			oi["exclude_cluster_identity"] = *machinePool.ExcludeClusterIdentity
		}
		if len(machinePool.UserAssignedIdentities) > 0 {
			ids := make([]interface{}, 0, len(machinePool.UserAssignedIdentities))
			for _, ref := range machinePool.UserAssignedIdentities {
				if ref != nil && ref.ResourceID != nil {
					ids = append(ids, *ref.ResourceID)
				}
			}
			oi["user_assigned_identities"] = schema.NewSet(schema.HashString, ids)
		}
		if machinePool.OsDisk != nil {
			d := make(map[string]interface{})
			d["size_gb"] = machinePool.OsDisk.DiskSizeGB
			d["type"] = machinePool.OsDisk.ManagedDisk.StorageAccountType

			oi["disk"] = []interface{}{d}
		}

		ois[i] = oi
	}

	return ois
}

func resourceClusterAzureUpdate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	resourceContext := d.Get("context").(string)
	c := getV1ClientWithResourceContext(m, resourceContext)

	// Warning or errors can be collected in a slice type
	var diags diag.Diagnostics
	appendOverrideHealthCheckConfigurationUpdateWarnings(d, &diags)
	err := validateSystemRepaveApproval(d, c)
	if err != nil {
		return diag.FromErr(err)
	}

	cloudConfigId := d.Get("cloud_config_id").(string)
	if d.HasChange("cloud_config") {
		cloudConfig := d.Get("cloud_config").([]interface{})[0].(map[string]interface{})
		if err := c.UpdateCloudConfigAzure(cloudConfigId, toCloudConfigAzure(cloudConfig)); err != nil {
			return diag.FromErr(err)
		}
	}
	//ClusterContext := d.Get("context").(string)
	CloudConfig, err := c.GetCloudConfigAzure(cloudConfigId)
	if err != nil {
		return diag.FromErr(err)
	}
	if d.HasChange("machine_pool") {
		// Validate override_Scaling configuration
		if err := validateOverrideScaling(d, "machine_pool"); err != nil {
			return diag.FromErr(err)
		}

		cluster, err := toAzureCluster(c, d)
		if err != nil {
			return diag.FromErr(err)
		}
		diags = validateCPPoolCount(cluster.Spec.Machinepoolconfig)
		if diags != nil {
			return diags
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
				hash := resourceMachinePoolAzureHash(machinePoolResource)
				var err error
				machinePool, err := toMachinePoolAzure(machinePoolResource)
				if err != nil {
					diag.FromErr(err)
				}

				if oldMachinePool, ok := osMap[name]; !ok {
					log.Printf("Create machine pool %s", name)
					err = c.CreateMachinePoolAzure(cloudConfigId, machinePool)
				} else if hash != resourceMachinePoolAzureHash(oldMachinePool) {
					log.Printf("Change in machine pool %s", name)
					err = c.UpdateMachinePoolAzure(cloudConfigId, machinePool)
					// Node Maintenance Actions
					err := resourceNodeAction(c, ctx, nsMap[name], c.GetNodeMaintenanceStatusAzure, CloudConfig.Kind, cloudConfigId, name)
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
			if err := c.DeleteMachinePoolAzure(cloudConfigId, name); err != nil {
				return diag.FromErr(err)
			}
		}
	}

	diagnostics, done := updateCommonFields(d, c)
	if done {
		return diagnostics
	}
	diags = append(diags, diagnostics...)

	resourceClusterAzureRead(ctx, d, m)

	return diags
}

func toAzureCluster(c *client.V1Client, d *schema.ResourceData) (*models.V1SpectroAzureClusterEntity, error) {
	// gnarly, I know! =/
	cloudConfig := d.Get("cloud_config").([]interface{})[0].(map[string]interface{})
	//clientSecret := strfmt.Password(d.Get("azure_client_secret").(string))
	clusterContext := d.Get("context").(string)
	profiles, err := toProfiles(c, d, clusterContext)
	if err != nil {
		return nil, err
	}
	cluster := &models.V1SpectroAzureClusterEntity{
		Metadata: getClusterMetadata(d),
		Spec: &models.V1SpectroAzureClusterEntitySpec{
			CloudAccountUID: types.Ptr(d.Get("cloud_account_id").(string)),
			Profiles:        profiles,
			ClusterTemplate: toClusterTemplateReference(d),
			Policies:        toPolicies(d),
			CloudConfig:     azureClusterConfigFromMap(cloudConfig),
		},
	}
	//for _, machinePool := range d.Get("machine_pool").([]interface{}) {
	machinePoolConfigs := make([]*models.V1AzureMachinePoolConfigEntity, 0)
	for _, machinePool := range d.Get("machine_pool").(*schema.Set).List() {
		mp, err := toMachinePoolAzure(machinePool)
		if err != nil {
			return nil, err
		}
		machinePoolConfigs = append(machinePoolConfigs, mp)
	}

	cluster.Spec.Machinepoolconfig = machinePoolConfigs
	cluster.Spec.ClusterConfig = toClusterConfig(d)

	return cluster, nil
}

func toStaticPlacement(c *models.V1SpectroAzureClusterEntity, cloudConfig map[string]interface{}) {
	if v, ok := cloudConfig["network_resource_group"]; ok && v != "" {
		c.Spec.CloudConfig.VnetResourceGroup = cloudConfig["network_resource_group"].(string)
		c.Spec.CloudConfig.VnetName = cloudConfig["virtual_network_name"].(string)
		c.Spec.CloudConfig.VnetCidrBlock = cloudConfig["virtual_network_cidr_block"].(string)
		cpSubnet := cloudConfig["control_plane_subnet"].([]interface{})[0].(map[string]interface{})
		c.Spec.CloudConfig.ControlPlaneSubnet = &models.V1Subnet{
			CidrBlock:         cpSubnet["cidr_block"].(string),
			Name:              cpSubnet["name"].(string),
			SecurityGroupName: cpSubnet["security_group_name"].(string),
		}
		workerSubnet := cloudConfig["worker_node_subnet"].([]interface{})[0].(map[string]interface{})
		c.Spec.CloudConfig.WorkerSubnet = &models.V1Subnet{
			CidrBlock:         workerSubnet["cidr_block"].(string),
			Name:              workerSubnet["name"].(string),
			SecurityGroupName: workerSubnet["security_group_name"].(string),
		}

		if v, ok := cloudConfig["private_api_server"]; ok {
			privateApiServer := v.([]interface{})
			if len(privateApiServer) > 0 {
				privateApiServerConfig := privateApiServer[0].(map[string]interface{})
				apiServerLB := &models.V1LoadBalancerSpec{
					PrivateDNSZoneResourceGroup: privateApiServerConfig["resource_group"].(string),
					PrivateDNSName:              privateApiServerConfig["private_dns_zone"].(string),
					APIServerLBStaticIP:         privateApiServerConfig["static_ip"].(string),
					IPAllocationMethod:          chooseIPMethod(privateApiServerConfig["static_ip"].(string)),
					Type:                        StringPtr("Internal"),
				}
				c.Spec.CloudConfig.InfraLBConfig = &models.V1InfraLBConfig{
					APIServerLB: apiServerLB,
				}
			}
		} else {
			apiServerLB := &models.V1LoadBalancerSpec{
				IPAllocationMethod:          chooseIPMethod(""),
				Type:                        StringPtr("Public"),
				PrivateDNSZoneResourceGroup: "",
				PrivateDNSName:              "",
				APIServerLBStaticIP:         "",
			}
			c.Spec.CloudConfig.InfraLBConfig = &models.V1InfraLBConfig{
				APIServerLB: apiServerLB,
			}
		}
	}
}

// isPrivateAPIServerLB reports whether the API server load balancer Palette returns is the
// private (Internal) one that cloud_config.private_api_server describes. Palette also returns
// the default Public load balancer when private_api_server is not configured; mapping that to
// private_api_server gave a perpetual plan to remove the block (PLT-2574).
func isPrivateAPIServerLB(lb *models.V1LoadBalancerSpec) bool {
	if lb == nil {
		return false
	}
	if lb.Type != nil && *lb.Type != "" {
		return strings.EqualFold(*lb.Type, "Internal")
	}
	return lb.PrivateDNSZoneResourceGroup != ""
}

func chooseIPMethod(ip string) *string {
	if ip == "" {
		return StringPtr("Dynamic")
	}
	return StringPtr("Static")
}

func toMachinePoolAzure(machinePool interface{}) (*models.V1AzureMachinePoolConfigEntity, error) {
	m := machinePool.(map[string]interface{})

	labels := make([]string, 0)
	controlPlane := m["control_plane"].(bool)
	controlPlaneAsWorker := m["control_plane_as_worker"].(bool)
	if controlPlane {
		labels = append(labels, "control-plane")
	} else {
		labels = append(labels, "worker")
	}

	var diskSize, diskType = DefaultDiskSize, DefaultDiskType
	disks := m["disk"].([]interface{})
	if len(disks) > 0 {
		disk0 := disks[0].(map[string]interface{})
		diskSize = disk0["size_gb"].(int)
		diskType = disk0["type"].(string)
	}

	azs := make([]string, 0)
	for _, az := range m["azs"].(*schema.Set).List() {
		azs = append(azs, az.(string))
	}

	osType := models.V1OsTypeLinux

	if m["os_type"] != "" {
		os_type := m["os_type"].(string)
		if os_type == "Windows" {
			osType = models.V1OsTypeWindows
		}
	}

	excludeClusterIdentity := false
	if v, ok := m["exclude_cluster_identity"].(bool); ok {
		excludeClusterIdentity = v
	}
	var userAssignedIdentities []*models.V1AzureIdentityRef
	if v, ok := m["user_assigned_identities"].(*schema.Set); ok {
		for _, raw := range v.List() {
			resourceID := raw.(string)
			userAssignedIdentities = append(userAssignedIdentities, &models.V1AzureIdentityRef{ResourceID: &resourceID})
		}
	}

	mp := &models.V1AzureMachinePoolConfigEntity{
		CloudConfig: &models.V1AzureMachinePoolCloudConfigEntity{
			Azs:          azs,
			InstanceType: m["instance_type"].(string),
			OsDisk: &models.V1AzureOSDisk{
				DiskSizeGB: SafeInt32(diskSize),
				ManagedDisk: &models.V1ManagedDisk{
					StorageAccountType: diskType,
				},
				OsType: &osType,
			},
			IsSystemNodePool:       m["is_system_node_pool"].(bool),
			ExcludeClusterIdentity: &excludeClusterIdentity,
			UserAssignedIdentities: userAssignedIdentities,
		},
		ManagedPoolConfig: &models.V1AzureManagedMachinePoolConfig{
			IsSystemNodePool: m["is_system_node_pool"].(bool),
		},
		PoolConfig: &models.V1MachinePoolConfigEntity{
			AdditionalLabels:        toAdditionalNodePoolLabels(m),
			AdditionalAnnotations:   toAdditionalNodePoolAnnotations(m),
			Taints:                  toClusterTaints(m),
			IsControlPlane:          controlPlane,
			Labels:                  labels,
			Name:                    types.Ptr(m["name"].(string)),
			Size:                    types.Ptr(SafeInt32(m["count"].(int))),
			UpdateStrategy:          toUpdateStrategy(m),
			UseControlPlaneAsWorker: controlPlaneAsWorker,
		},
	}

	// Handle override_kubeadm_configuration (worker pools only)
	if !controlPlane {
		if overrideKubeadm, ok := m["override_kubeadm_configuration"].(string); ok && overrideKubeadm != "" {
			mp.PoolConfig.OverrideKubeadmConfiguration = overrideKubeadm
		}
	}
	if overrideClusterAPIConfig, ok := m["override_cluster_api_config"].(string); ok && overrideClusterAPIConfig != "" {
		mp.PoolConfig.OverrideClusterAPIConfig = overrideClusterAPIConfig
	}
	expandOverrideHealthCheckConfiguration(m, mp.PoolConfig)

	if !controlPlane {
		nodeRepaveInterval := 0
		if m["node_repave_interval"] != nil {
			nodeRepaveInterval = m["node_repave_interval"].(int)
		}
		mp.PoolConfig.NodeRepaveInterval = SafeInt32(nodeRepaveInterval)
	} else {
		err := ValidationNodeRepaveIntervalForControlPlane(m["node_repave_interval"].(int))
		if err != nil {
			return mp, err
		}
	}

	if !controlPlane {
		skipK8sUpgrade := "disabled"
		if v, ok := m["skip_k8s_upgrade"].(string); ok && v != "" {
			skipK8sUpgrade = v
		}
		mp.PoolConfig.SkipK8sUpgrade = &skipK8sUpgrade
	}

	return mp, nil
}

func toCloudConfigAzure(cloudConfig map[string]interface{}) *models.V1AzureCloudClusterConfigEntity {
	return &models.V1AzureCloudClusterConfigEntity{
		ClusterConfig: azureClusterConfigFromMap(cloudConfig),
	}
}

func azureClusterConfigFromMap(cloudConfig map[string]interface{}) *models.V1AzureClusterConfig {
	cluster := &models.V1SpectroAzureClusterEntity{
		Spec: &models.V1SpectroAzureClusterEntitySpec{
			CloudConfig: &models.V1AzureClusterConfig{
				Location:           types.Ptr(cloudConfig["region"].(string)),
				SSHKey:             types.Ptr(cloudConfig["ssh_key"].(string)),
				SubscriptionID:     types.Ptr(cloudConfig["subscription_id"].(string)),
				ResourceGroup:      cloudConfig["resource_group"].(string),
				StorageAccountName: cloudConfig["storage_account_name"].(string),
				ContainerName:      cloudConfig["container_name"].(string),
			},
		},
	}
	toStaticPlacement(cluster, cloudConfig)
	if override, ok := cloudConfig["override_cluster_api_config"].(string); ok {
		cluster.Spec.CloudConfig.OverrideClusterAPIConfig = override
	}
	cluster.Spec.CloudConfig.ManagedIdentity = toAzureManagedIdentity(cloudConfig)
	return cluster.Spec.CloudConfig
}

// toAzureManagedIdentity builds cloud_config.managed_identity's clusterIdentity
// (PLT-2489). IaaS clusters only use clusterIdentity; aksServiceIdentity and
// kubeletIdentity are AKS-only (see resource_cluster_aks.go).
func toAzureManagedIdentity(cloudConfig map[string]interface{}) *models.V1AzureManagedIdentity {
	raw, ok := cloudConfig["managed_identity"].([]interface{})
	if !ok || len(raw) == 0 {
		return nil
	}
	managedIdentity := raw[0].(map[string]interface{})
	resourceID, ok := managedIdentity["cluster_identity_resource_id"].(string)
	if !ok || resourceID == "" {
		return nil
	}
	return &models.V1AzureManagedIdentity{
		ClusterIdentity: &models.V1AzureIdentityRef{ResourceID: &resourceID},
	}
}

func validateCPPoolCount(machinePool []*models.V1AzureMachinePoolConfigEntity) diag.Diagnostics {
	for _, machineConfig := range machinePool {
		if machineConfig.PoolConfig.IsControlPlane {
			if *machineConfig.PoolConfig.Size%2 == 0 {
				return diag.FromErr(fmt.Errorf("the control-plane node pool size should be in an odd number, but it set to an even number '%d' in node name '%s'", *machineConfig.PoolConfig.Size, *machineConfig.PoolConfig.Name))
			}
		}
	}
	return nil
}
