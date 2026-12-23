package spectrocloud

import (
	"context"
	"testing"

	"github.com/go-openapi/strfmt"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/spectrocloud/terraform-provider-spectrocloud/tests/mockApiServer/routes"
)

var (
	ociTLSTf = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"certificate": tftypes.String, "insecure_skip_verify": tftypes.Bool,
	}}
	ociCredentialsTf = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"credential_type": tftypes.String, "access_key": tftypes.String, "secret_key": tftypes.String,
		"arn": tftypes.String, "external_id": tftypes.String, "username": tftypes.String, "password": tftypes.String,
		"tls_config": tftypes.List{ElementType: ociTLSTf},
	}}
)

func ociCredentials(vals map[string]tftypes.Value, tls ...tftypes.Value) tftypes.Value {
	all := map[string]tftypes.Value{"tls_config": tfList(ociTLSTf, tls...)}
	for k, v := range vals {
		all[k] = v
	}
	return tfList(ociCredentialsTf, tfObj(ociCredentialsTf, all))
}

func ociTLSValue(cert string, insecure bool) tftypes.Value {
	return tfObj(ociTLSTf, map[string]tftypes.Value{"certificate": strVal(cert), "insecure_skip_verify": boolVal(insecure)})
}

// ociConfig is a basic (zarf) registry with basic authentication, with every defaulted attribute set.
func ociBasicConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	config := map[string]tftypes.Value{
		"name":               strVal("test-zarf-registry"),
		"type":               strVal("basic"),
		"is_private":         boolVal(true),
		"is_synchronization": boolVal(false),
		"endpoint":           strVal("https://registry.example.com"),
		"endpoint_suffix":    strVal(""),
		"base_content_path":  strVal("/"),
		"provider_type":      strVal("zarf"),
		"wait_for_sync":      boolVal(false),
		"credentials": ociCredentials(map[string]tftypes.Value{
			"credential_type": strVal("basic"), "username": strVal("test-username"), "password": strVal("test-password"),
		}),
	}
	for k, v := range extra {
		config[k] = v
	}
	return config
}

func ociEcrConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	config := map[string]tftypes.Value{
		"name":               strVal("testSecretRegistry"),
		"type":               strVal("ecr"),
		"is_private":         boolVal(true),
		"is_synchronization": boolVal(false),
		"endpoint":           strVal("123456789.dkr.ecr.us-east-1.amazonaws.com"),
		"endpoint_suffix":    strVal(""),
		"base_content_path":  strVal(""),
		"provider_type":      strVal("helm"),
		"wait_for_sync":      boolVal(false),
		"credentials": ociCredentials(map[string]tftypes.Value{
			"credential_type": strVal("sts"), "arn": strVal("test-arn"), "external_id": strVal("test-external-id"),
		}),
	}
	for k, v := range extra {
		config[k] = v
	}
	return config
}

func ociState(h *resourceHarness, config map[string]tftypes.Value, uid string) tftypes.Value {
	attrs := map[string]tftypes.Value{"id": strVal(uid)}
	for k, v := range config {
		attrs[k] = v
	}
	return h.value(attrs)
}

func newOciHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewRegistryOciResource(), meta)
}

func TestRegistryOciSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewRegistryOciResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_registry_oci", meta.TypeName)

	h := newOciHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "credentials")
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
	for _, name := range []string{"is_synchronization", "endpoint_suffix", "provider_type", "wait_for_sync", "wait_for_status_message"} {
		assert.True(t, h.schema.Schema.Attributes[name].IsComputed(), name)
	}
}

func modifyOciPlan(t *testing.T, config map[string]tftypes.Value) (diagsHaveError bool, summaries []string) {
	t.Helper()
	h := newOciHarness(t, nil)
	plan := tfsdk.Plan{Schema: h.schema.Schema, Raw: h.plan(config)}
	resp := &resource.ModifyPlanResponse{Plan: plan}
	h.r.(resource.ResourceWithModifyPlan).ModifyPlan(context.Background(), resource.ModifyPlanRequest{Plan: plan}, resp)
	for _, d := range resp.Diagnostics {
		summaries = append(summaries, d.Summary())
	}
	return resp.Diagnostics.HasError(), summaries
}

func TestRegistryOciModifyPlan(t *testing.T) {
	t.Run("a valid configuration", func(t *testing.T) {
		hasErr, _ := modifyOciPlan(t, ociBasicConfig(nil))
		assert.False(t, hasErr)
	})

	t.Run("zarf needs a basic registry", func(t *testing.T) {
		hasErr, summaries := modifyOciPlan(t, ociEcrConfig(map[string]tftypes.Value{"provider_type": strVal("zarf")}))
		require.True(t, hasErr)
		assert.Contains(t, summaries[0], "`zarf` is only allowed when `type` is `basic`")
	})

	t.Run("pack needs synchronization", func(t *testing.T) {
		hasErr, summaries := modifyOciPlan(t, ociBasicConfig(map[string]tftypes.Value{"provider_type": strVal("pack")}))
		require.True(t, hasErr)
		assert.Contains(t, summaries[0], "`pack` is only allowed when `is_synchronization`")
	})

	t.Run("synchronization needs a base content path", func(t *testing.T) {
		hasErr, summaries := modifyOciPlan(t, ociBasicConfig(map[string]tftypes.Value{
			"is_synchronization": boolVal(true), "base_content_path": strVal(""),
		}))
		require.True(t, hasErr)
		assert.Contains(t, summaries[0], "`base_content_path` is required")
	})

	t.Run("synchronization with a base content path", func(t *testing.T) {
		hasErr, _ := modifyOciPlan(t, ociBasicConfig(map[string]tftypes.Value{"is_synchronization": boolVal(true)}))
		assert.False(t, hasErr)
	})

	t.Run("unknown values are not checked", func(t *testing.T) {
		config := ociBasicConfig(map[string]tftypes.Value{"provider_type": tftypes.NewValue(tftypes.String, tftypes.UnknownValue)})
		hasErr, _ := modifyOciPlan(t, config)
		assert.False(t, hasErr)
	})
}

func TestRegistryOciModifyPlanDestroy(t *testing.T) {
	h := newOciHarness(t, nil)
	plan := tfsdk.Plan{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.objType, nil)}
	resp := &resource.ModifyPlanResponse{Plan: plan}
	h.r.(resource.ResourceWithModifyPlan).ModifyPlan(context.Background(), resource.ModifyPlanRequest{Plan: plan}, resp)
	assert.False(t, resp.Diagnostics.HasError())
}

func TestToRegistryEcr(t *testing.T) {
	plan := ociRegistryModel{
		Name: types.StringValue("ecr-reg"), Endpoint: types.StringValue("ecr.example.com"), IsPrivate: types.BoolValue(true),
		ProviderType: types.StringValue("helm"), IsSynchronization: types.BoolValue(true), BaseContentPath: types.StringValue("/base"),
	}
	creds := ociCredentialsModel{CredentialType: types.StringValue("secret"), AccessKey: types.StringValue("ak"), SecretKey: types.StringValue("sk")}
	tls := ociTLSModel{Certificate: types.StringValue("cert"), InsecureSkipVerify: types.BoolValue(true)}

	registry := toRegistryEcr(plan, creds, tls)
	assert.Equal(t, "ecr-reg", registry.Metadata.Name)
	assert.Equal(t, "ecr.example.com", *registry.Spec.Endpoint)
	assert.True(t, *registry.Spec.IsPrivate)
	assert.Equal(t, "helm", *registry.Spec.ProviderType)
	assert.True(t, registry.Spec.IsSyncSupported)
	assert.Equal(t, "/base", registry.Spec.BaseContentPath)
	assert.Equal(t, &models.V1TLSConfiguration{Certificate: "cert", Enabled: true, InsecureSkipVerify: true}, registry.Spec.TLS)
	assert.Equal(t, "ak", registry.Spec.Credentials.AccessKey)
	assert.Equal(t, "sk", registry.Spec.Credentials.SecretKey)
}

func TestToRegistryBasic(t *testing.T) {
	plan := ociRegistryModel{
		Name: types.StringValue("basic-reg"), Endpoint: types.StringValue("https://r.example.com"), EndpointSuffix: types.StringValue("/suffix"),
		ProviderType: types.StringValue("zarf"), IsSynchronization: types.BoolValue(true), BaseContentPath: types.StringValue("/base"),
	}
	tls := ociTLSModel{Certificate: types.StringValue("cert"), InsecureSkipVerify: types.BoolValue(false)}

	registry := toRegistryBasic(plan, ociCredentialsModel{
		CredentialType: types.StringValue("basic"), Username: types.StringValue("u"), Password: types.StringValue("p"),
	}, tls)
	assert.Equal(t, "basic-reg", registry.Metadata.Name)
	assert.Equal(t, "/suffix", registry.Spec.BasePath)
	assert.Equal(t, "/base", registry.Spec.BaseContentPath)
	assert.True(t, registry.Spec.IsSyncSupported)
	assert.Equal(t, "basic", registry.Spec.Auth.Type)
	assert.Equal(t, "u", registry.Spec.Auth.Username)
	assert.Equal(t, strfmt.Password("p"), registry.Spec.Auth.Password)
	assert.Equal(t, &models.V1TLSConfiguration{Certificate: "cert", Enabled: true}, registry.Spec.Auth.TLS)

	// noAuth sends no username and password, even when they are set.
	registry = toRegistryBasic(plan, ociCredentialsModel{
		CredentialType: types.StringValue("noAuth"), Username: types.StringValue("u"), Password: types.StringValue("p"),
	}, tls)
	assert.Equal(t, "noAuth", registry.Spec.Auth.Type)
	assert.Empty(t, registry.Spec.Auth.Username)
	assert.Empty(t, registry.Spec.Auth.Password.String())
}

func TestToRegistryAwsAccountCredential(t *testing.T) {
	secret := toRegistryAwsAccountCredential(ociCredentialsModel{
		CredentialType: types.StringValue("secret"), AccessKey: types.StringValue("ak"), SecretKey: types.StringValue("sk"),
	})
	assert.Equal(t, models.V1AwsCloudAccountCredentialTypeSecret, *secret.CredentialType)
	assert.Equal(t, "ak", secret.AccessKey)
	assert.Equal(t, "sk", secret.SecretKey)
	assert.Nil(t, secret.Sts)

	// An empty credential type is a secret.
	empty := toRegistryAwsAccountCredential(ociCredentialsModel{CredentialType: types.StringValue(""), AccessKey: types.StringValue("ak")})
	assert.Equal(t, models.V1AwsCloudAccountCredentialTypeSecret, *empty.CredentialType)

	sts := toRegistryAwsAccountCredential(ociCredentialsModel{
		CredentialType: types.StringValue("sts"), ARN: types.StringValue("arn:1"), ExternalID: types.StringValue("ext"),
		AccessKey: types.StringValue("ignored"),
	})
	assert.Equal(t, models.V1AwsCloudAccountCredentialTypeSts, *sts.CredentialType)
	assert.Equal(t, "arn:1", sts.Sts.Arn)
	assert.Equal(t, "ext", sts.Sts.ExternalID)
	assert.Empty(t, sts.AccessKey)
}

func TestOciTLSFromAPI(t *testing.T) {
	ctx := context.Background()

	list, diags := ociTLSFromAPI(ctx, false, ociTLSModel{}, nil)
	require.False(t, diags.HasError())
	assert.False(t, list.IsNull())
	assert.Empty(t, list.Elements())

	// The API's default TLS is not materialized when no block is configured.
	list, _ = ociTLSFromAPI(ctx, false, ociTLSModel{}, &models.V1TLSConfiguration{})
	assert.Empty(t, list.Elements())

	// A configured block is kept even if it matches the defaults.
	list, _ = ociTLSFromAPI(ctx, true, ociTLSModel{}, &models.V1TLSConfiguration{})
	assert.Len(t, list.Elements(), 1)

	// Meaningful TLS from the API is materialized.
	for _, api := range []*models.V1TLSConfiguration{{Certificate: "cert"}, {InsecureSkipVerify: true}} {
		list, _ = ociTLSFromAPI(ctx, false, ociTLSModel{}, api)
		tls, ok, _ := firstElement[ociTLSModel](ctx, list)
		require.True(t, ok)
		assert.Equal(t, api.Certificate, tls.Certificate.ValueString())
		assert.Equal(t, api.InsecureSkipVerify, tls.InsecureSkipVerify.ValueBool())
	}
}

func TestRegistryOciCreate(t *testing.T) {
	h := newOciHarness(t, unitTestMockAPIClient)

	t.Run("basic registry", func(t *testing.T) {
		resp := h.create(ociBasicConfig(nil))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-zarf-oci-reg-basic-uid", attrString(t, resp.State, "id"))
		assert.Empty(t, attrString(t, resp.State, "wait_for_status_message"), "no sync wait leaves the message null")
		creds := credentialsOf[ociCredentialsModel](t, resp.State)
		assert.Equal(t, "test-password", creds.Password.ValueString())
	})

	t.Run("ecr registry with STS", func(t *testing.T) {
		resp := h.create(ociEcrConfig(nil))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-sts-oci-reg-ecr-uid", attrString(t, resp.State, "id"))
	})

	t.Run("ecr registry with a secret key and TLS", func(t *testing.T) {
		resp := h.create(ociEcrConfig(map[string]tftypes.Value{
			"credentials": ociCredentials(map[string]tftypes.Value{
				"credential_type": strVal("secret"), "access_key": strVal("ak"), "secret_key": strVal("sk"),
			}, ociTLSValue("cert", true)),
		}))
		requireNoResourceDiags(t, resp.Diagnostics)
		creds := credentialsOf[ociCredentialsModel](t, resp.State)
		assert.Equal(t, "sk", creds.SecretKey.ValueString())
		assert.Len(t, creds.TLSConfig.Elements(), 1)
	})

	t.Run("a synchronized registry is validated", func(t *testing.T) {
		resp := h.create(ociBasicConfig(map[string]tftypes.Value{"is_synchronization": boolVal(true)}))
		requireNoResourceDiags(t, resp.Diagnostics)
		resp = h.create(ociEcrConfig(map[string]tftypes.Value{"is_synchronization": boolVal(true), "base_content_path": strVal("/path")}))
		requireNoResourceDiags(t, resp.Diagnostics)
	})

	t.Run("waiting for the sync stores the status message", func(t *testing.T) {
		resp := h.create(ociBasicConfig(map[string]tftypes.Value{"wait_for_sync": boolVal(true)}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "Registry synchronized successfully", attrString(t, resp.State, "wait_for_status_message"))

		resp = h.create(ociEcrConfig(map[string]tftypes.Value{"wait_for_sync": boolVal(true)}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "Registry synchronized successfully", attrString(t, resp.State, "wait_for_status_message"))
	})

	t.Run("no wait for providers other than helm and zarf", func(t *testing.T) {
		resp := h.create(ociBasicConfig(map[string]tftypes.Value{"wait_for_sync": boolVal(true), "provider_type": strVal("image")}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Empty(t, attrString(t, resp.State, "wait_for_status_message"))
	})
}

func TestRegistryOciCreateAPIError(t *testing.T) {
	h := newOciHarness(t, unitTestMockAPINegativeClient)
	require.True(t, h.create(ociBasicConfig(nil)).Diagnostics.HasError())
	require.True(t, h.create(ociEcrConfig(nil)).Diagnostics.HasError())
	// Validation fails first for a synchronized registry.
	require.True(t, h.create(ociBasicConfig(map[string]tftypes.Value{"is_synchronization": boolVal(true)})).Diagnostics.HasError())
	require.True(t, h.create(ociEcrConfig(map[string]tftypes.Value{"is_synchronization": boolVal(true), "base_content_path": strVal("/p")})).Diagnostics.HasError())
}

func TestRegistryOciRead(t *testing.T) {
	h := newOciHarness(t, unitTestMockAPIClient)

	t.Run("basic registry keeps the password from state", func(t *testing.T) {
		resp := h.read(ociState(h, ociBasicConfig(nil), "any-basic-uid"))
		requireNoResourceDiags(t, resp.Diagnostics)
		creds := credentialsOf[ociCredentialsModel](t, resp.State)
		assert.Equal(t, "basic", creds.CredentialType.ValueString())
		assert.Equal(t, "test-password", creds.Password.ValueString())
		assert.Empty(t, creds.TLSConfig.Elements())
		assertBoolAttr(t, resp.State, "is_synchronization", true)
		assert.Equal(t, "zarf", attrString(t, resp.State, "provider_type"))
	})

	t.Run("basic registry without authentication", func(t *testing.T) {
		config := ociBasicConfig(map[string]tftypes.Value{
			"credentials": ociCredentials(map[string]tftypes.Value{"credential_type": strVal("noAuth")}),
		})
		resp := h.read(ociState(h, config, "basic-uid-noauth"))
		requireNoResourceDiags(t, resp.Diagnostics)
		creds := credentialsOf[ociCredentialsModel](t, resp.State)
		assert.Equal(t, "noAuth", creds.CredentialType.ValueString())
		assert.True(t, creds.Username.IsNull())
		assertBoolAttr(t, resp.State, "is_private", false)
	})

	t.Run("image registry", func(t *testing.T) {
		resp := h.read(ociState(h, ociBasicConfig(map[string]tftypes.Value{"provider_type": strVal("image")}), "basic-uid-image"))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "image", attrString(t, resp.State, "provider_type"))
		assertBoolAttr(t, resp.State, "is_synchronization", false)
	})

	ecrSecret := func() map[string]tftypes.Value {
		return ociEcrConfig(map[string]tftypes.Value{
			"credentials": ociCredentials(map[string]tftypes.Value{
				"credential_type": strVal("secret"), "access_key": strVal("plain-access-key"), "secret_key": strVal("state-secret"),
			}),
		})
	}

	t.Run("ecr secret key is kept from state", func(t *testing.T) {
		resp := h.read(ociState(h, ecrSecret(), "ecr-uid-secret-plain"))
		requireNoResourceDiags(t, resp.Diagnostics)
		creds := credentialsOf[ociCredentialsModel](t, resp.State)
		assert.Equal(t, "secret", creds.CredentialType.ValueString())
		assert.Equal(t, "plain-access-key", creds.AccessKey.ValueString())
		assert.Equal(t, "state-secret", creds.SecretKey.ValueString())
	})

	t.Run("ecr masked secret key from the API is ignored", func(t *testing.T) {
		config := ociEcrConfig(map[string]tftypes.Value{
			"credentials": ociCredentials(map[string]tftypes.Value{"credential_type": strVal("secret"), "access_key": strVal("masked-access-key")}),
		})
		resp := h.read(ociState(h, config, "ecr-uid-secret-masked"))
		requireNoResourceDiags(t, resp.Diagnostics)
		creds := credentialsOf[ociCredentialsModel](t, resp.State)
		assert.True(t, creds.SecretKey.IsNull())
	})

	t.Run("ecr STS with the API's default TLS leaves the block out", func(t *testing.T) {
		resp := h.read(ociState(h, ociEcrConfig(nil), "ecr-uid-sts-default-tls"))
		requireNoResourceDiags(t, resp.Diagnostics)
		creds := credentialsOf[ociCredentialsModel](t, resp.State)
		assert.Equal(t, "sts", creds.CredentialType.ValueString())
		assert.Equal(t, "test-arn", creds.ARN.ValueString())
		assert.Equal(t, "test-external-id", creds.ExternalID.ValueString())
		assert.Empty(t, creds.TLSConfig.Elements())
	})

	t.Run("an explicit tls_config block is kept", func(t *testing.T) {
		config := ociEcrConfig(map[string]tftypes.Value{
			"credentials": ociCredentials(map[string]tftypes.Value{
				"credential_type": strVal("sts"), "arn": strVal("test-arn"), "external_id": strVal("test-external-id"),
			}, ociTLSValue("", false)),
		})
		resp := h.read(ociState(h, config, "ecr-uid-sts-default-tls"))
		requireNoResourceDiags(t, resp.Diagnostics)
		creds := credentialsOf[ociCredentialsModel](t, resp.State)
		assert.Len(t, creds.TLSConfig.Elements(), 1)
	})

	t.Run("an unknown ecr credential type is an error", func(t *testing.T) {
		resp := h.read(ociState(h, ociEcrConfig(nil), "ecr-uid-unknown-cred"))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "weird-type")
	})

	t.Run("an import leaves wait_for_sync false", func(t *testing.T) {
		state := ociState(h, ociBasicConfig(map[string]tftypes.Value{"wait_for_sync": tftypes.NewValue(tftypes.Bool, nil)}), "any-basic-uid")
		resp := h.read(state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assertBoolAttr(t, resp.State, "wait_for_sync", false)
	})

	t.Run("registries deleted outside Terraform are removed from state", func(t *testing.T) {
		resp := h.read(ociState(h, ociEcrConfig(nil), routes.EcrRegistryMissingUID))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
		resp = h.read(ociState(h, ociBasicConfig(nil), routes.BasicRegistryMissingUID))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
}

func TestRegistryOciReadAPIError(t *testing.T) {
	h := newOciHarness(t, unitTestMockAPINegativeClient)
	require.True(t, h.read(ociState(h, ociEcrConfig(nil), "any-uid")).Diagnostics.HasError())
	require.True(t, h.read(ociState(h, ociBasicConfig(nil), "any-uid")).Diagnostics.HasError())
}

func TestRegistryOciUpdate(t *testing.T) {
	h := newOciHarness(t, unitTestMockAPIClient)

	t.Run("basic registry", func(t *testing.T) {
		state := ociState(h, ociBasicConfig(nil), "basic-uid")
		resp := h.update(ociBasicConfig(map[string]tftypes.Value{"id": strVal("basic-uid"), "endpoint": strVal("https://new.example.com")}), state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "https://new.example.com", attrString(t, resp.State, "endpoint"))
		assert.Equal(t, "basic-uid", attrString(t, resp.State, "id"))
	})

	t.Run("ecr registry", func(t *testing.T) {
		state := ociState(h, ociEcrConfig(nil), "ecr-uid")
		resp := h.update(ociEcrConfig(map[string]tftypes.Value{"id": strVal("ecr-uid"), "endpoint": strVal("new.ecr.example.com")}), state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "new.ecr.example.com", attrString(t, resp.State, "endpoint"))
	})

	t.Run("waiting for the sync stores the status message", func(t *testing.T) {
		state := ociState(h, ociBasicConfig(nil), "basic-uid")
		resp := h.update(ociBasicConfig(map[string]tftypes.Value{"id": strVal("basic-uid"), "wait_for_sync": boolVal(true)}), state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "Registry synchronized successfully", attrString(t, resp.State, "wait_for_status_message"))
	})

	t.Run("the last status message stays when not waiting", func(t *testing.T) {
		state := ociState(h, ociBasicConfig(map[string]tftypes.Value{"wait_for_status_message": strVal("Status: Success")}), "basic-uid")
		resp := h.update(ociBasicConfig(map[string]tftypes.Value{"id": strVal("basic-uid")}), state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "Status: Success", attrString(t, resp.State, "wait_for_status_message"))
	})

	t.Run("a sync failure on wait is only a warning", func(t *testing.T) {
		state := ociState(h, ociBasicConfig(nil), "oci-sync-failed-with-message")
		resp := h.update(ociBasicConfig(map[string]tftypes.Value{"id": strVal("oci-sync-failed-with-message"), "wait_for_sync": boolVal(true)}), state)
		assert.False(t, resp.Diagnostics.HasError())
		assert.Equal(t, "boom", attrString(t, resp.State, "wait_for_status_message"))
	})
}

func TestRegistryOciUpdateSynchronization(t *testing.T) {
	h := newOciHarness(t, unitTestMockAPIClient)
	syncConfig := func(sync bool) map[string]tftypes.Value {
		return ociBasicConfig(map[string]tftypes.Value{"is_synchronization": boolVal(sync)})
	}

	// Synchronization can be enabled ...
	resp := h.update(syncConfig(true), ociState(h, syncConfig(false), "basic-uid"))
	requireNoResourceDiags(t, resp.Diagnostics)

	// ... but not disabled again.
	state := ociState(h, syncConfig(true), "basic-uid")
	resp = h.update(syncConfig(false), state)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "cannot disable synchronization")
	assertBoolAttr(t, resp.State, "is_synchronization", true)

	// Staying synchronized is fine.
	resp = h.update(syncConfig(true), state)
	requireNoResourceDiags(t, resp.Diagnostics)
}

func TestRegistryOciUpdateAPIError(t *testing.T) {
	h := newOciHarness(t, unitTestMockAPINegativeClient)
	state := ociState(h, ociBasicConfig(nil), "basic-uid")
	resp := h.update(ociBasicConfig(map[string]tftypes.Value{"id": strVal("basic-uid"), "endpoint": strVal("https://new.example.com")}), state)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "https://registry.example.com", attrString(t, resp.State, "endpoint"), "a failed update keeps the prior state")

	state = ociState(h, ociEcrConfig(nil), "ecr-uid")
	require.True(t, h.update(ociEcrConfig(map[string]tftypes.Value{"id": strVal("ecr-uid")}), state).Diagnostics.HasError())
}

func TestRegistryOciDelete(t *testing.T) {
	h := newOciHarness(t, unitTestMockAPIClient)
	requireNoResourceDiags(t, h.delete(ociState(h, ociBasicConfig(nil), "basic-uid")).Diagnostics)
	requireNoResourceDiags(t, h.delete(ociState(h, ociEcrConfig(nil), "ecr-uid")).Diagnostics)

	h = newOciHarness(t, unitTestMockAPINegativeClient)
	require.True(t, h.delete(ociState(h, ociBasicConfig(nil), "basic-uid")).Diagnostics.HasError())
	require.True(t, h.delete(ociState(h, ociEcrConfig(nil), "ecr-uid")).Diagnostics.HasError())
}

func TestRegistryOciImport(t *testing.T) {
	h := newOciHarness(t, unitTestMockAPIClient)

	// The mock serves any UID as an ECR registry.
	resp := h.importState("some-ecr-uid")
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "some-ecr-uid", attrString(t, resp.State, "id"))
	assert.Equal(t, "ecr", attrString(t, resp.State, "type"))
	assert.Equal(t, "testSecretRegistry", attrString(t, resp.State, "name"))

	// A UID that is not an ECR registry is looked up as a basic registry.
	resp = h.importState(routes.EcrRegistryMissingUID)
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "basic", attrString(t, resp.State, "type"))
	assert.Equal(t, "test-zarf-registry", attrString(t, resp.State, "name"))

	resp = h.importState("")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "required")
}

func TestRegistryOciImportByName(t *testing.T) {
	// Neither an ECR nor a basic registry has this UID, so the name summary is used.
	h := newOciHarness(t, unitTestMockAPIClient)
	resp := h.importState(routes.OciRegistryName)
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-registry-oci-uid", attrString(t, resp.State, "id"))
	assert.Equal(t, "test-registry-oci", attrString(t, resp.State, "name"))
	assert.Equal(t, "basic", attrString(t, resp.State, "type"))
}

func TestRegistryOciImportAPIError(t *testing.T) {
	h := newOciHarness(t, unitTestMockAPINegativeClient)
	require.True(t, h.importState("some-registry").Diagnostics.HasError())
}

func TestValidateRegistryCred(t *testing.T) {
	tests := []struct {
		name         string
		client       interface{}
		registryType string
		providerType string
		isSync       bool
		basicSpec    *models.V1BasicOciRegistrySpec
		ecrSpec      *models.V1EcrRegistrySpec
		expectError  bool
		description  string
	}{
		{
			name:         "Skip validation when isSync is false",
			client:       unitTestMockAPIClient,
			registryType: "basic",
			providerType: "helm",
			isSync:       false,
			basicSpec: &models.V1BasicOciRegistrySpec{
				Endpoint:     StringPtr("https://registry.example.com"),
				ProviderType: StringPtr("helm"),
			},
			ecrSpec:     nil,
			expectError: false,
			description: "Should skip validation when isSync is false, regardless of other parameters",
		},
		{
			name:         "Successfully validate basic registry with zarf provider",
			client:       unitTestMockAPIClient,
			registryType: "basic",
			providerType: "zarf",
			isSync:       true,
			basicSpec: &models.V1BasicOciRegistrySpec{
				Endpoint:     StringPtr("https://registry.example.com"),
				ProviderType: StringPtr("zarf"),
				Auth: &models.V1RegistryAuth{
					Type:     "basic",
					Username: "test-user",
					Password: strfmt.Password("test-pass"),
				},
			},
			ecrSpec:     nil,
			expectError: false,
			description: "Should successfully validate basic registry with zarf provider when all conditions are met",
		},
		{
			name:         "Successfully validate basic registry with pack provider",
			client:       unitTestMockAPIClient,
			registryType: "basic",
			providerType: "pack",
			isSync:       true,
			basicSpec: &models.V1BasicOciRegistrySpec{
				Endpoint:     StringPtr("https://registry.example.com"),
				ProviderType: StringPtr("pack"),
				Auth: &models.V1RegistryAuth{
					Type:     "basic",
					Username: "test-user",
					Password: strfmt.Password("test-pass"),
				},
			},
			ecrSpec:     nil,
			expectError: false,
			description: "Should successfully validate basic registry with pack provider when all conditions are met",
		},
		{
			name:         "Successfully validate basic registry",
			client:       unitTestMockAPIClient,
			registryType: "basic",
			providerType: "helm",
			isSync:       true,
			basicSpec: &models.V1BasicOciRegistrySpec{
				Endpoint:     StringPtr("https://registry.example.com"),
				ProviderType: StringPtr("helm"),
				Auth: &models.V1RegistryAuth{
					Type:     "basic",
					Username: "test-user",
					Password: strfmt.Password("test-pass"),
				},
			},
			ecrSpec:     nil,
			expectError: false,
			description: "Should successfully validate basic registry when all conditions are met",
		},
		{
			name:         "Skip validation when providerType is not pack/helm/zarf",
			client:       unitTestMockAPIClient,
			registryType: "basic",
			providerType: "not-a-real-provider",
			isSync:       true,
			basicSpec: &models.V1BasicOciRegistrySpec{
				Endpoint: StringPtr("https://registry.example.com"),
			},
			ecrSpec:     nil,
			expectError: false,
			description: "Should skip validation when providerType is outside the pack/helm/zarf set",
		},
		{
			name:         "Skip basic validate call when basicSpec is nil",
			client:       unitTestMockAPIClient,
			registryType: "basic",
			providerType: "helm",
			isSync:       true,
			basicSpec:    nil,
			ecrSpec:      nil,
			expectError:  false,
			description:  "Should skip the SDK call (and return nil) when basicSpec is nil",
		},
		{
			name:         "Skip ecr validate call when ecrSpec is nil",
			client:       unitTestMockAPIClient,
			registryType: "ecr",
			providerType: "helm",
			isSync:       true,
			basicSpec:    nil,
			ecrSpec:      nil,
			expectError:  false,
			description:  "Should skip the SDK call (and return nil) when ecrSpec is nil",
		},
		{
			name:         "Successfully validate ecr registry",
			client:       unitTestMockAPIClient,
			registryType: "ecr",
			providerType: "pack",
			isSync:       true,
			basicSpec:    nil,
			ecrSpec: &models.V1EcrRegistrySpec{
				Endpoint: StringPtr("123456.dkr.ecr.us-west-1.amazonaws.com"),
			},
			expectError: false,
			description: "Should successfully validate ecr registry when all conditions are met",
		},
		{
			name:         "Error from ValidateOciBasicRegistry surfaces",
			client:       unitTestMockAPINegativeClient,
			registryType: "basic",
			providerType: "helm",
			isSync:       true,
			basicSpec: &models.V1BasicOciRegistrySpec{
				Endpoint: StringPtr("https://registry.example.com"),
			},
			ecrSpec:     nil,
			expectError: true,
			description: "Should surface the SDK error when ValidateOciBasicRegistry fails",
		},
		{
			name:         "Error from ValidateOciEcrRegistry surfaces",
			client:       unitTestMockAPINegativeClient,
			registryType: "ecr",
			providerType: "zarf",
			isSync:       true,
			basicSpec:    nil,
			ecrSpec: &models.V1EcrRegistrySpec{
				Endpoint: StringPtr("123456.dkr.ecr.us-west-1.amazonaws.com"),
			},
			expectError: true,
			description: "Should surface the SDK error when ValidateOciEcrRegistry fails",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Convert interface{} client to *client.V1Client
			c := getV1ClientWithResourceContext(tt.client, "tenant")

			err := validateRegistryCred(c, tt.registryType, tt.providerType, tt.isSync, tt.basicSpec, tt.ecrSpec)

			if tt.expectError {
				assert.Error(t, err, tt.description)
			} else {
				assert.NoError(t, err, tt.description)
			}
		})
	}
}
