package spectrocloud

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Defaults that the SDK v2 provider applies through DefaultFunc / Default.
// The Framework has no schema-level equivalent for provider configuration, so
// they are applied in Configure and must stay in step with provider.go.
const (
	defaultHost          = "api.spectrocloud.com"
	defaultProjectName   = "Default"
	defaultRetryAttempts = 10
)

var _ provider.Provider = &frameworkProvider{}

// frameworkProvider is the Plugin Framework half of the provider. It is served
// next to the SDK v2 provider through terraform-plugin-mux, and resources and
// data sources move from the SDK v2 provider to this one a few at a time.
//
// Terraform configures both halves with the same provider block, so the schema
// below must stay identical to the SDK v2 provider's schema (the mux rejects a
// mismatch). Descriptions are read from that schema so there is one source of
// truth until the SDK v2 provider is removed.
type frameworkProvider struct {
	version string
	// reportClientErrors controls whether Configure reports a failure to build
	// the Palette client. While the SDK v2 provider is also served it reports the
	// same failure, and Terraform would otherwise show it twice. Set it to true
	// once the SDK v2 provider is removed.
	reportClientErrors bool
}

// NewFrameworkProvider returns the Plugin Framework provider.
func NewFrameworkProvider(version string, reportClientErrors bool) provider.Provider {
	return &frameworkProvider{version: version, reportClientErrors: reportClientErrors}
}

type frameworkProviderModel struct {
	Host                   types.String `tfsdk:"host"`
	APIKey                 types.String `tfsdk:"api_key"`
	Trace                  types.Bool   `tfsdk:"trace"`
	RetryAttempts          types.Int64  `tfsdk:"retry_attempts"`
	RequestTimeout         types.Int64  `tfsdk:"request_timeout"`
	ResponseIdleTimeout    types.Int64  `tfsdk:"response_idle_timeout"`
	ProjectName            types.String `tfsdk:"project_name"`
	IgnoreInsecureTLSError types.Bool   `tfsdk:"ignore_insecure_tls_error"`
	FeatureFlag            types.Map    `tfsdk:"feature_flag"`
	FeaturePreview         types.Map    `tfsdk:"feature_preview"`
}

func (p *frameworkProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "spectrocloud"
	resp.Version = p.version
}

func (p *frameworkProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	desc := New(p.version)().Schema // description source of truth, see type comment
	d := func(name string) string { return desc[name].Description }

	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"host": schema.StringAttribute{Optional: true, Description: d("host")},
			"api_key": schema.StringAttribute{
				Optional: true, Sensitive: true, Description: d("api_key"),
			},
			"trace":          schema.BoolAttribute{Optional: true, Description: d("trace")},
			"retry_attempts": schema.Int64Attribute{Optional: true, Description: d("retry_attempts")},
			"request_timeout": schema.Int64Attribute{
				Optional: true, Description: d("request_timeout"),
				Validators: []validator.Int64{int64validator.AtLeast(-1)},
			},
			"response_idle_timeout": schema.Int64Attribute{
				Optional: true, Description: d("response_idle_timeout"),
				Validators: []validator.Int64{int64validator.AtLeast(-1)},
			},
			"project_name": schema.StringAttribute{
				Optional: true, Description: d("project_name"),
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"ignore_insecure_tls_error": schema.BoolAttribute{
				Optional: true, Description: d("ignore_insecure_tls_error"),
			},
			"feature_flag": schema.MapAttribute{
				Optional: true, ElementType: types.BoolType, Description: d("feature_flag"),
			},
			"feature_preview": schema.MapAttribute{
				Optional: true, ElementType: types.BoolType, Description: d("feature_preview"),
			},
		},
	}
}

func (p *frameworkProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg frameworkProviderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// A value derived from another resource can be unknown while planning.
	// Leave the client unset; the SDK v2 provider handles that case the same way.
	for _, unknown := range []bool{
		cfg.Host.IsUnknown(), cfg.APIKey.IsUnknown(), cfg.Trace.IsUnknown(), cfg.RetryAttempts.IsUnknown(),
		cfg.RequestTimeout.IsUnknown(), cfg.ResponseIdleTimeout.IsUnknown(), cfg.ProjectName.IsUnknown(),
		cfg.IgnoreInsecureTLSError.IsUnknown(), cfg.FeatureFlag.IsUnknown(), cfg.FeaturePreview.IsUnknown(),
	} {
		if unknown {
			return
		}
	}

	settings, diags := resolveFrameworkSettings(ctx, cfg)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	flags, diags := boolMap(ctx, cfg.FeatureFlag)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	setFeatureFlags(flags)

	pm, err := newProviderMeta(settings, p.version)
	if err != nil {
		if p.reportClientErrors {
			resp.Diagnostics.AddError("Unable to create Spectro Cloud client", err.Error())
		}
		return
	}

	resp.DataSourceData = pm
	resp.ResourceData = pm
}

// DataSources lists the data sources served by the Framework provider. Move a
// data source here and remove it from the SDK v2 DataSourcesMap in the same change.
func (p *frameworkProvider) DataSources(context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewApplianceDataSource,
		NewAppliancesDataSource,
		NewApplicationProfileDataSource,
		NewBackupStorageLocationDataSource,
		NewCloudAccountApacheCloudStackDataSource,
		NewCloudAccountAwsDataSource,
		NewCloudAccountAzureDataSource,
		NewCloudAccountCustomDataSource,
		NewCloudAccountGcpDataSource,
		NewCloudAccountMaasDataSource,
		NewCloudAccountVsphereDataSource,
		NewClusterConfigPolicyDataSource,
		NewClusterConfigTemplateDataSource,
		NewClusterDataSource,
		NewClusterGroupDataSource,
		NewClusterProfileDataSource,
		NewFilterDataSource,
		NewHardenedImagesDataSource,
		NewMacrosDataSource,
		NewPCGDNSMapDataSource,
		NewPCGDataSource,
		NewPCGIPPoolDataSource,
		NewPackDataSource,
		NewPackSimpleDataSource,
		NewPermissionDataSource,
		NewProjectDataSource,
		NewRateConfigDataSource,
		NewRegistrationTokenDataSource,
		NewRegistryDataSource,
		NewRegistryHelmDataSource,
		NewRegistryOciDataSource,
		NewRegistryPackDataSource,
		NewRoleDataSource,
		NewSSHKeyDataSource,
		NewTeamDataSource,
		NewUserDataSource,
		NewWorkspaceDataSource,
	}
}

// Resources lists the resources served by the Framework provider. Move a resource
// here and remove it from the SDK v2 ResourcesMap in the same change.
func (p *frameworkProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewAlertResource,
		NewApplianceResource,
		NewBackupStorageLocationResource,
		NewClusterConfigPolicyResource,
		NewApplicationResource,
		NewApplicationProfileResource,
		NewClusterProfileResource,
		NewClusterProfileImportResource,
		NewAddonDeploymentResource,
		NewClusterGroupResource,
		NewWorkspaceResource,
		NewClusterConfigTemplateResource,
		NewAuditTrailResource,
		NewCloudAccountApacheCloudStackResource,
		NewCloudAccountAwsResource,
		NewCloudAccountAzureResource,
		NewCloudAccountCustomResource,
		NewCloudAccountGcpResource,
		NewCloudAccountMaasResource,
		NewCloudAccountVsphereResource,
		NewDeveloperSettingResource,
		NewFilterResource,
		NewHardenedImagesResource,
		NewMacrosResource,
		NewPasswordPolicyResource,
		NewPCGDNSMapResource,
		NewPCGIPPoolResource,
		NewPlatformSettingResource,
		NewProjectResource,
		NewRegistrationTokenResource,
		NewRegistryHelmResource,
		NewRegistryOciResource,
		NewRegistryPackResource,
		NewResourceLimitResource,
		NewRoleResource,
		NewSSHKeyResource,
		NewSSOResource,
		NewTeamResource,
		NewUserResource,
	}
}

// resolveFrameworkSettings applies the same precedence as the SDK v2 provider:
// configuration, then the SPECTROCLOUD_* environment variable, then the default.
func resolveFrameworkSettings(ctx context.Context, cfg frameworkProviderModel) (providerSettings, diag.Diagnostics) {
	var diags diag.Diagnostics
	s := providerSettings{
		Host:          stringSetting(cfg.Host, "SPECTROCLOUD_HOST", defaultHost),
		APIKey:        stringSetting(cfg.APIKey, "SPECTROCLOUD_APIKEY", ""),
		ProjectName:   defaultProjectName,
		Insecure:      cfg.IgnoreInsecureTLSError.ValueBool(),
		RetryAttempts: defaultRetryAttempts,
	}
	if !cfg.ProjectName.IsNull() {
		s.ProjectName = cfg.ProjectName.ValueString()
	}

	var ok bool
	if s.Trace, ok = boolSetting(cfg.Trace, "SPECTROCLOUD_TRACE", &diags); !ok {
		return s, diags
	}
	retries, ok := intSetting(cfg.RetryAttempts, "SPECTROCLOUD_RETRY_ATTEMPTS", defaultRetryAttempts, &diags)
	if !ok {
		return s, diags
	}
	s.RetryAttempts = int(retries)
	request, ok := intSetting(cfg.RequestTimeout, "SPECTROCLOUD_REQUEST_TIMEOUT", 0, &diags)
	if !ok {
		return s, diags
	}
	idle, ok := intSetting(cfg.ResponseIdleTimeout, "SPECTROCLOUD_RESPONSE_IDLE_TIMEOUT", 0, &diags)
	if !ok {
		return s, diags
	}
	s.RequestTimeout = time.Duration(request) * time.Second
	s.ResponseIdleTimeout = time.Duration(idle) * time.Second

	preview, d := boolMap(ctx, cfg.FeaturePreview)
	diags.Append(d...)
	s.FeaturePreview = preview
	return s, diags
}

func stringSetting(v types.String, env, def string) string {
	if !v.IsNull() {
		return v.ValueString()
	}
	if e := os.Getenv(env); e != "" {
		return e
	}
	return def
}

func boolSetting(v types.Bool, env string, diags *diag.Diagnostics) (bool, bool) {
	if !v.IsNull() {
		return v.ValueBool(), true
	}
	e := os.Getenv(env)
	if e == "" {
		return false, true
	}
	b, err := strconv.ParseBool(e)
	if err != nil {
		diags.AddError("Invalid environment variable", fmt.Sprintf("%s must be a boolean: %s", env, err))
		return false, false
	}
	return b, true
}

func intSetting(v types.Int64, env string, def int64, diags *diag.Diagnostics) (int64, bool) {
	if !v.IsNull() {
		return v.ValueInt64(), true
	}
	e := os.Getenv(env)
	if e == "" {
		return def, true
	}
	n, err := strconv.ParseInt(e, 10, 64)
	if err != nil {
		diags.AddError("Invalid environment variable", fmt.Sprintf("%s must be an integer: %s", env, err))
		return 0, false
	}
	return n, true
}

// boolMap converts a map of booleans from configuration. A null map is empty.
func boolMap(ctx context.Context, m types.Map) (map[string]bool, diag.Diagnostics) {
	out := map[string]bool{}
	if m.IsNull() {
		return out, nil
	}
	return out, m.ElementsAs(ctx, &out, false)
}
