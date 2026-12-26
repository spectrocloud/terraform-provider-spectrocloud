package spectrocloud

import (
	"context"
	"fmt"

	"github.com/go-openapi/strfmt"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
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
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &cloudAccountAzureResource{}
	_ resource.ResourceWithConfigure   = &cloudAccountAzureResource{}
	_ resource.ResourceWithImportState = &cloudAccountAzureResource{}
	_ resource.ResourceWithModifyPlan  = &cloudAccountAzureResource{}
)

// NewCloudAccountAzureResource returns the spectrocloud_cloudaccount_azure resource.
func NewCloudAccountAzureResource() resource.Resource {
	return &cloudAccountAzureResource{}
}

type cloudAccountAzureResource struct {
	frameworkResource
}

type cloudAccountAzureResourceModel struct {
	ID                           types.String `tfsdk:"id"`
	Name                         types.String `tfsdk:"name"`
	Context                      types.String `tfsdk:"context"`
	PrivateCloudGatewayID        types.String `tfsdk:"private_cloud_gateway_id"`
	AzureTenantID                types.String `tfsdk:"azure_tenant_id"`
	AzureClientID                types.String `tfsdk:"azure_client_id"`
	AzureClientSecret            types.String `tfsdk:"azure_client_secret"`
	IdentityType                 types.String `tfsdk:"identity_type"`
	ManagementIdentityResourceID types.String `tfsdk:"management_identity_resource_id"`
	TenantName                   types.String `tfsdk:"tenant_name"`
	DisablePropertiesRequest     types.Bool   `tfsdk:"disable_properties_request"`
	Cloud                        types.String `tfsdk:"cloud"`
	TLSCert                      types.String `tfsdk:"tls_cert"`
}

func (r *cloudAccountAzureResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudaccount_azure"
}

func (r *cloudAccountAzureResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Resource for managing Azure cloud account credentials in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the Azure cloud account.",
			},
			"context": accountContextAttribute("The context of the Azure configuration. " +
				"Defaults to `project`. " + PROJECT_NAME_NUANCE),
			"private_cloud_gateway_id": schema.StringAttribute{
				Optional:    true,
				Description: "ID of the private cloud gateway. This is the ID of the private cloud gateway that is used to connect to the private cluster endpoint.",
			},
			"azure_tenant_id": schema.StringAttribute{
				Required:    true,
				Description: "Unique tenant Id from Azure console.",
			},
			"azure_client_id": schema.StringAttribute{
				Required: true,
				Description: "Unique client Id from Azure console. When `identity_type` is `ServicePrincipal` (the default), this is the service principal's " +
					"application (client) ID. When `identity_type` is `UserAssignedMSI`, this must be the client ID of the user-assigned managed identity " +
					"attached to the private cloud gateway or self-hosted Palette VMs.",
			},
			"azure_client_secret": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "Azure secret for authentication. Required when `identity_type` is `ServicePrincipal` (the default). Do not set it when `identity_type` is `UserAssignedMSI`: Palette rejects a managed identity account that has a client secret.",
			},
			"identity_type": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString("ServicePrincipal"),
				Validators:    []validator.String{stringvalidator.OneOf("ServicePrincipal", "UserAssignedMSI")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description: "The type of identity Palette uses to authenticate to Azure. `ServicePrincipal` (default) authenticates with `azure_client_id`/`azure_client_secret`. " +
					"`UserAssignedMSI` authenticates using a user-assigned managed identity attached to the private cloud gateway or self-hosted Palette VMs; do not set `azure_client_secret` in this mode. " +
					"A managed identity can be used only by cloud accounts in one project of the tenant. " +
					"Changing this value forces a new resource - converting an existing cloud account between identity types is not supported.",
			},
			"management_identity_resource_id": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Description:   "The Azure resource ID of the user-assigned managed identity attached to the private cloud gateway or self-hosted Palette VMs. Resolved by Palette during validation when `identity_type` is `UserAssignedMSI`.",
			},
			"tenant_name": schema.StringAttribute{
				Optional:    true,
				Description: "The name of the tenant. This is the name of the tenant that is used to connect to the Azure cloud.",
			},
			"disable_properties_request": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Disable properties request. This is a boolean value that indicates whether to disable properties request or not. If not specified, the default value is `false`.",
			},
			"cloud": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString("AzurePublicCloud"),
				Validators: []validator.String{stringvalidator.OneOf("AzurePublicCloud", "AzureUSGovernmentCloud", "AzureUSSecretCloud")},
				Description: `The Azure partition in which the cloud account is located. 
Can be 'AzurePublicCloud' for standard Azure regions or 'AzureUSGovernmentCloud' for Azure GovCloud (US) regions or 'AzureUSSecretCloud' for Azure Secret Cloud regions.
Default is 'AzurePublicCloud'.`,
			},
			"tls_cert": schema.StringAttribute{
				Optional:    true,
				Description: "TLS certificate for authentication. This field is only allowed when cloud is set to 'AzureUSSecretCloud'.",
			},
		},
	}
}

func (r *cloudAccountAzureResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// ModifyPlan checks that the client secret is set for a service principal. It does not
// check while a value is not yet known, for example one taken from another resource.
func (r *cloudAccountAzureResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var identityType, clientSecret types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("identity_type"), &identityType)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("azure_client_secret"), &clientSecret)...)
	if resp.Diagnostics.HasError() || identityType.IsUnknown() || clientSecret.IsUnknown() {
		return
	}
	if err := validateAzureAccountIdentityType(identityType.ValueString(), clientSecret.ValueString()); err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
	}
}

func (r *cloudAccountAzureResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan cloudAccountAzureResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	// Validate tls_cert is only used with AzureUSSecretCloud
	if err := validateTlsCertConfiguration(plan.Cloud.ValueString(), plan.TLSCert.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	c := r.client(accountContext(plan.Context))
	uid, err := c.CreateCloudAccountAzure(azureAccountEntity("", plan))
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)

	// Palette resolves the managed identity resource ID while it validates the account.
	plan.ManagementIdentityResourceID = types.StringValue("")
	if account, err := c.GetCloudAccountAzure(uid); err == nil && account != nil && account.Spec != nil {
		plan.ManagementIdentityResourceID = types.StringValue(account.Spec.ManagementIdentityResourceID)
	}
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *cloudAccountAzureResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state cloudAccountAzureResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	account, err := r.client(accountContext(state.Context)).GetCloudAccountAzure(state.ID.ValueString())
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

	refreshAzureAccount(&state, account, loadExplicitEmpty(ctx, req.Private))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update leaves the prior state in place when it fails: the Framework only stores the
// plan when Update succeeds. Palette never returns azure_client_secret, so storing the
// plan of a rejected update would hide the failure from the next plan (PLT-2558).
func (r *cloudAccountAzureResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state cloudAccountAzureResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	// Validate tls_cert is only used with AzureUSSecretCloud
	if err := validateTlsCertConfiguration(plan.Cloud.ValueString(), plan.TLSCert.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	if err := r.client(accountContext(plan.Context)).UpdateCloudAccountAzure(azureAccountEntity(state.ID.ValueString(), plan)); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *cloudAccountAzureResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state cloudAccountAzureResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	if err := r.client(accountContext(state.Context)).DeleteCloudAccountAzure(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

func (r *cloudAccountAzureResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	scope, _, err := parseAccountImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	importCloudAccountState(ctx, r.client(scope), "azure", req.ID, resp)
}

// refreshedOptionals are the optional attributes that Read refreshes from Palette.
func (m cloudAccountAzureResourceModel) refreshedOptionals() map[string]attr.Value {
	return map[string]attr.Value{
		"private_cloud_gateway_id": m.PrivateCloudGatewayID, "tenant_name": m.TenantName,
	}
}

func azureAccountEntity(uid string, plan cloudAccountAzureResourceModel) *models.V1AzureAccount {
	clientID, tenantID := plan.AzureClientID.ValueString(), plan.AzureTenantID.ValueString()
	identityType, cloud := plan.IdentityType.ValueString(), plan.Cloud.ValueString()
	account := &models.V1AzureAccount{
		Metadata: &models.V1ObjectMeta{
			Name: plan.Name.ValueString(),
			Annotations: map[string]string{
				"scope":     plan.Context.ValueString(),
				OverlordUID: plan.PrivateCloudGatewayID.ValueString(),
			},
			UID: uid,
		},
		Spec: &models.V1AzureCloudAccount{
			ClientID:     &clientID,
			IdentityType: &identityType,
			TenantID:     &tenantID,
			TenantName:   plan.TenantName.ValueString(),
			Settings: &models.V1CloudAccountSettings{
				DisablePropertiesRequest: plan.DisablePropertiesRequest.ValueBool(),
			},
			AzureEnvironment: &cloud,
		},
	}

	// The secret is sent only when set, never as an empty string. A UserAssignedMSI account must leave
	// azure_client_secret unset: Palette rejects a managed identity account that has one (PLT-2558).
	if clientSecret := plan.AzureClientSecret.ValueString(); clientSecret != "" {
		secret := strfmt.Password(clientSecret).String()
		account.Spec.ClientSecret = &secret
	}

	// add TLS configuration if tls_cert is provided
	if tlsCert := plan.TLSCert.ValueString(); tlsCert != "" {
		account.Spec.TLS = &models.V1AzureSecretTLSConfig{Cert: tlsCert}
	}

	return account
}

// refreshAzureAccount copies what Palette returns into the state. Palette never
// returns the client secret.
func refreshAzureAccount(state *cloudAccountAzureResourceModel, account *models.V1AzureAccount, explicit explicitEmpty) {
	state.Name = types.StringValue(account.Metadata.Name)
	if scope, ok := account.Metadata.Annotations["scope"]; ok {
		state.Context = types.StringValue(scope)
	}
	state.PrivateCloudGatewayID = explicit.refreshString("private_cloud_gateway_id", state.PrivateCloudGatewayID, account.Metadata.Annotations[OverlordUID])

	spec := account.Spec
	if spec == nil {
		return
	}
	if spec.TenantID != nil {
		state.AzureTenantID = types.StringValue(*spec.TenantID)
	}
	if spec.ClientID != nil {
		state.AzureClientID = types.StringValue(*spec.ClientID)
	}
	state.TenantName = explicit.refreshString("tenant_name", state.TenantName, spec.TenantName)
	if spec.Settings != nil {
		state.DisablePropertiesRequest = types.BoolValue(spec.Settings.DisablePropertiesRequest)
	}
	// Accounts created before managed identities existed have no identity type.
	identityType := "ServicePrincipal"
	if spec.IdentityType != nil && *spec.IdentityType != "" {
		identityType = *spec.IdentityType
	}
	state.IdentityType = types.StringValue(identityType)
	state.ManagementIdentityResourceID = types.StringValue(spec.ManagementIdentityResourceID)
	if spec.AzureEnvironment != nil {
		state.Cloud = types.StringValue(*spec.AzureEnvironment)
	}
	if spec.TLS != nil && spec.TLS.Cert != "" {
		state.TLSCert = types.StringValue(spec.TLS.Cert)
	}
}

// validateAzureAccountIdentityType is the check for PLT-2489's conditional
// azure_client_secret requirement: it's required for ServicePrincipal (the default,
// including an empty/unset identityType) and not used for UserAssignedMSI.
func validateAzureAccountIdentityType(identityType, clientSecret string) error {
	if (identityType == "" || identityType == "ServicePrincipal") && clientSecret == "" {
		return fmt.Errorf("`azure_client_secret` is required when `identity_type` is `ServicePrincipal`")
	}
	return nil
}

func validateTlsCertConfiguration(cloud, tlsCert string) error {
	// If tls_cert is provided but cloud is not AzureUSSecretCloud, return an error
	if tlsCert != "" && cloud != "AzureUSSecretCloud" {
		return fmt.Errorf("tls_cert can only be set when cloud is 'AzureUSSecretCloud', but cloud is set to '%s'", cloud)
	}

	return nil
}
