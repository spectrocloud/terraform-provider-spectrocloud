package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &cloudAccountAwsResource{}
	_ resource.ResourceWithConfigure   = &cloudAccountAwsResource{}
	_ resource.ResourceWithImportState = &cloudAccountAwsResource{}
)

// NewCloudAccountAwsResource returns the spectrocloud_cloudaccount_aws resource.
func NewCloudAccountAwsResource() resource.Resource {
	return &cloudAccountAwsResource{}
}

type cloudAccountAwsResource struct {
	frameworkResource
}

type cloudAccountAwsResourceModel struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	Context               types.String `tfsdk:"context"`
	PrivateCloudGatewayID types.String `tfsdk:"private_cloud_gateway_id"`
	AwsAccessKey          types.String `tfsdk:"aws_access_key"`
	AwsSecuredAccessKey   types.String `tfsdk:"aws_secured_access_key"`
	AwsSecretKey          types.String `tfsdk:"aws_secret_key"`
	Type                  types.String `tfsdk:"type"`
	Arn                   types.String `tfsdk:"arn"`
	ExternalID            types.String `tfsdk:"external_id"`
	RoleArn               types.String `tfsdk:"role_arn"`
	PermissionBoundaryArn types.String `tfsdk:"permission_boundary_arn"`
	Partition             types.String `tfsdk:"partition"`
	PolicyArns            types.Set    `tfsdk:"policy_arns"`
}

func (r *cloudAccountAwsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudaccount_aws"
}

func (r *cloudAccountAwsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Resource for managing AWS cloud account credentials in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Name of the AWS cloud account.",
			},
			"context": accountContextAttribute("The context of the AWS configuration. Allowed values are `project` or `tenant`. " +
				"Default value is `project`. " + PROJECT_NAME_NUANCE),
			"private_cloud_gateway_id": schema.StringAttribute{
				Optional:    true,
				Description: "ID of the private cloud gateway. This is the ID of the private cloud gateway that is used to connect to the private cluster endpoint.",
			},
			"aws_access_key": schema.StringAttribute{
				Optional:    true,
				Description: "The AWS access key used to authenticate. **Deprecated:** Use `aws_secured_access_key` instead for enhanced security. **Note:** This field is mutually exclusive with `aws_secured_access_key`.",
			},
			"aws_secured_access_key": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The AWS access key used to authenticate. This is a secure alternative to `aws_access_key` with sensitive attribute enabled. **Note:** This field is mutually exclusive with `aws_access_key`.",
			},
			"aws_secret_key": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The AWS secret key used in conjunction with the access key for authentication.",
			},
			"type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("secret"),
				Validators:  []validator.String{stringvalidator.OneOf("secret", "sts", "pod-identity")},
				Description: "The type of AWS credentials to use. Can be `secret`, `sts`, or `pod-identity`. ",
			},
			"arn": schema.StringAttribute{
				Optional:    true,
				Description: "The Amazon Resource Name (ARN) associated with the AWS resource. This is used for identifying resources in AWS. Used for STS credential type.",
			},
			"external_id": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The external ID for STS role assumption. Required when `type` is `sts`. Must be the tenant's own STS external ID, which Palette shows when you add an AWS account with STS credentials. Palette rejects any other value.",
			},
			"role_arn": schema.StringAttribute{
				Optional:    true,
				Description: "The IAM Role ARN for AWS EKS Pod Identity authentication. Required when type is `pod-identity`.",
			},
			"permission_boundary_arn": schema.StringAttribute{
				Optional:    true,
				Description: "Optional Permission Boundary ARN to limit the maximum permissions for roles created by Hubble. Used with `pod-identity` credential type.",
			},
			"partition": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString("aws"),
				Validators: []validator.String{stringvalidator.OneOf("aws", "aws-us-gov")},
				Description: `The AWS partition in which the cloud account is located. 
Can be 'aws' for standard AWS regions or 'aws-us-gov' for AWS GovCloud (US) regions.
Default is 'aws'.`,
			},
			"policy_arns": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Description: "A set of ARNs for the IAM policies that should be associated with the cloud account.",
			},
		},
	}
}

func (r *cloudAccountAwsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func (r *cloudAccountAwsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan cloudAccountAwsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	account, diags := awsAccountEntity(ctx, "", plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	uid, err := r.client(accountContext(plan.Context)).CreateCloudAccountAws(account)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *cloudAccountAwsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state cloudAccountAwsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	account, err := r.client(accountContext(state.Context)).GetCloudAccountAws(state.ID.ValueString())
	if err != nil {
		if herr.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if account == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(refreshAwsAccount(ctx, &state, account, loadExplicitEmpty(ctx, req.Private))...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update leaves the prior state in place when it fails: the Framework only stores the
// plan when Update succeeds. Palette never returns the secrets, so storing the plan
// of a rejected update would hide the failure from the next plan.
func (r *cloudAccountAwsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state cloudAccountAwsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	account, diags := awsAccountEntity(ctx, state.ID.ValueString(), plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client(accountContext(plan.Context)).UpdateCloudAccountAws(account); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *cloudAccountAwsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state cloudAccountAwsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	if err := r.client(accountContext(state.Context)).DeleteCloudAccountAws(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

func (r *cloudAccountAwsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	scope, _, err := parseAccountImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	importCloudAccountState(ctx, r.client(scope), "aws", req.ID, resp)
}

// refreshedOptionals are the optional attributes that Read refreshes from Palette.
func (m cloudAccountAwsResourceModel) refreshedOptionals() map[string]attr.Value {
	return map[string]attr.Value{
		"private_cloud_gateway_id": m.PrivateCloudGatewayID, "aws_access_key": m.AwsAccessKey, "aws_secured_access_key": m.AwsSecuredAccessKey,
		"arn": m.Arn, "role_arn": m.RoleArn, "permission_boundary_arn": m.PermissionBoundaryArn, "policy_arns": m.PolicyArns,
	}
}

func awsAccountEntity(ctx context.Context, uid string, plan cloudAccountAwsResourceModel) (*models.V1AwsAccount, diag.Diagnostics) {
	var diags diag.Diagnostics

	// The secured access key wins over the deprecated one.
	accessKey := plan.AwsSecuredAccessKey.ValueString()
	if accessKey == "" {
		accessKey = plan.AwsAccessKey.ValueString()
	}
	partition := plan.Partition.ValueString()

	account := &models.V1AwsAccount{
		Metadata: &models.V1ObjectMeta{
			Name: plan.Name.ValueString(),
			UID:  uid,
			Annotations: map[string]string{
				"scope":     plan.Context.ValueString(),
				OverlordUID: plan.PrivateCloudGatewayID.ValueString(),
			},
		},
		Spec: &models.V1AwsCloudAccount{
			AccessKey: accessKey,
			SecretKey: plan.AwsSecretKey.ValueString(),
			Partition: &partition,
		},
	}

	switch plan.Type.ValueString() {
	case "", "secret":
		account.Spec.CredentialType = models.V1AwsCloudAccountCredentialTypeSecret.Pointer()
	case "sts":
		account.Spec.CredentialType = models.V1AwsCloudAccountCredentialTypeSts.Pointer()
		account.Spec.Sts = &models.V1AwsStsCredentials{
			Arn:        plan.Arn.ValueString(),
			ExternalID: plan.ExternalID.ValueString(),
		}
	case "pod-identity":
		account.Spec.CredentialType = models.V1AwsCloudAccountCredentialTypePodDashIdentity.Pointer()
		account.Spec.PodIdentity = &models.V1AwsPodIdentityCredentials{
			RoleArn:               plan.RoleArn.ValueString(),
			PermissionBoundaryArn: plan.PermissionBoundaryArn.ValueString(),
		}
	}

	if !plan.PolicyArns.IsNull() && !plan.PolicyArns.IsUnknown() {
		var policies []string
		diags.Append(plan.PolicyArns.ElementsAs(ctx, &policies, false)...)
		if len(policies) > 0 {
			account.Spec.PolicyARNs = policies
		}
	}
	return account, diags
}

// refreshAwsAccount copies what Palette returns into the state. Palette never returns
// the secret key, the STS external ID or the access key of a non-secret account.
func refreshAwsAccount(ctx context.Context, state *cloudAccountAwsResourceModel, account *models.V1AwsAccount, explicit explicitEmpty) diag.Diagnostics {
	var diags diag.Diagnostics

	state.Name = types.StringValue(account.Metadata.Name)
	if scope, ok := account.Metadata.Annotations["scope"]; ok {
		state.Context = types.StringValue(scope)
	}
	state.PrivateCloudGatewayID = explicit.refreshString("private_cloud_gateway_id", state.PrivateCloudGatewayID, account.Metadata.Annotations[OverlordUID])

	spec := account.Spec
	if spec == nil {
		return diags
	}
	if spec.CredentialType != nil {
		state.Type = types.StringValue(string(*spec.CredentialType))
		switch *spec.CredentialType {
		case models.V1AwsCloudAccountCredentialTypeSecret:
			// The access key is kept in the attribute that is in use: the secured one when
			// it is set, otherwise the deprecated one. The other stays unset.
			if state.AwsSecuredAccessKey.ValueString() != "" {
				state.AwsSecuredAccessKey = types.StringValue(spec.AccessKey)
				state.AwsAccessKey = explicit.refreshString("aws_access_key", state.AwsAccessKey, "")
			} else {
				state.AwsAccessKey = types.StringValue(spec.AccessKey)
				state.AwsSecuredAccessKey = explicit.refreshString("aws_secured_access_key", state.AwsSecuredAccessKey, "")
			}
		case models.V1AwsCloudAccountCredentialTypeSts:
			if spec.Sts != nil {
				state.Arn = explicit.refreshString("arn", state.Arn, spec.Sts.Arn)
			}
		case models.V1AwsCloudAccountCredentialTypePodDashIdentity:
			if spec.PodIdentity != nil {
				state.RoleArn = explicit.refreshString("role_arn", state.RoleArn, spec.PodIdentity.RoleArn)
				state.PermissionBoundaryArn = explicit.refreshString("permission_boundary_arn", state.PermissionBoundaryArn, spec.PodIdentity.PermissionBoundaryArn)
			}
		}
	}
	if spec.Partition != nil {
		state.Partition = types.StringValue(*spec.Partition)
	}
	if spec.PolicyARNs != nil {
		set, d := explicit.refreshStringSet(ctx, "policy_arns", state.PolicyArns, spec.PolicyARNs)
		diags.Append(d...)
		state.PolicyArns = set
	}
	return diags
}
