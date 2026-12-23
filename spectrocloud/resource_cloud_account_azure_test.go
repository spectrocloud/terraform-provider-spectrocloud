package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/terraform-provider-spectrocloud/tests/mockApiServer/routes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newAzureAccountHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewCloudAccountAzureResource(), meta)
}

func azureAccountConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	config := map[string]tftypes.Value{
		"name": strVal("azure-account"), "context": strVal("project"), "azure_tenant_id": strVal("tenant-id"),
		"azure_client_id": strVal("client-id"), "azure_client_secret": strVal("client-secret"),
		"identity_type": strVal("ServicePrincipal"), "disable_properties_request": boolVal(false), "cloud": strVal("AzurePublicCloud"),
		"private_cloud_gateway_id": strVal("test-pcg-id"),
	}
	for k, v := range extra {
		config[k] = v
	}
	return config
}

func azureModel(h *resourceHarness, config map[string]tftypes.Value) cloudAccountAzureResourceModel {
	var m cloudAccountAzureResourceModel
	require.False(h.t, h.tfState(h.value(config)).Get(context.Background(), &m).HasError())
	return m
}

func azureAccountState(h *resourceHarness, extra map[string]tftypes.Value) tftypes.Value {
	attrs := azureAccountConfig(map[string]tftypes.Value{
		"id": strVal("azure-account-uid"), "azure_client_id": strVal("client-id-old"), "azure_client_secret": strVal("secret-old"),
		"management_identity_resource_id": strVal(""),
	})
	for k, v := range extra {
		attrs[k] = v
	}
	return h.value(attrs)
}

func TestAzureAccountSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewCloudAccountAzureResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_cloudaccount_azure", meta.TypeName)

	attrs := newAzureAccountHarness(t, nil).schema.Schema.Attributes
	assert.True(t, attrs["azure_client_secret"].IsSensitive())
	assert.True(t, attrs["management_identity_resource_id"].IsComputed())
	assert.False(t, attrs["management_identity_resource_id"].IsOptional())
}

// PCP-3804 puts converting an existing service-principal account to managed identity
// authentication out of scope, so changing identity_type must replace the resource.
func TestAzureAccountIdentityTypeForcesReplacement(t *testing.T) {
	h := newAzureAccountHarness(t, nil)
	attr, ok := h.schema.Schema.Attributes["identity_type"].(schema.StringAttribute)
	require.True(t, ok)

	replaced := func(from, to string) bool {
		req := planmodifier.StringRequest{
			PlanValue: types.StringValue(to), StateValue: types.StringValue(from), ConfigValue: types.StringValue(to),
			Plan:  tfsdk.Plan{Schema: h.schema.Schema, Raw: h.value(azureAccountConfig(nil))},
			State: tfsdk.State{Schema: h.schema.Schema, Raw: azureAccountState(h, nil)},
		}
		resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}
		for _, m := range attr.PlanModifiers {
			m.PlanModifyString(context.Background(), req, resp)
		}
		return resp.RequiresReplace
	}
	assert.True(t, replaced("ServicePrincipal", "UserAssignedMSI"))
	assert.False(t, replaced("ServicePrincipal", "ServicePrincipal"))
}

func TestAzureAccountEntity(t *testing.T) {
	h := newAzureAccountHarness(t, nil)

	t.Run("service principal", func(t *testing.T) {
		account := azureAccountEntity("uid-1", azureModel(h, azureAccountConfig(map[string]tftypes.Value{"tenant_name": strVal("tenant")})))
		assert.Equal(t, "azure-account", account.Metadata.Name)
		assert.Equal(t, "uid-1", account.Metadata.UID)
		assert.Equal(t, map[string]string{"scope": "project", OverlordUID: "test-pcg-id"}, account.Metadata.Annotations)
		assert.Equal(t, "client-id", *account.Spec.ClientID)
		assert.Equal(t, "tenant-id", *account.Spec.TenantID)
		assert.Equal(t, "tenant", account.Spec.TenantName)
		assert.Equal(t, "ServicePrincipal", *account.Spec.IdentityType)
		assert.Equal(t, "AzurePublicCloud", *account.Spec.AzureEnvironment)
		require.NotNil(t, account.Spec.ClientSecret)
		assert.Equal(t, "client-secret", *account.Spec.ClientSecret)
		assert.False(t, account.Spec.Settings.DisablePropertiesRequest)
		assert.Nil(t, account.Spec.TLS)
	})

	// A UserAssignedMSI account with no azure_client_secret must send a nil ClientSecret
	// (omitted from the request), not a pointer to an empty string.
	t.Run("managed identity omits the client secret", func(t *testing.T) {
		account := azureAccountEntity("", azureModel(h, azureAccountConfig(map[string]tftypes.Value{
			"identity_type": strVal("UserAssignedMSI"), "azure_client_secret": tftypes.NewValue(tftypes.String, nil),
		})))
		assert.Equal(t, "UserAssignedMSI", *account.Spec.IdentityType)
		assert.Nil(t, account.Spec.ClientSecret)
	})

	t.Run("tls certificate", func(t *testing.T) {
		account := azureAccountEntity("", azureModel(h, azureAccountConfig(map[string]tftypes.Value{
			"cloud": strVal("AzureUSSecretCloud"), "tls_cert": strVal("cert-data"), "disable_properties_request": boolVal(true),
		})))
		assert.Equal(t, "cert-data", account.Spec.TLS.Cert)
		assert.True(t, account.Spec.Settings.DisablePropertiesRequest)
	})
}

func TestValidateAzureAccountIdentityType(t *testing.T) {
	for _, tt := range []struct {
		name, identityType, secret string
		wantErr                    bool
	}{
		{"service principal with secret", "ServicePrincipal", "s", false},
		{"service principal without secret", "ServicePrincipal", "", true},
		{"unset identity type without secret", "", "", true},
		{"managed identity without secret", "UserAssignedMSI", "", false},
		{"managed identity with secret", "UserAssignedMSI", "s", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := validateAzureAccountIdentityType(tt.identityType, tt.secret)
			assert.Equal(t, tt.wantErr, err != nil)
		})
	}
}

func TestAzureAccountModifyPlan(t *testing.T) {
	h := newAzureAccountHarness(t, nil)
	r := NewCloudAccountAzureResource().(resource.ResourceWithModifyPlan)
	run := func(plan tftypes.Value) *resource.ModifyPlanResponse {
		p := tfsdk.Plan{Schema: h.schema.Schema, Raw: plan}
		resp := &resource.ModifyPlanResponse{Plan: p}
		r.ModifyPlan(context.Background(), resource.ModifyPlanRequest{Plan: p}, resp)
		return resp
	}

	assert.False(t, run(h.value(azureAccountConfig(nil))).Diagnostics.HasError())

	noSecret := run(h.value(azureAccountConfig(map[string]tftypes.Value{"azure_client_secret": tftypes.NewValue(tftypes.String, nil)})))
	require.True(t, noSecret.Diagnostics.HasError())
	assert.Contains(t, noSecret.Diagnostics[0].Summary(), "`azure_client_secret` is required when `identity_type` is `ServicePrincipal`")

	assert.False(t, run(h.value(azureAccountConfig(map[string]tftypes.Value{
		"identity_type": strVal("UserAssignedMSI"), "azure_client_secret": tftypes.NewValue(tftypes.String, nil),
	}))).Diagnostics.HasError(), "a managed identity needs no secret")

	assert.False(t, run(h.value(azureAccountConfig(map[string]tftypes.Value{
		"azure_client_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
	}))).Diagnostics.HasError(), "a secret that is not known yet is not checked")

	assert.False(t, run(tftypes.NewValue(h.objType, nil)).Diagnostics.HasError(), "nothing is checked on destroy")
}

func TestValidateTlsCertConfiguration(t *testing.T) {
	for _, tt := range []struct {
		name, cloud, tlsCert, errorMsg string
		wantErr                        bool
	}{
		{"secret cloud with tls_cert", "AzureUSSecretCloud", "cert", "", false},
		{"secret cloud without tls_cert", "AzureUSSecretCloud", "", "", false},
		{"public cloud without tls_cert", "AzurePublicCloud", "", "", false},
		{"public cloud with tls_cert", "AzurePublicCloud", "cert", "tls_cert can only be set when cloud is 'AzureUSSecretCloud', but cloud is set to 'AzurePublicCloud'", true},
		{"government cloud with tls_cert", "AzureUSGovernmentCloud", "cert", "tls_cert can only be set when cloud is 'AzureUSSecretCloud', but cloud is set to 'AzureUSGovernmentCloud'", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := validateTlsCertConfiguration(tt.cloud, tt.tlsCert)
			if tt.wantErr {
				require.Error(t, err)
				assert.Equal(t, tt.errorMsg, err.Error())
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestAzureAccountCreate(t *testing.T) {
	h := newAzureAccountHarness(t, unitTestMockAPIClient)
	resp := h.create(azureAccountConfig(nil))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.NotEmpty(t, attrString(t, resp.State, "id"))
	assert.Equal(t, "client-secret", attrString(t, resp.State, "azure_client_secret"))
	assert.Equal(t, "", attrString(t, resp.State, "management_identity_resource_id"), "it is known after create")
}

// Create drives the managed identity validation branch (overlord-scoped) of the client.
func TestAzureAccountCreateManagedIdentity(t *testing.T) {
	h := newAzureAccountHarness(t, unitTestMockAPIClient)
	resp := h.create(azureAccountConfig(map[string]tftypes.Value{
		"name": strVal("test-msi-account"), "azure_client_id": strVal("msi-client-id"), "identity_type": strVal("UserAssignedMSI"),
		"azure_client_secret": tftypes.NewValue(tftypes.String, nil),
	}))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.NotEmpty(t, attrString(t, resp.State, "id"))
}

func TestAzureAccountCreateErrors(t *testing.T) {
	neg := newAzureAccountHarness(t, unitTestMockAPINegativeClient)
	resp := neg.create(azureAccountConfig(nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())

	h := newAzureAccountHarness(t, unitTestMockAPIClient)
	badTLS := h.create(azureAccountConfig(map[string]tftypes.Value{"tls_cert": strVal("cert")}))
	require.True(t, badTLS.Diagnostics.HasError())
	assert.Contains(t, badTLS.Diagnostics[0].Summary(), "tls_cert can only be set when cloud is 'AzureUSSecretCloud'")
	assert.True(t, badTLS.State.Raw.IsNull())
}

func TestAzureAccountRead(t *testing.T) {
	h := newAzureAccountHarness(t, unitTestMockAPIClient)
	resp := h.read(azureAccountState(h, map[string]tftypes.Value{"id": strVal("test-azure-account-id-1")}))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-azure-account-1", attrString(t, resp.State, "name"))
	assert.Equal(t, "tenant-id", attrString(t, resp.State, "azure_tenant_id"))
	assert.Equal(t, "test-client-id", attrString(t, resp.State, "azure_client_id"))
	assert.Equal(t, "ServicePrincipal", attrString(t, resp.State, "identity_type"), "accounts without an identity type are service principals")
	assert.Equal(t, "secret-old", attrString(t, resp.State, "azure_client_secret"), "the API never returns the secret")
}

func TestAzureAccountReadManagedIdentity(t *testing.T) {
	h := newAzureAccountHarness(t, unitTestMockAPIClient)
	resp := h.read(azureAccountState(h, map[string]tftypes.Value{"id": strVal(routes.AzureMSIAccountUID)}))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "UserAssignedMSI", attrString(t, resp.State, "identity_type"))
	assert.Equal(t, "test-managed-identity-resource-id", attrString(t, resp.State, "management_identity_resource_id"))
}

func TestRefreshAzureAccount(t *testing.T) {
	h := newAzureAccountHarness(t, nil)
	clientID, tenantID := "client", "tenant"

	t.Run("no identity type means service principal", func(t *testing.T) {
		state := azureModel(h, azureAccountConfig(nil))
		refreshAzureAccount(&state, &models.V1AzureAccount{
			Metadata: &models.V1ObjectMeta{Name: "acc", Annotations: map[string]string{}},
			Spec:     &models.V1AzureCloudAccount{ClientID: &clientID, TenantID: &tenantID, Settings: &models.V1CloudAccountSettings{}},
		}, explicitEmpty{})
		assert.Equal(t, "ServicePrincipal", state.IdentityType.ValueString())
		assert.Equal(t, "", state.ManagementIdentityResourceID.ValueString())
		assert.Equal(t, "project", state.Context.ValueString(), "the context stays when Palette sends no scope")
		assert.Equal(t, "", state.PrivateCloudGatewayID.ValueString(), "a gateway Palette no longer reports is drift")
	})

	t.Run("an unset optional attribute stays null", func(t *testing.T) {
		state := azureModel(h, azureAccountConfig(map[string]tftypes.Value{"private_cloud_gateway_id": tftypes.NewValue(tftypes.String, nil)}))
		refreshAzureAccount(&state, &models.V1AzureAccount{
			Metadata: &models.V1ObjectMeta{Name: "acc", Annotations: map[string]string{OverlordUID: ""}},
			Spec:     &models.V1AzureCloudAccount{ClientID: &clientID, TenantID: &tenantID},
		}, explicitEmpty{})
		assert.True(t, state.PrivateCloudGatewayID.IsNull())
		assert.True(t, state.TenantName.IsNull())
		assert.True(t, state.TLSCert.IsNull())
	})

	t.Run("tls certificate and environment", func(t *testing.T) {
		state := azureModel(h, azureAccountConfig(nil))
		env := "AzureUSSecretCloud"
		refreshAzureAccount(&state, &models.V1AzureAccount{
			Metadata: &models.V1ObjectMeta{Name: "acc", Annotations: map[string]string{"scope": "tenant"}},
			Spec: &models.V1AzureCloudAccount{ClientID: &clientID, TenantID: &tenantID, AzureEnvironment: &env, TenantName: "name",
				TLS: &models.V1AzureSecretTLSConfig{Cert: "cert"}, Settings: &models.V1CloudAccountSettings{DisablePropertiesRequest: true}},
		}, explicitEmpty{})
		assert.Equal(t, "tenant", state.Context.ValueString())
		assert.Equal(t, env, state.Cloud.ValueString())
		assert.Equal(t, "cert", state.TLSCert.ValueString())
		assert.Equal(t, "name", state.TenantName.ValueString())
		assert.True(t, state.DisablePropertiesRequest.ValueBool())
	})
}

// PLT-2558: when Palette rejects an update, state must keep the values from before the
// apply. Palette never returns azure_client_secret, so refresh cannot correct it.
func TestAzureAccountUpdateFailureKeepsPriorState(t *testing.T) {
	h := newAzureAccountHarness(t, unitTestMockAPINegativeClient)
	state := azureAccountState(h, nil)
	upd := h.update(azureAccountConfig(map[string]tftypes.Value{
		"azure_client_id": strVal("client-id-new"), "azure_client_secret": strVal("secret-new"), "management_identity_resource_id": strVal(""),
	}), state)
	require.True(t, upd.Diagnostics.HasError(), "the negative mock rejects the update")
	assert.Equal(t, "secret-old", attrString(t, upd.State, "azure_client_secret"))
	assert.Equal(t, "client-id-old", attrString(t, upd.State, "azure_client_id"))
	assert.Equal(t, "azure-account-uid", attrString(t, upd.State, "id"))
}

func TestAzureAccountUpdateSuccessSavesNewState(t *testing.T) {
	h := newAzureAccountHarness(t, unitTestMockAPIClient)
	upd := h.update(azureAccountConfig(map[string]tftypes.Value{
		"azure_client_secret": strVal("secret-new"), "management_identity_resource_id": strVal(""),
	}), azureAccountState(h, nil))
	requireNoResourceDiags(t, upd.Diagnostics)
	assert.Equal(t, "secret-new", attrString(t, upd.State, "azure_client_secret"))
	assert.Equal(t, "azure-account-uid", attrString(t, upd.State, "id"))
}

func TestAzureAccountUpdateInvalidTLS(t *testing.T) {
	h := newAzureAccountHarness(t, unitTestMockAPIClient)
	upd := h.update(azureAccountConfig(map[string]tftypes.Value{"tls_cert": strVal("cert"), "management_identity_resource_id": strVal("")}), azureAccountState(h, nil))
	require.True(t, upd.Diagnostics.HasError())
	assert.Contains(t, upd.Diagnostics[0].Summary(), "tls_cert can only be set")
}

func TestAzureAccountDeleteAndImport(t *testing.T) {
	h := newAzureAccountHarness(t, unitTestMockAPIClient)
	requireNoResourceDiags(t, h.delete(azureAccountState(h, nil)).Diagnostics)

	ok := h.importState("test-import-acc-id:project")
	requireNoResourceDiags(t, ok.Diagnostics)
	assert.Equal(t, "test-import-acc-id", attrString(t, ok.State, "id"))

	for _, bad := range []string{"", "no-colon", "id:staging"} {
		assert.True(t, h.importState(bad).Diagnostics.HasError(), "import ID %q must be rejected", bad)
	}
}
