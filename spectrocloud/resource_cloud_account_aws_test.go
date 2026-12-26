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
)

func newAwsAccountHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewCloudAccountAwsResource(), meta)
}

func awsAccountConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	config := map[string]tftypes.Value{
		"name": strVal("aws-account"), "context": strVal("project"), "type": strVal("secret"), "partition": strVal("aws"),
		"aws_access_key": strVal("legacy-key"), "aws_secret_key": strVal("secret-key"),
	}
	for k, v := range extra {
		config[k] = v
	}
	return config
}

func awsModel(h *resourceHarness, config map[string]tftypes.Value) cloudAccountAwsResourceModel {
	var m cloudAccountAwsResourceModel
	require.False(h.t, h.tfState(h.value(config)).Get(context.Background(), &m).HasError())
	return m
}

func TestAwsAccountEntity(t *testing.T) {
	ctx := context.Background()
	h := newAwsAccountHarness(t, nil)

	t.Run("secret with the deprecated access key", func(t *testing.T) {
		account, diags := awsAccountEntity(ctx, "uid-1", awsModel(h, awsAccountConfig(map[string]tftypes.Value{"private_cloud_gateway_id": strVal("pcg")})))
		require.False(t, diags.HasError())
		assert.Equal(t, "aws-account", account.Metadata.Name)
		assert.Equal(t, "uid-1", account.Metadata.UID)
		assert.Equal(t, map[string]string{"scope": "project", OverlordUID: "pcg"}, account.Metadata.Annotations)
		assert.Equal(t, models.V1AwsCloudAccountCredentialTypeSecret, *account.Spec.CredentialType)
		assert.Equal(t, "legacy-key", account.Spec.AccessKey)
		assert.Equal(t, "secret-key", account.Spec.SecretKey)
		assert.Equal(t, "aws", *account.Spec.Partition)
		assert.Empty(t, account.Spec.PolicyARNs)
	})

	t.Run("the secured access key wins", func(t *testing.T) {
		account, _ := awsAccountEntity(ctx, "", awsModel(h, awsAccountConfig(map[string]tftypes.Value{"aws_secured_access_key": strVal("secured-key")})))
		assert.Equal(t, "secured-key", account.Spec.AccessKey)
	})

	t.Run("sts", func(t *testing.T) {
		account, _ := awsAccountEntity(ctx, "", awsModel(h, awsAccountConfig(map[string]tftypes.Value{
			"type": strVal("sts"), "arn": strVal("arn:role"), "external_id": strVal("ext"), "partition": strVal("aws-us-gov"),
		})))
		assert.Equal(t, models.V1AwsCloudAccountCredentialTypeSts, *account.Spec.CredentialType)
		assert.Equal(t, "arn:role", account.Spec.Sts.Arn)
		assert.Equal(t, "ext", account.Spec.Sts.ExternalID)
		assert.Equal(t, "aws-us-gov", *account.Spec.Partition)
	})

	t.Run("pod identity and policies", func(t *testing.T) {
		account, _ := awsAccountEntity(ctx, "", awsModel(h, awsAccountConfig(map[string]tftypes.Value{
			"type": strVal("pod-identity"), "role_arn": strVal("arn:role"), "permission_boundary_arn": strVal("arn:boundary"),
			"policy_arns": setOfStrings("arn:p1", "arn:p2"),
		})))
		assert.Equal(t, models.V1AwsCloudAccountCredentialTypePodDashIdentity, *account.Spec.CredentialType)
		assert.Equal(t, "arn:role", account.Spec.PodIdentity.RoleArn)
		assert.Equal(t, "arn:boundary", account.Spec.PodIdentity.PermissionBoundaryArn)
		assert.ElementsMatch(t, []string{"arn:p1", "arn:p2"}, account.Spec.PolicyARNs)
	})
}

func TestAwsAccountSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewCloudAccountAwsResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_cloudaccount_aws", meta.TypeName)

	attrs := newAwsAccountHarness(t, nil).schema.Schema.Attributes
	for _, name := range []string{"aws_secured_access_key", "aws_secret_key", "external_id"} {
		assert.True(t, attrs[name].IsSensitive(), name)
	}
	for _, name := range []string{"context", "type", "partition"} {
		assert.True(t, attrs[name].IsComputed(), "%s defaults, so it is computed", name)
	}
}

func TestAwsAccountCreate(t *testing.T) {
	h := newAwsAccountHarness(t, unitTestMockAPIClient)
	for name, config := range map[string]map[string]tftypes.Value{
		"secret":       awsAccountConfig(nil),
		"secured key":  awsAccountConfig(map[string]tftypes.Value{"aws_access_key": tftypes.NewValue(tftypes.String, nil), "aws_secured_access_key": strVal("secured")}),
		"sts":          awsAccountConfig(map[string]tftypes.Value{"type": strVal("sts"), "arn": strVal("arn:role"), "external_id": strVal("ext")}),
		"pod identity": awsAccountConfig(map[string]tftypes.Value{"type": strVal("pod-identity"), "role_arn": strVal("arn:role")}),
	} {
		t.Run(name, func(t *testing.T) {
			resp := h.create(config)
			requireNoResourceDiags(t, resp.Diagnostics)
			assert.Equal(t, "test-aws-account-1", attrString(t, resp.State, "id"))
			assert.Equal(t, "aws-account", attrString(t, resp.State, "name"))
		})
	}
}

func TestAwsAccountCreateError(t *testing.T) {
	h := newAwsAccountHarness(t, unitTestMockAPINegativeClient)
	resp := h.create(awsAccountConfig(nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func awsAccountState(h *resourceHarness, extra map[string]tftypes.Value) tftypes.Value {
	attrs := map[string]tftypes.Value{
		"id": strVal("test-aws-account-id-1"), "name": strVal("old"), "context": strVal("project"), "type": strVal("secret"),
		"partition": strVal("aws"), "aws_access_key": strVal("old-key"), "aws_secret_key": strVal("kept-secret"),
	}
	for k, v := range extra {
		attrs[k] = v
	}
	return h.value(attrs)
}

func TestAwsAccountRead(t *testing.T) {
	h := newAwsAccountHarness(t, unitTestMockAPIClient)
	resp := h.read(awsAccountState(h, nil))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-aws-account-1", attrString(t, resp.State, "name"))
	assert.Equal(t, "test-access-key", attrString(t, resp.State, "aws_access_key"))
	assert.Equal(t, "kept-secret", attrString(t, resp.State, "aws_secret_key"), "the API never returns the secret key")
	assert.Equal(t, "", attrString(t, resp.State, "private_cloud_gateway_id"), "an unset optional attribute stays null")
}

func TestRefreshAwsAccount(t *testing.T) {
	ctx := context.Background()
	h := newAwsAccountHarness(t, nil)
	secret := models.V1AwsCloudAccountCredentialTypeSecret
	sts := models.V1AwsCloudAccountCredentialTypeSts
	pod := models.V1AwsCloudAccountCredentialTypePodDashIdentity
	account := func(spec *models.V1AwsCloudAccount) *models.V1AwsAccount {
		return &models.V1AwsAccount{Metadata: &models.V1ObjectMeta{Name: "acc", Annotations: map[string]string{"scope": "tenant", OverlordUID: "pcg"}}, Spec: spec}
	}

	t.Run("the secured access key stays in use", func(t *testing.T) {
		state := awsModel(h, awsAccountConfig(map[string]tftypes.Value{"aws_access_key": tftypes.NewValue(tftypes.String, nil), "aws_secured_access_key": strVal("old")}))
		require.False(t, refreshAwsAccount(ctx, &state, account(&models.V1AwsCloudAccount{CredentialType: &secret, AccessKey: "from-api"}), explicitEmpty{}).HasError())
		assert.Equal(t, "from-api", state.AwsSecuredAccessKey.ValueString())
		assert.True(t, state.AwsAccessKey.IsNull(), "the other access key attribute stays unset")
		assert.Equal(t, "tenant", state.Context.ValueString())
		assert.Equal(t, "pcg", state.PrivateCloudGatewayID.ValueString())
	})

	t.Run("the deprecated access key stays in use", func(t *testing.T) {
		state := awsModel(h, awsAccountConfig(nil))
		require.False(t, refreshAwsAccount(ctx, &state, account(&models.V1AwsCloudAccount{CredentialType: &secret, AccessKey: "from-api"}), explicitEmpty{}).HasError())
		assert.Equal(t, "from-api", state.AwsAccessKey.ValueString())
		assert.True(t, state.AwsSecuredAccessKey.IsNull())
	})

	t.Run("sts", func(t *testing.T) {
		state := awsModel(h, awsAccountConfig(map[string]tftypes.Value{"type": strVal("sts")}))
		require.False(t, refreshAwsAccount(ctx, &state, account(&models.V1AwsCloudAccount{CredentialType: &sts, Sts: &models.V1AwsStsCredentials{Arn: "arn:role"}}), explicitEmpty{}).HasError())
		assert.Equal(t, "sts", state.Type.ValueString())
		assert.Equal(t, "arn:role", state.Arn.ValueString())
	})

	t.Run("pod identity, partition and policies", func(t *testing.T) {
		state := awsModel(h, awsAccountConfig(nil))
		partition := "aws-us-gov"
		require.False(t, refreshAwsAccount(ctx, &state, account(&models.V1AwsCloudAccount{
			CredentialType: &pod, Partition: &partition, PolicyARNs: []string{"arn:p1"},
			PodIdentity: &models.V1AwsPodIdentityCredentials{RoleArn: "arn:role", PermissionBoundaryArn: "arn:boundary"},
		}), explicitEmpty{}).HasError())
		assert.Equal(t, "arn:role", state.RoleArn.ValueString())
		assert.Equal(t, "arn:boundary", state.PermissionBoundaryArn.ValueString())
		assert.Equal(t, "aws-us-gov", state.Partition.ValueString())
		var policies []string
		require.False(t, state.PolicyArns.ElementsAs(ctx, &policies, false).HasError())
		assert.Equal(t, []string{"arn:p1"}, policies)
	})

	t.Run("no policies stays null", func(t *testing.T) {
		state := awsModel(h, awsAccountConfig(nil))
		require.False(t, refreshAwsAccount(ctx, &state, account(&models.V1AwsCloudAccount{CredentialType: &secret, PolicyARNs: []string{}}), explicitEmpty{}).HasError())
		assert.True(t, state.PolicyArns.IsNull())

		// SDK v2 stored an unset set as empty: that is null here, unless it was configured as empty.
		state.PolicyArns = types.SetValueMust(types.StringType, nil)
		require.False(t, refreshAwsAccount(ctx, &state, account(&models.V1AwsCloudAccount{CredentialType: &secret, PolicyARNs: []string{}}), explicitEmpty{}).HasError())
		assert.True(t, state.PolicyArns.IsNull())

		state.PolicyArns = types.SetValueMust(types.StringType, nil)
		require.False(t, refreshAwsAccount(ctx, &state, account(&models.V1AwsCloudAccount{CredentialType: &secret, PolicyARNs: []string{}}), explicitEmpty{"policy_arns": true}).HasError())
		assert.False(t, state.PolicyArns.IsNull(), "an explicitly empty set stays an empty set")
	})
}

func TestAwsAccountUpdateAndDelete(t *testing.T) {
	h := newAwsAccountHarness(t, unitTestMockAPIClient)
	state := awsAccountState(h, nil)
	upd := h.update(awsAccountConfig(map[string]tftypes.Value{"aws_secret_key": strVal("new-secret")}), state)
	requireNoResourceDiags(t, upd.Diagnostics)
	assert.Equal(t, "test-aws-account-id-1", attrString(t, upd.State, "id"))
	assert.Equal(t, "new-secret", attrString(t, upd.State, "aws_secret_key"))

	requireNoResourceDiags(t, h.delete(state).Diagnostics)
}

// When Palette rejects an update, the state keeps the values from before the apply.
func TestAwsAccountUpdateFailureKeepsPriorState(t *testing.T) {
	h := newAwsAccountHarness(t, unitTestMockAPINegativeClient)
	state := awsAccountState(h, nil)
	upd := h.update(awsAccountConfig(map[string]tftypes.Value{"aws_secret_key": strVal("new-secret")}), state)
	require.True(t, upd.Diagnostics.HasError(), "the negative mock rejects the update")
	assert.Equal(t, "kept-secret", attrString(t, upd.State, "aws_secret_key"))
	assert.Equal(t, "old", attrString(t, upd.State, "name"))
}

// PLT-2553: Palette rejects an STS external ID that is not the tenant's own. When it rejects an
// update, the state keeps the previous external_id, which a refresh cannot restore because
// Palette never returns it.
func TestAwsAccountUpdateFailureKeepsPriorExternalID(t *testing.T) {
	h := newAwsAccountHarness(t, unitTestMockAPINegativeClient)
	sts := func(externalID string) map[string]tftypes.Value {
		return awsAccountConfig(map[string]tftypes.Value{
			"type": strVal("sts"), "arn": strVal("arn:aws:iam::123456789012:role/palette"), "external_id": strVal(externalID),
			"aws_access_key": tftypes.NewValue(tftypes.String, nil), "aws_secret_key": tftypes.NewValue(tftypes.String, nil),
		})
	}
	state := h.value(func() map[string]tftypes.Value {
		m := sts("tenant-external-id")
		m["id"] = strVal("test-aws-account-id-1")
		return m
	}())
	upd := h.update(sts("rejected-external-id"), state)
	require.True(t, upd.Diagnostics.HasError())
	assert.Equal(t, "tenant-external-id", attrString(t, upd.State, "external_id"))
}

func TestAwsAccountImport(t *testing.T) {
	h := newAwsAccountHarness(t, unitTestMockAPIClient)
	ok := h.importState("test-import-acc-id:project")
	requireNoResourceDiags(t, ok.Diagnostics)
	assert.Equal(t, "test-import-acc-id", attrString(t, ok.State, "id"))
	assert.Equal(t, "project", attrString(t, ok.State, "context"))

	for _, bad := range []string{"", "no-colon", "id:staging"} {
		assert.True(t, h.importState(bad).Diagnostics.HasError(), "import ID %q must be rejected", bad)
	}
}
