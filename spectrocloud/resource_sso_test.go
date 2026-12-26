package spectrocloud

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newSSOHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewSSOResource(), meta)
}

var (
	stringSetTf  = tftypes.Set{ElementType: tftypes.String}
	ssoUserInfoT = objectTf(map[string]tftypes.Type{"first_name": tftypes.String, "last_name": tftypes.String, "email": tftypes.String, "spectro_team": tftypes.String})
	ssoOIDCTf    = objectTf(map[string]tftypes.Type{
		"issuer_url": tftypes.String, "identity_provider_ca_certificate": tftypes.String, "insecure_skip_tls_verify": tftypes.Bool,
		"client_id": tftypes.String, "client_secret": tftypes.String, "callback_url": tftypes.String, "logout_url": tftypes.String,
		"default_team_ids": stringSetTf, "scopes": stringSetTf, "first_name": tftypes.String, "last_name": tftypes.String,
		"email": tftypes.String, "spectro_team": tftypes.String, "user_info_endpoint": tftypes.List{ElementType: ssoUserInfoT},
	})
	ssoSAMLTf = objectTf(map[string]tftypes.Type{
		"issuer": tftypes.String, "certificate": tftypes.String, "service_provider": tftypes.String, "identity_provider_metadata": tftypes.String,
		"default_team_ids": stringSetTf, "enable_single_logout": tftypes.Bool, "single_logout_url": tftypes.String, "entity_id": tftypes.String,
		"name_id_format": tftypes.String, "login_url": tftypes.String, "first_name": tftypes.String, "last_name": tftypes.String,
		"email": tftypes.String, "spectro_team": tftypes.String, "service_provider_metadata": tftypes.String,
	})
)

func unknownString() tftypes.Value { return tftypes.NewValue(tftypes.String, tftypes.UnknownValue) }

// oidcBlock is an oidc block with the defaults; the computed attributes are unknown, as in a plan.
func oidcBlock(vals map[string]tftypes.Value) tftypes.Value {
	all := map[string]tftypes.Value{
		"issuer_url": strVal("https://issuer.example.com"), "identity_provider_ca_certificate": strVal(""), "insecure_skip_tls_verify": boolVal(false),
		"client_id": strVal("client"), "client_secret": strVal("secret"), "callback_url": unknownString(), "logout_url": unknownString(),
		"scopes": setOfStrings("openid", "email"), "first_name": strVal("given_name"), "last_name": strVal("family_name"),
		"email": strVal("email"), "spectro_team": strVal("groups"), "user_info_endpoint": tfList(ssoUserInfoT),
	}
	for k, v := range vals {
		all[k] = v
	}
	return tfList(ssoOIDCTf, tfObj(ssoOIDCTf, all))
}

func samlBlock(vals map[string]tftypes.Value) tftypes.Value {
	all := map[string]tftypes.Value{
		"issuer": unknownString(), "certificate": unknownString(), "single_logout_url": unknownString(), "entity_id": unknownString(),
		"login_url": unknownString(), "service_provider_metadata": unknownString(),
		"service_provider": strVal("Okta"), "identity_provider_metadata": strVal("<xml/>"), "enable_single_logout": boolVal(false),
		"name_id_format": strVal("urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"),
		"first_name":     strVal("FirstName"), "last_name": strVal("LastName"), "email": strVal("Email"), "spectro_team": strVal("SpectroTeam"),
	}
	for k, v := range vals {
		all[k] = v
	}
	return tfList(ssoSAMLTf, tfObj(ssoSAMLTf, all))
}

func ssoConfig(authType string, extra map[string]tftypes.Value) map[string]tftypes.Value {
	cfg := map[string]tftypes.Value{
		"sso_auth_type": strVal(authType),
		"oidc":          tfList(ssoOIDCTf),
		"saml":          tfList(ssoSAMLTf),
	}
	for k, v := range extra {
		cfg[k] = v
	}
	return cfg
}

func ssoState(h *resourceHarness, cfg map[string]tftypes.Value) tftypes.Value {
	attrs := map[string]tftypes.Value{"id": strVal("sso_settings")}
	for k, v := range cfg {
		attrs[k] = v
	}
	return h.value(attrs)
}

func TestSSOSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewSSOResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_sso", meta.TypeName)

	h := newSSOHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version)
	for _, block := range []string{"oidc", "saml", "timeouts"} {
		assert.Contains(t, h.schema.Schema.Blocks, block)
	}
	a := h.schema.Schema.Attributes["sso_auth_type"]
	assert.True(t, a.IsOptional() && a.IsComputed())
}

// blankOIDC and blankSAML are blocks without any value: their sets and lists are null of the right type.
func blankOIDC() oidcModel {
	return oidcModel{DefaultTeamIDs: types.SetNull(types.StringType), Scopes: types.SetNull(types.StringType), UserInfoEndpoint: types.ListNull(types.ObjectType{AttrTypes: oidcUserInfoAttrTypes})}
}

func blankSAML() samlModel { return samlModel{DefaultTeamIDs: types.SetNull(types.StringType)} }

func ssoModelOf(t *testing.T, authType string, oidc []oidcModel, saml []samlModel) ssoModel {
	ctx := context.Background()
	oidcList, diags := listOf(ctx, oidcAttrTypes, oidc)
	require.False(t, diags.HasError())
	samlList, diags := listOf(ctx, samlAttrTypes, saml)
	require.False(t, diags.HasError())
	return ssoModel{SSOAuthType: types.StringValue(authType), OIDC: oidcList, SAML: samlList}
}

func TestValidateSSO(t *testing.T) {
	for name, tc := range map[string]struct {
		model   ssoModel
		wantErr string
	}{
		"none":                    {ssoModelOf(t, "none", nil, nil), ""},
		"none with saml":          {ssoModelOf(t, "none", nil, []samlModel{blankSAML()}), "sso_auth_type is set to 'none', so 'saml' and 'oidc' should not be defined"},
		"none with oidc":          {ssoModelOf(t, "none", []oidcModel{blankOIDC()}, nil), "sso_auth_type is set to 'none', so 'saml' and 'oidc' should not be defined"},
		"saml":                    {ssoModelOf(t, "saml", nil, []samlModel{blankSAML()}), ""},
		"saml with oidc":          {ssoModelOf(t, "saml", []oidcModel{blankOIDC()}, []samlModel{blankSAML()}), "sso_auth_type is set to 'saml', so 'oidc' should not be defined"},
		"saml without saml block": {ssoModelOf(t, "saml", nil, nil), "sso_auth_type is set to 'saml', so 'saml' should be defined"},
		"oidc":                    {ssoModelOf(t, "oidc", []oidcModel{blankOIDC()}, nil), ""},
		"oidc with saml":          {ssoModelOf(t, "oidc", []oidcModel{blankOIDC()}, []samlModel{blankSAML()}), "sso_auth_type is set to 'oidc', so 'saml' should not be defined"},
		"oidc without oidc block": {ssoModelOf(t, "oidc", nil, nil), "sso_auth_type is set to 'oidc', so 'oidc' should be defined"},
		"empty type":              {ssoModel{SSOAuthType: types.StringValue(""), OIDC: types.ListNull(types.ObjectType{AttrTypes: oidcAttrTypes}), SAML: types.ListNull(types.ObjectType{AttrTypes: samlAttrTypes})}, ""},
	} {
		err := validateSSO(tc.model)
		if tc.wantErr == "" {
			assert.NoError(t, err, name)
		} else {
			require.Error(t, err, name)
			assert.Contains(t, err.Error(), tc.wantErr, name)
		}
	}
	unknown := ssoModelOf(t, "saml", nil, nil)
	unknown.SSOAuthType = types.StringUnknown()
	assert.NoError(t, validateSSO(unknown))
}

func TestSSOModifyPlan(t *testing.T) {
	h := newSSOHarness(t, nil)
	modify := func(raw tftypes.Value, cfg map[string]tftypes.Value) *resource.ModifyPlanResponse {
		req := resource.ModifyPlanRequest{Plan: tfsdk.Plan{Schema: h.schema.Schema, Raw: raw}, Config: tfsdk.Config{Schema: h.schema.Schema, Raw: h.value(cfg)}}
		resp := &resource.ModifyPlanResponse{Plan: req.Plan}
		h.r.(resource.ResourceWithModifyPlan).ModifyPlan(context.Background(), req, resp)
		return resp
	}
	cfg := ssoConfig("saml", map[string]tftypes.Value{"saml": samlBlock(nil)})
	requireNoResourceDiags(t, modify(h.plan(cfg), cfg).Diagnostics)

	bad := ssoConfig("oidc", map[string]tftypes.Value{"saml": samlBlock(nil)})
	resp := modify(h.plan(bad), bad)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "so 'saml' should not be defined")

	requireNoResourceDiags(t, modify(tftypes.NewValue(h.objType, nil), cfg).Diagnostics)
}

func TestDomainValidator(t *testing.T) {
	invalid := func(value types.String) bool {
		resp := &validator.StringResponse{}
		domainValidator{}.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("domains"), ConfigValue: value}, resp)
		return resp.Diagnostics.HasError()
	}
	assert.False(t, invalid(types.StringValue("example.com")))
	assert.False(t, invalid(types.StringValue("sub.example.co.uk")))
	assert.False(t, invalid(types.StringNull()))
	assert.False(t, invalid(types.StringUnknown()))
	assert.True(t, invalid(types.StringValue("")))
	assert.True(t, invalid(types.StringValue("  ")))
	assert.True(t, invalid(types.StringValue("not a domain")))
	assert.True(t, invalid(types.StringValue("localhost")))
	assert.NotEmpty(t, domainValidator{}.Description(context.Background()))
	assert.NotEmpty(t, domainValidator{}.MarkdownDescription(context.Background()))
}

func setOf(t *testing.T, values ...string) types.Set {
	set, diags := types.SetValueFrom(context.Background(), types.StringType, values)
	require.False(t, diags.HasError())
	return set
}

func TestToOIDC(t *testing.T) {
	ctx := context.Background()
	oidc := oidcModel{
		IssuerURL: types.StringValue("https://issuer"), IdentityProviderCACertificate: types.StringValue("CA"), InsecureSkipTLSVerify: types.BoolValue(true),
		ClientID: types.StringValue("id"), ClientSecret: types.StringValue("secret"), CallbackURL: types.StringUnknown(), LogoutURL: types.StringValue("https://logout"),
		DefaultTeamIDs: setOf(t, "team1"), Scopes: setOf(t, "openid"), FirstName: types.StringValue("fn"), LastName: types.StringValue("ln"),
		Email: types.StringValue("em"), SpectroTeam: types.StringValue("grp"), UserInfoEndpoint: types.ListNull(types.ObjectType{AttrTypes: oidcUserInfoAttrTypes}),
	}

	t.Run("without user info endpoint", func(t *testing.T) {
		spec, err := toOIDC(ctx, oidc)
		require.NoError(t, err)
		assert.Equal(t, "https://issuer", spec.IssuerURL)
		assert.Equal(t, "id", spec.ClientID)
		assert.Equal(t, "secret", spec.ClientSecret)
		assert.Equal(t, "", spec.CallbackURL, "an unknown callback URL is sent empty")
		assert.Equal(t, "https://logout", spec.LogoutURL)
		assert.Equal(t, []string{"team1"}, spec.DefaultTeams)
		assert.Equal(t, []string{"openid"}, spec.Scopes)
		assert.True(t, spec.IsSsoEnabled)
		assert.True(t, spec.SyncSsoTeams)
		assert.Equal(t, "CA", spec.IssuerTLS.CaCertificateBase64)
		assert.True(t, *spec.IssuerTLS.InsecureSkipVerify)
		assert.Equal(t, models.V1TenantOidcClaims{Email: "em", FirstName: "fn", LastName: "ln", SpectroTeam: "grp"}, *spec.RequiredClaims)
		require.NotNil(t, spec.UserInfo)
		assert.False(t, *spec.UserInfo.UseUserInfo, "userinfo is disabled explicitly when the block is absent")
		assert.Nil(t, spec.UserInfo.Claims)
	})

	t.Run("with user info endpoint", func(t *testing.T) {
		withInfo := oidc
		var d = listOfMust(t, oidcUserInfoAttrTypes, []oidcUserInfoModel{{
			FirstName: types.StringValue("ufn"), LastName: types.StringValue("uln"), Email: types.StringNull(), SpectroTeam: types.StringValue("ugrp"),
		}})
		withInfo.UserInfoEndpoint = d
		spec, err := toOIDC(ctx, withInfo)
		require.NoError(t, err)
		assert.True(t, *spec.UserInfo.UseUserInfo)
		assert.Equal(t, models.V1TenantOidcClaims{FirstName: "ufn", LastName: "uln", SpectroTeam: "ugrp"}, *spec.UserInfo.Claims)
	})
}

func listOfMust[T any](t *testing.T, attrTypes map[string]attr.Type, elems []T) types.List {
	l, diags := listOf(context.Background(), attrTypes, elems)
	require.False(t, diags.HasError())
	return l
}

func TestToSAML(t *testing.T) {
	spec, err := toSAML(context.Background(), samlModel{
		ServiceProvider: types.StringValue("Okta"), IdentityProviderMeta: types.StringValue("<xml/>"), DefaultTeamIDs: setOf(t, "t1"),
		EnableSingleLogout: types.BoolValue(true), NameIDFormat: types.StringValue("fmt"),
		FirstName: types.StringValue("fn"), LastName: types.StringValue("ln"), Email: types.StringValue("em"), SpectroTeam: types.StringValue("st"),
	})
	require.NoError(t, err)
	assert.Equal(t, "Okta", spec.IdentityProvider)
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("<xml/>")), spec.FederationMetadata)
	assert.Equal(t, []string{"t1"}, spec.DefaultTeams)
	assert.True(t, spec.IsSingleLogoutEnabled)
	assert.True(t, spec.IsSsoEnabled)
	assert.True(t, spec.SyncSsoTeams)
	assert.Equal(t, "fmt", spec.NameIDFormat)
	require.Len(t, spec.Attributes, 4)
	mapped := map[string]string{}
	for _, a := range spec.Attributes {
		mapped[a.Name] = a.MappedAttribute
		assert.Equal(t, "urn:oasis:names:tc:SAML:2.0:attrname-format:unspecified", a.NameFormat)
	}
	assert.Equal(t, map[string]string{"FirstName": "fn", "LastName": "ln", "Email": "em", "SpectroTeam": "st"}, mapped)
}

func TestDomainsAndProviders(t *testing.T) {
	ctx := context.Background()
	assert.Equal(t, []string{"a.com"}, toDomains([]string{"a.com"}).Domains)
	assert.NotNil(t, toDomains(nil).Domains, "an empty domain list is sent as [], not null")

	enabled := toAuthProviders([]string{"github", "google"})
	assert.True(t, enabled.IsEnabled)
	assert.Equal(t, []string{"github", "google"}, enabled.SsoLogins)
	disabled := toAuthProviders(nil)
	assert.False(t, disabled.IsEnabled)
	assert.Equal(t, []string{""}, disabled.SsoLogins)

	prior := setOf(t, "keep.com")
	got, diags := flattenDomains(ctx, prior, &models.V1TenantDomains{Domains: []string{"a.com", "b.com"}})
	require.False(t, diags.HasError())
	assert.Len(t, got.Elements(), 2)
	got, _ = flattenDomains(ctx, prior, &models.V1TenantDomains{})
	assert.Equal(t, prior, got, "no domains in the response keeps state")
	got, _ = flattenDomains(ctx, prior, nil)
	assert.Equal(t, prior, got)

	got, _ = flattenAuthProviders(ctx, prior, &models.V1TenantSsoAuthProvidersEntity{SsoLogins: []string{"github"}})
	assert.Len(t, got.Elements(), 1)
	got, _ = flattenAuthProviders(ctx, prior, nil)
	assert.Equal(t, prior, got)
}

func TestResolveOIDCClientSecret(t *testing.T) {
	assert.Equal(t, "mine", resolveOIDCClientSecret("mine", ""))
	assert.Equal(t, "mine", resolveOIDCClientSecret("mine", "****"))
	assert.Equal(t, "new", resolveOIDCClientSecret("mine", "new"))
	assert.Equal(t, "api", resolveOIDCClientSecret("", "api"))
	assert.Equal(t, "", resolveOIDCClientSecret("", "****"))
	assert.Equal(t, "", resolveOIDCClientSecret("", ""))
}

func TestFlattenOidc(t *testing.T) {
	ctx := context.Background()
	useInfo, noInfo := true, false
	skip := true
	spec := func(info *models.V1OidcUserInfo) *models.V1TenantOidcClientSpec {
		return &models.V1TenantOidcClientSpec{
			CallbackURL: "https://cb", ClientID: "id", ClientSecret: "****", DefaultTeams: []string{"team1"}, IssuerURL: "https://issuer", LogoutURL: "https://logout",
			IssuerTLS:      &models.V1OidcIssuerTLS{CaCertificateBase64: base64.StdEncoding.EncodeToString([]byte("CA PEM")), InsecureSkipVerify: &skip},
			RequiredClaims: &models.V1TenantOidcClaims{Email: "em", FirstName: "fn", LastName: "ln", SpectroTeam: "grp"},
			Scopes:         []string{"openid"}, UserInfo: info,
		}
	}
	first := func(l types.List) oidcModel {
		o, ok, diags := firstElement[oidcModel](ctx, l)
		require.False(t, diags.HasError())
		require.True(t, ok)
		return o
	}
	prior := oidcModel{ClientSecret: types.StringValue("mine"), DefaultTeamIDs: types.SetNull(types.StringType), UserInfoEndpoint: types.ListNull(types.ObjectType{AttrTypes: oidcUserInfoAttrTypes})}

	t.Run("without user info", func(t *testing.T) {
		list, diags := flattenOidc(ctx, explicitEmpty{}, prior, spec(&models.V1OidcUserInfo{UseUserInfo: &noInfo}))
		require.False(t, diags.HasError())
		o := first(list)
		assert.Equal(t, "mine", o.ClientSecret.ValueString(), "a masked secret keeps the one in state")
		assert.Equal(t, "https://cb", o.CallbackURL.ValueString())
		assert.Equal(t, "https://logout", o.LogoutURL.ValueString())
		assert.Equal(t, "CA PEM", o.IdentityProviderCACertificate.ValueString())
		assert.True(t, o.InsecureSkipTLSVerify.ValueBool())
		assert.Equal(t, "em", o.Email.ValueString())
		assert.Len(t, o.DefaultTeamIDs.Elements(), 1)
		assert.Len(t, o.Scopes.Elements(), 1)
		assert.Empty(t, o.UserInfoEndpoint.Elements())
	})

	t.Run("with user info", func(t *testing.T) {
		list, _ := flattenOidc(ctx, explicitEmpty{}, prior, spec(&models.V1OidcUserInfo{UseUserInfo: &useInfo, Claims: &models.V1TenantOidcClaims{FirstName: "ufn", LastName: "uln", SpectroTeam: "ugrp"}}))
		info, ok, _ := firstElement[oidcUserInfoModel](ctx, first(list).UserInfoEndpoint)
		require.True(t, ok)
		assert.Equal(t, "ufn", info.FirstName.ValueString())
		assert.True(t, info.Email.IsNull(), "an empty email stays null")
	})

	t.Run("user info without claims", func(t *testing.T) {
		list, _ := flattenOidc(ctx, explicitEmpty{}, prior, spec(&models.V1OidcUserInfo{UseUserInfo: &useInfo}))
		info, ok, _ := firstElement[oidcUserInfoModel](ctx, first(list).UserInfoEndpoint)
		require.True(t, ok)
		assert.Equal(t, "", info.FirstName.ValueString())
	})

	t.Run("an empty email set explicitly stays empty", func(t *testing.T) {
		priorInfo := listOfMust(t, oidcUserInfoAttrTypes, []oidcUserInfoModel{{Email: types.StringValue("")}})
		p := prior
		p.UserInfoEndpoint = priorInfo
		list, _ := flattenOidc(ctx, explicitEmpty{"oidc.user_info_endpoint.email": true}, p, spec(&models.V1OidcUserInfo{UseUserInfo: &useInfo, Claims: &models.V1TenantOidcClaims{}}))
		info, _, _ := firstElement[oidcUserInfoModel](ctx, first(list).UserInfoEndpoint)
		assert.False(t, info.Email.IsNull())
	})

	t.Run("nothing optional in the response", func(t *testing.T) {
		list, diags := flattenOidc(ctx, explicitEmpty{}, prior, &models.V1TenantOidcClientSpec{})
		require.False(t, diags.HasError())
		o := first(list)
		assert.Equal(t, "mine", o.ClientSecret.ValueString())
		assert.Equal(t, "", o.IdentityProviderCACertificate.ValueString())
		assert.False(t, o.InsecureSkipTLSVerify.ValueBool())
		assert.Equal(t, "", o.Email.ValueString())
		assert.True(t, o.DefaultTeamIDs.IsNull())
	})
}

func TestFlattenSAML(t *testing.T) {
	ctx := context.Background()
	spec := &models.V1TenantSamlSpec{
		Issuer: "issuer", Certificate: "cert", IdentityProvider: "Okta", FederationMetadata: base64.StdEncoding.EncodeToString([]byte("<xml/>")),
		DefaultTeams: []string{"t1"}, IsSingleLogoutEnabled: true, SingleLogoutURL: "https://slo", EntityID: "entity", NameIDFormat: "fmt",
		AudienceURL: "https://login", ServiceProviderMetadata: "<sp/>",
		Attributes: []*models.V1TenantSamlSpecAttribute{
			nil,
			{Name: "FirstName", MappedAttribute: "fn"}, {Name: "LastName", MappedAttribute: "ln"},
			{Name: "Email", MappedAttribute: "em"}, {Name: "SpectroTeam", MappedAttribute: "st"},
		},
	}
	first := func(l types.List) samlModel {
		s, ok, diags := firstElement[samlModel](ctx, l)
		require.False(t, diags.HasError())
		require.True(t, ok)
		return s
	}
	prior := samlModel{DefaultTeamIDs: types.SetNull(types.StringType), FirstName: types.StringNull(), LastName: types.StringNull(), Email: types.StringNull(), SpectroTeam: types.StringNull()}

	list, diags := flattenSAML(ctx, explicitEmpty{}, prior, spec)
	require.False(t, diags.HasError())
	s := first(list)
	assert.Equal(t, "issuer", s.Issuer.ValueString())
	assert.Equal(t, "cert", s.Certificate.ValueString())
	assert.Equal(t, "Okta", s.ServiceProvider.ValueString())
	assert.Equal(t, "<xml/>", s.IdentityProviderMeta.ValueString())
	assert.True(t, s.EnableSingleLogout.ValueBool())
	assert.Equal(t, "https://slo", s.SingleLogoutURL.ValueString())
	assert.Equal(t, "entity", s.EntityID.ValueString())
	assert.Equal(t, "https://login", s.LoginURL.ValueString())
	assert.Equal(t, "<sp/>", s.ServiceProviderMetadata.ValueString())
	assert.Equal(t, "fn", s.FirstName.ValueString())
	assert.Equal(t, "ln", s.LastName.ValueString())
	assert.Equal(t, "em", s.Email.ValueString())
	assert.Equal(t, "st", s.SpectroTeam.ValueString())
	assert.Len(t, s.DefaultTeamIDs.Elements(), 1)

	t.Run("a claim missing from the response keeps state, or the default after an import", func(t *testing.T) {
		list, _ := flattenSAML(ctx, explicitEmpty{}, samlModel{FirstName: types.StringValue("mine"), DefaultTeamIDs: types.SetNull(types.StringType)}, &models.V1TenantSamlSpec{})
		s := first(list)
		assert.Equal(t, "mine", s.FirstName.ValueString())
		assert.Equal(t, "LastName", s.LastName.ValueString())
		assert.Equal(t, "Email", s.Email.ValueString())
		assert.Equal(t, "SpectroTeam", s.SpectroTeam.ValueString())
		assert.True(t, s.DefaultTeamIDs.IsNull())
	})
}

func TestSAMLFillUnknown(t *testing.T) {
	m := samlModel{Issuer: types.StringUnknown(), Certificate: types.StringValue("kept"), SingleLogoutURL: types.StringUnknown(), EntityID: types.StringUnknown(), LoginURL: types.StringUnknown(), ServiceProviderMetadata: types.StringUnknown()}
	assert.True(t, m.hasUnknownComputed())
	withSpec := m
	withSpec.fillUnknown(&models.V1TenantSamlSpec{Issuer: "i", Certificate: "c", EntityID: "e", AudienceURL: "l"})
	assert.Equal(t, "i", withSpec.Issuer.ValueString())
	assert.Equal(t, "kept", withSpec.Certificate.ValueString())
	assert.Equal(t, "e", withSpec.EntityID.ValueString())
	assert.False(t, withSpec.hasUnknownComputed())

	m.fillUnknown(nil)
	assert.True(t, m.Issuer.IsNull())
	assert.Equal(t, "kept", m.Certificate.ValueString())
	assert.False(t, m.hasUnknownComputed())
}

func TestSSOLifecycleNone(t *testing.T) {
	h := newSSOHarness(t, unitTestMockAPIClient)
	cfg := ssoConfig("none", map[string]tftypes.Value{"domains": setOfStrings("example.com"), "auth_providers": setOfStrings("github")})

	created := h.create(cfg)
	requireNoResourceDiags(t, created.Diagnostics)
	assert.Equal(t, "sso_settings", attrString(t, created.State, "id"))
	assert.Equal(t, []string{"example.com"}, attrStrings(t, created.State, "domains"))

	// Read refreshes the domains from Palette; the mock serves example.com.
	state := ssoState(h, ssoConfig("none", map[string]tftypes.Value{"domains": setOfStrings("old.example.com"), "auth_providers": setOfStrings("github")}))
	read := h.read(state)
	requireNoResourceDiags(t, read.Diagnostics)
	assert.Equal(t, []string{"example.com"}, attrStrings(t, read.State, "domains"))
	assert.Empty(t, attrStrings(t, read.State, "auth_providers"), "the mock reports no provider")

	// Update to no domains and no providers sends the removal.
	updated := h.update(ssoConfig("none", nil), state)
	requireNoResourceDiags(t, updated.Diagnostics)
	assert.True(t, attrIsNull(t, updated.State, "domains"))

	requireNoResourceDiags(t, h.delete(state).Diagnostics)
}

func TestSSOLifecycleOIDC(t *testing.T) {
	h := newSSOHarness(t, unitTestMockAPIClient)
	cfg := ssoConfig("oidc", map[string]tftypes.Value{"oidc": oidcBlock(nil)})

	created := h.create(cfg)
	requireNoResourceDiags(t, created.Diagnostics)
	oidc, ok := blockOf[oidcModel](t, created.State, "oidc")
	require.True(t, ok)
	assert.False(t, oidc.CallbackURL.IsUnknown(), "the computed URLs are known after create")
	assert.Equal(t, "secret", oidc.ClientSecret.ValueString())

	// The mock serves an empty OIDC configuration: the secret is kept from state, other values come from Palette.
	read := h.read(ssoState(h, cfg))
	requireNoResourceDiags(t, read.Diagnostics)
	oidc, ok = blockOf[oidcModel](t, read.State, "oidc")
	require.True(t, ok)
	assert.Equal(t, "secret", oidc.ClientSecret.ValueString())
	assert.Equal(t, "", oidc.IssuerURL.ValueString())

	// Switching to SAML.
	samlCfg := ssoConfig("saml", map[string]tftypes.Value{"saml": samlBlock(nil)})
	updated := h.update(samlCfg, ssoState(h, cfg))
	requireNoResourceDiags(t, updated.Diagnostics)
	saml, ok := blockOf[samlModel](t, updated.State, "saml")
	require.True(t, ok)
	assert.False(t, saml.Issuer.IsUnknown())
	assert.False(t, saml.ServiceProviderMetadata.IsUnknown())
}

func TestSSOReadSAMLAndOIDCFromPalette(t *testing.T) {
	h := newSSOHarness(t, unitTestMockAPIClient)
	read := h.read(ssoState(h, ssoConfig("saml", map[string]tftypes.Value{"saml": samlBlock(map[string]tftypes.Value{"issuer": strVal("i"), "certificate": strVal("c"), "single_logout_url": strVal("s"), "entity_id": strVal("e"), "login_url": strVal("l"), "service_provider_metadata": strVal("m")})})))
	requireNoResourceDiags(t, read.Diagnostics)
	saml, ok := blockOf[samlModel](t, read.State, "saml")
	require.True(t, ok)
	assert.Equal(t, "FirstName", saml.FirstName.ValueString(), "the claims keep the values of state")
	assert.Empty(t, attrStrings(t, read.State, "domains"))
}

func TestSSOCrossPlaneAndEmptyID(t *testing.T) {
	h := newSSOHarness(t, unitTestMockAPIClient)
	resp := h.read(h.value(map[string]tftypes.Value{"id": strVal("test-tenant-uid"), "sso_auth_type": strVal("none")}))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a resource of another provider is removed")
}

func TestSSOAPIErrors(t *testing.T) {
	h := newSSOHarness(t, unitTestMockAPINegativeClient)

	// Disabling the SSO reads the configuration first, and the SDK client dereferences the response before it
	// checks the error: its failure cannot be tested.
	for name, cfg := range map[string]map[string]tftypes.Value{
		"saml": ssoConfig("saml", map[string]tftypes.Value{"saml": samlBlock(nil)}),
		"oidc": ssoConfig("oidc", map[string]tftypes.Value{"oidc": oidcBlock(nil)}),
	} {
		resp := h.create(cfg)
		require.True(t, resp.Diagnostics.HasError(), name)
		assert.True(t, resp.State.Raw.IsNull(), name)

		state := ssoState(h, cfg)
		upd := h.update(cfg, state)
		require.True(t, upd.Diagnostics.HasError(), name)
		assert.True(t, upd.State.Raw.Equal(state), name+": the prior state is kept")
	}
}

func TestSSOImport(t *testing.T) {
	h := newSSOHarness(t, unitTestMockAPIClient)

	t.Run("invalid ID format", func(t *testing.T) {
		for _, id := range []string{"test-tenant-uid", "test-tenant-uid:none", "a:b:saml"} {
			resp := h.importState(id)
			require.True(t, resp.Diagnostics.HasError(), id)
			assert.Contains(t, resp.Diagnostics[0].Summary(), "invalid import ID format")
		}
	})
	t.Run("another tenant", func(t *testing.T) {
		resp := h.importState("not-the-tenant:saml")
		require.True(t, resp.Diagnostics.HasError())
	})
	t.Run("tenant UID", func(t *testing.T) {
		for _, authType := range []string{"saml", "oidc"} {
			resp := h.importState("test-tenant-uid:" + authType)
			requireNoResourceDiags(t, resp.Diagnostics)
			assert.Equal(t, authType, attrString(t, resp.State, "sso_auth_type"))
			assert.Equal(t, "sso_settings", attrString(t, resp.State, "id"))
			assert.Equal(t, []string{"example.com"}, attrStrings(t, resp.State, "domains"))
			// Nothing configured in Palette stays null so an imported state plans no change.
			assert.True(t, attrIsNull(t, resp.State, "auth_providers"))
		}
	})
	t.Run("API error", func(t *testing.T) {
		hn := newSSOHarness(t, unitTestMockAPINegativeClient)
		require.True(t, hn.importState("not-the-tenant:saml").Diagnostics.HasError())
	})
}
