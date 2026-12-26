package spectrocloud

import (
	"context"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
)

var (
	_ resource.Resource                = &ssoResource{}
	_ resource.ResourceWithConfigure   = &ssoResource{}
	_ resource.ResourceWithImportState = &ssoResource{}
	_ resource.ResourceWithModifyPlan  = &ssoResource{}
)

const (
	ssoID               = "sso_settings"
	ssoOperationTimeout = 10 * time.Minute

	ssoTypeNone = "none"
	ssoTypeSAML = "saml"
	ssoTypeOIDC = "oidc"
)

var domainRegex = regexp.MustCompile(`^([a-zA-Z0-9-]+\.)+[a-zA-Z]{2,}$`)

// NewSSOResource returns the spectrocloud_sso resource.
func NewSSOResource() resource.Resource {
	return &ssoResource{}
}

type ssoResource struct {
	frameworkResource
}

type ssoModel struct {
	ID            types.String   `tfsdk:"id"`
	SSOAuthType   types.String   `tfsdk:"sso_auth_type"`
	Domains       types.Set      `tfsdk:"domains"`
	AuthProviders types.Set      `tfsdk:"auth_providers"`
	OIDC          types.List     `tfsdk:"oidc"`
	SAML          types.List     `tfsdk:"saml"`
	Timeouts      timeouts.Value `tfsdk:"timeouts"`
}

type oidcModel struct {
	IssuerURL                     types.String `tfsdk:"issuer_url"`
	IdentityProviderCACertificate types.String `tfsdk:"identity_provider_ca_certificate"`
	InsecureSkipTLSVerify         types.Bool   `tfsdk:"insecure_skip_tls_verify"`
	ClientID                      types.String `tfsdk:"client_id"`
	ClientSecret                  types.String `tfsdk:"client_secret"`
	CallbackURL                   types.String `tfsdk:"callback_url"`
	LogoutURL                     types.String `tfsdk:"logout_url"`
	DefaultTeamIDs                types.Set    `tfsdk:"default_team_ids"`
	Scopes                        types.Set    `tfsdk:"scopes"`
	FirstName                     types.String `tfsdk:"first_name"`
	LastName                      types.String `tfsdk:"last_name"`
	Email                         types.String `tfsdk:"email"`
	SpectroTeam                   types.String `tfsdk:"spectro_team"`
	UserInfoEndpoint              types.List   `tfsdk:"user_info_endpoint"`
}

type oidcUserInfoModel struct {
	FirstName   types.String `tfsdk:"first_name"`
	LastName    types.String `tfsdk:"last_name"`
	Email       types.String `tfsdk:"email"`
	SpectroTeam types.String `tfsdk:"spectro_team"`
}

type samlModel struct {
	Issuer                  types.String `tfsdk:"issuer"`
	Certificate             types.String `tfsdk:"certificate"`
	ServiceProvider         types.String `tfsdk:"service_provider"`
	IdentityProviderMeta    types.String `tfsdk:"identity_provider_metadata"`
	DefaultTeamIDs          types.Set    `tfsdk:"default_team_ids"`
	EnableSingleLogout      types.Bool   `tfsdk:"enable_single_logout"`
	SingleLogoutURL         types.String `tfsdk:"single_logout_url"`
	EntityID                types.String `tfsdk:"entity_id"`
	NameIDFormat            types.String `tfsdk:"name_id_format"`
	LoginURL                types.String `tfsdk:"login_url"`
	FirstName               types.String `tfsdk:"first_name"`
	LastName                types.String `tfsdk:"last_name"`
	Email                   types.String `tfsdk:"email"`
	SpectroTeam             types.String `tfsdk:"spectro_team"`
	ServiceProviderMetadata types.String `tfsdk:"service_provider_metadata"`
}

var (
	oidcUserInfoAttrTypes = map[string]attr.Type{
		"first_name":   types.StringType,
		"last_name":    types.StringType,
		"email":        types.StringType,
		"spectro_team": types.StringType,
	}
	oidcAttrTypes = map[string]attr.Type{
		"issuer_url":                       types.StringType,
		"identity_provider_ca_certificate": types.StringType,
		"insecure_skip_tls_verify":         types.BoolType,
		"client_id":                        types.StringType,
		"client_secret":                    types.StringType,
		"callback_url":                     types.StringType,
		"logout_url":                       types.StringType,
		"default_team_ids":                 types.SetType{ElemType: types.StringType},
		"scopes":                           types.SetType{ElemType: types.StringType},
		"first_name":                       types.StringType,
		"last_name":                        types.StringType,
		"email":                            types.StringType,
		"spectro_team":                     types.StringType,
		"user_info_endpoint":               types.ListType{ElemType: types.ObjectType{AttrTypes: oidcUserInfoAttrTypes}},
	}
	samlAttrTypes = map[string]attr.Type{
		"issuer":                     types.StringType,
		"certificate":                types.StringType,
		"service_provider":           types.StringType,
		"identity_provider_metadata": types.StringType,
		"default_team_ids":           types.SetType{ElemType: types.StringType},
		"enable_single_logout":       types.BoolType,
		"single_logout_url":          types.StringType,
		"entity_id":                  types.StringType,
		"name_id_format":             types.StringType,
		"login_url":                  types.StringType,
		"first_name":                 types.StringType,
		"last_name":                  types.StringType,
		"email":                      types.StringType,
		"spectro_team":               types.StringType,
		"service_provider_metadata":  types.StringType,
	}
)

func (r *ssoResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sso"
}

// domainValidator checks that a domain is not empty and looks like a domain name.
type domainValidator struct{}

func (domainValidator) Description(context.Context) string {
	return "value must be a valid domain name"
}
func (v domainValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (domainValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	v := req.ConfigValue.ValueString()
	if strings.TrimSpace(v) == "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid attribute value", fmt.Sprintf("%q must not be empty", req.Path))
		return
	}
	if !domainRegex.MatchString(v) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid attribute value", fmt.Sprintf("%q must be a valid domain name", req.Path))
	}
}

// keepComputedString keeps a computed value of a block from state, so it is not shown as "known after apply" on every
// update.
func keepComputedString() planmodifier.String { return stringplanmodifier.UseStateForUnknown() }

func nonEmptyString() validator.String { return stringvalidator.LengthAtLeast(1) }

func (r *ssoResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{
			Computed:      true,
			PlanModifiers: []planmodifier.String{keepComputedString()},
			Description:   description,
		}
	}
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "Resource for managing tenant-level single sign-on configuration in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"sso_auth_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(ssoTypeNone),
				Validators:  []validator.String{stringvalidator.OneOf(ssoTypeNone, ssoTypeSAML, ssoTypeOIDC)},
				Description: "Defines the type of SSO authentication. Supported values: none, saml, oidc.",
			},
			"domains": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Validators:  []validator.Set{setvalidator.ValueStringsAre(domainValidator{})},
				Description: "A set of domains associated with the SSO configuration.",
			},
			"auth_providers": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Validators:  []validator.Set{setvalidator.ValueStringsAre(stringvalidator.OneOf("", "github", "google"))},
				Description: "A set of external authentication providers such as GitHub and Google.",
			},
		},
		Blocks: map[string]schema.Block{
			"oidc": schema.ListNestedBlock{
				Validators: atMostOne(),
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"issuer_url": schema.StringAttribute{
							Required:    true,
							Description: "URL of the OIDC issuer.",
						},
						"identity_provider_ca_certificate": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     stringdefault.StaticString(""),
							Description: "Certificate authority (CA) certificate for the identity provider.",
						},
						"insecure_skip_tls_verify": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
							Description: "Boolean to skip TLS verification for identity provider communication. ⚠️ WARNING: Setting this to true disables SSL certificate verification and makes connections vulnerable to man-in-the-middle attacks. Only use this when connecting to identity providers with self-signed certificates in trusted networks.",
						},
						"client_id": schema.StringAttribute{
							Required:    true,
							Validators:  []validator.String{nonEmptyString()},
							Description: "Client ID for OIDC authentication.",
						},
						"client_secret": schema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Validators:  []validator.String{nonEmptyString()},
							Description: "Client secret for OIDC authentication (sensitive).",
						},
						"callback_url": computedString("URL to which the identity provider redirects after authentication."),
						"logout_url":   computedString("URL used for logging out of the OIDC session."),
						"default_team_ids": schema.SetAttribute{
							Optional:    true,
							ElementType: types.StringType,
							Description: "A set of default team IDs assigned to users.",
						},
						"scopes": schema.SetAttribute{
							Required:    true,
							ElementType: types.StringType,
							Description: "Set of OIDC scope strings requested during authentication.",
						},
						"first_name": schema.StringAttribute{
							Required:    true,
							Description: "The name of the claim that returns the user's first name from the identity provider.",
						},
						"last_name": schema.StringAttribute{
							Required:    true,
							Description: "The name of the claim that returns the user's last name from the identity provider.",
						},
						"email": schema.StringAttribute{
							Required:    true,
							Validators:  []validator.String{nonEmptyString()},
							Description: "The name of the claim that returns the user's email address from the identity provider.",
						},
						"spectro_team": schema.StringAttribute{
							Required:    true,
							Description: "The name of the claim that returns the user's group memberships from the Identity Provider. The values of this claim will map to SpectroCloud teams.",
						},
					},
					Blocks: map[string]schema.Block{
						"user_info_endpoint": schema.ListNestedBlock{
							Description: "To allow Palette to query the OIDC userinfo endpoint using the provided Issuer URL. Palette will first attempt to retrieve role and group information from userInfo endpoint. If unavailable, Palette will fall back to using Required Claims as specified above. Use the following fields to specify what Required Claims Palette will include when querying the userinfo endpoint.",
							Validators:  atMostOne(),
							NestedObject: schema.NestedBlockObject{
								Attributes: map[string]schema.Attribute{
									"first_name": schema.StringAttribute{
										Required:    true,
										Description: "The name of the claim that returns the user's first name from the identity provider.",
									},
									"last_name": schema.StringAttribute{
										Required:    true,
										Description: "The name of the claim that returns the user's last name from the identity provider.",
									},
									"email": schema.StringAttribute{
										Optional:    true,
										Description: "The name of the claim that returns the user's email address from the identity provider.",
									},
									"spectro_team": schema.StringAttribute{
										Required:    true,
										Description: "The name of the claim that returns the user's group memberships from the Identity Provider. The values of this claim will map to SpectroCloud teams.",
									},
								},
							},
						},
					},
				},
			},
			"saml": schema.ListNestedBlock{
				Description: "Configuration for Security Assertion Markup Language (SAML) authentication.",
				Validators:  atMostOne(),
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"issuer":      computedString("SAML identity provider issuer URL."),
						"certificate": computedString("Certificate for SAML authentication."),
						"service_provider": schema.StringAttribute{
							Required:    true,
							Validators:  []validator.String{stringvalidator.OneOf("Azure Active Directory", "Okta", "Keycloak", "OneLogin", "Microsoft ADFS", "Others")},
							Description: "The identity provider service used for SAML authentication.",
						},
						"identity_provider_metadata": schema.StringAttribute{
							Required:    true,
							Description: "Metadata XML of the SAML identity provider.",
						},
						"default_team_ids": schema.SetAttribute{
							Optional:    true,
							ElementType: types.StringType,
							Description: "A set of default team IDs assigned to users.",
						},
						"enable_single_logout": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
							Description: "Boolean to enable SAML single logout feature.",
						},
						"single_logout_url": computedString("URL used for initiating SAML single logout."),
						"entity_id":         computedString("Entity ID used to identify the service provider."),
						"name_id_format": schema.StringAttribute{
							Required:    true,
							Description: "Format of the NameID attribute in SAML responses.",
						},
						"login_url": computedString("Login URL for the SAML identity provider."),
						"first_name": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     stringdefault.StaticString("FirstName"),
							Description: "User's first name retrieved from identity provider.",
						},
						"last_name": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     stringdefault.StaticString("LastName"),
							Description: "User's last name retrieved from identity provider.",
						},
						"email": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     stringdefault.StaticString("Email"),
							Validators:  []validator.String{nonEmptyString()},
							Description: "User's email address retrieved from identity provider.",
						},
						"spectro_team": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     stringdefault.StaticString("SpectroTeam"),
							Description: "The SpectroCloud team the user belongs to.",
						},
						"service_provider_metadata": computedString("Metadata XML of the SAML service provider."),
					},
				},
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *ssoResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// validateSSO ports the SDK v2 CustomizeDiff: the block of the SSO type must be defined, and the other must not.
func validateSSO(m ssoModel) error {
	if m.SSOAuthType.IsUnknown() || m.SSOAuthType.ValueString() == "" || m.SAML.IsUnknown() || m.OIDC.IsUnknown() {
		return nil // No validation needed if not set
	}
	samlExists, oidcExists := len(m.SAML.Elements()) > 0, len(m.OIDC.Elements()) > 0

	switch authType := m.SSOAuthType.ValueString(); authType {
	case ssoTypeNone:
		if samlExists || oidcExists {
			return fmt.Errorf("sso_auth_type is set to 'none', so 'saml' and 'oidc' should not be defined")
		}
	case ssoTypeSAML:
		if oidcExists {
			return fmt.Errorf("sso_auth_type is set to 'saml', so 'oidc' should not be defined")
		}
		if !samlExists {
			return fmt.Errorf("sso_auth_type is set to 'saml', so 'saml' should be defined")
		}
	case ssoTypeOIDC:
		if samlExists {
			return fmt.Errorf("sso_auth_type is set to 'oidc', so 'saml' should not be defined")
		}
		if !oidcExists {
			return fmt.Errorf("sso_auth_type is set to 'oidc', so 'oidc' should be defined")
		}
	}
	return nil
}

func (r *ssoResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var plan ssoModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := validateSSO(plan); err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
	}
}

func disableSSO(c *client.V1Client, tenantUID string) error {
	// disable
	samlSpec, err := c.GetSAML(tenantUID)
	if err != nil {
		return err
	}
	samlEntity := &models.V1TenantSamlRequestSpec{
		Attributes:            samlSpec.Attributes,
		DefaultTeams:          samlSpec.DefaultTeams,
		FederationMetadata:    samlSpec.FederationMetadata,
		IdentityProvider:      samlSpec.IdentityProvider,
		IsSingleLogoutEnabled: samlSpec.IsSingleLogoutEnabled,
		IsSsoEnabled:          false,
		NameIDFormat:          samlSpec.NameIDFormat,
		SyncSsoTeams:          samlSpec.SyncSsoTeams,
	}
	if err := c.UpdateSAML(tenantUID, samlEntity); err != nil {
		return err
	}

	oidcEntity, err := c.GetOIDC(tenantUID)
	if err != nil {
		return err
	}
	oidcEntity.IsSsoEnabled = false
	if err := c.UpdateOIDC(tenantUID, oidcEntity); err != nil {
		return err
	}

	// disable domain
	if err := c.UpdateDomain(tenantUID, toDomains(nil)); err != nil {
		return err
	}
	// disable auth provider
	authPro := toAuthProviders(nil)
	authPro.IsEnabled = false
	return c.UpdateProviders(tenantUID, authPro)
}

// apply writes the SSO configuration the way the SDK v2 Create and Update did: the configuration of the SSO type
// first, then the domains and the authentication providers. They are sent when there are any, and on an update also
// when they were removed. prior is the state of an update, nil on create.
func (r *ssoResource) apply(ctx context.Context, plan ssoModel, tenantUID string, prior *ssoModel) error {
	c := r.client(tenantString)
	switch plan.SSOAuthType.ValueString() {
	case ssoTypeNone:
		if err := disableSSO(c, tenantUID); err != nil {
			return err
		}
	case ssoTypeSAML:
		saml, ok, diags := firstElement[samlModel](ctx, plan.SAML)
		if diags.HasError() || !ok {
			return fmt.Errorf("saml block is required")
		}
		spec, err := toSAML(ctx, saml)
		if err != nil {
			return err
		}
		if err := c.UpdateSAML(tenantUID, spec); err != nil {
			return err
		}
	case ssoTypeOIDC:
		oidc, ok, diags := firstElement[oidcModel](ctx, plan.OIDC)
		if diags.HasError() || !ok {
			return fmt.Errorf("oidc block is required")
		}
		spec, err := toOIDC(ctx, oidc)
		if err != nil {
			return err
		}
		if err := c.UpdateOIDC(tenantUID, spec); err != nil {
			return err
		}
	}

	domains, d := stringsFromSet(ctx, plan.Domains)
	if d.HasError() {
		return fmt.Errorf("invalid domains: %v", d)
	}
	if len(domains) > 0 || (prior != nil && !plan.Domains.Equal(prior.Domains)) {
		if err := c.UpdateDomain(tenantUID, toDomains(domains)); err != nil {
			return err
		}
	}
	providers, d := stringsFromSet(ctx, plan.AuthProviders)
	if d.HasError() {
		return fmt.Errorf("invalid auth_providers: %v", d)
	}
	if len(providers) > 0 || (prior != nil && !plan.AuthProviders.Equal(prior.AuthProviders)) {
		if err := c.UpdateProviders(tenantUID, toAuthProviders(providers)); err != nil {
			return err
		}
	}
	return nil
}

func (r *ssoResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ssoModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, ssoOperationTimeout)
	resp.Diagnostics.Append(diags...)

	tenantUID, err := r.client(tenantString).GetTenantUID()
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if err := r.apply(ctx, plan, tenantUID, nil); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(ssoID)
	resp.Diagnostics.Append(r.resolveComputed(ctx, tenantUID, &plan)...)
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.explicitEmptyValues(ctx))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// resolveComputed fills the computed attributes of the oidc and saml blocks that are not known yet, with what Palette
// reports. A failure is a warning: the next refresh sets them.
func (r *ssoResource) resolveComputed(ctx context.Context, tenantUID string, m *ssoModel) diag.Diagnostics {
	var diags diag.Diagnostics
	c := r.client(tenantString)
	switch m.SSOAuthType.ValueString() {
	case ssoTypeOIDC:
		oidc, ok, d := firstElement[oidcModel](ctx, m.OIDC)
		diags.Append(d...)
		if !ok || diags.HasError() || !(oidc.CallbackURL.IsUnknown() || oidc.LogoutURL.IsUnknown()) {
			break
		}
		spec, err := c.GetOIDC(tenantUID)
		if err != nil {
			oidc.CallbackURL, oidc.LogoutURL = types.StringNull(), types.StringNull()
			diags.AddWarning("Could not read the OIDC configuration", err.Error())
		} else {
			if oidc.CallbackURL.IsUnknown() {
				oidc.CallbackURL = types.StringValue(spec.CallbackURL)
			}
			if oidc.LogoutURL.IsUnknown() {
				oidc.LogoutURL = types.StringValue(spec.LogoutURL)
			}
		}
		m.OIDC, d = listOf(ctx, oidcAttrTypes, []oidcModel{oidc})
		diags.Append(d...)
	case ssoTypeSAML:
		saml, ok, d := firstElement[samlModel](ctx, m.SAML)
		diags.Append(d...)
		if !ok || diags.HasError() || !saml.hasUnknownComputed() {
			break
		}
		spec, err := c.GetSAML(tenantUID)
		if err != nil {
			diags.AddWarning("Could not read the SAML configuration", err.Error())
			saml.fillUnknown(nil)
		} else {
			saml.fillUnknown(spec)
		}
		m.SAML, d = listOf(ctx, samlAttrTypes, []samlModel{saml})
		diags.Append(d...)
	}
	return diags
}

func (m samlModel) hasUnknownComputed() bool {
	return m.Issuer.IsUnknown() || m.Certificate.IsUnknown() || m.SingleLogoutURL.IsUnknown() || m.EntityID.IsUnknown() ||
		m.LoginURL.IsUnknown() || m.ServiceProviderMetadata.IsUnknown()
}

// fillUnknown sets the computed attributes that are unknown to what Palette reports, or to null without a response.
func (m *samlModel) fillUnknown(spec *models.V1TenantSamlSpec) {
	fill := func(v *types.String, value string) {
		if v.IsUnknown() {
			if spec == nil {
				*v = types.StringNull()
			} else {
				*v = types.StringValue(value)
			}
		}
	}
	var issuer, certificate, logout, entity, login, metadata string
	if spec != nil {
		issuer, certificate, logout, entity, login, metadata = spec.Issuer, spec.Certificate, spec.SingleLogoutURL, spec.EntityID, spec.AudienceURL, spec.ServiceProviderMetadata
	}
	fill(&m.Issuer, issuer)
	fill(&m.Certificate, certificate)
	fill(&m.SingleLogoutURL, logout)
	fill(&m.EntityID, entity)
	fill(&m.LoginURL, login)
	fill(&m.ServiceProviderMetadata, metadata)
}

// explicitEmptyValues lists the optional attributes Read refreshes, for saveExplicitEmpty.
func (m ssoModel) explicitEmptyValues(ctx context.Context) map[string]attr.Value {
	out := map[string]attr.Value{}
	if oidc, ok, _ := firstElement[oidcModel](ctx, m.OIDC); ok {
		out["oidc.default_team_ids"] = oidc.DefaultTeamIDs
		if info, ok, _ := firstElement[oidcUserInfoModel](ctx, oidc.UserInfoEndpoint); ok {
			out["oidc.user_info_endpoint.email"] = info.Email
		}
	}
	if saml, ok, _ := firstElement[samlModel](ctx, m.SAML); ok {
		out["saml.default_team_ids"] = saml.DefaultTeamIDs
	}
	return out
}

func (r *ssoResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ssoModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client(tenantString)
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	// handling case for cross-plane for singleton resource
	if state.ID.ValueString() != ssoID {
		resp.State.RemoveResource(ctx)
		return
	}
	explicit := loadExplicitEmpty(ctx, req.Private)

	switch state.SSOAuthType.ValueString() {
	case ssoTypeSAML:
		spec, err := c.GetSAML(tenantUID)
		if err != nil {
			resourceReadFailed(ctx, resp, err)
			return
		}
		prior, _, d := firstElement[samlModel](ctx, state.SAML)
		resp.Diagnostics.Append(d...)
		state.SAML, d = flattenSAML(ctx, explicit, prior, spec)
		resp.Diagnostics.Append(d...)
	case ssoTypeOIDC:
		spec, err := c.GetOIDC(tenantUID)
		if err != nil {
			resourceReadFailed(ctx, resp, err)
			return
		}
		prior, _, d := firstElement[oidcModel](ctx, state.OIDC)
		resp.Diagnostics.Append(d...)
		state.OIDC, d = flattenOidc(ctx, explicit, prior, spec)
		resp.Diagnostics.Append(d...)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	if !state.Domains.IsNull() && len(state.Domains.Elements()) > 0 {
		domains, err := c.GetDomains(tenantUID)
		if err != nil {
			resourceReadFailed(ctx, resp, err)
			return
		}
		var d diag.Diagnostics
		if state.Domains, d = flattenDomains(ctx, state.Domains, domains); d.HasError() {
			resp.Diagnostics.Append(d...)
			return
		}
	}
	if !state.AuthProviders.IsNull() && len(state.AuthProviders.Elements()) > 0 {
		providers, err := c.GetProviders(tenantUID)
		if err != nil {
			resourceReadFailed(ctx, resp, err)
			return
		}
		var d diag.Diagnostics
		if state.AuthProviders, d = flattenAuthProviders(ctx, state.AuthProviders, providers); d.HasError() {
			resp.Diagnostics.Append(d...)
			return
		}
	}

	// A list block is never null: the block of the other SSO type is an empty list.
	if state.SAML.IsNull() || state.SAML.IsUnknown() {
		state.SAML, _ = listOf[samlModel](ctx, samlAttrTypes, nil)
	}
	if state.OIDC.IsNull() || state.OIDC.IsUnknown() {
		state.OIDC, _ = listOf[oidcModel](ctx, oidcAttrTypes, nil)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ssoResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ssoModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, ssoOperationTimeout)
	resp.Diagnostics.Append(diags...)

	// A failed update returns without saving, so Terraform keeps the prior state.
	tenantUID, err := r.client(tenantString).GetTenantUID()
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if err := r.apply(ctx, plan, tenantUID, &state); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(ssoID)
	resp.Diagnostics.Append(r.resolveComputed(ctx, tenantUID, &plan)...)
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.explicitEmptyValues(ctx))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete disables the SSO, since the SSO configuration cannot be deleted.
func (r *ssoResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ssoModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, ssoOperationTimeout)
	resp.Diagnostics.Append(diags...)

	c := r.client(tenantString)
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if err := disableSSO(c, tenantUID); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState imports the SSO configuration with the ID "<tenant UID or organization name>:<saml|oidc>".
func (r *ssoResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client(tenantString)
	idParts := strings.Split(req.ID, ":")
	if len(idParts) != 2 || (idParts[1] != ssoTypeSAML && idParts[1] != ssoTypeOIDC) {
		resp.Diagnostics.AddError(fmt.Sprintf("invalid import ID format: expected '{tenantUID_or_orgName}:{saml|oidc}', got %q", req.ID), "")
		return
	}
	inputID, ssoType := idParts[0], idParts[1]

	// Resolve org name → tenant UID if a name was provided instead of a UID
	resolvedTenantUID, err := resolveUidorNameToContextID(r.meta, c, inputID)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	// Re-acquire the client after name resolution (resolveUidorNameToContextID may mutate the shared client scope)
	c = r.client(tenantString)

	actualTenantID, err := c.GetTenantUID()
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if resolvedTenantUID != actualTenantID {
		resp.Diagnostics.AddError(fmt.Sprintf("invalid import: tenant %q does not match your authorized tenant UID %q", inputID, actualTenantID), "")
		return
	}

	domains, err := c.GetDomains(resolvedTenantUID)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	providers, err := c.GetProviders(resolvedTenantUID)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("sso_auth_type"), ssoType)...)
	// Set the canonical ID so Read passes its singleton check
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), ssoID)...)
	// Nothing configured in Palette stays null, so an imported state plans no change for an unset attribute.
	if domains != nil {
		if values := nonEmptyStrings(domains.Domains); len(values) > 0 {
			set, d := types.SetValueFrom(ctx, types.StringType, values)
			resp.Diagnostics.Append(d...)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domains"), set)...)
		}
	}
	if providers != nil {
		if values := nonEmptyStrings(providers.SsoLogins); len(values) > 0 {
			set, d := types.SetValueFrom(ctx, types.StringType, values)
			resp.Diagnostics.Append(d...)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("auth_providers"), set)...)
		}
	}
}

func nonEmptyStrings(in []string) []string {
	var out []string
	for _, v := range in {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func toDomains(domains []string) *models.V1TenantDomains {
	if domains == nil {
		domains = []string{}
	}
	return &models.V1TenantDomains{Domains: domains}
}

func flattenDomains(ctx context.Context, prior types.Set, domains *models.V1TenantDomains) (types.Set, diag.Diagnostics) {
	if domains == nil || domains.Domains == nil {
		return prior, nil
	}
	return types.SetValueFrom(ctx, types.StringType, domains.Domains)
}

func toAuthProviders(providers []string) *models.V1TenantSsoAuthProvidersEntity {
	if len(providers) == 0 {
		return &models.V1TenantSsoAuthProvidersEntity{
			IsEnabled: false,
			SsoLogins: []string{""},
		}
	}
	return &models.V1TenantSsoAuthProvidersEntity{
		IsEnabled: true,
		SsoLogins: providers,
	}
}

func flattenAuthProviders(ctx context.Context, prior types.Set, providers *models.V1TenantSsoAuthProvidersEntity) (types.Set, diag.Diagnostics) {
	if providers == nil {
		return prior, nil
	}
	return types.SetValueFrom(ctx, types.StringType, providers.SsoLogins)
}

func toOIDC(ctx context.Context, oidc oidcModel) (*models.V1TenantOidcClientSpec, error) {
	defaultTeams, diags := stringsFromSet(ctx, oidc.DefaultTeamIDs)
	if diags.HasError() {
		return nil, fmt.Errorf("invalid default_team_ids: %v", diags)
	}
	scopes, diags := stringsFromSet(ctx, oidc.Scopes)
	if diags.HasError() {
		return nil, fmt.Errorf("invalid scopes: %v", diags)
	}
	spec := &models.V1TenantOidcClientSpec{
		CallbackURL:  oidc.CallbackURL.ValueString(),
		ClientID:     oidc.ClientID.ValueString(),
		ClientSecret: oidc.ClientSecret.ValueString(),
		DefaultTeams: defaultTeams,
		IsSsoEnabled: true,
		IssuerTLS: &models.V1OidcIssuerTLS{
			CaCertificateBase64: oidc.IdentityProviderCACertificate.ValueString(),
			InsecureSkipVerify:  BoolPtr(oidc.InsecureSkipTLSVerify.ValueBool()),
		},
		IssuerURL: oidc.IssuerURL.ValueString(),
		LogoutURL: oidc.LogoutURL.ValueString(),
		RequiredClaims: &models.V1TenantOidcClaims{
			Email:       oidc.Email.ValueString(),
			FirstName:   oidc.FirstName.ValueString(),
			LastName:    oidc.LastName.ValueString(),
			SpectroTeam: oidc.SpectroTeam.ValueString(),
		},
		Scopes:          scopes,
		ScopesDelimiter: "",
		SyncSsoTeams:    true,
	}

	info, ok, diags := firstElement[oidcUserInfoModel](ctx, oidc.UserInfoEndpoint)
	if diags.HasError() {
		return nil, fmt.Errorf("invalid user_info_endpoint: %v", diags)
	}
	if ok {
		spec.UserInfo = &models.V1OidcUserInfo{
			Claims: &models.V1TenantOidcClaims{
				Email:       info.Email.ValueString(),
				FirstName:   info.FirstName.ValueString(),
				LastName:    info.LastName.ValueString(),
				SpectroTeam: info.SpectroTeam.ValueString(),
			},
			UseUserInfo: BoolPtr(true),
		}
	} else {
		// Explicitly disable userinfo when the block is absent or empty so read/apply stay aligned with the API.
		spec.UserInfo = &models.V1OidcUserInfo{UseUserInfo: BoolPtr(false)}
	}
	return spec, nil
}

// resolveOIDCClientSecret picks the value to store in state after a read. The API often returns a masked
// client secret; in that case we keep the last known value from state so Terraform does not plan a change every refresh.
func resolveOIDCClientSecret(priorFromState, apiSecret string) string {
	if priorFromState != "" {
		if apiSecret == "" || strings.Contains(apiSecret, "*") {
			return priorFromState
		}
		return apiSecret
	}
	if apiSecret != "" && !strings.Contains(apiSecret, "*") {
		return apiSecret
	}
	return ""
}

func flattenOidc(ctx context.Context, explicit explicitEmpty, prior oidcModel, spec *models.V1TenantOidcClientSpec) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := oidcModel{
		CallbackURL:  types.StringValue(spec.CallbackURL),
		ClientID:     types.StringValue(spec.ClientID),
		ClientSecret: types.StringValue(resolveOIDCClientSecret(prior.ClientSecret.ValueString(), spec.ClientSecret)),
		IssuerURL:    types.StringValue(spec.IssuerURL),
		LogoutURL:    types.StringValue(spec.LogoutURL),
	}
	var d diag.Diagnostics
	out.DefaultTeamIDs, d = explicit.refreshStringSet(ctx, "oidc.default_team_ids", prior.DefaultTeamIDs, spec.DefaultTeams)
	diags.Append(d...)
	out.Scopes, d = types.SetValueFrom(ctx, types.StringType, spec.Scopes)
	diags.Append(d...)

	out.IdentityProviderCACertificate = types.StringValue("")
	out.InsecureSkipTLSVerify = types.BoolValue(false)
	if spec.IssuerTLS != nil {
		decoded, _ := base64.StdEncoding.DecodeString(spec.IssuerTLS.CaCertificateBase64)
		out.IdentityProviderCACertificate = types.StringValue(string(decoded))
		out.InsecureSkipTLSVerify = types.BoolValue(spec.IssuerTLS.InsecureSkipVerify != nil && *spec.IssuerTLS.InsecureSkipVerify)
	}
	if claims := spec.RequiredClaims; claims != nil {
		out.Email, out.FirstName, out.LastName, out.SpectroTeam = types.StringValue(claims.Email), types.StringValue(claims.FirstName),
			types.StringValue(claims.LastName), types.StringValue(claims.SpectroTeam)
	} else {
		out.Email, out.FirstName, out.LastName, out.SpectroTeam = types.StringValue(""), types.StringValue(""), types.StringValue(""), types.StringValue("")
	}

	// Only populate user_info_endpoint when the tenant has OIDC userinfo lookup enabled.
	// Otherwise Terraform would constantly propose removing a block that read() always re-filled.
	var infoModels []oidcUserInfoModel
	if spec.UserInfo != nil && spec.UserInfo.UseUserInfo != nil && *spec.UserInfo.UseUserInfo {
		priorInfo, _, d := firstElement[oidcUserInfoModel](ctx, prior.UserInfoEndpoint)
		diags.Append(d...)
		info := oidcUserInfoModel{
			FirstName: types.StringValue(""), LastName: types.StringValue(""), SpectroTeam: types.StringValue(""),
			Email: explicit.refreshString("oidc.user_info_endpoint.email", priorInfo.Email, ""),
		}
		if spec.UserInfo.Claims != nil {
			info.FirstName = types.StringValue(spec.UserInfo.Claims.FirstName)
			info.LastName = types.StringValue(spec.UserInfo.Claims.LastName)
			info.SpectroTeam = types.StringValue(spec.UserInfo.Claims.SpectroTeam)
			info.Email = explicit.refreshString("oidc.user_info_endpoint.email", priorInfo.Email, spec.UserInfo.Claims.Email)
		}
		infoModels = []oidcUserInfoModel{info}
	}
	out.UserInfoEndpoint, d = listOf(ctx, oidcUserInfoAttrTypes, infoModels)
	diags.Append(d...)

	list, d := listOf(ctx, oidcAttrTypes, []oidcModel{out})
	diags.Append(d...)
	return list, diags
}

func toSAML(ctx context.Context, saml samlModel) (*models.V1TenantSamlRequestSpec, error) {
	defaultTeams, diags := stringsFromSet(ctx, saml.DefaultTeamIDs)
	if diags.HasError() {
		return nil, fmt.Errorf("invalid default_team_ids: %v", diags)
	}
	attribute := func(name, value, mapped string) *models.V1TenantSamlSpecAttribute {
		return &models.V1TenantSamlSpecAttribute{
			AttributeValue:  value,
			MappedAttribute: mapped,
			Name:            name,
			NameFormat:      "urn:oasis:names:tc:SAML:2.0:attrname-format:unspecified",
		}
	}
	return &models.V1TenantSamlRequestSpec{
		Attributes: []*models.V1TenantSamlSpecAttribute{
			attribute("FirstName", "[FIRST_NAME_OF_USER]", saml.FirstName.ValueString()),
			attribute("LastName", "[LAST_NAME_OF_USER]", saml.LastName.ValueString()),
			attribute("Email", "[EMAIL_OF_USER]", saml.Email.ValueString()),
			attribute("SpectroTeam", "[SPECTRO_TEAM_OF_USER]", saml.SpectroTeam.ValueString()),
		},
		DefaultTeams:          defaultTeams,
		FederationMetadata:    base64.StdEncoding.EncodeToString([]byte(saml.IdentityProviderMeta.ValueString())),
		IdentityProvider:      saml.ServiceProvider.ValueString(),
		IsSingleLogoutEnabled: saml.EnableSingleLogout.ValueBool(),
		IsSsoEnabled:          true,
		NameIDFormat:          saml.NameIDFormat.ValueString(),
		SyncSsoTeams:          true,
	}, nil
}

func flattenSAML(ctx context.Context, explicit explicitEmpty, prior samlModel, spec *models.V1TenantSamlSpec) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	decoded, _ := base64.StdEncoding.DecodeString(spec.FederationMetadata)
	out := samlModel{
		Issuer:                  types.StringValue(spec.Issuer),
		Certificate:             types.StringValue(spec.Certificate),
		ServiceProvider:         types.StringValue(spec.IdentityProvider),
		IdentityProviderMeta:    types.StringValue(string(decoded)),
		EnableSingleLogout:      types.BoolValue(spec.IsSingleLogoutEnabled),
		SingleLogoutURL:         types.StringValue(spec.SingleLogoutURL),
		EntityID:                types.StringValue(spec.EntityID),
		NameIDFormat:            types.StringValue(spec.NameIDFormat),
		LoginURL:                types.StringValue(spec.AudienceURL),
		ServiceProviderMetadata: types.StringValue(spec.ServiceProviderMetadata),
		// A claim Palette does not report keeps its value in state.
		FirstName:   prior.FirstName,
		LastName:    prior.LastName,
		Email:       prior.Email,
		SpectroTeam: prior.SpectroTeam,
	}
	var d diag.Diagnostics
	out.DefaultTeamIDs, d = explicit.refreshStringSet(ctx, "saml.default_team_ids", prior.DefaultTeamIDs, spec.DefaultTeams)
	diags.Append(d...)

	for _, a := range spec.Attributes {
		if a == nil {
			continue
		}
		switch a.Name {
		case "FirstName":
			out.FirstName = types.StringValue(a.MappedAttribute)
		case "LastName":
			out.LastName = types.StringValue(a.MappedAttribute)
		case "Email":
			out.Email = types.StringValue(a.MappedAttribute)
		case "SpectroTeam":
			out.SpectroTeam = types.StringValue(a.MappedAttribute)
		}
	}
	// After an import there is nothing in state: fall back to the defaults.
	for field, def := range map[*types.String]string{&out.FirstName: "FirstName", &out.LastName: "LastName", &out.Email: "Email", &out.SpectroTeam: "SpectroTeam"} {
		if field.IsNull() || field.IsUnknown() {
			*field = types.StringValue(def)
		}
	}

	list, d := listOf(ctx, samlAttrTypes, []samlModel{out})
	diags.Append(d...)
	return list, diags
}
