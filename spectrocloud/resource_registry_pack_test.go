package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/spectrocloud/terraform-provider-spectrocloud/tests/mockApiServer/routes"
)

var packCredentialsTfType = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
	"credential_type": tftypes.String,
	"username":        tftypes.String,
	"password":        tftypes.String,
	"tls_config":      tftypes.List{ElementType: registryTLSTf},
}}

func packTLSList(tls ...tftypes.Value) tftypes.Value { return tfList(registryTLSTf, tls...) }

func packDefaultTLS() tftypes.Value {
	return tfObj(registryTLSTf, map[string]tftypes.Value{"enabled": boolVal(true), "insecure_skip_verify": boolVal(false)})
}

func packCredentials(password string, tls ...tftypes.Value) tftypes.Value {
	return tfList(packCredentialsTfType, tfObj(packCredentialsTfType, map[string]tftypes.Value{
		"credential_type": strVal("basic"),
		"username":        strVal("pack-user"),
		"password":        strVal(password),
		"tls_config":      packTLSList(tls...),
	}))
}

func packConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	config := map[string]tftypes.Value{
		"name":          strVal("test-pack-registry"),
		"endpoint":      strVal("https://pack.example.com:5000"),
		"wait_for_sync": boolVal(false),
		"credentials":   packCredentials("secret-pass"),
	}
	for k, v := range extra {
		config[k] = v
	}
	return config
}

func packState(h *resourceHarness, uid string, extra map[string]tftypes.Value) tftypes.Value {
	attrs := packConfig(map[string]tftypes.Value{"id": strVal(uid)})
	for k, v := range extra {
		attrs[k] = v
	}
	return h.value(attrs)
}

func TestRegistryPackSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewRegistryPackResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_registry_pack", meta.TypeName)

	h := newResourceHarness(t, NewRegistryPackResource(), nil)
	assert.Equal(t, int64(0), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "credentials")
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
	assert.True(t, h.schema.Schema.Attributes["wait_for_sync"].IsComputed())
}

func TestPackRegistryEntity(t *testing.T) {
	ctx := context.Background()
	creds, _ := listOf(ctx, packCredentialsAttrTypes, []packCredentialsModel{{
		CredentialType: types.StringValue("basic"),
		Username:       types.StringValue("u"),
		Password:       types.StringValue("p"),
		TLSConfig: func() types.List {
			l, _ := listOf(ctx, registryTLSAttrTypes, []registryTLSModel{{
				Enabled: types.BoolValue(true), CA: types.StringValue("ca"), Certificate: types.StringNull(),
				Key: types.StringNull(), InsecureSkipVerify: types.BoolValue(true),
			}})
			return l
		}(),
	}})
	registry, diags := packRegistryEntity(ctx, packRegistryModel{
		Name: types.StringValue("reg"), Endpoint: types.StringValue("https://x"), Credentials: creds,
	})
	require.False(t, diags.HasError())
	assert.Equal(t, "reg", registry.Metadata.Name)
	assert.Equal(t, "reg", registry.Spec.Name)
	assert.Equal(t, "https://x", *registry.Spec.Endpoint)
	assert.Equal(t, "basic", registry.Spec.Auth.Type)
	assert.Equal(t, "u", registry.Spec.Auth.Username)
	assert.Equal(t, "p", registry.Spec.Auth.Password.String())
	assert.Equal(t, &models.V1TLSConfiguration{Enabled: true, Ca: "ca", InsecureSkipVerify: true}, registry.Spec.Auth.TLS)
}

func TestRegistryPackCreate(t *testing.T) {
	h := newResourceHarness(t, NewRegistryPackResource(), unitTestMockAPIClient)
	resp := h.create(packConfig(nil))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, routes.PackRegistryUID, attrString(t, resp.State, "id"))
	creds := credentialsOf[packCredentialsModel](t, resp.State)
	assert.Equal(t, "secret-pass", creds.Password.ValueString())
	assert.Equal(t, "basic", creds.CredentialType.ValueString())
}

func TestRegistryPackCreateWithTLS(t *testing.T) {
	h := newResourceHarness(t, NewRegistryPackResource(), unitTestMockAPIClient)
	config := packConfig(map[string]tftypes.Value{"credentials": packCredentials("p", packDefaultTLS())})
	resp := h.create(config)
	requireNoResourceDiags(t, resp.Diagnostics)
	creds := credentialsOf[packCredentialsModel](t, resp.State)
	assert.Len(t, creds.TLSConfig.Elements(), 1)
}

func TestRegistryPackCreateWithWaitForSync(t *testing.T) {
	h := newResourceHarness(t, NewRegistryPackResource(), unitTestMockAPIClient)
	resp := h.create(packConfig(map[string]tftypes.Value{"wait_for_sync": boolVal(true)}))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, routes.PackRegistryUID, attrString(t, resp.State, "id"))
}

func TestRegistryPackCreateFailsValidation(t *testing.T) {
	h := newResourceHarness(t, NewRegistryPackResource(), unitTestMockAPIClient)
	resp := h.create(packConfig(map[string]tftypes.Value{"endpoint": strVal(routes.PackRegistryUnreachable)}))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "failed validation")
	assert.Empty(t, attrString(t, resp.State, "id"), "nothing is created when validation fails")
}

func TestRegistryPackCreateAPIError(t *testing.T) {
	h := newResourceHarness(t, NewRegistryPackResource(), unitTestMockAPINegativeClient)
	resp := h.create(packConfig(nil))
	require.True(t, resp.Diagnostics.HasError())
}

func TestRegistryPackRead(t *testing.T) {
	h := newResourceHarness(t, NewRegistryPackResource(), unitTestMockAPIClient)

	t.Run("password is kept from state and TLS stays omitted", func(t *testing.T) {
		resp := h.read(packState(h, routes.PackRegistryUID, nil))
		requireNoResourceDiags(t, resp.Diagnostics)
		creds := credentialsOf[packCredentialsModel](t, resp.State)
		assert.Equal(t, "secret-pass", creds.Password.ValueString())
		assert.Equal(t, "pack-user", creds.Username.ValueString())
		assert.Empty(t, creds.TLSConfig.Elements())
		assert.False(t, creds.TLSConfig.IsNull())
	})

	t.Run("TLS from the API is materialized", func(t *testing.T) {
		resp := h.read(packState(h, routes.PackRegistryTLSUID, nil))
		requireNoResourceDiags(t, resp.Diagnostics)
		creds := credentialsOf[packCredentialsModel](t, resp.State)
		tls, ok, _ := firstElement[registryTLSModel](context.Background(), creds.TLSConfig)
		require.True(t, ok)
		assert.Equal(t, "test-ca-pem", tls.CA.ValueString())
		assert.True(t, tls.InsecureSkipVerify.ValueBool())
	})

	t.Run("drift in the username is picked up", func(t *testing.T) {
		state := packState(h, routes.PackRegistryUID, map[string]tftypes.Value{
			"endpoint": strVal("https://old.example.com"),
		})
		resp := h.read(state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "https://pack.example.com:5000", attrString(t, resp.State, "endpoint"))
	})

	t.Run("a registry deleted outside Terraform is removed from state", func(t *testing.T) {
		resp := h.read(packState(h, routes.PackRegistryMissingUID, nil))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
}

func TestRegistryPackReadAPIError(t *testing.T) {
	h := newResourceHarness(t, NewRegistryPackResource(), unitTestMockAPINegativeClient)
	resp := h.read(packState(h, "any-uid", nil))
	require.True(t, resp.Diagnostics.HasError())
}

func TestRegistryPackUpdate(t *testing.T) {
	h := newResourceHarness(t, NewRegistryPackResource(), unitTestMockAPIClient)

	t.Run("changed credentials are validated and saved", func(t *testing.T) {
		state := packState(h, routes.PackRegistryUID, nil)
		resp := h.update(packConfig(map[string]tftypes.Value{
			"id":          strVal(routes.PackRegistryUID),
			"credentials": packCredentials("new-pass"),
		}), state)
		requireNoResourceDiags(t, resp.Diagnostics)
		creds := credentialsOf[packCredentialsModel](t, resp.State)
		assert.Equal(t, "new-pass", creds.Password.ValueString())
		assert.Equal(t, routes.PackRegistryUID, attrString(t, resp.State, "id"))
	})

	t.Run("an unreachable endpoint fails validation and keeps the prior state", func(t *testing.T) {
		state := packState(h, routes.PackRegistryUID, nil)
		resp := h.update(packConfig(map[string]tftypes.Value{
			"id":       strVal(routes.PackRegistryUID),
			"endpoint": strVal(routes.PackRegistryUnreachable),
		}), state)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "https://pack.example.com:5000", attrString(t, resp.State, "endpoint"))
	})

	t.Run("a failed sync fails the update", func(t *testing.T) {
		state := packState(h, routes.PackRegistrySyncFailUID, nil)
		resp := h.update(packConfig(map[string]tftypes.Value{
			"id":            strVal(routes.PackRegistrySyncFailUID),
			"wait_for_sync": boolVal(true),
		}), state)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "sync failed")
	})
}

func TestRegistryPackUpdateAPIError(t *testing.T) {
	h := newResourceHarness(t, NewRegistryPackResource(), unitTestMockAPINegativeClient)
	state := packState(h, "any-uid", nil)
	resp := h.update(packConfig(map[string]tftypes.Value{"id": strVal("any-uid"), "name": strVal("test-pack-registry")}), state)
	require.True(t, resp.Diagnostics.HasError())
}

func TestRegistryPackDelete(t *testing.T) {
	h := newResourceHarness(t, NewRegistryPackResource(), unitTestMockAPIClient)
	resp := h.delete(packState(h, routes.PackRegistryUID, nil))
	requireNoResourceDiags(t, resp.Diagnostics)

	// Deleting a registry that is already gone is not an error.
	resp = h.delete(packState(h, routes.PackRegistryMissingUID, nil))
	requireNoResourceDiags(t, resp.Diagnostics)
}

func TestRegistryPackImport(t *testing.T) {
	h := newResourceHarness(t, NewRegistryPackResource(), unitTestMockAPIClient)

	resp := h.importState(routes.PackRegistryUID)
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, routes.PackRegistryUID, attrString(t, resp.State, "id"))

	// By name: the registry list holds "test-registry-name".
	resp = h.importState("test-registry-name")
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-registry-uid", attrString(t, resp.State, "id"))

	resp = h.importState("")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "required")

	resp = h.importState("no-such-registry")
	require.True(t, resp.Diagnostics.HasError())
}

func TestRegistryPackImportAPIError(t *testing.T) {
	h := newResourceHarness(t, NewRegistryPackResource(), unitTestMockAPINegativeClient)
	resp := h.importState("some-registry")
	require.True(t, resp.Diagnostics.HasError())
}

func TestFlattenRegistryPackEmptySpec(t *testing.T) {
	state := packRegistryModel{WaitForSync: types.BoolNull()}
	diags := flattenRegistryPack(context.Background(), &state, &models.V1PackRegistry{Metadata: &models.V1ObjectMeta{Name: "n"}}, explicitEmpty{})
	require.False(t, diags.HasError())
	assert.Equal(t, "n", state.Name.ValueString())
}
