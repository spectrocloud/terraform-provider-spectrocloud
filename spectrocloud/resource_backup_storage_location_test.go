package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/spectrocloud/terraform-provider-spectrocloud/tests/mockApiServer/routes"
)

// UIDs of the locations served by tests/mockApiServer/routes/mockBackup.go.
const (
	testS3BSLUID    = "test-bsl-location-id"
	testMinioBSLUID = "test-minio-bsl-id"
	testGCPBSLUID   = "test-gcp-bsl-id"
	testAzureBSLUID = "test-azure-bsl-id"
)

func newBSLHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewBackupStorageLocationResource(), meta)
}

// bslBlock builds a one element list block.
func bslBlock(h *resourceHarness, block string, attrs map[string]tftypes.Value) tftypes.Value {
	elemType := h.objType.AttributeTypes[block].(tftypes.List).ElementType
	values := map[string]tftypes.Value{}
	for name, typ := range elemType.(tftypes.Object).AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	for k, v := range attrs {
		values[k] = v
	}
	return tftypes.NewValue(tftypes.List{ElementType: elemType}, []tftypes.Value{
		tftypes.NewValue(elemType, values),
	})
}

func emptyBSLBlock(h *resourceHarness, block string) tftypes.Value {
	return tftypes.NewValue(h.objType.AttributeTypes[block], []tftypes.Value{})
}

func bslS3Config(h *resourceHarness, provider string) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"name":             strVal("test-bsl-location"),
		"storage_provider": strVal(provider),
		"context":          strVal("project"),
		"is_default":       boolVal(false),
		"region":           strVal("test-east"),
		"bucket_name":      strVal("test-bucket"),
		"s3": bslBlock(h, "s3", map[string]tftypes.Value{
			"credential_type": strVal("secret"),
			"access_key":      strVal("test-access-key"),
			"secret_key":      strVal("test-secret-key"),
			"s3_url":          strVal("s3://test/test"),
		}),
	}
}

func bslGCPConfig(h *resourceHarness, projectID string) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"name":             strVal("test-gcp-bsl"),
		"storage_provider": strVal("gcp"),
		"context":          strVal("project"),
		"is_default":       boolVal(false),
		"bucket_name":      strVal("test-gcp-bucket"),
		"gcp_storage_config": bslBlock(h, "gcp_storage_config", map[string]tftypes.Value{
			"project_id":           strVal(projectID),
			"gcp_json_credentials": strVal(`{"type":"service_account"}`),
		}),
	}
}

func bslAzureConfig(h *resourceHarness) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"name":             strVal("test-azure-bsl"),
		"storage_provider": strVal("azure"),
		"context":          strVal("project"),
		"is_default":       boolVal(false),
		"azure_storage_config": bslBlock(h, "azure_storage_config", map[string]tftypes.Value{
			"container_name":      strVal("test-container"),
			"storage_name":        strVal("teststorage"),
			"stock_keeping_unit":  strVal("Standard_LRS"),
			"resource_group":      strVal("test-rg"),
			"azure_tenant_id":     strVal("test-tenant-id"),
			"azure_client_id":     strVal("test-client-id"),
			"subscription_id":     strVal("test-sub-id"),
			"azure_client_secret": strVal("azure-secret"),
		}),
	}
}

func bslState(h *resourceHarness, id string, cfg map[string]tftypes.Value) tftypes.Value {
	attrs := map[string]tftypes.Value{"id": strVal(id)}
	for k, v := range cfg {
		attrs[k] = v
	}
	return h.value(attrs)
}

func TestBSLSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewBackupStorageLocationResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_backup_storage_location", meta.TypeName)

	h := newBSLHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
	for _, name := range []string{"storage_provider", "context", "is_default"} {
		assert.True(t, h.schema.Schema.Attributes[name].IsComputed(), name)
	}
	for value, ok := range map[string]bool{"aws": true, "minio": true, "gcp": true, "azure": true, "s4": false} {
		assert.Equal(t, ok, stringAttributeValid(t, h, "storage_provider", value), value)
	}
	for value, ok := range map[string]bool{"project": true, "tenant": true, "system": false} {
		assert.Equal(t, ok, stringAttributeValid(t, h, "context", value), value)
	}
}

func TestValidateBackupStorageLocation(t *testing.T) {
	ctx := context.Background()
	h := newBSLHarness(t, nil)
	model := func(cfg map[string]tftypes.Value) bslModel {
		var m bslModel
		diags := tfsdk.Plan{Schema: h.schema.Schema, Raw: h.value(cfg)}.Get(ctx, &m)
		require.False(t, diags.HasError(), "%v", diags)
		return m
	}
	with := func(base map[string]tftypes.Value, override map[string]tftypes.Value) map[string]tftypes.Value {
		out := map[string]tftypes.Value{}
		for k, v := range base {
			out[k] = v
		}
		for k, v := range override {
			out[k] = v
		}
		return out
	}
	s3 := bslS3Config(h, "aws")
	gcp := bslGCPConfig(h, "p")
	azure := bslAzureConfig(h)
	str := func(s string) tftypes.Value { return strVal(s) }

	tests := []struct {
		name    string
		cfg     map[string]tftypes.Value
		wantErr string
	}{
		{"aws ok", s3, ""},
		{"minio ok", with(s3, map[string]tftypes.Value{"storage_provider": str("minio")}), ""},
		{"gcp ok", gcp, ""},
		{"azure ok", azure, ""},
		{"aws without s3", with(s3, map[string]tftypes.Value{"s3": emptyBSLBlock(h, "s3")}), "`s3, bucket_name & region` is required"},
		{"aws without bucket", with(s3, map[string]tftypes.Value{"bucket_name": str("")}), "`s3, bucket_name & region` is required"},
		{"aws without region", with(s3, map[string]tftypes.Value{"region": tftypes.NewValue(tftypes.String, nil)}), "`s3, bucket_name & region` is required"},
		{"aws with gcp block", with(s3, map[string]tftypes.Value{"gcp_storage_config": gcp["gcp_storage_config"]}), "`gcp_storage_config or azure_storage_config` are not allowed"},
		{"aws with azure block", with(s3, map[string]tftypes.Value{"azure_storage_config": azure["azure_storage_config"]}), "`gcp_storage_config or azure_storage_config` are not allowed"},
		{"gcp without block", with(gcp, map[string]tftypes.Value{"gcp_storage_config": emptyBSLBlock(h, "gcp_storage_config")}), "`gcp_storage_config & bucket_name` is required"},
		{"gcp without bucket", with(gcp, map[string]tftypes.Value{"bucket_name": tftypes.NewValue(tftypes.String, nil)}), "`gcp_storage_config & bucket_name` is required"},
		{"gcp with region", with(gcp, map[string]tftypes.Value{"region": str("r")}), "are not allowed when location provider set to 'gcp'"},
		{"gcp with ca_cert", with(gcp, map[string]tftypes.Value{"ca_cert": str("c")}), "are not allowed when location provider set to 'gcp'"},
		{"gcp with s3", with(gcp, map[string]tftypes.Value{"s3": s3["s3"]}), "are not allowed when location provider set to 'gcp'"},
		{"azure without block", with(azure, map[string]tftypes.Value{"azure_storage_config": emptyBSLBlock(h, "azure_storage_config")}), "`azure_storage_config` is required"},
		{"azure with bucket", with(azure, map[string]tftypes.Value{"bucket_name": str("b")}), "are not allowed when location provider set to 'azure'"},
		{"azure with region", with(azure, map[string]tftypes.Value{"region": str("r")}), "are not allowed when location provider set to 'azure'"},
		{"azure with s3", with(azure, map[string]tftypes.Value{"s3": s3["s3"]}), "are not allowed when location provider set to 'azure'"},
		{"unknown values are skipped", with(s3, map[string]tftypes.Value{"storage_provider": tftypes.NewValue(tftypes.String, tftypes.UnknownValue)}), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateBackupStorageLocation(model(tt.cfg))
			if tt.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}

	t.Run("an unknown bucket is not an error", func(t *testing.T) {
		cfg := with(s3, map[string]tftypes.Value{"bucket_name": tftypes.NewValue(tftypes.String, tftypes.UnknownValue)})
		assert.NoError(t, validateBackupStorageLocation(model(cfg)))
	})
	t.Run("ModifyPlan reports the error", func(t *testing.T) {
		plan := tfsdk.Plan{Schema: h.schema.Schema, Raw: h.value(with(s3, map[string]tftypes.Value{"s3": emptyBSLBlock(h, "s3")}))}
		resp := &resource.ModifyPlanResponse{Plan: plan}
		h.r.(resource.ResourceWithModifyPlan).ModifyPlan(ctx, resource.ModifyPlanRequest{Plan: plan}, resp)
		require.True(t, resp.Diagnostics.HasError())
		destroy := &resource.ModifyPlanResponse{}
		h.r.(resource.ResourceWithModifyPlan).ModifyPlan(ctx, resource.ModifyPlanRequest{
			Plan: tfsdk.Plan{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.objType, nil)},
		}, destroy)
		assert.False(t, destroy.Diagnostics.HasError())
	})
}

func TestBSLCreate(t *testing.T) {
	h := newBSLHarness(t, unitTestMockAPIClient)
	cases := []struct {
		name string
		cfg  map[string]tftypes.Value
		id   string
	}{
		{"aws", bslS3Config(h, "aws"), "test-backup-location-id"},
		{"minio", bslS3Config(h, "minio"), testMinioBSLUID},
		{"gcp", bslGCPConfig(h, "test-project"), testGCPBSLUID},
		{"azure", bslAzureConfig(h), testAzureBSLUID},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			resp := h.create(tt.cfg)
			requireNoResourceDiags(t, resp.Diagnostics)
			assert.Equal(t, tt.id, attrString(t, resp.State, "id"))
		})
	}

	t.Run("gcp credentials rejected by validation", func(t *testing.T) {
		resp := h.create(bslGCPConfig(h, routes.GcpBackupStorageLocationValidateRejectProjectID))
		require.True(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull(), "nothing is saved")
	})
	t.Run("missing block", func(t *testing.T) {
		cfg := bslS3Config(h, "aws")
		cfg["s3"] = emptyBSLBlock(h, "s3")
		resp := h.create(cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "`s3` block is required")
	})
}

func TestBSLRead(t *testing.T) {
	h := newBSLHarness(t, unitTestMockAPIClient)

	t.Run("aws keeps the secret in state", func(t *testing.T) {
		cfg := bslS3Config(h, "aws")
		cfg["name"] = strVal("outdated")
		cfg["region"] = strVal("outdated")
		resp := h.read(bslState(h, testS3BSLUID, cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-bsl-location", attrString(t, resp.State, "name"))
		assert.Equal(t, "test-east", attrString(t, resp.State, "region"))
		assert.Equal(t, "test-bucket", attrString(t, resp.State, "bucket_name"))
		assert.Equal(t, "test-cert", attrString(t, resp.State, "ca_cert"))
		var s3 []bslS3Model
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("s3"), &s3).HasError())
		require.Len(t, s3, 1)
		assert.Equal(t, "secret", s3[0].CredentialType.ValueString())
		assert.Equal(t, "test-access-key", s3[0].AccessKey.ValueString())
		assert.Equal(t, "test-secret-key", s3[0].SecretKey.ValueString())
		assert.Equal(t, "s3://test/test", s3[0].S3URL.ValueString())
		assert.True(t, s3[0].S3ForcePathStyle.IsNull(), "false from Palette stays unset")
		assert.True(t, s3[0].ARN.IsNull())
	})

	t.Run("minio", func(t *testing.T) {
		cfg := bslS3Config(h, "minio")
		cfg["s3"] = emptyBSLBlock(h, "s3")
		resp := h.read(bslState(h, testMinioBSLUID, cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-minio-bsl", attrString(t, resp.State, "name"))
		assert.Equal(t, "test-minio-bucket", attrString(t, resp.State, "bucket_name"))
		var s3 []bslS3Model
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("s3"), &s3).HasError())
		require.Len(t, s3, 1)
		assert.Equal(t, "minio-access-key", s3[0].AccessKey.ValueString())
		assert.Equal(t, "minio-secret-key", s3[0].SecretKey.ValueString(), "the API value is used when state has none")
		assert.True(t, s3[0].S3ForcePathStyle.ValueBool())
	})

	t.Run("gcp keeps the credentials in state", func(t *testing.T) {
		resp := h.read(bslState(h, testGCPBSLUID, bslGCPConfig(h, "outdated")))
		requireNoResourceDiags(t, resp.Diagnostics)
		var gcp []bslGCPModel
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("gcp_storage_config"), &gcp).HasError())
		require.Len(t, gcp, 1)
		assert.Equal(t, "test-project", gcp[0].ProjectID.ValueString())
		assert.Equal(t, `{"type":"service_account"}`, gcp[0].GCPJSONCredentials.ValueString())
		assert.Equal(t, "test-gcp-bucket", attrString(t, resp.State, "bucket_name"))
	})

	t.Run("azure keeps the secret in state", func(t *testing.T) {
		resp := h.read(bslState(h, testAzureBSLUID, bslAzureConfig(h)))
		requireNoResourceDiags(t, resp.Diagnostics)
		var az []bslAzureModel
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("azure_storage_config"), &az).HasError())
		require.Len(t, az, 1)
		assert.Equal(t, "test-container", az[0].ContainerName.ValueString())
		assert.Equal(t, "Standard_LRS", az[0].StockKeepingUnit.ValueString())
		assert.Equal(t, "test-sub-id", az[0].SubscriptionID.ValueString())
		assert.Equal(t, "azure-secret", az[0].AzureClientSecret.ValueString())
	})

	t.Run("a location of another type leaves the settings alone", func(t *testing.T) {
		cfg := bslS3Config(h, "gcp")
		resp := h.read(bslState(h, testS3BSLUID, cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-bsl-location", attrString(t, resp.State, "name"))
		assert.Equal(t, "test-east", attrString(t, resp.State, "region"))
	})

	t.Run("unknown location is removed", func(t *testing.T) {
		resp := h.read(bslState(h, "does-not-exist", bslS3Config(h, "aws")))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
}

func TestBSLUpdate(t *testing.T) {
	h := newBSLHarness(t, unitTestMockAPIClient)
	cases := []struct {
		name string
		cfg  map[string]tftypes.Value
		id   string
	}{
		{"aws", bslS3Config(h, "aws"), testS3BSLUID},
		{"minio", bslS3Config(h, "minio"), testMinioBSLUID},
		{"gcp", bslGCPConfig(h, "test-project"), testGCPBSLUID},
		{"azure", bslAzureConfig(h), testAzureBSLUID},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			cfg := map[string]tftypes.Value{}
			for k, v := range tt.cfg {
				cfg[k] = v
			}
			cfg["is_default"] = boolVal(true)
			resp := h.update(cfg, bslState(h, tt.id, tt.cfg))
			requireNoResourceDiags(t, resp.Diagnostics)
			assert.Equal(t, tt.id, attrString(t, resp.State, "id"))
			assert.True(t, attrBool(t, resp.State, "is_default"))
		})
	}

	t.Run("failure keeps the prior state", func(t *testing.T) {
		prior := bslState(h, testGCPBSLUID, bslGCPConfig(h, "test-project"))
		resp := h.update(bslGCPConfig(h, routes.GcpBackupStorageLocationValidateRejectProjectID), prior)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, attrBool(t, resp.State, "is_default"))
		assert.Equal(t, testGCPBSLUID, attrString(t, resp.State, "id"))
	})
}

func TestBSLDelete(t *testing.T) {
	h := newBSLHarness(t, unitTestMockAPIClient)
	requireNoResourceDiags(t, h.delete(bslState(h, testS3BSLUID, bslS3Config(h, "aws"))).Diagnostics)
	hn := newBSLHarness(t, unitTestMockAPINegativeClient)
	require.True(t, hn.delete(bslState(hn, testS3BSLUID, bslS3Config(hn, "aws"))).Diagnostics.HasError())
}

func TestBSLImport(t *testing.T) {
	h := newBSLHarness(t, unitTestMockAPIClient)
	t.Run("by name", func(t *testing.T) {
		resp := h.importState("test-bsl-location:project")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-bsl-location", attrString(t, resp.State, "name"))
		assert.Equal(t, testS3BSLUID, attrString(t, resp.State, "id"))
		assert.Equal(t, "project", attrString(t, resp.State, "context"))
		assert.Equal(t, "aws", attrString(t, resp.State, "storage_provider"))
	})
	t.Run("by UID in the tenant context", func(t *testing.T) {
		resp := h.importState(testMinioBSLUID + ":tenant")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, testMinioBSLUID, attrString(t, resp.State, "id"))
		assert.Equal(t, "tenant", attrString(t, resp.State, "context"))
		assert.Equal(t, "minio", attrString(t, resp.State, "storage_provider"))
	})
	t.Run("the context defaults to project", func(t *testing.T) {
		resp := h.importState("test-gcp-bsl")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "project", attrString(t, resp.State, "context"))
		assert.Equal(t, "gcp", attrString(t, resp.State, "storage_provider"))
	})
	t.Run("invalid context", func(t *testing.T) {
		resp := h.importState(testS3BSLUID + ":system")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "invalid context")
	})
	t.Run("empty ID", func(t *testing.T) {
		require.True(t, h.importState("").Diagnostics.HasError())
	})
	t.Run("not found", func(t *testing.T) {
		resp := h.importState("nope:project")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "not found in context project")
	})
	t.Run("API error", func(t *testing.T) {
		hn := newBSLHarness(t, unitTestMockAPINegativeClient)
		require.True(t, hn.importState("test-bsl-location").Diagnostics.HasError())
	})
}

func TestFlattenBSLS3Variants(t *testing.T) {
	ctx := context.Background()
	secret := models.V1AwsCloudAccountCredentialTypeSecret
	sts := models.V1AwsCloudAccountCredentialTypeSts
	force := true
	location := func(cred *models.V1AwsCloudAccount) *models.V1UserAssetsLocationS3 {
		bucket, region := "b", "r"
		return &models.V1UserAssetsLocationS3{Spec: &models.V1UserAssetsLocationS3Spec{Config: &models.V1S3StorageConfig{
			BucketName: &bucket, Region: &region, S3ForcePathStyle: &force, Credentials: cred,
		}}}
	}
	empty := types.ListNull(types.ObjectType{AttrTypes: bslS3AttrTypes})

	t.Run("sts", func(t *testing.T) {
		state := bslModel{S3: empty}
		diags := flattenBSLS3(ctx, &state, location(&models.V1AwsCloudAccount{
			CredentialType: &sts, Sts: &models.V1AwsStsCredentials{Arn: "arn:aws:iam::1:role/x", ExternalID: "ext"},
		}), true, explicitEmpty{})
		requireNoResourceDiags(t, diags)
		s3, ok, _ := firstElement[bslS3Model](ctx, state.S3)
		require.True(t, ok)
		assert.Equal(t, "sts", s3.CredentialType.ValueString())
		assert.Equal(t, "arn:aws:iam::1:role/x", s3.ARN.ValueString())
		assert.Equal(t, "ext", s3.ExternalID.ValueString())
		assert.True(t, s3.AccessKey.IsNull())
		assert.True(t, s3.S3ForcePathStyle.ValueBool())
	})
	t.Run("minio ignores sts", func(t *testing.T) {
		state := bslModel{S3: empty}
		requireNoResourceDiags(t, flattenBSLS3(ctx, &state, location(&models.V1AwsCloudAccount{
			CredentialType: &sts, Sts: &models.V1AwsStsCredentials{Arn: "arn"},
		}), false, explicitEmpty{}))
		s3, _, _ := firstElement[bslS3Model](ctx, state.S3)
		assert.True(t, s3.ARN.IsNull())
	})
	t.Run("a masked secret is not stored", func(t *testing.T) {
		state := bslModel{S3: empty}
		requireNoResourceDiags(t, flattenBSLS3(ctx, &state, location(&models.V1AwsCloudAccount{
			CredentialType: &secret, AccessKey: "ak", SecretKey: "****",
		}), true, explicitEmpty{}))
		s3, _, _ := firstElement[bslS3Model](ctx, state.S3)
		assert.Equal(t, "ak", s3.AccessKey.ValueString())
		assert.True(t, s3.SecretKey.IsNull())
	})
	t.Run("an explicit false stays false", func(t *testing.T) {
		f := false
		loc := location(&models.V1AwsCloudAccount{CredentialType: &secret})
		loc.Spec.Config.S3ForcePathStyle = &f
		prior, _ := listOf(ctx, bslS3AttrTypes, []bslS3Model{{
			S3ForcePathStyle: types.BoolValue(false), CredentialType: types.StringValue("secret"),
			S3URL: types.StringNull(), AccessKey: types.StringNull(), SecretKey: types.StringNull(),
			ARN: types.StringNull(), ExternalID: types.StringNull(),
		}})
		state := bslModel{S3: prior}
		requireNoResourceDiags(t, flattenBSLS3(ctx, &state, loc, true, explicitEmpty{"s3.s3_force_path_style": true}))
		s3, _, _ := firstElement[bslS3Model](ctx, state.S3)
		assert.False(t, s3.S3ForcePathStyle.IsNull())
		assert.False(t, s3.S3ForcePathStyle.ValueBool())
	})
	t.Run("an incomplete response changes nothing", func(t *testing.T) {
		state := bslModel{S3: empty}
		requireNoResourceDiags(t, flattenBSLS3(ctx, &state, &models.V1UserAssetsLocationS3{}, true, explicitEmpty{}))
		assert.True(t, state.S3.IsNull())
		requireNoResourceDiags(t, flattenBSLGCP(ctx, &state, &models.V1UserAssetsLocationGcp{}, explicitEmpty{}))
		requireNoResourceDiags(t, flattenBSLAzure(ctx, &state, &models.V1UserAssetsLocationAzure{}))
	})
	t.Run("azure without credentials", func(t *testing.T) {
		state := bslModel{Azure: types.ListNull(types.ObjectType{AttrTypes: bslAzureAttrTypes})}
		requireNoResourceDiags(t, flattenBSLAzure(ctx, &state, &models.V1UserAssetsLocationAzure{
			Spec: &models.V1UserAssetsLocationAzureSpec{Config: &models.V1AzureStorageConfig{Sku: "s"}},
		}))
		az, ok, _ := firstElement[bslAzureModel](ctx, state.Azure)
		require.True(t, ok)
		assert.Equal(t, "s", az.StockKeepingUnit.ValueString())
		assert.True(t, az.AzureClientSecret.IsNull())
	})
}

func TestToBSLConversions(t *testing.T) {
	ctx := context.Background()
	h := newBSLHarness(t, nil)
	model := func(cfg map[string]tftypes.Value) bslModel {
		var m bslModel
		require.False(t, tfsdk.Plan{Schema: h.schema.Schema, Raw: h.value(cfg)}.Get(ctx, &m).HasError())
		return m
	}

	s3cfg := bslS3Config(h, "aws")
	s3cfg["ca_cert"] = strVal("cert")
	s3cfg["is_default"] = boolVal(true)
	entity, cred, err := toBSLS3(ctx, model(s3cfg))
	require.NoError(t, err)
	assert.Equal(t, "test-bsl-location", entity.Metadata.Name)
	assert.Equal(t, "test-bucket", *entity.Spec.Config.BucketName)
	assert.Equal(t, "test-east", *entity.Spec.Config.Region)
	assert.Equal(t, "cert", entity.Spec.Config.CaCert)
	assert.Equal(t, "s3://test/test", entity.Spec.Config.S3URL)
	assert.False(t, *entity.Spec.Config.S3ForcePathStyle)
	assert.True(t, entity.Spec.IsDefault)
	assert.Equal(t, "test-access-key", entity.Spec.Config.Credentials.AccessKey)
	assert.Equal(t, "test-secret-key", entity.Spec.Config.Credentials.SecretKey)
	assert.Equal(t, "s3://test/test", cred.Folder)
	assert.Equal(t, "test-bucket", *cred.Bucket)

	gcp, gcpCred, err := toBSLGCP(ctx, model(bslGCPConfig(h, "proj")))
	require.NoError(t, err)
	assert.Equal(t, "proj", gcp.Spec.Config.ProjectID)
	assert.Equal(t, StorageProviderGCP, gcp.Spec.Type)
	assert.Equal(t, `{"type":"service_account"}`, gcpCred.Credentials.JSONCredentials)

	az, azCred, err := toBSLAzure(ctx, model(bslAzureConfig(h)))
	require.NoError(t, err)
	assert.Equal(t, "test-container", *az.Spec.Config.ContainerName)
	assert.Equal(t, "public", *az.Spec.Config.Credentials.ClientCloud)
	assert.Equal(t, StorageProviderAzure, az.Spec.Type)
	assert.Equal(t, "AzurePublicCloud", *azCred.AzureEnvironment)
	assert.Equal(t, "azure-secret", *azCred.ClientSecret)

	_, _, err = toBSLGCP(ctx, model(s3cfg))
	assert.Error(t, err)
	_, _, err = toBSLAzure(ctx, model(s3cfg))
	assert.Error(t, err)
}

func TestToAwsAccountCredential(t *testing.T) {
	secret := toAwsAccountCredential(bslS3Model{
		CredentialType: types.StringValue("secret"), AccessKey: types.StringValue("a"), SecretKey: types.StringValue("s"),
	})
	assert.Equal(t, models.V1AwsCloudAccountCredentialTypeSecret, *secret.CredentialType)
	assert.Equal(t, "a", secret.AccessKey)
	assert.Equal(t, "s", secret.SecretKey)

	unset := toAwsAccountCredential(bslS3Model{CredentialType: types.StringNull()})
	assert.Equal(t, models.V1AwsCloudAccountCredentialTypeSecret, *unset.CredentialType)

	sts := toAwsAccountCredential(bslS3Model{
		CredentialType: types.StringValue("sts"), ARN: types.StringValue("arn"), ExternalID: types.StringValue("ext"),
	})
	assert.Equal(t, models.V1AwsCloudAccountCredentialTypeSts, *sts.CredentialType)
	assert.Equal(t, "arn", sts.Sts.Arn)
	assert.Equal(t, "ext", sts.Sts.ExternalID)
}

func TestMapAPITypeToTerraformProviderDefault(t *testing.T) {
	assert.Equal(t, "aws", mapAPITypeToTerraformProvider(""))
}
