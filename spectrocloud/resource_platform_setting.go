package spectrocloud

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/terraform-provider-spectrocloud/spectrocloud/constants"
)

func resourcePlatformSetting() *schema.Resource {
	return &schema.Resource{
		CreateContext: resourcePlatformSettingCreate,
		ReadContext:   resourcePlatformSettingRead,
		UpdateContext: resourcePlatformSettingUpdate,
		DeleteContext: resourcePlatformSettingDelete,
		Importer: &schema.ResourceImporter{
			StateContext: resourcePlatformSettingImport,
		},
		Description: "Resource for managing tenant and project platform settings in Spectro Cloud.",
		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(10 * time.Minute),
			Update: schema.DefaultTimeout(10 * time.Minute),
			Delete: schema.DefaultTimeout(10 * time.Minute),
		},
		SchemaVersion: 2,
		Schema: map[string]*schema.Schema{
			"context": {
				Type:         schema.TypeString,
				Optional:     true,
				Default:      "tenant",
				ForceNew:     true,
				ValidateFunc: validation.StringInSlice([]string{"project", "tenant"}, false),
				Description: "Defines the scope of the platform setting. Valid values are `project` or `tenant`. " +
					"By default, it is set to `tenant`. " + PROJECT_NAME_NUANCE,
			},
			"session_timeout": {
				Type:        schema.TypeInt,
				Optional:    true,
				Computed:    true,
				Description: "Specifies the duration in minutes of inactivity before a user is automatically logged out. The default is 240 minutes in Palette. If omitted, the current Palette value is kept. Allowed only for `tenant` context.",
			},
			"pause_agent_upgrades": {
				Type:         schema.TypeString,
				Optional:     true,
				Default:      "unlock",
				ValidateFunc: validation.StringInSlice([]string{"lock", "unlock"}, false),
				Description: "Controls automatic upgrades for Palette components and agents in clusters deployed under a tenant or project. " +
					"Setting it to `lock` disables automatic upgrades, while `unlock` (default) allows automatic upgrades.",
			},
			"pause_agent_upgrades_reapply_trigger": {
				Type:         schema.TypeString,
				Optional:     true,
				ValidateFunc: validation.IsRFC3339Time,
				Description: "Timestamp that re-applies `pause_agent_upgrades = \"lock\"` to every cluster in the tenant when its value changes, " +
					"including clusters and projects that opted out of the pause. The pause is re-applied immediately; the timestamp does NOT schedule it. " +
					"Set it to the current time each time you want to re-apply the pause. Changing it requires `pause_agent_upgrades = \"lock\"`. " +
					"Format: RFC3339 (e.g., '2026-12-01T10:30:00Z'). Allowed only for `tenant` context.",
			},
			"enable_auto_remediation": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     true,
				Description: "Enables automatic remediation. Allowed only for `project` context.",
			},
			"cluster_auto_remediation": {
				Type:     schema.TypeBool,
				Optional: true,
				Default:  true,
				Description: "Enables automatic remediation for unhealthy nodes in Palette-provisioned clusters by replacing them with new nodes. " +
					"Disabling this feature prevents auto-remediation. Not applicable to `EKS`, `AKS`, or `TKE` clusters.",
			},
			"automatic_cluster_role_binding": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Enables automatic cluster role binding for clusters deployed under a tenant or project. Setting it to `false` disables automatic cluster role binding.",
			},
			"non_fips_addon_pack": {
				Type:        schema.TypeBool,
				Optional:    true,
				Description: "Allows users in this tenant to use non-FIPS-compliant addon packs when creating cluster profiles. The `non_fips_addon_pack` setting is supported only in Palette Vertex environments. Allowed only for `tenant` context.",
			},
			"non_fips_features": {
				Type:        schema.TypeBool,
				Optional:    true,
				Description: "Allows users in this tenant to access non-FIPS-compliant features such as backup, restore, and scans. The `non_fips_features` setting is supported only in Palette Vertex environments. Allowed only for `tenant` context.",
			},
			"non_fips_cluster_import": {
				Type:        schema.TypeBool,
				Optional:    true,
				Description: "Allows users in this tenant to import clusters that may not be FIPS-compliant. The `non_fips_cluster_import` setting is supported only in Palette Vertex environments. Allowed only for `tenant` context.",
			},
			"login_banner": {
				Type:        schema.TypeList,
				MaxItems:    1,
				Optional:    true,
				Description: "Configure a login banner that users must acknowledge before signing in. Allowed only for `tenant` context",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"title": {
							Type:        schema.TypeString,
							Required:    true,
							Description: "Specify the title of the login banner.",
						},
						"message": {
							Type:        schema.TypeString,
							Required:    true,
							Description: "Specify the message displayed in the login banner.",
						},
					},
				},
			},
		},
		CustomizeDiff: validateContextDependencies,
	}
}

func validateContextDependencies(ctx context.Context, d *schema.ResourceDiff, meta interface{}) error {
	contextVal := d.Get("context").(string)

	if contextVal == "project" {
		disallowedFields := []string{"session_timeout", "login_banner", "non_fips_addon_pack", "non_fips_features", "non_fips_cluster_import", "pause_agent_upgrades_reapply_trigger"}

		for _, field := range disallowedFields {
			if field == "session_timeout" {
				// session_timeout is Computed, so a value read in tenant context can remain in the plan;
				// only reject it when the configuration sets it.
				if sessionTimeoutConfigured(d) {
					return fmt.Errorf("attribute %q is not allowed when context is set to 'project'", field)
				}
				continue
			}
			if _, exists := d.GetOk(field); exists {
				return fmt.Errorf("attribute %q is not allowed when context is set to 'project'", field)
			}
		}
	}
	// A changed trigger re-applies the pause, which only makes sense while it is "lock". An unchanged
	// trigger left in the configuration is ignored, so switching to "unlock" doesn't require removing it.
	if d.HasChange("pause_agent_upgrades_reapply_trigger") && d.Get("pause_agent_upgrades_reapply_trigger").(string) != "" &&
		d.Get("pause_agent_upgrades").(string) != "lock" {
		return errors.New(`pause_agent_upgrades_reapply_trigger can only be changed when pause_agent_upgrades is "lock"`)
	}
	return nil
}

// sessionTimeoutConfigured reports whether session_timeout is set in the configuration.
// It falls back to the planned value when the raw configuration is not available.
func sessionTimeoutConfigured(d *schema.ResourceDiff) bool {
	raw := d.GetRawConfig()
	if raw.IsNull() || !raw.IsKnown() || !raw.Type().IsObjectType() || !raw.Type().HasAttribute("session_timeout") {
		_, ok := d.GetOk("session_timeout")
		return ok
	}
	return !raw.GetAttr("session_timeout").IsNull()
}

func updatePlatformSettings(d *schema.ResourceData, m interface{}) diag.Diagnostics {
	platformSettingContext := d.Get("context").(string)
	c := getV1ClientWithResourceContext(m, platformSettingContext)
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		return diag.FromErr(err)
	}
	var diags diag.Diagnostics

	remediationSettings := &models.V1NodesAutoRemediationSettings{
		DisableNodesAutoRemediation: d.Get("cluster_auto_remediation").(bool),
		IsEnabled:                   d.Get("enable_auto_remediation").(bool), // when ever we are setting `cluster_auto_remediation` we need enable it hence set same attribute
	}
	if platformSettingContext == tenantString {
		// session timeout
		if sessionTime, ok := d.GetOk("session_timeout"); ok {
			sessionTimeInt := sessionTime.(int)
			if sessionTimeInt > constants.Int32MaxValue {
				return diag.FromErr(fmt.Errorf("session_timeout value %d is out of range for int32", sessionTimeInt))
			}
			err = c.UpdateSessionTimeout(tenantUID,
				&models.V1AuthTokenSettings{ExpiryTimeMinutes: SafeInt32(sessionTimeInt)})
			if err != nil {
				return diag.FromErr(err)
			}
		}

		if automaticClusterRoleBinding, ok := d.GetOk("automatic_cluster_role_binding"); ok {
			var bindingMode string
			if automaticClusterRoleBinding.(bool) {
				bindingMode = "enabled"
			} else {
				bindingMode = "disabled"
			}
			err = c.UpdateAutomaticClusterRoleBinding(tenantUID,
				&models.V1TenantClusterRbacSettings{AutomaticClusterRoleBinding: &bindingMode})
			if err != nil {
				return diag.FromErr(err)
			}
		}

		loginBanner := d.Get("login_banner").([]interface{})
		// login banner
		if len(loginBanner) == 1 {
			bannerData := loginBanner[0].(map[string]interface{})
			bannerSetting := &models.V1LoginBannerSettings{
				Message:   bannerData["message"].(string),
				IsEnabled: true,
				Title:     bannerData["title"].(string),
			}
			err = c.UpdateLoginBanner(tenantUID, bannerSetting)
			if err != nil {
				return diag.FromErr(err)
			}
		} else {
			bannerSetting := &models.V1LoginBannerSettings{
				Message:   "",
				IsEnabled: false,
				Title:     "",
			}
			err = c.UpdateLoginBanner(tenantUID, bannerSetting)
			if err != nil {
				return diag.FromErr(err)
			}
		}
		// cluster node remediation for tenant
		err = c.UpdateClusterAutoRemediationForTenant(tenantUID, remediationSettings)
		if err != nil {
			return diag.FromErr(err)
		}

		// non fip related setting
		fipsAddonPack := "nonFipsDisabled"
		fipsFeatures := "nonFipsDisabled"
		fipsClusterImport := "nonFipsDisabled"

		fp, fpOk := d.GetOk("non_fips_addon_pack")
		ff, ffOk := d.GetOk("non_fips_features")
		fi, fiOk := d.GetOk("non_fips_cluster_import")

		if fpOk {
			fipsAddonPack = convertFIPSBool(fp.(bool))
		}
		if ffOk {
			fipsFeatures = convertFIPSBool(ff.(bool))
		}
		if fiOk {
			fipsClusterImport = convertFIPSBool(fi.(bool))
		}

		if fiOk || ffOk || fpOk {
			err = c.UpdateFIPSPreference(tenantUID, &models.V1FipsSettings{
				FipsClusterFeatureConfig: &models.V1NonFipsConfig{Mode: &fipsFeatures},
				FipsClusterImportConfig:  &models.V1NonFipsConfig{Mode: &fipsClusterImport},
				FipsPackConfig:           &models.V1NonFipsConfig{Mode: &fipsAddonPack},
			})
			if err != nil {
				return diag.FromErr(err)
			}
		}
		d.SetId(fmt.Sprintf("platformsetting-%s", tenantUID))
	} else {
		// cluster node remediation for project
		err = c.UpdateClusterAutoRemediationForProject(getProviderProjectUID(m), remediationSettings)
		if err != nil {
			return diag.FromErr(err)
		}
		d.SetId(fmt.Sprintf("platformsetting-%s", getProviderProjectUID(m)))
	}
	// pause agent upgrade setting according to context
	err = c.UpdatePlatformClusterUpgradeSetting(&models.V1ClusterUpgradeSettingsEntity{
		SpectroComponents: d.Get("pause_agent_upgrades").(string)})
	if err != nil {
		return diag.FromErr(err)
	}

	return diags
}

func convertFIPSBool(flag bool) string {
	if flag {
		return "nonFipsEnabled"
	}
	return "nonFipsDisabled"
}

func convertFIPSString(flag string) bool {
	return flag == "nonFipsEnabled"
}

func resourcePlatformSettingCreate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	diags := updatePlatformSettings(d, m)
	return diags
}

func resourcePlatformSettingRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	platformSettingContext := d.Get("context").(string)
	c := getV1ClientWithResourceContext(m, platformSettingContext)
	var diags diag.Diagnostics
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		return handleReadError(d, err, diags)
	}
	// handling case for cross-plane for singleton resource
	if d.Id() == "" {
		d.SetId("")
		return diags
	}

	if platformSettingContext == tenantString {
		// read session timeout
		var respSessionTimeout *models.V1AuthTokenSettings
		respSessionTimeout, err = c.GetSessionTimeout(tenantUID)
		if err != nil {
			return handleReadError(d, err, diags)
		}
		if err = d.Set("session_timeout", respSessionTimeout.ExpiryTimeMinutes); err != nil {
			return diag.FromErr(err)
		}

		// read automatic cluster role binding
		var respAutomaticClusterRoleBinding *models.V1TenantClusterRbacSettings
		respAutomaticClusterRoleBinding, err = c.GetAutomaticClusterRoleBinding(tenantUID)
		if err != nil {
			return handleReadError(d, err, diags)
		}
		if err = d.Set("automatic_cluster_role_binding", respAutomaticClusterRoleBinding.AutomaticClusterRoleBinding != nil && *respAutomaticClusterRoleBinding.AutomaticClusterRoleBinding == "enabled"); err != nil {
			return diag.FromErr(err)
		}

		// read login banner
		var respLoginBanner *models.V1LoginBannerSettings
		respLoginBanner, err = c.GetLoginBanner(tenantUID)
		if err != nil {
			return handleReadError(d, err, diags)
		}
		if respLoginBanner.Title != "" && respLoginBanner.Message != "" {
			bannerDetails := make([]interface{}, 0)
			bd := map[string]string{
				"title":   respLoginBanner.Title,
				"message": respLoginBanner.Message,
			}
			bannerDetails = append(bannerDetails, bd)
			if err = d.Set("login_banner", bannerDetails); err != nil {
				return diag.FromErr(err)
			}
		}
		// get cluster_auto_remediation tenant
		var respRemediation *models.V1TenantClusterSettings
		respRemediation, err = c.GetClusterAutoRemediationForTenant(tenantUID)
		if err != nil {
			return handleReadError(d, err, diags)
		}
		if err = d.Set("cluster_auto_remediation", respRemediation.NodesAutoRemediationSetting.DisableNodesAutoRemediation); err != nil {
			return diag.FromErr(err)
		}
		// get fips settings
		var fipsPreference *models.V1FipsSettings

		_, fpOk := d.GetOk("non_fips_addon_pack")
		_, ffOk := d.GetOk("non_fips_features")
		_, fiOk := d.GetOk("non_fips_cluster_import")

		if fiOk || ffOk || fpOk {
			fipsPreference, err = c.GetFIPSPreference(tenantUID)
			if err != nil {
				return handleReadError(d, err, diags)
			}
			if _, ok := d.GetOk("non_fips_addon_pack"); ok {
				err := d.Set("non_fips_addon_pack", convertFIPSString(*fipsPreference.FipsPackConfig.Mode))
				if err != nil {
					return diag.FromErr(err)
				}
			}
			if _, ok := d.GetOk("non_fips_features"); ok {
				err := d.Set("non_fips_features", convertFIPSString(*fipsPreference.FipsClusterFeatureConfig.Mode))
				if err != nil {
					return nil
				}
			}
			if _, ok := d.GetOk("non_fips_cluster_import"); ok {
				err := d.Set("non_fips_cluster_import", convertFIPSString(*fipsPreference.FipsClusterImportConfig.Mode))
				if err != nil {
					return nil
				}
			}
		}
		// enable auto remediation is project context only attribute to make schema compatible with tenant context we need to set it to true always
		err := d.Set("enable_auto_remediation", true)
		if err != nil {
			return nil
		}
	} else {
		// get cluster_auto_remediation project
		var respProjectRemediation *models.V1ProjectClusterSettings
		respProjectRemediation, err = c.GetClusterAutoRemediationForProject(getProviderProjectUID(m))
		if err != nil {
			return handleReadError(d, err, diags)
		}
		if err = d.Set("cluster_auto_remediation", respProjectRemediation.NodesAutoRemediationSetting.DisableNodesAutoRemediation); err != nil {
			return diag.FromErr(err)
		}
		if err = d.Set("enable_auto_remediation", respProjectRemediation.NodesAutoRemediationSetting.IsEnabled); err != nil {
			return diag.FromErr(err)
		}
	}
	// pause agent upgrade setting according to context
	var upgradeSetting *models.V1ClusterUpgradeSettingsEntity
	upgradeSetting, err = c.GetPlatformClustersUpgradeSetting()
	if err != nil {
		return handleReadError(d, err, diags)
	}
	if err = d.Set("pause_agent_upgrades", upgradeSetting.SpectroComponents); err != nil {
		return diag.FromErr(err)
	}
	return diags
}

func resourcePlatformSettingUpdate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	platformSettingContext := d.Get("context").(string)
	c := getV1ClientWithResourceContext(m, platformSettingContext)
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		return diag.FromErr(err)
	}
	var diags diag.Diagnostics

	remediationSettings := &models.V1NodesAutoRemediationSettings{
		DisableNodesAutoRemediation: d.Get("cluster_auto_remediation").(bool),
		IsEnabled:                   d.Get("enable_auto_remediation").(bool), // when ever we are setting `cluster_auto_remediation` we need enable it hence set same attribute
	}
	if platformSettingContext == tenantString {
		// session timeout
		if d.HasChange("session_timeout") {
			if sessionTime, ok := d.GetOk("session_timeout"); ok {
				sessionTimeInt := sessionTime.(int)
				if sessionTimeInt > constants.Int32MaxValue {
					return diag.FromErr(fmt.Errorf("session_timeout value %d is out of range for int32", sessionTimeInt))
				}
				err = c.UpdateSessionTimeout(tenantUID,
					&models.V1AuthTokenSettings{ExpiryTimeMinutes: SafeInt32(sessionTimeInt)})
				if err != nil {
					return diag.FromErr(err)
				}
			}
		}

		if ok := d.HasChange("automatic_cluster_role_binding"); ok {
			automaticClusterRoleBinding := d.Get("automatic_cluster_role_binding")
			var bindingMode string
			if automaticClusterRoleBinding.(bool) {
				bindingMode = "enabled"
			} else {
				bindingMode = "disabled"
			}
			err = c.UpdateAutomaticClusterRoleBinding(tenantUID,
				&models.V1TenantClusterRbacSettings{AutomaticClusterRoleBinding: &bindingMode})
			if err != nil {
				return diag.FromErr(err)
			}
		}

		if d.HasChange("login_banner") {
			loginBanner := d.Get("login_banner").([]interface{})
			// login banner
			if len(loginBanner) == 1 {
				bannerData := loginBanner[0].(map[string]interface{})
				bannerSetting := &models.V1LoginBannerSettings{
					Message:   bannerData["message"].(string),
					IsEnabled: true,
					Title:     bannerData["title"].(string),
				}
				err = c.UpdateLoginBanner(tenantUID, bannerSetting)
				if err != nil {
					return diag.FromErr(err)
				}
			} else {
				bannerSetting := &models.V1LoginBannerSettings{
					Message:   "",
					IsEnabled: false,
					Title:     "",
				}
				err = c.UpdateLoginBanner(tenantUID, bannerSetting)
				if err != nil {
					return diag.FromErr(err)
				}
			}
		}
		if d.HasChanges("cluster_auto_remediation", "enable_auto_remediation") {
			// cluster node remediation for tenant
			err = c.UpdateClusterAutoRemediationForTenant(tenantUID, remediationSettings)
			if err != nil {
				return diag.FromErr(err)
			}
		}

		// non fip related setting
		fipsAddonPack := "nonFipsDisabled"
		fipsFeatures := "nonFipsDisabled"
		fipsClusterImport := "nonFipsDisabled"
		if d.HasChanges("non_fips_addon_pack", "non_fips_features", "non_fips_cluster_import") {
			if v, ok := d.GetOk("non_fips_addon_pack"); ok {
				fipsAddonPack = convertFIPSBool(v.(bool))
			}
			if v, ok := d.GetOk("non_fips_features"); ok {
				fipsFeatures = convertFIPSBool(v.(bool))
			}
			if v, ok := d.GetOk("non_fips_cluster_import"); ok {
				fipsClusterImport = convertFIPSBool(v.(bool))
			}
			err = c.UpdateFIPSPreference(tenantUID, &models.V1FipsSettings{
				FipsClusterFeatureConfig: &models.V1NonFipsConfig{Mode: &fipsFeatures},
				FipsClusterImportConfig:  &models.V1NonFipsConfig{Mode: &fipsClusterImport},
				FipsPackConfig:           &models.V1NonFipsConfig{Mode: &fipsAddonPack},
			})
			if err != nil {
				return diag.FromErr(err)
			}
		}
	} else {
		// cluster node remediation for project
		if d.HasChanges("cluster_auto_remediation", "enable_auto_remediation") {
			err = c.UpdateClusterAutoRemediationForProject(getProviderProjectUID(m), remediationSettings)
			if err != nil {
				return diag.FromErr(err)
			}
		}
	}
	// pause agent upgrade setting according to context. A changed pause_agent_upgrades_reapply_trigger sends
	// "lock" again even when pause_agent_upgrades itself is unchanged: Palette applies the most recently written
	// of the cluster, project and tenant settings, so a new tenant write overrides cluster and project opt-outs.
	pauseAgentUpgrades := d.Get("pause_agent_upgrades").(string)
	reapplyPause := platformSettingContext == tenantString && pauseAgentUpgrades == "lock" &&
		d.HasChange("pause_agent_upgrades_reapply_trigger") && d.Get("pause_agent_upgrades_reapply_trigger").(string) != ""
	if d.HasChange("pause_agent_upgrades") || reapplyPause {
		err = c.UpdatePlatformClusterUpgradeSetting(&models.V1ClusterUpgradeSettingsEntity{
			SpectroComponents: pauseAgentUpgrades})
		if err != nil {
			// Keep the prior state so a rejected request doesn't record the new trigger as applied.
			return updateFailedKeepPriorState(d, err)
		}
	}

	return diags
}

func updatePlatformSettingsDefault(d *schema.ResourceData, m interface{}) diag.Diagnostics {
	platformSettingContext := d.Get("context").(string)
	c := getV1ClientWithResourceContext(m, platformSettingContext)
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		return diag.FromErr(err)
	}
	var diags diag.Diagnostics
	remediationSettings := &models.V1NodesAutoRemediationSettings{
		DisableNodesAutoRemediation: true,
		IsEnabled:                   true,
	}
	if platformSettingContext == tenantString {
		// session timeout
		err = c.UpdateSessionTimeout(tenantUID,
			&models.V1AuthTokenSettings{ExpiryTimeMinutes: SafeInt32(240)})
		if err != nil {
			return diag.FromErr(err)
		}

		bindingMode := "disabled"
		err = c.UpdateAutomaticClusterRoleBinding(tenantUID,
			&models.V1TenantClusterRbacSettings{AutomaticClusterRoleBinding: &bindingMode})
		if err != nil {
			return diag.FromErr(err)
		}

		bannerSetting := &models.V1LoginBannerSettings{
			Message:   "",
			IsEnabled: false,
			Title:     "",
		}
		err = c.UpdateLoginBanner(tenantUID, bannerSetting)
		if err != nil {
			return diag.FromErr(err)
		}
		// cluster node remediation for tenant
		err = c.UpdateClusterAutoRemediationForTenant(tenantUID, remediationSettings)
		if err != nil {
			return diag.FromErr(err)
		}
		// fips setting to default
		_, fpOk := d.GetOk("non_fips_addon_pack")
		_, ffOk := d.GetOk("non_fips_features")
		_, fiOk := d.GetOk("non_fips_cluster_import")

		fipsAddonPack := "nonFipsDisabled"
		fipsFeatures := "nonFipsDisabled"
		fipsClusterImport := "nonFipsDisabled"
		if fiOk || ffOk || fpOk {
			err = c.UpdateFIPSPreference(tenantUID, &models.V1FipsSettings{
				FipsClusterFeatureConfig: &models.V1NonFipsConfig{Mode: &fipsFeatures},
				FipsClusterImportConfig:  &models.V1NonFipsConfig{Mode: &fipsClusterImport},
				FipsPackConfig:           &models.V1NonFipsConfig{Mode: &fipsAddonPack},
			})
			if err != nil {
				return diag.FromErr(err)
			}
		}
	} else {
		// cluster node remediation for project
		err = c.UpdateClusterAutoRemediationForProject(getProviderProjectUID(m), remediationSettings)
		if err != nil {
			return diag.FromErr(err)
		}
	}
	// pause agent upgrade setting according to context
	err = c.UpdatePlatformClusterUpgradeSetting(&models.V1ClusterUpgradeSettingsEntity{
		SpectroComponents: "unlock"})
	if err != nil {
		return diag.FromErr(err)
	}

	return diags
}

func resourcePlatformSettingDelete(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	return updatePlatformSettingsDefault(d, m)
}

func resourcePlatformSettingImport(ctx context.Context, d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	platformContext, uid, err := ParseResourceID(d)
	if err != nil {
		return nil, err
	}
	err = ValidateContext(platformContext)
	if err != nil {
		return nil, err
	}

	c := getV1ClientWithResourceContext(m, platformContext)

	// Resolve name → UID for both tenant and project contexts
	resolvedID, err := resolveUidorNameToContextID(m, c, strings.TrimPrefix(uid, "platformsetting-"), platformContext)
	if err != nil {
		return nil, err
	}

	// Re-acquire the client after name resolution (resolveUidorNameToContextID may mutate the shared client scope)
	c = getV1ClientWithResourceContext(m, platformContext)

	if platformContext == tenantString {
		actualTenantId, err := c.GetTenantUID()
		if err != nil {
			return nil, err
		}
		if resolvedID != actualTenantId {
			return nil, fmt.Errorf("invalid import: tenant %q does not match your authorized tenant UID %q", uid, actualTenantId)
		}
		if err = d.Set("context", tenantString); err != nil {
			return nil, err
		}
		d.SetId(fmt.Sprintf("platformsetting-%s", actualTenantId))
	} else {
		if resolvedID != getProviderProjectUID(m) {
			return nil, fmt.Errorf("invalid import: given project %q and provider project UID %q are different — project must match the provider configuration", uid, getProviderProjectUID(m))
		}
		if err = d.Set("context", "project"); err != nil {
			return nil, err
		}
		d.SetId(fmt.Sprintf("platformsetting-%s", getProviderProjectUID(m)))
	}

	diags := resourcePlatformSettingRead(ctx, d, m)
	if diags.HasError() {
		return nil, fmt.Errorf("could not read platform settings for import: %v", diags)
	}
	return []*schema.ResourceData{d}, nil
}
