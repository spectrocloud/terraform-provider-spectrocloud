package spectrocloud

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
	"github.com/spectrocloud/terraform-provider-spectrocloud/spectrocloud/constants"
)

var (
	_ resource.Resource                = &platformSettingResource{}
	_ resource.ResourceWithConfigure   = &platformSettingResource{}
	_ resource.ResourceWithImportState = &platformSettingResource{}
	_ resource.ResourceWithModifyPlan  = &platformSettingResource{}
)

const (
	platformSettingOperationTimeout = 10 * time.Minute
	platformSettingIDPrefix         = "platformsetting-"

	defaultSessionTimeoutMins  = 240
	fipsEnabledMode            = "nonFipsEnabled"
	fipsDisabledMode           = "nonFipsDisabled"
	pauseAgentUpgradesLocked   = "lock"
	pauseAgentUpgradesUnlocked = "unlock"
)

// NewPlatformSettingResource returns the spectrocloud_platform_setting resource.
func NewPlatformSettingResource() resource.Resource {
	return &platformSettingResource{}
}

type platformSettingResource struct {
	frameworkResource
}

type platformSettingModel struct {
	ID                               types.String   `tfsdk:"id"`
	Context                          types.String   `tfsdk:"context"`
	SessionTimeout                   types.Int64    `tfsdk:"session_timeout"`
	PauseAgentUpgrades               types.String   `tfsdk:"pause_agent_upgrades"`
	PauseAgentUpgradesReapplyTrigger types.String   `tfsdk:"pause_agent_upgrades_reapply_trigger"`
	EnableAutoRemediation            types.Bool     `tfsdk:"enable_auto_remediation"`
	ClusterAutoRemediation           types.Bool     `tfsdk:"cluster_auto_remediation"`
	AutomaticClusterRoleBinding      types.Bool     `tfsdk:"automatic_cluster_role_binding"`
	NonFipsAddonPack                 types.Bool     `tfsdk:"non_fips_addon_pack"`
	NonFipsFeatures                  types.Bool     `tfsdk:"non_fips_features"`
	NonFipsClusterImport             types.Bool     `tfsdk:"non_fips_cluster_import"`
	LoginBanner                      types.List     `tfsdk:"login_banner"`
	Timeouts                         timeouts.Value `tfsdk:"timeouts"`
}

type loginBannerModel struct {
	Title   types.String `tfsdk:"title"`
	Message types.String `tfsdk:"message"`
}

var loginBannerAttrTypes = map[string]attr.Type{
	"title":   types.StringType,
	"message": types.StringType,
}

func (r *platformSettingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_platform_setting"
}

// rfc3339Validator checks that a string is an RFC3339 timestamp.
type rfc3339Validator struct{}

func (rfc3339Validator) Description(context.Context) string { return "value must be an RFC3339 time" }
func (v rfc3339Validator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (rfc3339Validator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid attribute value",
			fmt.Sprintf("expected %s to be a valid RFC3339 date, got %q: %s", req.Path, req.ConfigValue.ValueString(), err))
	}
}

func (r *platformSettingResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "Resource for managing tenant and project platform settings in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"context": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString(tenantString),
				Validators: []validator.String{stringvalidator.OneOf(projectString, tenantString)},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Description: "Defines the scope of the platform setting. Valid values are `project` or `tenant`. " +
					"By default, it is set to `tenant`. " + PROJECT_NAME_NUANCE,
			},
			"session_timeout": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
				Description:   "Specifies the duration in minutes of inactivity before a user is automatically logged out. The default is 240 minutes in Palette. If omitted, the current Palette value is kept. Allowed only for `tenant` context.",
			},
			"pause_agent_upgrades": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString(pauseAgentUpgradesUnlocked),
				Validators: []validator.String{stringvalidator.OneOf(pauseAgentUpgradesLocked, pauseAgentUpgradesUnlocked)},
				Description: "Controls automatic upgrades for Palette components and agents in clusters deployed under a tenant or project. " +
					"Setting it to `lock` disables automatic upgrades, while `unlock` (default) allows automatic upgrades.",
			},
			"pause_agent_upgrades_reapply_trigger": schema.StringAttribute{
				Optional:   true,
				Validators: []validator.String{rfc3339Validator{}},
				Description: "Timestamp that re-applies `pause_agent_upgrades = \"lock\"` to every cluster in the tenant when its value changes, " +
					"including clusters and projects that opted out of the pause. The pause is re-applied immediately; the timestamp does NOT schedule it. " +
					"Set it to the current time each time you want to re-apply the pause. Changing it requires `pause_agent_upgrades = \"lock\"`. " +
					"Format: RFC3339 (e.g., '2026-12-01T10:30:00Z'). Allowed only for `tenant` context.",
			},
			"enable_auto_remediation": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
				Description: "Enables automatic remediation. Allowed only for `project` context.",
			},
			"cluster_auto_remediation": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
				Description: "Enables automatic remediation for unhealthy nodes in Palette-provisioned clusters by replacing them with new nodes. " +
					"Disabling this feature prevents auto-remediation. Not applicable to `EKS`, `AKS`, or `TKE` clusters.",
			},
			"automatic_cluster_role_binding": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Enables automatic cluster role binding for clusters deployed under a tenant or project. Setting it to `false` disables automatic cluster role binding.",
			},
			"non_fips_addon_pack": schema.BoolAttribute{
				Optional:    true,
				Description: "Allows users in this tenant to use non-FIPS-compliant addon packs when creating cluster profiles. The `non_fips_addon_pack` setting is supported only in Palette Vertex environments. Allowed only for `tenant` context.",
			},
			"non_fips_features": schema.BoolAttribute{
				Optional:    true,
				Description: "Allows users in this tenant to access non-FIPS-compliant features such as backup, restore, and scans. The `non_fips_features` setting is supported only in Palette Vertex environments. Allowed only for `tenant` context.",
			},
			"non_fips_cluster_import": schema.BoolAttribute{
				Optional:    true,
				Description: "Allows users in this tenant to import clusters that may not be FIPS-compliant. The `non_fips_cluster_import` setting is supported only in Palette Vertex environments. Allowed only for `tenant` context.",
			},
		},
		Blocks: map[string]schema.Block{
			"login_banner": schema.ListNestedBlock{
				Description: "Configure a login banner that users must acknowledge before signing in. Allowed only for `tenant` context",
				Validators:  atMostOne(),
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"title": schema.StringAttribute{
							Required:    true,
							Description: "Specify the title of the login banner.",
						},
						"message": schema.StringAttribute{
							Required:    true,
							Description: "Specify the message displayed in the login banner.",
						},
					},
				},
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *platformSettingResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func fipsMode(enabled bool) string {
	if enabled {
		return fipsEnabledMode
	}
	return fipsDisabledMode
}

func convertFIPSBool(flag bool) string { return fipsMode(flag) }

func convertFIPSString(flag string) bool {
	return flag == fipsEnabledMode
}

func fipsConfigEnabled(cfg *models.V1NonFipsConfig) bool {
	return cfg != nil && cfg.Mode != nil && convertFIPSString(*cfg.Mode)
}

// isTrue is the SDK v2 GetOk of a bool: it is set only when true.
func isTrue(b types.Bool) bool { return !b.IsNull() && !b.IsUnknown() && b.ValueBool() }

func (m platformSettingModel) anyNonFips() bool {
	return isTrue(m.NonFipsAddonPack) || isTrue(m.NonFipsFeatures) || isTrue(m.NonFipsClusterImport)
}

// validatePlatformSetting ports the SDK v2 CustomizeDiff: tenant-only attributes cannot be used in the project context,
// and the reapply trigger can only change while the pause is locked. sessionTimeoutConfigured tells whether
// session_timeout is set in the configuration, as the plan can carry the value Palette reported.
func validatePlatformSetting(plan, state platformSettingModel, sessionTimeoutConfigured, isCreate bool) error {
	if plan.Context.ValueString() == projectString {
		if sessionTimeoutConfigured {
			return fmt.Errorf("attribute %q is not allowed when context is set to 'project'", "session_timeout")
		}
		if !plan.LoginBanner.IsUnknown() && len(plan.LoginBanner.Elements()) > 0 {
			return fmt.Errorf("attribute %q is not allowed when context is set to 'project'", "login_banner")
		}
		for _, f := range []struct {
			name  string
			value types.Bool
		}{
			{"non_fips_addon_pack", plan.NonFipsAddonPack},
			{"non_fips_features", plan.NonFipsFeatures},
			{"non_fips_cluster_import", plan.NonFipsClusterImport},
		} {
			if isTrue(f.value) {
				return fmt.Errorf("attribute %q is not allowed when context is set to 'project'", f.name)
			}
		}
		if !plan.PauseAgentUpgradesReapplyTrigger.IsUnknown() && plan.PauseAgentUpgradesReapplyTrigger.ValueString() != "" {
			return fmt.Errorf("attribute %q is not allowed when context is set to 'project'", "pause_agent_upgrades_reapply_trigger")
		}
	}
	// A changed trigger re-applies the pause, which only makes sense while it is "lock". An unchanged
	// trigger left in the configuration is ignored, so switching to "unlock" doesn't require removing it.
	trigger := plan.PauseAgentUpgradesReapplyTrigger
	if trigger.IsUnknown() || plan.PauseAgentUpgrades.IsUnknown() {
		return nil
	}
	changed := isCreate || trigger.ValueString() != state.PauseAgentUpgradesReapplyTrigger.ValueString()
	if changed && trigger.ValueString() != "" && plan.PauseAgentUpgrades.ValueString() != pauseAgentUpgradesLocked {
		return fmt.Errorf(`pause_agent_upgrades_reapply_trigger can only be changed when pause_agent_upgrades is "lock"`)
	}
	return nil
}

func (r *platformSettingResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var plan, state platformSettingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	}
	var session types.Int64
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("session_timeout"), &session)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := validatePlatformSetting(plan, state, !session.IsNull(), req.State.Raw.IsNull()); err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
	}
}

func (m platformSettingModel) remediationSettings() *models.V1NodesAutoRemediationSettings {
	return &models.V1NodesAutoRemediationSettings{
		DisableNodesAutoRemediation: m.ClusterAutoRemediation.ValueBool(),
		IsEnabled:                   m.EnableAutoRemediation.ValueBool(), // whenever we set `cluster_auto_remediation` we need to enable it, hence the same attribute
	}
}

func (m platformSettingModel) loginBannerEntity(ctx context.Context) (*models.V1LoginBannerSettings, error) {
	banner, ok, diags := firstElement[loginBannerModel](ctx, m.LoginBanner)
	if diags.HasError() {
		return nil, fmt.Errorf("invalid login_banner: %v", diags)
	}
	if !ok {
		return &models.V1LoginBannerSettings{}, nil
	}
	return &models.V1LoginBannerSettings{
		Message:   banner.Message.ValueString(),
		IsEnabled: true,
		Title:     banner.Title.ValueString(),
	}, nil
}

func fipsSettings(m platformSettingModel) *models.V1FipsSettings {
	pack, features, imports := fipsMode(isTrue(m.NonFipsAddonPack)), fipsMode(isTrue(m.NonFipsFeatures)), fipsMode(isTrue(m.NonFipsClusterImport))
	return &models.V1FipsSettings{
		FipsClusterFeatureConfig: &models.V1NonFipsConfig{Mode: &features},
		FipsClusterImportConfig:  &models.V1NonFipsConfig{Mode: &imports},
		FipsPackConfig:           &models.V1NonFipsConfig{Mode: &pack},
	}
}

func sessionTimeoutRequest(minutes int64) (*models.V1AuthTokenSettings, error) {
	if minutes > constants.Int32MaxValue {
		return nil, fmt.Errorf("session_timeout value %d is out of range for int32", minutes)
	}
	return &models.V1AuthTokenSettings{ExpiryTimeMinutes: SafeInt32(int(minutes))}, nil
}

func bindingModeEntity(enabled bool) *models.V1TenantClusterRbacSettings {
	mode := "disabled"
	if enabled {
		mode = "enabled"
	}
	return &models.V1TenantClusterRbacSettings{AutomaticClusterRoleBinding: &mode}
}

func (r *platformSettingResource) settingsClient(m platformSettingModel) (*client.V1Client, string, error) {
	c := r.client(m.Context.ValueString())
	tenantUID, err := c.GetTenantUID()
	return c, tenantUID, err
}

// createSettings writes the settings to Palette the way the SDK v2 Create did, and returns the ID of the
// resource. The pause of the agent upgrades is applied afterwards, by pauseAgentUpgrades.
func (r *platformSettingResource) createSettings(ctx context.Context, plan platformSettingModel) (string, error) {
	c, tenantUID, err := r.settingsClient(plan)
	if err != nil {
		return "", err
	}
	if plan.Context.ValueString() != tenantString {
		projectUID := getProviderProjectUID(r.meta)
		if err := c.UpdateClusterAutoRemediationForProject(projectUID, plan.remediationSettings()); err != nil {
			return "", err
		}
		return platformSettingIDPrefix + projectUID, nil
	}

	if !plan.SessionTimeout.IsNull() && !plan.SessionTimeout.IsUnknown() && plan.SessionTimeout.ValueInt64() != 0 {
		req, err := sessionTimeoutRequest(plan.SessionTimeout.ValueInt64())
		if err != nil {
			return "", err
		}
		if err := c.UpdateSessionTimeout(tenantUID, req); err != nil {
			return "", err
		}
	}
	if isTrue(plan.AutomaticClusterRoleBinding) {
		if err := c.UpdateAutomaticClusterRoleBinding(tenantUID, bindingModeEntity(true)); err != nil {
			return "", err
		}
	}
	banner, err := plan.loginBannerEntity(ctx)
	if err != nil {
		return "", err
	}
	if err := c.UpdateLoginBanner(tenantUID, banner); err != nil {
		return "", err
	}
	if err := c.UpdateClusterAutoRemediationForTenant(tenantUID, plan.remediationSettings()); err != nil {
		return "", err
	}
	if plan.anyNonFips() {
		if err := c.UpdateFIPSPreference(tenantUID, fipsSettings(plan)); err != nil {
			return "", err
		}
	}
	return platformSettingIDPrefix + tenantUID, nil
}

func (r *platformSettingResource) pauseAgentUpgrades(m platformSettingModel) error {
	return r.client(m.Context.ValueString()).UpdatePlatformClusterUpgradeSetting(&models.V1ClusterUpgradeSettingsEntity{
		SpectroComponents: m.PauseAgentUpgrades.ValueString()})
}

func (r *platformSettingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan platformSettingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, platformSettingOperationTimeout)
	resp.Diagnostics.Append(diags...)

	id, err := r.createSettings(ctx, plan)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(id)

	// The session timeout is computed: when it is not configured, report what Palette uses.
	var sessionErr error
	if plan.SessionTimeout.IsUnknown() {
		plan.SessionTimeout = types.Int64Null()
		if plan.Context.ValueString() == tenantString {
			plan.SessionTimeout, sessionErr = r.readSessionTimeout(plan)
		}
	}
	// The resource exists from here on: a failure below leaves it in state, tainted.
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if sessionErr != nil {
		addAPIError(&resp.Diagnostics, sessionErr)
		return
	}
	if err := r.pauseAgentUpgrades(plan); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

func (r *platformSettingResource) readSessionTimeout(m platformSettingModel) (types.Int64, error) {
	c, tenantUID, err := r.settingsClient(m)
	if err != nil {
		return types.Int64Null(), err
	}
	settings, err := c.GetSessionTimeout(tenantUID)
	if err != nil {
		return types.Int64Null(), err
	}
	return types.Int64Value(int64(settings.ExpiryTimeMinutes)), nil
}

func (r *platformSettingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state platformSettingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c, tenantUID, err := r.settingsClient(state)
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	// handling case for cross-plane for singleton resource
	if state.ID.IsNull() || state.ID.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}

	if state.Context.ValueString() == tenantString {
		if err := r.readTenantSettings(ctx, c, tenantUID, &state); err != nil {
			resourceReadFailed(ctx, resp, err)
			return
		}
	} else {
		remediation, err := c.GetClusterAutoRemediationForProject(getProviderProjectUID(r.meta))
		if err != nil {
			resourceReadFailed(ctx, resp, err)
			return
		}
		if setting := remediation.NodesAutoRemediationSetting; setting != nil {
			state.ClusterAutoRemediation = types.BoolValue(setting.DisableNodesAutoRemediation)
			state.EnableAutoRemediation = types.BoolValue(setting.IsEnabled)
		}
		// Not a project setting: keep the attribute default so an imported project plans no change.
		if state.AutomaticClusterRoleBinding.IsNull() || state.AutomaticClusterRoleBinding.IsUnknown() {
			state.AutomaticClusterRoleBinding = types.BoolValue(false)
		}
	}
	// pause agent upgrade setting according to context
	upgrade, err := c.GetPlatformClustersUpgradeSetting()
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	state.PauseAgentUpgrades = types.StringValue(upgrade.SpectroComponents)

	// A list block is never null: after an import there is no login banner, which is an empty list.
	if state.LoginBanner.IsNull() || state.LoginBanner.IsUnknown() {
		state.LoginBanner = types.ListValueMust(types.ObjectType{AttrTypes: loginBannerAttrTypes}, []attr.Value{})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *platformSettingResource) readTenantSettings(ctx context.Context, c *client.V1Client, tenantUID string, state *platformSettingModel) error {
	timeout, err := c.GetSessionTimeout(tenantUID)
	if err != nil {
		return err
	}
	state.SessionTimeout = types.Int64Value(int64(timeout.ExpiryTimeMinutes))

	binding, err := c.GetAutomaticClusterRoleBinding(tenantUID)
	if err != nil {
		return err
	}
	state.AutomaticClusterRoleBinding = types.BoolValue(binding.AutomaticClusterRoleBinding != nil && *binding.AutomaticClusterRoleBinding == "enabled")

	// The login banner is only read when Palette has one.
	banner, err := c.GetLoginBanner(tenantUID)
	if err != nil {
		return err
	}
	if banner.Title != "" && banner.Message != "" {
		list, diags := listOf(ctx, loginBannerAttrTypes, []loginBannerModel{{
			Title:   types.StringValue(banner.Title),
			Message: types.StringValue(banner.Message),
		}})
		if diags.HasError() {
			return fmt.Errorf("could not read the login banner: %v", diags)
		}
		state.LoginBanner = list
	}

	remediation, err := c.GetClusterAutoRemediationForTenant(tenantUID)
	if err != nil {
		return err
	}
	if setting := remediation.NodesAutoRemediationSetting; setting != nil {
		state.ClusterAutoRemediation = types.BoolValue(setting.DisableNodesAutoRemediation)
	}

	// The FIPS settings are only read for the ones that are enabled in state.
	if state.anyNonFips() {
		prefs, err := c.GetFIPSPreference(tenantUID)
		if err != nil {
			return err
		}
		if isTrue(state.NonFipsAddonPack) {
			state.NonFipsAddonPack = types.BoolValue(fipsConfigEnabled(prefs.FipsPackConfig))
		}
		if isTrue(state.NonFipsFeatures) {
			state.NonFipsFeatures = types.BoolValue(fipsConfigEnabled(prefs.FipsClusterFeatureConfig))
		}
		if isTrue(state.NonFipsClusterImport) {
			state.NonFipsClusterImport = types.BoolValue(fipsConfigEnabled(prefs.FipsClusterImportConfig))
		}
	}
	// enable auto remediation is a project context only attribute: to make the schema compatible with
	// the tenant context it is always true.
	state.EnableAutoRemediation = types.BoolValue(true)
	return nil
}

func (r *platformSettingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state platformSettingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, platformSettingOperationTimeout)
	resp.Diagnostics.Append(diags...)

	// A failed update returns without saving, so Terraform keeps the prior state.
	if err := r.updateSettings(ctx, plan, state); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	if plan.SessionTimeout.IsUnknown() {
		plan.SessionTimeout = state.SessionTimeout
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *platformSettingResource) updateSettings(ctx context.Context, plan, state platformSettingModel) error {
	c, tenantUID, err := r.settingsClient(plan)
	if err != nil {
		return err
	}
	remediationChanged := !plan.ClusterAutoRemediation.Equal(state.ClusterAutoRemediation) ||
		!plan.EnableAutoRemediation.Equal(state.EnableAutoRemediation)

	if plan.Context.ValueString() == tenantString {
		if !plan.SessionTimeout.IsUnknown() && !plan.SessionTimeout.Equal(state.SessionTimeout) &&
			!plan.SessionTimeout.IsNull() && plan.SessionTimeout.ValueInt64() != 0 {
			req, err := sessionTimeoutRequest(plan.SessionTimeout.ValueInt64())
			if err != nil {
				return err
			}
			if err := c.UpdateSessionTimeout(tenantUID, req); err != nil {
				return err
			}
		}
		if !plan.AutomaticClusterRoleBinding.Equal(state.AutomaticClusterRoleBinding) {
			if err := c.UpdateAutomaticClusterRoleBinding(tenantUID, bindingModeEntity(plan.AutomaticClusterRoleBinding.ValueBool())); err != nil {
				return err
			}
		}
		if !plan.LoginBanner.Equal(state.LoginBanner) {
			banner, err := plan.loginBannerEntity(ctx)
			if err != nil {
				return err
			}
			if err := c.UpdateLoginBanner(tenantUID, banner); err != nil {
				return err
			}
		}
		if remediationChanged {
			if err := c.UpdateClusterAutoRemediationForTenant(tenantUID, plan.remediationSettings()); err != nil {
				return err
			}
		}
		if !plan.NonFipsAddonPack.Equal(state.NonFipsAddonPack) || !plan.NonFipsFeatures.Equal(state.NonFipsFeatures) ||
			!plan.NonFipsClusterImport.Equal(state.NonFipsClusterImport) {
			if err := c.UpdateFIPSPreference(tenantUID, fipsSettings(plan)); err != nil {
				return err
			}
		}
	} else if remediationChanged {
		if err := c.UpdateClusterAutoRemediationForProject(getProviderProjectUID(r.meta), plan.remediationSettings()); err != nil {
			return err
		}
	}

	// pause agent upgrade setting according to context. A changed pause_agent_upgrades_reapply_trigger sends
	// "lock" again even when pause_agent_upgrades itself is unchanged: Palette applies the most recently written
	// of the cluster, project and tenant settings, so a new tenant write overrides cluster and project opt-outs.
	reapplyPause := plan.Context.ValueString() == tenantString && plan.PauseAgentUpgrades.ValueString() == pauseAgentUpgradesLocked &&
		plan.PauseAgentUpgradesReapplyTrigger.ValueString() != state.PauseAgentUpgradesReapplyTrigger.ValueString() &&
		plan.PauseAgentUpgradesReapplyTrigger.ValueString() != ""
	if !plan.PauseAgentUpgrades.Equal(state.PauseAgentUpgrades) || reapplyPause {
		return r.pauseAgentUpgrades(plan)
	}
	return nil
}

// Delete resets the settings to the defaults, since they cannot be deleted.
func (r *platformSettingResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state platformSettingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, platformSettingOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.resetSettings(state); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

func (r *platformSettingResource) resetSettings(state platformSettingModel) error {
	c, tenantUID, err := r.settingsClient(state)
	if err != nil {
		return err
	}
	remediation := &models.V1NodesAutoRemediationSettings{DisableNodesAutoRemediation: true, IsEnabled: true}
	if state.Context.ValueString() == tenantString {
		timeout, err := sessionTimeoutRequest(defaultSessionTimeoutMins)
		if err != nil {
			return err
		}
		if err := c.UpdateSessionTimeout(tenantUID, timeout); err != nil {
			return err
		}
		if err := c.UpdateAutomaticClusterRoleBinding(tenantUID, bindingModeEntity(false)); err != nil {
			return err
		}
		if err := c.UpdateLoginBanner(tenantUID, &models.V1LoginBannerSettings{}); err != nil {
			return err
		}
		if err := c.UpdateClusterAutoRemediationForTenant(tenantUID, remediation); err != nil {
			return err
		}
		// the FIPS settings are only reset when they are used
		if state.anyNonFips() {
			if err := c.UpdateFIPSPreference(tenantUID, fipsSettings(platformSettingModel{})); err != nil {
				return err
			}
		}
	} else if err := c.UpdateClusterAutoRemediationForProject(getProviderProjectUID(r.meta), remediation); err != nil {
		return err
	}
	return c.UpdatePlatformClusterUpgradeSetting(&models.V1ClusterUpgradeSettingsEntity{SpectroComponents: pauseAgentUpgradesUnlocked})
}

// ImportState imports the settings of the tenant or the project, with the ID "<tenant or project>:tenant|project".
func (r *platformSettingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	platformContext, uid, err := parseScopedID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	c := r.client(platformContext)

	// Resolve name → UID for both tenant and project contexts
	resolvedID, err := resolveUidorNameToContextID(r.meta, c, strings.TrimPrefix(uid, platformSettingIDPrefix), platformContext)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	// Re-acquire the client after name resolution (resolveUidorNameToContextID may mutate the shared client scope)
	c = r.client(platformContext)

	var id string
	if platformContext == tenantString {
		actualTenantID, err := c.GetTenantUID()
		if err != nil {
			resp.Diagnostics.AddError(err.Error(), "")
			return
		}
		if resolvedID != actualTenantID {
			resp.Diagnostics.AddError(fmt.Sprintf("invalid import: tenant %q does not match your authorized tenant UID %q", uid, actualTenantID), "")
			return
		}
		id = platformSettingIDPrefix + actualTenantID
	} else {
		projectUID := getProviderProjectUID(r.meta)
		if resolvedID != projectUID {
			resp.Diagnostics.AddError(fmt.Sprintf("invalid import: given project %q and provider project UID %q are different — project must match the provider configuration", uid, projectUID), "")
			return
		}
		id = platformSettingIDPrefix + projectUID
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("context"), platformContext)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
