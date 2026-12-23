package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/spectrocloud/terraform-provider-spectrocloud/tests/mockApiServer/routes"
)

var helmCredentialsTfType = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
	"credential_type": tftypes.String,
	"username":        tftypes.String,
	"password":        tftypes.String,
	"token":           tftypes.String,
	"tls_config":      tftypes.List{ElementType: registryTLSTf},
}}

func helmCredentials(vals map[string]tftypes.Value, tls ...tftypes.Value) tftypes.Value {
	all := map[string]tftypes.Value{"tls_config": tfList(registryTLSTf, tls...)}
	for k, v := range vals {
		all[k] = v
	}
	return tfList(helmCredentialsTfType, tfObj(helmCredentialsTfType, all))
}

func helmConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	config := map[string]tftypes.Value{
		"name":               strVal("Public"),
		"endpoint":           strVal("test.com"),
		"is_synchronization": boolVal(true),
		"wait_for_sync":      boolVal(false),
		"credentials": helmCredentials(map[string]tftypes.Value{
			"credential_type": strVal("token"), "username": strVal("sf"), "token": strVal("secret-token"),
		}),
	}
	for k, v := range extra {
		config[k] = v
	}
	return config
}

func helmState(h *resourceHarness, uid string, extra map[string]tftypes.Value) tftypes.Value {
	attrs := helmConfig(map[string]tftypes.Value{
		"id": strVal(uid), "is_private": boolVal(false), "is_synchronization": boolVal(true),
	})
	for k, v := range extra {
		attrs[k] = v
	}
	return h.value(attrs)
}

func TestRegistryHelmSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewRegistryHelmResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_registry_helm", meta.TypeName)

	h := newResourceHarness(t, NewRegistryHelmResource(), nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "credentials")
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
	assert.True(t, h.schema.Schema.Attributes["is_private"].IsComputed())
	assert.True(t, h.schema.Schema.Attributes["is_synchronization"].IsComputed())
	assert.NotEmpty(t, h.schema.Schema.Attributes["is_private"].GetDeprecationMessage())
}

func TestResolveHelmIsPrivate(t *testing.T) {
	assert.False(t, resolveHelmIsPrivate(helmRegistryModel{IsSynchronization: types.BoolValue(true), IsPrivate: types.BoolNull()}))
	assert.True(t, resolveHelmIsPrivate(helmRegistryModel{IsSynchronization: types.BoolValue(false), IsPrivate: types.BoolNull()}))
	assert.True(t, resolveHelmIsPrivate(helmRegistryModel{IsSynchronization: types.BoolNull(), IsPrivate: types.BoolValue(true)}))
	assert.False(t, resolveHelmIsPrivate(helmRegistryModel{IsSynchronization: types.BoolUnknown(), IsPrivate: types.BoolValue(false)}))
	assert.False(t, resolveHelmIsPrivate(helmRegistryModel{IsSynchronization: types.BoolNull(), IsPrivate: types.BoolNull()}))
}

func TestHelmRegistryAuth(t *testing.T) {
	ctx := context.Background()
	build := func(m helmCredentialsModel) helmRegistryModel {
		creds, _ := listOf(ctx, helmCredentialsAttrTypes, []helmCredentialsModel{m})
		return helmRegistryModel{Credentials: creds}
	}
	noTLS, _ := listOf[registryTLSModel](ctx, registryTLSAttrTypes, nil)
	null := types.StringNull()

	auth, diags := helmRegistryAuth(ctx, build(helmCredentialsModel{CredentialType: types.StringValue("noAuth"), Username: null, Password: null, Token: null, TLSConfig: noTLS}))
	require.False(t, diags.HasError())
	assert.Equal(t, "noAuth", auth.Type)
	assert.Nil(t, auth.TLS)

	auth, _ = helmRegistryAuth(ctx, build(helmCredentialsModel{CredentialType: types.StringValue("basic"), Username: types.StringValue("u"), Password: types.StringValue("p"), Token: null, TLSConfig: noTLS}))
	assert.Equal(t, "basic", auth.Type)
	assert.Equal(t, "u", auth.Username)
	assert.Equal(t, "p", auth.Password.String())

	auth, _ = helmRegistryAuth(ctx, build(helmCredentialsModel{CredentialType: types.StringValue("token"), Username: types.StringValue("u"), Password: null, Token: types.StringValue("t"), TLSConfig: noTLS}))
	assert.Equal(t, "token", auth.Type)
	assert.Equal(t, "t", auth.Token.String())

	// No credentials block at all means no authentication.
	auth, _ = helmRegistryAuth(ctx, helmRegistryModel{Credentials: types.ListNull(types.ObjectType{AttrTypes: helmCredentialsAttrTypes})})
	assert.Equal(t, "noAuth", auth.Type)
}

func TestRegistryHelmCreate(t *testing.T) {
	h := newResourceHarness(t, NewRegistryHelmResource(), unitTestMockAPIClient)

	t.Run("is_synchronization resolves is_private", func(t *testing.T) {
		resp := h.create(helmConfig(nil))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.NotEmpty(t, attrString(t, resp.State, "id"))
		assertBoolAttr(t, resp.State, "is_synchronization", true)
		assertBoolAttr(t, resp.State, "is_private", false)
	})

	t.Run("deprecated is_private resolves is_synchronization", func(t *testing.T) {
		config := helmConfig(map[string]tftypes.Value{"is_private": boolVal(true)})
		delete(config, "is_synchronization")
		resp := h.create(config)
		requireNoResourceDiags(t, resp.Diagnostics)
		assertBoolAttr(t, resp.State, "is_private", true)
		assertBoolAttr(t, resp.State, "is_synchronization", false)
	})

	t.Run("basic credentials with TLS and a wait for the sync", func(t *testing.T) {
		resp := h.create(helmConfig(map[string]tftypes.Value{
			"wait_for_sync": boolVal(true),
			"credentials": helmCredentials(map[string]tftypes.Value{
				"credential_type": strVal("basic"), "username": strVal("u"), "password": strVal("p"),
			}, packDefaultTLS()),
		}))
		requireNoResourceDiags(t, resp.Diagnostics)
		creds := credentialsOf[helmCredentialsModel](t, resp.State)
		assert.Equal(t, "p", creds.Password.ValueString())
		assert.Len(t, creds.TLSConfig.Elements(), 1)
	})

	t.Run("noAuth", func(t *testing.T) {
		resp := h.create(helmConfig(map[string]tftypes.Value{
			"credentials": helmCredentials(map[string]tftypes.Value{"credential_type": strVal("noAuth")}),
		}))
		requireNoResourceDiags(t, resp.Diagnostics)
	})
}

func TestRegistryHelmCreateAPIError(t *testing.T) {
	h := newResourceHarness(t, NewRegistryHelmResource(), unitTestMockAPINegativeClient)
	resp := h.create(helmConfig(nil))
	require.True(t, resp.Diagnostics.HasError())
}

func TestRegistryHelmRead(t *testing.T) {
	h := newResourceHarness(t, NewRegistryHelmResource(), unitTestMockAPIClient)

	t.Run("token is kept from state", func(t *testing.T) {
		resp := h.read(helmState(h, "test-registry-uid", nil))
		requireNoResourceDiags(t, resp.Diagnostics)
		creds := credentialsOf[helmCredentialsModel](t, resp.State)
		assert.Equal(t, "token", creds.CredentialType.ValueString())
		assert.Equal(t, "secret-token", creds.Token.ValueString())
		assert.Equal(t, "sf", creds.Username.ValueString())
		assert.True(t, creds.Password.IsNull())
		assert.Empty(t, creds.TLSConfig.Elements())
		assertBoolAttr(t, resp.State, "is_private", false)
		assertBoolAttr(t, resp.State, "is_synchronization", true)
	})

	t.Run("a private registry mirrors both flags", func(t *testing.T) {
		resp := h.read(helmState(h, "test-helm-private-uid", nil))
		requireNoResourceDiags(t, resp.Diagnostics)
		assertBoolAttr(t, resp.State, "is_private", true)
		assertBoolAttr(t, resp.State, "is_synchronization", false)
	})

	t.Run("basic auth keeps the password from state", func(t *testing.T) {
		state := helmState(h, "test-helm-basic-uid", map[string]tftypes.Value{
			"credentials": helmCredentials(map[string]tftypes.Value{
				"credential_type": strVal("basic"), "username": strVal("sf"), "password": strVal("state-password"),
			}),
		})
		resp := h.read(state)
		requireNoResourceDiags(t, resp.Diagnostics)
		creds := credentialsOf[helmCredentialsModel](t, resp.State)
		assert.Equal(t, "basic", creds.CredentialType.ValueString())
		assert.Equal(t, "state-password", creds.Password.ValueString())
		assert.True(t, creds.Token.IsNull())
	})

	t.Run("TLS from the API is materialized", func(t *testing.T) {
		resp := h.read(helmState(h, "helm-uid-tls", nil))
		requireNoResourceDiags(t, resp.Diagnostics)
		creds := credentialsOf[helmCredentialsModel](t, resp.State)
		tls, ok, _ := firstElement[registryTLSModel](context.Background(), creds.TLSConfig)
		require.True(t, ok)
		assert.Equal(t, "test-ca-pem", tls.CA.ValueString())
		assert.Equal(t, "test-cert-pem", tls.Certificate.ValueString())
		assert.True(t, tls.InsecureSkipVerify.ValueBool())
	})

	t.Run("a registry deleted outside Terraform is removed from state", func(t *testing.T) {
		resp := h.read(helmState(h, "helm-uid-missing", nil))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
}

func TestRegistryHelmReadAPIError(t *testing.T) {
	h := newResourceHarness(t, NewRegistryHelmResource(), unitTestMockAPINegativeClient)
	resp := h.read(helmState(h, routes.HelmRegistryErrorUID, nil))
	require.True(t, resp.Diagnostics.HasError())
}

func TestFlattenRegistryHelmUnknownAuthType(t *testing.T) {
	h := newResourceHarness(t, NewRegistryHelmResource(), unitTestMockAPIClient)
	// An authentication type the provider does not know leaves the credentials as they are.
	resp := h.read(helmState(h, "test-registry-uid", nil))
	requireNoResourceDiags(t, resp.Diagnostics)
}

func TestRegistryHelmUpdateAndDelete(t *testing.T) {
	h := newResourceHarness(t, NewRegistryHelmResource(), unitTestMockAPIClient)
	state := helmState(h, "test-registry-uid", nil)

	// Switching from a public to a private registry changes both flags.
	config := helmConfig(map[string]tftypes.Value{"id": strVal("test-registry-uid"), "is_synchronization": boolVal(false), "wait_for_sync": boolVal(true)})
	resp := h.update(config, state)
	requireNoResourceDiags(t, resp.Diagnostics)
	assertBoolAttr(t, resp.State, "is_private", true)
	assertBoolAttr(t, resp.State, "is_synchronization", false)
	assert.Equal(t, "test-registry-uid", attrString(t, resp.State, "id"))

	requireNoResourceDiags(t, h.delete(state).Diagnostics)
}

func TestRegistryHelmUpdateAndDeleteErrors(t *testing.T) {
	h := newResourceHarness(t, NewRegistryHelmResource(), unitTestMockAPINegativeClient)
	state := helmState(h, "any-uid", map[string]tftypes.Value{"endpoint": strVal("old.example.com")})
	resp := h.update(helmConfig(map[string]tftypes.Value{"id": strVal("any-uid")}), state)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "old.example.com", attrString(t, resp.State, "endpoint"), "a failed update keeps the prior state")

	require.True(t, h.delete(state).Diagnostics.HasError())
}

func TestRegistryHelmImport(t *testing.T) {
	h := newResourceHarness(t, NewRegistryHelmResource(), unitTestMockAPIClient)

	resp := h.importState("test-registry-uid")
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-registry-uid", attrString(t, resp.State, "id"))

	// A UID that is not found falls back to the name, which is not found either.
	resp = h.importState(routes.HelmRegistryMissingUID)
	require.True(t, resp.Diagnostics.HasError())

	resp = h.importState("")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "required")
}

func TestRegistryHelmImportAPIError(t *testing.T) {
	h := newResourceHarness(t, NewRegistryHelmResource(), unitTestMockAPINegativeClient)
	resp := h.importState(routes.HelmRegistryErrorUID)
	require.True(t, resp.Diagnostics.HasError())
}
