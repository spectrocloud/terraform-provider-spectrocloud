package spectrocloud

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-openapi/strfmt"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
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
	spectypes "github.com/spectrocloud/terraform-provider-spectrocloud/types"
)

var (
	_ resource.Resource                = &auditTrailResource{}
	_ resource.ResourceWithConfigure   = &auditTrailResource{}
	_ resource.ResourceWithImportState = &auditTrailResource{}
	_ resource.ResourceWithModifyPlan  = &auditTrailResource{}
)

const (
	auditTrailTypeCloudWatch = "cloudwatch"
	auditTrailTypeSplunk     = "splunk"

	auditTrailOperationTimeout = 10 * time.Minute
)

// NewAuditTrailResource returns the spectrocloud_audit_trail resource.
func NewAuditTrailResource() resource.Resource {
	return &auditTrailResource{}
}

type auditTrailResource struct {
	frameworkResource
}

type auditTrailModel struct {
	ID         types.String   `tfsdk:"id"`
	Name       types.String   `tfsdk:"name"`
	Type       types.String   `tfsdk:"type"`
	CloudWatch types.List     `tfsdk:"cloudwatch"`
	Splunk     types.List     `tfsdk:"splunk"`
	Timeouts   timeouts.Value `tfsdk:"timeouts"`
}

type cloudWatchModel struct {
	Group          types.String `tfsdk:"group"`
	Region         types.String `tfsdk:"region"`
	Stream         types.String `tfsdk:"stream"`
	CredentialType types.String `tfsdk:"credential_type"`
	AccessKey      types.String `tfsdk:"access_key"`
	SecretKey      types.String `tfsdk:"secret_key"`
	ARN            types.String `tfsdk:"arn"`
	ExternalID     types.String `tfsdk:"external_id"`
	Partition      types.String `tfsdk:"partition"`
}

type splunkModel struct {
	HecURL    types.String `tfsdk:"hec_url"`
	Token     types.String `tfsdk:"token"`
	Index     types.String `tfsdk:"index"`
	Source    types.String `tfsdk:"source"`
	TLSConfig types.List   `tfsdk:"tls_config"`
}

type splunkTLSModel struct {
	CACertBase64       types.String `tfsdk:"ca_cert_base64"`
	TLSVerification    types.Bool   `tfsdk:"tls_verification"`
	InsecureSkipVerify types.Bool   `tfsdk:"insecure_skip_verify"`
}

var (
	cloudWatchAttrTypes = map[string]attr.Type{
		"group":           types.StringType,
		"region":          types.StringType,
		"stream":          types.StringType,
		"credential_type": types.StringType,
		"access_key":      types.StringType,
		"secret_key":      types.StringType,
		"arn":             types.StringType,
		"external_id":     types.StringType,
		"partition":       types.StringType,
	}
	splunkTLSAttrTypes = map[string]attr.Type{
		"ca_cert_base64":       types.StringType,
		"tls_verification":     types.BoolType,
		"insecure_skip_verify": types.BoolType,
	}
	splunkAttrTypes = map[string]attr.Type{
		"hec_url":    types.StringType,
		"token":      types.StringType,
		"index":      types.StringType,
		"source":     types.StringType,
		"tls_config": types.ListType{ElemType: types.ObjectType{AttrTypes: splunkTLSAttrTypes}},
	}
)

func (r *auditTrailResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_audit_trail"
}

// invertSiblingBool is the plan modifier of a computed boolean that is the inverse of a sibling attribute: its
// value is known as soon as the sibling is, so a plan shows it instead of "known after apply".
type invertSiblingBool struct{ sibling string }

func (m invertSiblingBool) Description(context.Context) string {
	return fmt.Sprintf("Is the inverse of `%s`.", m.sibling)
}

func (m invertSiblingBool) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m invertSiblingBool) PlanModifyBool(ctx context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var other types.Bool
	if diags := req.Plan.GetAttribute(ctx, req.Path.ParentPath().AtName(m.sibling), &other); diags.HasError() || other.IsNull() || other.IsUnknown() {
		return
	}
	resp.PlanValue = types.BoolValue(!other.ValueBool())
}

func (r *auditTrailResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "Resource for managing tenant audit trail data sinks (CloudWatch or Splunk) in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Human-readable name for the audit trail.",
			},
			"type": schema.StringAttribute{
				Required:      true,
				Validators:    []validator.String{stringvalidator.OneOf(auditTrailTypeCloudWatch, auditTrailTypeSplunk)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "Audit trail sink type. Allowed values are `cloudwatch` or `splunk`.",
			},
		},
		Blocks: map[string]schema.Block{
			"cloudwatch": schema.ListNestedBlock{
				Description: "CloudWatch audit trail configuration. Required when `type` is `cloudwatch`.",
				Validators:  atMostOne(),
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"group": schema.StringAttribute{
							Required:    true,
							Description: "CloudWatch log group name.",
						},
						"region": schema.StringAttribute{
							Required:    true,
							Description: "AWS region for CloudWatch.",
						},
						"stream": schema.StringAttribute{
							Optional:    true,
							Description: "Optional CloudWatch log stream name.",
						},
						"credential_type": schema.StringAttribute{
							Optional:      true,
							Computed:      true,
							Default:       stringdefault.StaticString("secret"),
							Validators:    []validator.String{stringvalidator.OneOf("secret", "sts")},
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Description:   "AWS credential type. Allowed values are `secret` or `sts`. Default is `secret`.",
						},
						"access_key": schema.StringAttribute{
							Optional:    true,
							Sensitive:   true,
							Description: "AWS access key. Required when `credential_type` is `secret`.",
						},
						"secret_key": schema.StringAttribute{
							Optional:    true,
							Sensitive:   true,
							Description: "AWS secret key. Required when `credential_type` is `secret`.",
						},
						"arn": schema.StringAttribute{
							Optional:    true,
							Description: "IAM role ARN. Required when `credential_type` is `sts`.",
						},
						"external_id": schema.StringAttribute{
							Optional:    true,
							Sensitive:   true,
							Description: "External ID for STS role assumption. Used with `credential_type` `sts`. Must be the tenant's own STS external ID, which Palette shows when you add an AWS account with STS credentials. Palette rejects any other value.",
						},
						"partition": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     stringdefault.StaticString("aws"),
							Validators:  []validator.String{stringvalidator.OneOf("aws", "aws-us-gov")},
							Description: "AWS partition. Allowed values are `aws` or `aws-us-gov`. Default is `aws`.",
						},
					},
				},
			},
			"splunk": schema.ListNestedBlock{
				Description: "Splunk HEC audit trail configuration. Required when `type` is `splunk`.",
				Validators:  atMostOne(),
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"hec_url": schema.StringAttribute{
							Required:    true,
							Description: "Splunk HTTP Event Collector (HEC) URL.",
						},
						"token": schema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "Splunk HEC token.",
						},
						"index": schema.StringAttribute{
							Optional:    true,
							Description: "Optional Splunk index. Uses the token default when empty.",
						},
						"source": schema.StringAttribute{
							Optional:    true,
							Description: "Optional Splunk source. Uses the token default when empty.",
						},
					},
					Blocks: map[string]schema.Block{
						"tls_config": schema.ListNestedBlock{
							Description: "Optional TLS configuration for Splunk HEC.",
							Validators:  atMostOne(),
							NestedObject: schema.NestedBlockObject{
								Attributes: map[string]schema.Attribute{
									"ca_cert_base64": schema.StringAttribute{
										Optional:    true,
										Description: "Base64-encoded CA certificate for self-signed Splunk instances.",
									},
									"tls_verification": schema.BoolAttribute{
										Computed:      true,
										PlanModifiers: []planmodifier.Bool{invertSiblingBool{sibling: "insecure_skip_verify"}},
										Description:   "Whether TLS certificate verification is enabled. Computed as the inverse of `insecure_skip_verify`.",
									},
									"insecure_skip_verify": schema.BoolAttribute{
										Optional:    true,
										Computed:    true,
										Default:     booldefault.StaticBool(true),
										Description: "Skip TLS certificate verification when set to `true`. Default is `false`.",
									},
								},
							},
						},
					},
				},
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *auditTrailResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// validateAuditTrail ports the SDK v2 CustomizeDiff: the block of the type is required with its credentials,
// and the block of the other type must not be set. Values that are not known yet are not checked.
func validateAuditTrail(ctx context.Context, m auditTrailModel) error {
	if m.Type.IsUnknown() || m.CloudWatch.IsUnknown() || m.Splunk.IsUnknown() {
		return nil
	}
	hasCloudWatch, hasSplunk := len(m.CloudWatch.Elements()) > 0, len(m.Splunk.Elements()) > 0

	switch m.Type.ValueString() {
	case auditTrailTypeCloudWatch:
		if !hasCloudWatch {
			return fmt.Errorf("`cloudwatch` block is required when `type` is `cloudwatch`")
		}
		if hasSplunk {
			return fmt.Errorf("`splunk` block must not be set when `type` is `cloudwatch`")
		}
		cw, _, diags := firstElement[cloudWatchModel](ctx, m.CloudWatch)
		if diags.HasError() {
			return fmt.Errorf("invalid cloudwatch block: %v", diags)
		}
		credentialType := cw.CredentialType.ValueString()
		if cw.CredentialType.IsUnknown() {
			return nil
		}
		if credentialType == "" {
			credentialType = "secret"
		}
		switch credentialType {
		case "secret":
			if (!cw.AccessKey.IsUnknown() && cw.AccessKey.ValueString() == "") || (!cw.SecretKey.IsUnknown() && cw.SecretKey.ValueString() == "") {
				return fmt.Errorf("`access_key` and `secret_key` are required when `credential_type` is `secret`")
			}
		case "sts":
			if !cw.ARN.IsUnknown() && cw.ARN.ValueString() == "" {
				return fmt.Errorf("`arn` is required when `credential_type` is `sts`")
			}
		}
	case auditTrailTypeSplunk:
		if !hasSplunk {
			return fmt.Errorf("`splunk` block is required when `type` is `splunk`")
		}
		if hasCloudWatch {
			return fmt.Errorf("`cloudwatch` block must not be set when `type` is `splunk`")
		}
		sp, _, diags := firstElement[splunkModel](ctx, m.Splunk)
		if diags.HasError() {
			return fmt.Errorf("invalid splunk block: %v", diags)
		}
		if (!sp.HecURL.IsUnknown() && sp.HecURL.ValueString() == "") || (!sp.Token.IsUnknown() && sp.Token.ValueString() == "") {
			return fmt.Errorf("`hec_url` and `token` are required in the `splunk` block")
		}
	}
	return nil
}

func (r *auditTrailResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var plan auditTrailModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := validateAuditTrail(ctx, plan); err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
	}
}

func (m auditTrailModel) cloudWatch(ctx context.Context) (cloudWatchModel, error) {
	cw, ok, diags := firstElement[cloudWatchModel](ctx, m.CloudWatch)
	if diags.HasError() || !ok {
		return cw, fmt.Errorf("cloudwatch block is required")
	}
	return cw, nil
}

func (m auditTrailModel) splunk(ctx context.Context) (splunkModel, error) {
	sp, ok, diags := firstElement[splunkModel](ctx, m.Splunk)
	if diags.HasError() || !ok {
		return sp, fmt.Errorf("splunk block is required")
	}
	return sp, nil
}

func toCloudWatchCredentials(cw cloudWatchModel) *models.V1AwsCloudAccount {
	credentialType := cw.CredentialType.ValueString()
	if credentialType == "" {
		credentialType = "secret"
	}
	credentials := &models.V1AwsCloudAccount{
		Partition: spectypes.Ptr(cw.Partition.ValueString()),
	}
	if *credentials.Partition == "" {
		credentials.Partition = spectypes.Ptr("aws")
	}
	switch credentialType {
	case "sts":
		credentials.CredentialType = models.V1AwsCloudAccountCredentialTypeSts.Pointer()
		credentials.Sts = &models.V1AwsStsCredentials{
			Arn:        cw.ARN.ValueString(),
			ExternalID: cw.ExternalID.ValueString(),
		}
	default:
		credentials.CredentialType = models.V1AwsCloudAccountCredentialTypeSecret.Pointer()
		credentials.AccessKey = cw.AccessKey.ValueString()
		credentials.SecretKey = cw.SecretKey.ValueString()
	}
	return credentials
}

func toCloudWatchValidateConfig(cw cloudWatchModel) *models.V1CloudWatchConfig {
	return &models.V1CloudWatchConfig{
		Group:       cw.Group.ValueString(),
		Region:      cw.Region.ValueString(),
		Stream:      cw.Stream.ValueString(),
		Credentials: toCloudWatchCredentials(cw),
	}
}

func toCloudWatchDataSinkConfig(name string, cw cloudWatchModel, uid string) *models.V1DataSinkConfig {
	config := &models.V1DataSinkConfig{
		Metadata: &models.V1ObjectMeta{Name: name},
		Spec: &models.V1DataSinkSpec{
			AuditDataSinks: []*models.V1DataSinkableSpec{
				{
					Type: models.V1DataSinkableSpecTypeCloudwatch,
					CloudWatch: &models.V1CloudWatch{
						Group:       cw.Group.ValueString(),
						Region:      cw.Region.ValueString(),
						Stream:      cw.Stream.ValueString(),
						Credentials: toCloudWatchCredentials(cw),
					},
				},
			},
		},
	}
	if uid != "" {
		config.Metadata.UID = uid
	}
	return config
}

func toSplunkSinkEntity(ctx context.Context, name string, sp splunkModel) (*models.V1SplunkSinkEntity, error) {
	tokenVal := strfmt.Password(sp.Token.ValueString())
	spec := &models.V1SplunkSinkSpec{
		HecURL: spectypes.Ptr(sp.HecURL.ValueString()),
		Token:  &tokenVal,
		Index:  sp.Index.ValueString(),
		Source: sp.Source.ValueString(),
	}
	tls, ok, diags := firstElement[splunkTLSModel](ctx, sp.TLSConfig)
	if diags.HasError() {
		return nil, fmt.Errorf("invalid tls_config block: %v", diags)
	}
	if ok {
		spec.TLSConfig = &models.V1TLSCA{
			CaCertBase64:       tls.CACertBase64.ValueString(),
			InsecureSkipVerify: tls.InsecureSkipVerify.ValueBool(),
			Enabled:            true,
		}
	}
	return &models.V1SplunkSinkEntity{Name: spectypes.Ptr(name), Spec: spec}, nil
}

// explicitEmptyValues lists the optional strings Read refreshes, for saveExplicitEmpty.
func (m auditTrailModel) explicitEmptyValues(ctx context.Context) map[string]attr.Value {
	out := map[string]attr.Value{}
	if cw, ok, _ := firstElement[cloudWatchModel](ctx, m.CloudWatch); ok {
		out["cloudwatch.stream"], out["cloudwatch.access_key"], out["cloudwatch.secret_key"] = cw.Stream, cw.AccessKey, cw.SecretKey
		out["cloudwatch.arn"], out["cloudwatch.external_id"] = cw.ARN, cw.ExternalID
	}
	if sp, ok, _ := firstElement[splunkModel](ctx, m.Splunk); ok {
		out["splunk.index"], out["splunk.source"] = sp.Index, sp.Source
		if tls, ok, _ := firstElement[splunkTLSModel](ctx, sp.TLSConfig); ok {
			out["splunk.tls_config.ca_cert_base64"] = tls.CACertBase64
		}
	}
	return out
}

// withTLSVerification resolves the computed tls_verification of a planned splunk block.
func withTLSVerification(ctx context.Context, m *auditTrailModel) diag.Diagnostics {
	sp, ok, diags := firstElement[splunkModel](ctx, m.Splunk)
	if !ok || diags.HasError() {
		return diags
	}
	tls, ok, d := firstElement[splunkTLSModel](ctx, sp.TLSConfig)
	diags.Append(d...)
	if !ok || diags.HasError() {
		return diags
	}
	tls.TLSVerification = types.BoolValue(!tls.InsecureSkipVerify.ValueBool())
	sp.TLSConfig, d = listOf(ctx, splunkTLSAttrTypes, []splunkTLSModel{tls})
	diags.Append(d...)
	m.Splunk, d = listOf(ctx, splunkAttrTypes, []splunkModel{sp})
	diags.Append(d...)
	return diags
}

// validate asks Palette to check the sink, like the SDK v2 Create and Update did.
func (r *auditTrailResource) validate(ctx context.Context, c *client.V1Client, tenantUID string, m auditTrailModel) error {
	switch m.Type.ValueString() {
	case auditTrailTypeCloudWatch:
		cw, err := m.cloudWatch(ctx)
		if err != nil {
			return err
		}
		return c.ValidateCloudWatchAuditTrail(toCloudWatchValidateConfig(cw))
	case auditTrailTypeSplunk:
		sp, err := m.splunk(ctx)
		if err != nil {
			return err
		}
		entity, err := toSplunkSinkEntity(ctx, m.Name.ValueString(), sp)
		if err != nil {
			return err
		}
		return c.ValidateSplunkAuditTrail(tenantUID, entity.Spec)
	}
	return fmt.Errorf("unsupported audit trail type: %s", m.Type.ValueString())
}

func (r *auditTrailResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan auditTrailModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, auditTrailOperationTimeout)
	resp.Diagnostics.Append(diags...)

	c := r.client(tenantString)
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if err := r.validate(ctx, c, tenantUID, plan); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	var uid string
	switch plan.Type.ValueString() {
	case auditTrailTypeCloudWatch:
		cw, _ := plan.cloudWatch(ctx)
		uid, err = c.CreateCloudWatchAuditTrail(tenantUID, toCloudWatchDataSinkConfig(plan.Name.ValueString(), cw, ""))
	case auditTrailTypeSplunk:
		sp, _ := plan.splunk(ctx)
		var entity *models.V1SplunkSinkEntity
		if entity, err = toSplunkSinkEntity(ctx, plan.Name.ValueString(), sp); err == nil {
			uid, err = c.CreateSplunkAuditTrail(tenantUID, entity)
		}
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	plan.ID = types.StringValue(uid)
	resp.Diagnostics.Append(withTLSVerification(ctx, &plan)...)
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.explicitEmptyValues(ctx))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *auditTrailResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state auditTrailModel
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

	explicit := loadExplicitEmpty(ctx, req.Private)
	switch state.Type.ValueString() {
	case auditTrailTypeCloudWatch:
		config, err := c.GetCloudWatchAuditTrail(tenantUID)
		if err != nil {
			resourceReadFailed(ctx, resp, err)
			return
		}
		if config == nil {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.Append(flattenCloudWatchAuditTrail(ctx, explicit, &state, config)...)
	case auditTrailTypeSplunk:
		sink, err := c.GetSplunkAuditTrail(tenantUID, state.ID.ValueString())
		if err != nil {
			resourceReadFailed(ctx, resp, err)
			return
		}
		if sink == nil {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.Append(flattenSplunkAuditTrail(ctx, explicit, &state, sink)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *auditTrailResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state auditTrailModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, auditTrailOperationTimeout)
	resp.Diagnostics.Append(diags...)

	// A failed update returns without saving, so Terraform keeps the prior state.
	c := r.client(tenantString)
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if err := r.validate(ctx, c, tenantUID, plan); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	switch plan.Type.ValueString() {
	case auditTrailTypeCloudWatch:
		cw, _ := plan.cloudWatch(ctx)
		err = c.UpdateCloudWatchAuditTrail(tenantUID, toCloudWatchDataSinkConfig(plan.Name.ValueString(), cw, state.ID.ValueString()))
	case auditTrailTypeSplunk:
		sp, _ := plan.splunk(ctx)
		var entity *models.V1SplunkSinkEntity
		if entity, err = toSplunkSinkEntity(ctx, plan.Name.ValueString(), sp); err == nil {
			err = c.UpdateSplunkAuditTrail(tenantUID, state.ID.ValueString(), entity)
		}
	default:
		err = fmt.Errorf("unsupported audit trail type: %s", plan.Type.ValueString())
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	plan.ID = state.ID
	resp.Diagnostics.Append(withTLSVerification(ctx, &plan)...)
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.explicitEmptyValues(ctx))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *auditTrailResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state auditTrailModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, auditTrailOperationTimeout)
	resp.Diagnostics.Append(diags...)

	c := r.client(tenantString)
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	switch state.Type.ValueString() {
	case auditTrailTypeCloudWatch:
		err = c.DeleteCloudWatchAuditTrail(tenantUID)
	case auditTrailTypeSplunk:
		err = c.DeleteSplunkAuditTrail(tenantUID, state.ID.ValueString())
	default:
		err = fmt.Errorf("unsupported audit trail type: %s", state.Type.ValueString())
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState imports an audit trail by its UID. A Splunk sink is looked up by UID; the CloudWatch sink is the one of
// the tenant, so it must have that UID.
func (r *auditTrailResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	uid := req.ID
	if uid == "" {
		resp.Diagnostics.AddError("audit trail import ID is required", "")
		return
	}
	c := r.client(tenantString)
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	auditType := auditTrailTypeSplunk
	sink, err := c.GetSplunkAuditTrail(tenantUID, uid)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if sink == nil {
		config, err := c.GetCloudWatchAuditTrail(tenantUID)
		if err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
		if config == nil || config.Metadata == nil || config.Metadata.UID != uid {
			resp.Diagnostics.AddError(fmt.Sprintf("audit trail with id '%s' not found", uid), "")
			return
		}
		auditType = auditTrailTypeCloudWatch
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), uid)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("type"), auditType)...)
}

// secretFromPrior keeps the secret Palette masks: the value in state, else the value Palette reports when it is not masked.
func secretFromPrior(name string, explicit explicitEmpty, prior types.String, fromAPI string) types.String {
	if !prior.IsNull() && !prior.IsUnknown() && prior.ValueString() != "" {
		return prior
	}
	if fromAPI != "" && !strings.Contains(fromAPI, "*") {
		return types.StringValue(fromAPI)
	}
	return explicit.refreshString(name, prior, "")
}

func flattenCloudWatchAuditTrail(ctx context.Context, explicit explicitEmpty, m *auditTrailModel, config *models.V1DataSinkConfig) diag.Diagnostics {
	if config.Metadata != nil {
		m.Name = types.StringValue(config.Metadata.Name)
	}
	var cw *models.V1CloudWatch
	if config.Spec != nil {
		for _, sink := range config.Spec.AuditDataSinks {
			if sink != nil && sink.CloudWatch != nil {
				cw = sink.CloudWatch
				break
			}
		}
	}
	var diags diag.Diagnostics
	if cw == nil {
		diags.AddError("cloudwatch audit trail configuration not found in API response", "")
		return diags
	}

	prior, _, d := firstElement[cloudWatchModel](ctx, m.CloudWatch)
	diags.Append(d...)
	out := cloudWatchModel{
		Group:          types.StringValue(cw.Group),
		Region:         types.StringValue(cw.Region),
		Stream:         explicit.refreshString("cloudwatch.stream", prior.Stream, cw.Stream),
		CredentialType: prior.CredentialType,
		Partition:      prior.Partition,
		AccessKey:      types.StringNull(),
		SecretKey:      types.StringNull(),
		ARN:            types.StringNull(),
		ExternalID:     types.StringNull(),
	}
	if cw.Credentials != nil {
		partition := "aws"
		if cw.Credentials.Partition != nil && *cw.Credentials.Partition != "" {
			partition = *cw.Credentials.Partition
		}
		out.Partition = types.StringValue(partition)

		if cw.Credentials.CredentialType != nil && *cw.Credentials.CredentialType == models.V1AwsCloudAccountCredentialTypeSts {
			out.CredentialType = types.StringValue("sts")
			if cw.Credentials.Sts != nil {
				out.ARN = explicit.refreshString("cloudwatch.arn", prior.ARN, cw.Credentials.Sts.Arn)
				out.ExternalID = secretFromPrior("cloudwatch.external_id", explicit, prior.ExternalID, cw.Credentials.Sts.ExternalID)
			}
		} else {
			out.CredentialType = types.StringValue("secret")
			out.AccessKey = explicit.refreshString("cloudwatch.access_key", prior.AccessKey, cw.Credentials.AccessKey)
			out.SecretKey = secretFromPrior("cloudwatch.secret_key", explicit, prior.SecretKey, cw.Credentials.SecretKey)
		}
	}
	var list types.List
	list, d = listOf(ctx, cloudWatchAttrTypes, []cloudWatchModel{out})
	diags.Append(d...)
	m.CloudWatch = list
	m.Splunk, d = listOf[splunkModel](ctx, splunkAttrTypes, nil)
	diags.Append(d...)
	return diags
}

func flattenSplunkAuditTrail(ctx context.Context, explicit explicitEmpty, m *auditTrailModel, sink *models.V1SplunkSink) diag.Diagnostics {
	var diags diag.Diagnostics
	if sink.Metadata != nil {
		m.Name = types.StringValue(sink.Metadata.Name)
	}
	if sink.Spec == nil {
		diags.AddError("splunk audit trail spec not found in API response", "")
		return diags
	}
	prior, _, d := firstElement[splunkModel](ctx, m.Splunk)
	diags.Append(d...)

	hecURL := ""
	if sink.Spec.HecURL != nil {
		hecURL = *sink.Spec.HecURL
	}
	out := splunkModel{
		HecURL: types.StringValue(hecURL),
		// Palette never returns the token: it stays as it is in state.
		Token:  prior.Token,
		Index:  explicit.refreshString("splunk.index", prior.Index, sink.Spec.Index),
		Source: explicit.refreshString("splunk.source", prior.Source, sink.Spec.Source),
	}
	if out.Token.IsUnknown() {
		out.Token = types.StringNull()
	}
	priorTLS, _, d := firstElement[splunkTLSModel](ctx, prior.TLSConfig)
	diags.Append(d...)
	var tlsModels []splunkTLSModel
	if sink.Spec.TLSConfig != nil {
		insecure := sink.Spec.TLSConfig.InsecureSkipVerify
		tlsModels = []splunkTLSModel{{
			CACertBase64:       explicit.refreshString("splunk.tls_config.ca_cert_base64", priorTLS.CACertBase64, sink.Spec.TLSConfig.CaCertBase64),
			InsecureSkipVerify: types.BoolValue(insecure),
			TLSVerification:    types.BoolValue(!insecure),
		}}
	}
	out.TLSConfig, d = listOf(ctx, splunkTLSAttrTypes, tlsModels)
	diags.Append(d...)

	m.Splunk, d = listOf(ctx, splunkAttrTypes, []splunkModel{out})
	diags.Append(d...)
	m.CloudWatch, d = listOf[cloudWatchModel](ctx, cloudWatchAttrTypes, nil)
	diags.Append(d...)
	return diags
}
