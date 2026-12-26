package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newAuditTrailHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewAuditTrailResource(), meta)
}

func objectTf(attrTypes map[string]tftypes.Type) tftypes.Object {
	return tftypes.Object{AttributeTypes: attrTypes}
}

var (
	cloudWatchTf = objectTf(map[string]tftypes.Type{
		"group": tftypes.String, "region": tftypes.String, "stream": tftypes.String, "credential_type": tftypes.String,
		"access_key": tftypes.String, "secret_key": tftypes.String, "arn": tftypes.String, "external_id": tftypes.String,
		"partition": tftypes.String,
	})
	splunkTLSTf = objectTf(map[string]tftypes.Type{
		"ca_cert_base64": tftypes.String, "tls_verification": tftypes.Bool, "insecure_skip_verify": tftypes.Bool,
	})
	splunkTf = objectTf(map[string]tftypes.Type{
		"hec_url": tftypes.String, "token": tftypes.String, "index": tftypes.String, "source": tftypes.String,
		"tls_config": tftypes.List{ElementType: splunkTLSTf},
	})
)

// cloudWatchBlock is a cloudwatch block with the defaults, plus the given attributes.
func cloudWatchBlock(vals map[string]tftypes.Value) tftypes.Value {
	all := map[string]tftypes.Value{
		"group": strVal("logs"), "region": strVal("us-east-1"), "credential_type": strVal("secret"), "partition": strVal("aws"),
		"access_key": strVal("AKIATEST"), "secret_key": strVal("secret"),
	}
	for k, v := range vals {
		all[k] = v
	}
	return tfList(cloudWatchTf, tfObj(cloudWatchTf, all))
}

// splunkBlock is a splunk block, with a tls_config block when tls is not nil.
func splunkBlock(vals map[string]tftypes.Value, tls map[string]tftypes.Value) tftypes.Value {
	all := map[string]tftypes.Value{
		"hec_url": strVal("https://splunk.example.com:8088"), "token": strVal("hec-token"),
		"tls_config": tfList(splunkTLSTf),
	}
	if tls != nil {
		tlsAll := map[string]tftypes.Value{
			"insecure_skip_verify": boolVal(true),
			"tls_verification":     tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue),
		}
		for k, v := range tls {
			tlsAll[k] = v
		}
		all["tls_config"] = tfList(splunkTLSTf, tfObj(splunkTLSTf, tlsAll))
	}
	for k, v := range vals {
		all[k] = v
	}
	return tfList(splunkTf, tfObj(splunkTf, all))
}

func auditTrailConfig(name, auditType string, cloudwatch, splunk tftypes.Value) map[string]tftypes.Value {
	cfg := map[string]tftypes.Value{
		"name":       strVal(name),
		"type":       strVal(auditType),
		"cloudwatch": tfList(cloudWatchTf),
		"splunk":     tfList(splunkTf),
	}
	if cloudwatch.Type() != nil {
		cfg["cloudwatch"] = cloudwatch
	}
	if splunk.Type() != nil {
		cfg["splunk"] = splunk
	}
	return cfg
}

var noBlock = tftypes.Value{}

func auditTrailState(h *resourceHarness, id string, cfg map[string]tftypes.Value) tftypes.Value {
	attrs := map[string]tftypes.Value{"id": strVal(id)}
	for k, v := range cfg {
		attrs[k] = v
	}
	return h.value(attrs)
}

// blockOf decodes the first element of a block of a state.
func blockOf[T any](t *testing.T, state tfsdk.State, name string) (T, bool) {
	t.Helper()
	var list types.List
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &list).HasError())
	elem, ok, diags := firstElement[T](context.Background(), list)
	require.False(t, diags.HasError())
	return elem, ok
}

func TestAuditTrailSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewAuditTrailResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_audit_trail", meta.TypeName)

	h := newAuditTrailHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version)
	for _, block := range []string{"cloudwatch", "splunk", "timeouts"} {
		assert.Contains(t, h.schema.Schema.Blocks, block)
	}
	assert.True(t, h.schema.Schema.Attributes["name"].IsRequired())
	assert.True(t, h.schema.Schema.Attributes["type"].IsRequired())
}

func cwModel(vals cloudWatchModel) cloudWatchModel {
	fill := func(s *types.String, def types.String) {
		if s.IsNull() && def.ValueString() != "" {
			*s = def
		}
	}
	fill(&vals.CredentialType, types.StringValue("secret"))
	fill(&vals.Partition, types.StringValue("aws"))
	return vals
}

func auditModel(t *testing.T, auditType string, cw []cloudWatchModel, sp []splunkModel) auditTrailModel {
	ctx := context.Background()
	cwList, diags := listOf(ctx, cloudWatchAttrTypes, cw)
	require.False(t, diags.HasError())
	spList, diags := listOf(ctx, splunkAttrTypes, sp)
	require.False(t, diags.HasError())
	return auditTrailModel{Name: types.StringValue("n"), Type: types.StringValue(auditType), CloudWatch: cwList, Splunk: spList}
}

func nullCW() cloudWatchModel {
	return cloudWatchModel{
		Group: types.StringValue("g"), Region: types.StringValue("r"), Stream: types.StringNull(), CredentialType: types.StringNull(),
		AccessKey: types.StringNull(), SecretKey: types.StringNull(), ARN: types.StringNull(), ExternalID: types.StringNull(), Partition: types.StringNull(),
	}
}

func TestValidateAuditTrail(t *testing.T) {
	ctx := context.Background()
	secretCW := cwModel(func() cloudWatchModel {
		m := nullCW()
		m.AccessKey, m.SecretKey = types.StringValue("a"), types.StringValue("s")
		return m
	}())
	splunk := splunkModel{HecURL: types.StringValue("https://h"), Token: types.StringValue("t"), Index: types.StringNull(), Source: types.StringNull(), TLSConfig: types.ListNull(types.ObjectType{AttrTypes: splunkTLSAttrTypes})}

	for name, tc := range map[string]struct {
		model   auditTrailModel
		wantErr string
	}{
		"valid cloudwatch":         {auditModel(t, "cloudwatch", []cloudWatchModel{secretCW}, nil), ""},
		"valid splunk":             {auditModel(t, "splunk", nil, []splunkModel{splunk}), ""},
		"cloudwatch without block": {auditModel(t, "cloudwatch", nil, nil), "`cloudwatch` block is required when `type` is `cloudwatch`"},
		"cloudwatch with splunk":   {auditModel(t, "cloudwatch", []cloudWatchModel{secretCW}, []splunkModel{splunk}), "`splunk` block must not be set when `type` is `cloudwatch`"},
		"splunk without block":     {auditModel(t, "splunk", nil, nil), "`splunk` block is required when `type` is `splunk`"},
		"splunk with cloudwatch":   {auditModel(t, "splunk", []cloudWatchModel{secretCW}, []splunkModel{splunk}), "`cloudwatch` block must not be set when `type` is `splunk`"},
		"secret without keys":      {auditModel(t, "cloudwatch", []cloudWatchModel{cwModel(nullCW())}, nil), "`access_key` and `secret_key` are required when `credential_type` is `secret`"},
		"sts without arn":          {auditModel(t, "cloudwatch", []cloudWatchModel{func() cloudWatchModel { m := cwModel(nullCW()); m.CredentialType = types.StringValue("sts"); return m }()}, nil), "`arn` is required when `credential_type` is `sts`"},
		"sts with arn": {auditModel(t, "cloudwatch", []cloudWatchModel{func() cloudWatchModel {
			m := cwModel(nullCW())
			m.CredentialType = types.StringValue("sts")
			m.ARN = types.StringValue("arn")
			return m
		}()}, nil), ""},
		"empty credential type is secret": {auditModel(t, "cloudwatch", []cloudWatchModel{func() cloudWatchModel { m := nullCW(); m.CredentialType = types.StringValue(""); return m }()}, nil), "`access_key` and `secret_key` are required"},
		"splunk without token":            {auditModel(t, "splunk", nil, []splunkModel{func() splunkModel { s := splunk; s.Token = types.StringValue(""); return s }()}), "`hec_url` and `token` are required in the `splunk` block"},
		"unknown keys are not checked": {auditModel(t, "cloudwatch", []cloudWatchModel{func() cloudWatchModel {
			m := cwModel(nullCW())
			m.AccessKey, m.SecretKey = types.StringUnknown(), types.StringUnknown()
			return m
		}()}, nil), ""},
		"unknown token is not checked": {auditModel(t, "splunk", nil, []splunkModel{func() splunkModel { s := splunk; s.Token = types.StringUnknown(); return s }()}), ""},
	} {
		err := validateAuditTrail(ctx, tc.model)
		if tc.wantErr == "" {
			assert.NoError(t, err, name)
		} else {
			require.Error(t, err, name)
			assert.Contains(t, err.Error(), tc.wantErr, name)
		}
	}

	t.Run("unknown type is not checked", func(t *testing.T) {
		m := auditModel(t, "cloudwatch", nil, nil)
		m.Type = types.StringUnknown()
		assert.NoError(t, validateAuditTrail(ctx, m))
	})
}

func TestAuditTrailModifyPlan(t *testing.T) {
	h := newAuditTrailHarness(t, nil)
	modify := func(cfg map[string]tftypes.Value) *resource.ModifyPlanResponse {
		req := resource.ModifyPlanRequest{
			Config: tfsdk.Config{Schema: h.schema.Schema, Raw: h.value(cfg)},
			Plan:   tfsdk.Plan{Schema: h.schema.Schema, Raw: h.plan(cfg)},
			State:  h.tfState(tftypes.NewValue(h.objType, nil)),
		}
		resp := &resource.ModifyPlanResponse{Plan: req.Plan}
		h.r.(resource.ResourceWithModifyPlan).ModifyPlan(context.Background(), req, resp)
		return resp
	}
	requireNoResourceDiags(t, modify(auditTrailConfig("n", "cloudwatch", cloudWatchBlock(nil), noBlock)).Diagnostics)
	resp := modify(auditTrailConfig("n", "splunk", cloudWatchBlock(nil), splunkBlock(nil, nil)))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "`cloudwatch` block must not be set")

	destroy := &resource.ModifyPlanResponse{}
	h.r.(resource.ResourceWithModifyPlan).ModifyPlan(context.Background(), resource.ModifyPlanRequest{
		Plan: tfsdk.Plan{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.objType, nil)},
	}, destroy)
	requireNoResourceDiags(t, destroy.Diagnostics)
}

func TestInvertSiblingBool(t *testing.T) {
	h := newAuditTrailHarness(t, nil)
	tlsPath := path.Root("splunk").AtListIndex(0).AtName("tls_config").AtListIndex(0).AtName("tls_verification")
	modify := func(insecure tftypes.Value) types.Bool {
		cfg := auditTrailConfig("n", "splunk", noBlock, splunkBlock(nil, map[string]tftypes.Value{"insecure_skip_verify": insecure}))
		req := planmodifier.BoolRequest{Path: tlsPath, Plan: tfsdk.Plan{Schema: h.schema.Schema, Raw: h.plan(cfg)}, PlanValue: types.BoolUnknown()}
		resp := &planmodifier.BoolResponse{PlanValue: types.BoolUnknown()}
		invertSiblingBool{sibling: "insecure_skip_verify"}.PlanModifyBool(context.Background(), req, resp)
		return resp.PlanValue
	}
	assert.Equal(t, types.BoolValue(false), modify(boolVal(true)))
	assert.Equal(t, types.BoolValue(true), modify(boolVal(false)))
	assert.True(t, modify(tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue)).IsUnknown())
	assert.True(t, modify(tftypes.NewValue(tftypes.Bool, nil)).IsUnknown())

	// destroy
	resp := &planmodifier.BoolResponse{PlanValue: types.BoolUnknown()}
	invertSiblingBool{sibling: "x"}.PlanModifyBool(context.Background(), planmodifier.BoolRequest{Path: tlsPath, Plan: tfsdk.Plan{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.objType, nil)}}, resp)
	assert.True(t, resp.PlanValue.IsUnknown())
	assert.NotEmpty(t, invertSiblingBool{sibling: "x"}.Description(context.Background()))
	assert.NotEmpty(t, invertSiblingBool{sibling: "x"}.MarkdownDescription(context.Background()))
}

func TestToCloudWatchPayloads(t *testing.T) {
	cw := cloudWatchModel{
		Group: types.StringValue("logs"), Region: types.StringValue("us-east-1"), Stream: types.StringValue("audit"),
		CredentialType: types.StringValue("secret"), AccessKey: types.StringValue("AKIATEST"), SecretKey: types.StringValue("secret"),
		Partition: types.StringValue("aws"),
	}

	t.Run("data sink config", func(t *testing.T) {
		config := toCloudWatchDataSinkConfig("test-cw", cw, "uid-123")
		assert.Equal(t, "test-cw", config.Metadata.Name)
		assert.Equal(t, "uid-123", config.Metadata.UID)
		require.Len(t, config.Spec.AuditDataSinks, 1)
		sink := config.Spec.AuditDataSinks[0]
		assert.Equal(t, models.V1DataSinkableSpecTypeCloudwatch, sink.Type)
		assert.Equal(t, "logs", sink.CloudWatch.Group)
		assert.Equal(t, "audit", sink.CloudWatch.Stream)
		assert.Equal(t, "AKIATEST", sink.CloudWatch.Credentials.AccessKey)
		assert.Equal(t, models.V1AwsCloudAccountCredentialTypeSecret, *sink.CloudWatch.Credentials.CredentialType)
	})

	t.Run("no uid on create", func(t *testing.T) {
		assert.Empty(t, toCloudWatchDataSinkConfig("n", cw, "").Metadata.UID)
	})

	t.Run("validate config", func(t *testing.T) {
		got := toCloudWatchValidateConfig(cw)
		assert.Equal(t, "logs", got.Group)
		assert.Equal(t, "us-east-1", got.Region)
		assert.Equal(t, "secret", got.Credentials.SecretKey)
	})

	t.Run("sts credentials", func(t *testing.T) {
		sts := cw
		sts.CredentialType, sts.ARN, sts.ExternalID = types.StringValue("sts"), types.StringValue("arn:aws:iam::1:role/x"), types.StringValue("ext")
		creds := toCloudWatchCredentials(sts)
		assert.Equal(t, models.V1AwsCloudAccountCredentialTypeSts, *creds.CredentialType)
		assert.Equal(t, "arn:aws:iam::1:role/x", creds.Sts.Arn)
		assert.Equal(t, "ext", creds.Sts.ExternalID)
		assert.Empty(t, creds.AccessKey)
	})

	t.Run("defaults for the credential type and partition", func(t *testing.T) {
		bare := cw
		bare.CredentialType, bare.Partition = types.StringValue(""), types.StringValue("")
		creds := toCloudWatchCredentials(bare)
		assert.Equal(t, models.V1AwsCloudAccountCredentialTypeSecret, *creds.CredentialType)
		assert.Equal(t, "aws", *creds.Partition)
	})
}

func TestToSplunkSinkEntity(t *testing.T) {
	ctx := context.Background()
	tlsList, diags := listOf(ctx, splunkTLSAttrTypes, []splunkTLSModel{{
		CACertBase64: types.StringValue("Q0E="), InsecureSkipVerify: types.BoolValue(false), TLSVerification: types.BoolValue(true),
	}})
	require.False(t, diags.HasError())
	sp := splunkModel{
		HecURL: types.StringValue("https://splunk:8088"), Token: types.StringValue("tok"), Index: types.StringValue("main"),
		Source: types.StringValue("palette"), TLSConfig: tlsList,
	}
	entity, err := toSplunkSinkEntity(ctx, "audit", sp)
	require.NoError(t, err)
	assert.Equal(t, "audit", *entity.Name)
	assert.Equal(t, "https://splunk:8088", *entity.Spec.HecURL)
	assert.Equal(t, "tok", string(*entity.Spec.Token))
	assert.Equal(t, "main", entity.Spec.Index)
	assert.Equal(t, "palette", entity.Spec.Source)
	require.NotNil(t, entity.Spec.TLSConfig)
	assert.Equal(t, "Q0E=", entity.Spec.TLSConfig.CaCertBase64)
	assert.False(t, entity.Spec.TLSConfig.InsecureSkipVerify)
	assert.True(t, entity.Spec.TLSConfig.Enabled)

	sp.TLSConfig, _ = listOf[splunkTLSModel](ctx, splunkTLSAttrTypes, nil)
	entity, err = toSplunkSinkEntity(ctx, "audit", sp)
	require.NoError(t, err)
	assert.Nil(t, entity.Spec.TLSConfig, "no tls_config block, no TLS configuration")
}

func TestFlattenCloudWatchAuditTrail(t *testing.T) {
	ctx := context.Background()
	secret := models.V1AwsCloudAccountCredentialTypeSecret
	sts := models.V1AwsCloudAccountCredentialTypeSts
	partition := "aws-us-gov"
	apiConfig := func(creds *models.V1AwsCloudAccount) *models.V1DataSinkConfig {
		return &models.V1DataSinkConfig{
			Metadata: &models.V1ObjectMeta{Name: "from-api"},
			Spec: &models.V1DataSinkSpec{AuditDataSinks: []*models.V1DataSinkableSpec{
				nil,
				{CloudWatch: &models.V1CloudWatch{Group: "g", Region: "r", Stream: "", Credentials: creds}},
			}},
		}
	}
	prior := func(cw cloudWatchModel) auditTrailModel {
		return auditModel(t, "cloudwatch", []cloudWatchModel{cw}, nil)
	}
	first := func(m auditTrailModel) cloudWatchModel {
		cw, _, diags := firstElement[cloudWatchModel](ctx, m.CloudWatch)
		require.False(t, diags.HasError())
		return cw
	}

	t.Run("the secret key in state wins over the masked one of Palette", func(t *testing.T) {
		m := prior(cloudWatchModel{SecretKey: types.StringValue("mine")})
		diags := flattenCloudWatchAuditTrail(ctx, explicitEmpty{}, &m, apiConfig(&models.V1AwsCloudAccount{AccessKey: "AK", SecretKey: "****", CredentialType: &secret, Partition: &partition}))
		require.False(t, diags.HasError())
		cw := first(m)
		assert.Equal(t, "from-api", m.Name.ValueString())
		assert.Equal(t, "mine", cw.SecretKey.ValueString())
		assert.Equal(t, "AK", cw.AccessKey.ValueString())
		assert.Equal(t, "secret", cw.CredentialType.ValueString())
		assert.Equal(t, "aws-us-gov", cw.Partition.ValueString())
		assert.True(t, cw.Stream.IsNull(), "an empty stream stays null")
		assert.True(t, cw.ARN.IsNull())
		assert.Empty(t, m.Splunk.Elements())
	})

	t.Run("the secret key of Palette is used when state has none and it is not masked", func(t *testing.T) {
		m := prior(cloudWatchModel{})
		require.False(t, flattenCloudWatchAuditTrail(ctx, explicitEmpty{}, &m, apiConfig(&models.V1AwsCloudAccount{AccessKey: "AK", SecretKey: "plain", CredentialType: &secret})).HasError())
		cw := first(m)
		assert.Equal(t, "plain", cw.SecretKey.ValueString())
		assert.Equal(t, "aws", cw.Partition.ValueString())
	})

	t.Run("a masked secret key and none in state stays null", func(t *testing.T) {
		m := prior(cloudWatchModel{})
		require.False(t, flattenCloudWatchAuditTrail(ctx, explicitEmpty{}, &m, apiConfig(&models.V1AwsCloudAccount{SecretKey: "****", CredentialType: &secret})).HasError())
		assert.True(t, first(m).SecretKey.IsNull())
	})

	t.Run("sts", func(t *testing.T) {
		m := prior(cloudWatchModel{ExternalID: types.StringValue("mine")})
		require.False(t, flattenCloudWatchAuditTrail(ctx, explicitEmpty{}, &m, apiConfig(&models.V1AwsCloudAccount{
			CredentialType: &sts, Sts: &models.V1AwsStsCredentials{Arn: "arn:x", ExternalID: "****"},
		})).HasError())
		cw := first(m)
		assert.Equal(t, "sts", cw.CredentialType.ValueString())
		assert.Equal(t, "arn:x", cw.ARN.ValueString())
		assert.Equal(t, "mine", cw.ExternalID.ValueString())
		assert.True(t, cw.AccessKey.IsNull())
	})

	t.Run("sts external ID of Palette when not masked", func(t *testing.T) {
		m := prior(cloudWatchModel{})
		require.False(t, flattenCloudWatchAuditTrail(ctx, explicitEmpty{}, &m, apiConfig(&models.V1AwsCloudAccount{
			CredentialType: &sts, Sts: &models.V1AwsStsCredentials{Arn: "arn:x", ExternalID: "ext"},
		})).HasError())
		assert.Equal(t, "ext", first(m).ExternalID.ValueString())
	})

	t.Run("an empty optional string set explicitly stays empty", func(t *testing.T) {
		m := prior(cloudWatchModel{Stream: types.StringValue("")})
		require.False(t, flattenCloudWatchAuditTrail(ctx, explicitEmpty{"cloudwatch.stream": true}, &m, apiConfig(&models.V1AwsCloudAccount{CredentialType: &secret})).HasError())
		assert.Equal(t, "", first(m).Stream.ValueString())
		assert.False(t, first(m).Stream.IsNull())
	})

	t.Run("no cloudwatch configuration in the response", func(t *testing.T) {
		m := prior(cloudWatchModel{})
		diags := flattenCloudWatchAuditTrail(ctx, explicitEmpty{}, &m, &models.V1DataSinkConfig{})
		require.True(t, diags.HasError())
		assert.Contains(t, diags[0].Summary(), "cloudwatch audit trail configuration not found")
	})

	t.Run("no credentials keeps the credential type and partition", func(t *testing.T) {
		m := prior(cloudWatchModel{CredentialType: types.StringValue("secret"), Partition: types.StringValue("aws")})
		require.False(t, flattenCloudWatchAuditTrail(ctx, explicitEmpty{}, &m, apiConfig(nil)).HasError())
		assert.Equal(t, "secret", first(m).CredentialType.ValueString())
	})
}

func TestFlattenSplunkAuditTrail(t *testing.T) {
	ctx := context.Background()
	hec := "https://splunk.example.com:8088"
	prior := func(sp splunkModel) auditTrailModel {
		return auditModel(t, "splunk", nil, []splunkModel{sp})
	}
	first := func(m auditTrailModel) splunkModel {
		sp, _, diags := firstElement[splunkModel](ctx, m.Splunk)
		require.False(t, diags.HasError())
		return sp
	}
	noTLS := types.ListNull(types.ObjectType{AttrTypes: splunkTLSAttrTypes})

	t.Run("the token stays as it is in state", func(t *testing.T) {
		m := prior(splunkModel{Token: types.StringValue("mine"), TLSConfig: noTLS})
		diags := flattenSplunkAuditTrail(ctx, explicitEmpty{}, &m, &models.V1SplunkSink{
			Metadata: &models.V1ObjectMeta{Name: "from-api"},
			Spec:     &models.V1SplunkSinkSpec{HecURL: &hec, Index: "main", Source: "palette"},
		})
		require.False(t, diags.HasError())
		sp := first(m)
		assert.Equal(t, "from-api", m.Name.ValueString())
		assert.Equal(t, "mine", sp.Token.ValueString())
		assert.Equal(t, hec, sp.HecURL.ValueString())
		assert.Equal(t, "main", sp.Index.ValueString())
		assert.Equal(t, "palette", sp.Source.ValueString())
		assert.Empty(t, sp.TLSConfig.Elements())
		assert.Empty(t, m.CloudWatch.Elements())
	})

	t.Run("no token in state after an import", func(t *testing.T) {
		m := prior(splunkModel{Token: types.StringUnknown(), TLSConfig: noTLS})
		require.False(t, flattenSplunkAuditTrail(ctx, explicitEmpty{}, &m, &models.V1SplunkSink{Spec: &models.V1SplunkSinkSpec{HecURL: &hec}}).HasError())
		sp := first(m)
		assert.True(t, sp.Token.IsNull())
		assert.True(t, sp.Index.IsNull())
		assert.True(t, sp.Source.IsNull())
	})

	t.Run("tls configuration", func(t *testing.T) {
		m := prior(splunkModel{TLSConfig: noTLS})
		require.False(t, flattenSplunkAuditTrail(ctx, explicitEmpty{}, &m, &models.V1SplunkSink{Spec: &models.V1SplunkSinkSpec{
			HecURL: &hec, TLSConfig: &models.V1TLSCA{CaCertBase64: "Q0E=", InsecureSkipVerify: true},
		}}).HasError())
		tls, ok, _ := firstElement[splunkTLSModel](ctx, first(m).TLSConfig)
		require.True(t, ok)
		assert.Equal(t, "Q0E=", tls.CACertBase64.ValueString())
		assert.True(t, tls.InsecureSkipVerify.ValueBool())
		assert.False(t, tls.TLSVerification.ValueBool(), "tls_verification is the inverse of insecure_skip_verify")

		require.False(t, flattenSplunkAuditTrail(ctx, explicitEmpty{}, &m, &models.V1SplunkSink{Spec: &models.V1SplunkSinkSpec{
			HecURL: &hec, TLSConfig: &models.V1TLSCA{},
		}}).HasError())
		tls, _, _ = firstElement[splunkTLSModel](ctx, first(m).TLSConfig)
		assert.True(t, tls.CACertBase64.IsNull())
		assert.False(t, tls.InsecureSkipVerify.ValueBool())
		assert.True(t, tls.TLSVerification.ValueBool())
	})

	t.Run("no spec in the response", func(t *testing.T) {
		m := prior(splunkModel{TLSConfig: noTLS})
		diags := flattenSplunkAuditTrail(ctx, explicitEmpty{}, &m, &models.V1SplunkSink{})
		require.True(t, diags.HasError())
		assert.Contains(t, diags[0].Summary(), "splunk audit trail spec not found")
	})
}

func TestAuditTrailCloudWatchLifecycle(t *testing.T) {
	h := newAuditTrailHarness(t, unitTestMockAPIClient)
	cfg := auditTrailConfig("test-cw-audit", "cloudwatch", cloudWatchBlock(map[string]tftypes.Value{"stream": strVal("audit")}), noBlock)

	created := h.create(cfg)
	requireNoResourceDiags(t, created.Diagnostics)
	assert.Equal(t, "test-cw-audit-uid", attrString(t, created.State, "id"))
	cw, ok := blockOf[cloudWatchModel](t, created.State, "cloudwatch")
	require.True(t, ok)
	assert.Equal(t, "secret", cw.SecretKey.ValueString())
	assert.Equal(t, "audit", cw.Stream.ValueString())

	// Read: the mock reports the same sink, with the secret masked.
	state := auditTrailState(h, "test-cw-audit-uid", cfg)
	read := h.read(state)
	requireNoResourceDiags(t, read.Diagnostics)
	assert.Equal(t, "test-cw-audit", attrString(t, read.State, "name"))
	cw, _ = blockOf[cloudWatchModel](t, read.State, "cloudwatch")
	assert.Equal(t, "secret", cw.SecretKey.ValueString(), "the secret is kept from state")
	assert.Equal(t, "AKIATEST", cw.AccessKey.ValueString())
	assert.Equal(t, "logs", cw.Group.ValueString())

	updated := h.update(auditTrailConfig("renamed", "cloudwatch", cloudWatchBlock(map[string]tftypes.Value{"stream": strVal("audit")}), noBlock), state)
	requireNoResourceDiags(t, updated.Diagnostics)
	assert.Equal(t, "renamed", attrString(t, updated.State, "name"))
	assert.Equal(t, "test-cw-audit-uid", attrString(t, updated.State, "id"))

	requireNoResourceDiags(t, h.delete(state).Diagnostics)
}

func TestAuditTrailSplunkLifecycle(t *testing.T) {
	h := newAuditTrailHarness(t, unitTestMockAPIClient)
	cfg := auditTrailConfig("test-splunk-audit", "splunk", noBlock,
		splunkBlock(map[string]tftypes.Value{"index": strVal("main"), "source": strVal("palette-audit")}, map[string]tftypes.Value{"insecure_skip_verify": boolVal(false)}))

	created := h.create(cfg)
	requireNoResourceDiags(t, created.Diagnostics)
	assert.Equal(t, "test-splunk-audit-uid", attrString(t, created.State, "id"))
	sp, ok := blockOf[splunkModel](t, created.State, "splunk")
	require.True(t, ok)
	tls, ok, _ := firstElement[splunkTLSModel](context.Background(), sp.TLSConfig)
	require.True(t, ok)
	assert.True(t, tls.TLSVerification.ValueBool(), "tls_verification is known after create")

	// Read: the mock reports no TLS configuration, which removes the block; the token is kept.
	state := auditTrailState(h, "test-splunk-audit-uid", cfg)
	read := h.read(state)
	requireNoResourceDiags(t, read.Diagnostics)
	sp, _ = blockOf[splunkModel](t, read.State, "splunk")
	assert.Equal(t, "hec-token", sp.Token.ValueString())
	assert.Equal(t, "main", sp.Index.ValueString())
	assert.Empty(t, sp.TLSConfig.Elements())

	updated := h.update(auditTrailConfig("renamed", "splunk", noBlock, splunkBlock(nil, nil)), state)
	requireNoResourceDiags(t, updated.Diagnostics)
	assert.Equal(t, "renamed", attrString(t, updated.State, "name"))

	requireNoResourceDiags(t, h.delete(state).Diagnostics)
}

func TestAuditTrailUnsupportedType(t *testing.T) {
	h := newAuditTrailHarness(t, unitTestMockAPIClient)
	cfg := auditTrailConfig("x", "elasticsearch", noBlock, noBlock)
	state := auditTrailState(h, "uid", cfg)

	resp := h.create(cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "unsupported audit trail type")
	assert.True(t, resp.State.Raw.IsNull())

	upd := h.update(cfg, state)
	require.True(t, upd.Diagnostics.HasError())
	assert.Contains(t, upd.Diagnostics[0].Summary(), "unsupported audit trail type")

	del := h.delete(state)
	require.True(t, del.Diagnostics.HasError())
	assert.Contains(t, del.Diagnostics[0].Summary(), "unsupported audit trail type")

	// An unsupported type has no state to read.
	requireNoResourceDiags(t, h.read(state).Diagnostics)
}

func TestAuditTrailAPIErrors(t *testing.T) {
	h := newAuditTrailHarness(t, unitTestMockAPINegativeClient)
	cwCfg := auditTrailConfig("cw", "cloudwatch", cloudWatchBlock(nil), noBlock)
	spCfg := auditTrailConfig("sp", "splunk", noBlock, splunkBlock(nil, nil))

	t.Run("create fails the validation", func(t *testing.T) {
		resp := h.create(cwCfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Invalid CloudWatch credentials")
		assert.True(t, resp.State.Raw.IsNull())

		resp = h.create(spCfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Invalid Splunk configuration")
	})

	t.Run("update fails the validation and keeps the prior state", func(t *testing.T) {
		for _, cfg := range []map[string]tftypes.Value{cwCfg, spCfg} {
			state := auditTrailState(h, "uid", cfg)
			resp := h.update(cfg, state)
			require.True(t, resp.Diagnostics.HasError())
			assert.True(t, resp.State.Raw.Equal(state))
		}
	})

	t.Run("delete surfaces the error", func(t *testing.T) {
		resp := h.delete(auditTrailState(h, "test-cw-audit-uid", cwCfg))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Failed to delete CloudWatch audit trail")
		resp = h.delete(auditTrailState(h, "test-splunk-audit-uid", spCfg))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Failed to delete Splunk audit trail")
	})

	t.Run("a sink that is gone is removed from state", func(t *testing.T) {
		for _, cfg := range []map[string]tftypes.Value{cwCfg, spCfg} {
			resp := h.read(auditTrailState(h, "gone", cfg))
			requireNoResourceDiags(t, resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull())
		}
	})
}

func TestAuditTrailImport(t *testing.T) {
	t.Run("empty id errors", func(t *testing.T) {
		h := newAuditTrailHarness(t, unitTestMockAPIClient)
		resp := h.importState("")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "required")
	})

	t.Run("splunk uid found", func(t *testing.T) {
		// The positive mock's splunk GET returns a payload for any UID, so the Splunk lookup wins.
		h := newAuditTrailHarness(t, unitTestMockAPIClient)
		resp := h.importState("test-splunk-audit-uid")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-splunk-audit-uid", attrString(t, resp.State, "id"))
		assert.Equal(t, auditTrailTypeSplunk, attrString(t, resp.State, "type"))
	})

	t.Run("unknown uid", func(t *testing.T) {
		// The negative mock answers 404 for both sinks.
		h := newAuditTrailHarness(t, unitTestMockAPINegativeClient)
		resp := h.importState("nope")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "audit trail with id 'nope' not found")
	})
}

func TestSecretFromPrior(t *testing.T) {
	assert.Equal(t, "mine", secretFromPrior("k", explicitEmpty{}, types.StringValue("mine"), "api").ValueString())
	assert.Equal(t, "api", secretFromPrior("k", explicitEmpty{}, types.StringNull(), "api").ValueString())
	assert.True(t, secretFromPrior("k", explicitEmpty{}, types.StringNull(), "ap*i").IsNull())
	assert.True(t, secretFromPrior("k", explicitEmpty{}, types.StringUnknown(), "").IsNull())
	assert.Equal(t, "", secretFromPrior("k", explicitEmpty{"k": true}, types.StringValue(""), "").ValueString())
}

// PLT-2553: Palette rejects an STS external ID that is not the tenant's own. When it rejects an update, state must keep
// the previous external_id. The audit trail cannot correct it on refresh: it keeps the value from state because
// Palette returns it masked. Without this, the next plan would show no changes even though Palette still has the old
// value.
func TestAuditTrailUpdateFailureKeepsPriorExternalID(t *testing.T) {
	h := newAuditTrailHarness(t, unitTestMockAPINegativeClient)
	trail := func(externalID string) map[string]tftypes.Value {
		return auditTrailConfig("cloudwatch-trail", "cloudwatch", cloudWatchBlock(map[string]tftypes.Value{
			"credential_type": strVal("sts"),
			"arn":             strVal("arn:aws:iam::123456789012:role/palette"),
			"external_id":     strVal(externalID),
			"access_key":      tftypes.NewValue(tftypes.String, nil),
			"secret_key":      tftypes.NewValue(tftypes.String, nil),
		}), noBlock)
	}
	state := auditTrailState(h, "resource-uid", trail("tenant-external-id"))
	resp := h.update(trail("rejected-external-id"), state)
	require.True(t, resp.Diagnostics.HasError(), "the negative server rejects the update")
	cw, ok := blockOf[cloudWatchModel](t, resp.State, "cloudwatch")
	require.True(t, ok)
	assert.Equal(t, "tenant-external-id", cw.ExternalID.ValueString())
}
