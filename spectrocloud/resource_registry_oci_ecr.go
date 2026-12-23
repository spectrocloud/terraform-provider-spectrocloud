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
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &ociRegistryResource{}
	_ resource.ResourceWithConfigure   = &ociRegistryResource{}
	_ resource.ResourceWithImportState = &ociRegistryResource{}
	_ resource.ResourceWithModifyPlan  = &ociRegistryResource{}
)

const ociRegistryOperationTimeout = 10 * time.Minute

// NewRegistryOciResource returns the spectrocloud_registry_oci resource.
func NewRegistryOciResource() resource.Resource {
	return &ociRegistryResource{}
}

type ociRegistryResource struct {
	frameworkResource
}

type ociRegistryModel struct {
	ID                   types.String   `tfsdk:"id"`
	Name                 types.String   `tfsdk:"name"`
	Type                 types.String   `tfsdk:"type"`
	IsPrivate            types.Bool     `tfsdk:"is_private"`
	IsSynchronization    types.Bool     `tfsdk:"is_synchronization"`
	Endpoint             types.String   `tfsdk:"endpoint"`
	EndpointSuffix       types.String   `tfsdk:"endpoint_suffix"`
	BaseContentPath      types.String   `tfsdk:"base_content_path"`
	ProviderType         types.String   `tfsdk:"provider_type"`
	WaitForSync          types.Bool     `tfsdk:"wait_for_sync"`
	WaitForStatusMessage types.String   `tfsdk:"wait_for_status_message"`
	Credentials          types.List     `tfsdk:"credentials"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

type ociCredentialsModel struct {
	CredentialType types.String `tfsdk:"credential_type"`
	AccessKey      types.String `tfsdk:"access_key"`
	SecretKey      types.String `tfsdk:"secret_key"`
	ARN            types.String `tfsdk:"arn"`
	ExternalID     types.String `tfsdk:"external_id"`
	Username       types.String `tfsdk:"username"`
	Password       types.String `tfsdk:"password"`
	TLSConfig      types.List   `tfsdk:"tls_config"`
}

type ociTLSModel struct {
	Certificate        types.String `tfsdk:"certificate"`
	InsecureSkipVerify types.Bool   `tfsdk:"insecure_skip_verify"`
}

var (
	ociTLSAttrTypes = map[string]attr.Type{
		"certificate":          types.StringType,
		"insecure_skip_verify": types.BoolType,
	}
	ociCredentialsAttrTypes = map[string]attr.Type{
		"credential_type": types.StringType,
		"access_key":      types.StringType,
		"secret_key":      types.StringType,
		"arn":             types.StringType,
		"external_id":     types.StringType,
		"username":        types.StringType,
		"password":        types.StringType,
		"tls_config":      types.ListType{ElemType: types.ObjectType{AttrTypes: ociTLSAttrTypes}},
	}
)

func (r *ociRegistryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_registry_oci"
}

func (r *ociRegistryResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	optionalString := func(description string, sensitive bool) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Sensitive: sensitive, Description: description}
	}
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "Resource for managing OCI registries in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "The name of the OCI registry.",
			},
			"type": schema.StringAttribute{
				Required:      true,
				Validators:    []validator.String{stringvalidator.OneOf("ecr", "basic")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "The type of the registry. Possible values are 'ecr' (Amazon Elastic Container Registry) or 'basic' (for other types of OCI registries).",
			},
			"is_private": schema.BoolAttribute{
				Required:    true,
				Description: "Specifies whether the registry is private or public. Private registries require authentication to access.",
			},
			"is_synchronization": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Specifies whether the registry is synchronized.",
			},
			"endpoint": schema.StringAttribute{
				Required:    true,
				Description: "The URL endpoint of the OCI registry. This is where the container images are hosted and accessed.",
			},
			"endpoint_suffix": schema.StringAttribute{
				Optional: true,
				Computed: true,
				// Not a default: SDK v2 left it null in state for ECR registries.
				PlanModifiers: []planmodifier.String{keepStateUnlessConfigured{defaultValue: ""}},
				Description:   "Specifies a suffix to append to the endpoint. This field is optional, but some registries (e.g., JFrog) may require it. The final registry URL is constructed by appending this suffix to the endpoint.",
			},
			"base_content_path": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The relative path to the endpoint specified. Required when `is_synchronization` is set to `true`.",
			},
			"provider_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("helm"),
				Validators:  []validator.String{stringvalidator.OneOf("helm", "zarf", "pack", "image")},
				Description: "The type of provider used for interacting with the registry. Supported value's are `helm`, `zarf`, `pack` and `image`, The default is 'helm'. `zarf` is allowed with `type=\"basic\"`. `image` registries are not used as a pack source and host Edge Native provider (OS/bootstrap) images instead.",
			},
			"wait_for_sync": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "If `true`, Terraform will wait for the OCI registry to complete its initial synchronization before marking the resource as created or updated. This option is applicable when `provider_type` is set to `zarf` or `helm`. Default value is `false`.",
			},
			"wait_for_status_message": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{keepSyncMessageUnlessWaiting{}},
				Description:   "The status message from the last sync operation. This is a computed field that is populated after sync completes.",
			},
		},
		Blocks: map[string]schema.Block{
			"credentials": schema.ListNestedBlock{
				Description: "Authentication credentials to access the private OCI registry. Required if `is_private` is set to `true`",
				Validators:  exactlyOne(),
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"credential_type": schema.StringAttribute{
							Required:    true,
							Validators:  []validator.String{stringvalidator.OneOf("secret", "sts", "basic", "noAuth")},
							Description: "The type of authentication used for accessing the registry. Supported values are 'secret', 'sts', 'basic', and 'noAuth'.",
						},
						"access_key":  optionalString("The access key for accessing the registry (credential). Required if 'credential_type' is set to 'secret'.", true),
						"secret_key":  optionalString("The secret key for accessing the registry. Required if 'credential_type' is set to 'secret'.", true),
						"arn":         optionalString("The Amazon Resource Name (ARN) used for AWS-based authentication. Required if 'credential_type' is 'sts'.", false),
						"external_id": optionalString("The external ID used for AWS STS (Security Token Service) authentication. Required if 'credential_type' is 'sts'. Must be the tenant's own STS external ID, which Palette shows when you add an AWS account with STS credentials. Palette rejects any other value.", false),
						"username":    optionalString("The username for basic authentication. Required if 'credential_type' is 'basic'.", false),
						"password":    optionalString("The password for basic authentication. Required if 'credential_type' is 'basic'.", true),
					},
					Blocks: map[string]schema.Block{
						"tls_config": schema.ListNestedBlock{
							Description: "TLS configuration for the registry.",
							Validators:  atMostOne(),
							NestedObject: schema.NestedBlockObject{
								Attributes: map[string]schema.Attribute{
									"certificate": schema.StringAttribute{
										Optional:    true,
										Computed:    true,
										Default:     stringdefault.StaticString(""),
										Description: "Specifies the TLS certificate used for secure communication. Required for enabling SSL/TLS encryption.",
									},
									"insecure_skip_verify": schema.BoolAttribute{
										Optional:    true,
										Computed:    true,
										Default:     booldefault.StaticBool(false),
										Description: "Disables TLS certificate verification when set to true. ⚠️ WARNING: Setting this to true disables SSL certificate verification and makes connections vulnerable to man-in-the-middle attacks. Only use this when connecting to registries with self-signed certificates in trusted networks.",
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

func (r *ociRegistryResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// ModifyPlan checks the combinations of attributes that no single attribute can check, at plan time.
func (r *ociRegistryResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan ociRegistryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	known := func(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }

	// Validate that `provider_type` is "zarf" only if `type` is "basic".
	if known(plan.ProviderType) && known(plan.Type) && plan.ProviderType.ValueString() == "zarf" && plan.Type.ValueString() != "basic" {
		resp.Diagnostics.AddError("`provider_type` set to `zarf` is only allowed when `type` is `basic`", "")
	}
	if known(plan.ProviderType) && known(plan.IsSynchronization) && plan.ProviderType.ValueString() == "pack" && !plan.IsSynchronization.ValueBool() {
		resp.Diagnostics.AddError("`provider_type` set to `pack` is only allowed when `is_synchronization` is set to `true`", "")
	}
	// The Palette API requires `base_content_path` when synchronization is enabled;
	// surface this at plan time rather than as a raw API error at apply.
	if known(plan.IsSynchronization) && known(plan.BaseContentPath) && plan.IsSynchronization.ValueBool() && plan.BaseContentPath.ValueString() == "" {
		resp.Diagnostics.AddError("`base_content_path` is required when `is_synchronization` is set to `true`", "")
	}
}

func (r *ociRegistryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ociRegistryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	timeout, diags := plan.Timeouts.Create(ctx, ociRegistryOperationTimeout)
	resp.Diagnostics.Append(diags...)

	c := r.client("tenant")
	uid, d := saveOciRegistry(ctx, c, plan, "")
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(uid)
	// An unset status message is computed, and nothing waits for a sync unless asked to.
	if plan.WaitForStatusMessage.IsUnknown() {
		plan.WaitForStatusMessage = types.StringNull()
	}

	// The registry exists from here on. If the wait fails, the resource is saved so that
	// Terraform marks it tainted, as SDK v2 did.
	resp.Diagnostics.Append(waitForOciSync(ctx, c, &plan, uid, timeout)...)
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals(ctx))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// saveOciRegistry validates and creates (uid is empty) or updates the registry in Palette.
func saveOciRegistry(ctx context.Context, c *client.V1Client, plan ociRegistryModel, uid string) (string, diag.Diagnostics) {
	var diags diag.Diagnostics
	registryType := plan.Type.ValueString()
	providerType := plan.ProviderType.ValueString()
	isSync := plan.IsSynchronization.ValueBool()
	creds, _, d := firstElement[ociCredentialsModel](ctx, plan.Credentials)
	diags.Append(d...)
	tls, _, d := firstElement[ociTLSModel](ctx, creds.TLSConfig)
	diags.Append(d...)
	if diags.HasError() {
		return "", diags
	}

	switch registryType {
	case "ecr":
		registry := toRegistryEcr(plan, creds, tls)
		if err := validateRegistryCred(c, registryType, providerType, isSync, nil, registry.Spec); err != nil {
			diags.AddError(err.Error(), "")
			return "", diags
		}
		if uid == "" {
			newUID, err := c.CreateOciEcrRegistry(registry)
			if err != nil {
				addAPIError(&diags, err)
			}
			return newUID, diags
		}
		if err := c.UpdateOciEcrRegistry(uid, registry); err != nil {
			addAPIError(&diags, err)
		}
	case "basic":
		registry := toRegistryBasic(plan, creds, tls)
		if err := validateRegistryCred(c, registryType, providerType, isSync, registry.Spec, nil); err != nil {
			diags.AddError(err.Error(), "")
			return "", diags
		}
		if uid == "" {
			newUID, err := c.CreateOciBasicRegistry(registry)
			if err != nil {
				addAPIError(&diags, err)
			}
			return newUID, diags
		}
		if err := c.UpdateOciBasicRegistry(uid, registry); err != nil {
			addAPIError(&diags, err)
		}
	}
	return uid, diags
}

// waitForOciSync waits for the sync when it is asked for and the provider type is zarf or helm,
// and stores the final sync status message.
func waitForOciSync(ctx context.Context, c *client.V1Client, plan *ociRegistryModel, uid string, timeout time.Duration) diag.Diagnostics {
	providerType := plan.ProviderType.ValueString()
	if !(providerType == "zarf" || providerType == "helm") || !plan.WaitForSync.ValueBool() {
		return nil
	}
	registryType := plan.Type.ValueString()
	diags, _ := registrySyncWaiter{
		label:   "OCI",
		refresh: resourceOciRegistrySyncRefreshFunc(c, uid, registryType),
		status:  func() (*models.V1RegistrySyncStatus, error) { return getOciRegistrySyncStatus(c, uid, registryType) },
	}.wait(ctx, timeout)

	// The final sync status is stored, whatever the result of the wait.
	if syncStatus, err := getOciRegistrySyncStatus(c, uid, registryType); err == nil && syncStatus != nil {
		message := ""
		if syncStatus.Message != "" {
			message = syncStatus.Message
		} else if syncStatus.Status != "" {
			message = fmt.Sprintf("Status: %s", syncStatus.Status)
		}
		plan.WaitForStatusMessage = types.StringValue(message)
	}
	return diags
}

func (r *ociRegistryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ociRegistryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	found, d := readOciRegistry(ctx, r.client("tenant"), &state, loadExplicitEmpty(ctx, req.Private))
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// readOciRegistry refreshes the state from Palette. It returns false when the registry no longer exists.
func readOciRegistry(ctx context.Context, c *client.V1Client, state *ociRegistryModel, explicit explicitEmpty) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	uid := state.ID.ValueString()
	prior, hasPrior, d := firstElement[ociCredentialsModel](ctx, state.Credentials)
	diags.Append(d...)
	priorTLS, _, d := firstElement[ociTLSModel](ctx, prior.TLSConfig)
	diags.Append(d...)

	// wait_for_sync is not returned by the API; on import default to false, otherwise preserve from state.
	if state.WaitForSync.IsNull() || state.WaitForSync.IsUnknown() {
		state.WaitForSync = types.BoolValue(false)
	}

	switch state.Type.ValueString() {
	case "ecr":
		registry, err := c.GetOciEcrRegistry(uid)
		if err != nil {
			if herr.IsNotFound(err) {
				return false, diags
			}
			addAPIError(&diags, err)
			return false, diags
		}
		if registry == nil || registry.Metadata == nil || registry.Spec == nil {
			// Deleted - Terraform will recreate it
			return false, diags
		}

		state.Name = types.StringValue(registry.Metadata.Name)
		state.IsPrivate = types.BoolValue(registry.Spec.IsPrivate != nil && *registry.Spec.IsPrivate)
		if registry.Spec.Endpoint != nil {
			state.Endpoint = types.StringValue(*registry.Spec.Endpoint)
		}
		state.BaseContentPath = types.StringValue(registry.Spec.BaseContentPath)
		state.IsSynchronization = types.BoolValue(registry.Status != nil && registry.Status.SyncStatus != nil && registry.Status.SyncStatus.IsSyncSupported)
		if registry.Spec.ProviderType != nil {
			state.ProviderType = types.StringValue(*registry.Spec.ProviderType)
		}

		cred := ociCredentialsModel{
			AccessKey: types.StringNull(), SecretKey: types.StringNull(), ARN: types.StringNull(),
			ExternalID: types.StringNull(), Username: types.StringNull(), Password: types.StringNull(),
		}
		apiCreds := registry.Spec.Credentials
		if apiCreds == nil || apiCreds.CredentialType == nil {
			diags.AddError("Registry type  not implemented.", "")
			return false, diags
		}
		switch *apiCreds.CredentialType {
		case models.V1AwsCloudAccountCredentialTypeSts:
			cred.CredentialType = types.StringValue(string(models.V1AwsCloudAccountCredentialTypeSts))
			if apiCreds.Sts != nil {
				cred.ARN = explicit.refreshString("credentials.arn", prior.ARN, apiCreds.Sts.Arn)
				cred.ExternalID = explicit.refreshString("credentials.external_id", prior.ExternalID, apiCreds.Sts.ExternalID)
			}
		case models.V1AwsCloudAccountCredentialTypeSecret:
			cred.CredentialType = types.StringValue(string(models.V1AwsCloudAccountCredentialTypeSecret))
			cred.AccessKey = explicit.refreshString("credentials.access_key", prior.AccessKey, apiCreds.AccessKey)
			if sk := ociEcrSecretKeyForRead(prior.SecretKey, apiCreds.SecretKey); sk != "" {
				cred.SecretKey = types.StringValue(sk)
			}
		default:
			diags.AddError(fmt.Sprintf("Registry type %s not implemented.", *apiCreds.CredentialType), "")
			return false, diags
		}
		// Materialize tls_config only when it's meaningful, otherwise Read will inject the API's default
		// TLS block into state and produce perpetual plan drift for configs that omit tls_config entirely
		// (see PLT-2300, PLT-2509).
		tls, d := ociTLSFromAPI(ctx, hasPrior && len(prior.TLSConfig.Elements()) > 0, priorTLS, registry.Spec.TLS)
		diags.Append(d...)
		cred.TLSConfig = tls
		creds, d := listOf(ctx, ociCredentialsAttrTypes, []ociCredentialsModel{cred})
		diags.Append(d...)
		state.Credentials = creds
		return true, diags

	case "basic":
		registry, err := c.GetOciBasicRegistry(uid)
		if err != nil {
			if herr.IsNotFound(err) {
				return false, diags
			}
			addAPIError(&diags, err)
			return false, diags
		}
		if registry == nil || registry.Metadata == nil || registry.Spec == nil || registry.Spec.Auth == nil {
			// Deleted - Terraform will recreate it
			return false, diags
		}

		state.Name = types.StringValue(registry.Metadata.Name)
		if registry.Spec.Endpoint != nil {
			state.Endpoint = types.StringValue(*registry.Spec.Endpoint)
		}
		state.IsPrivate = types.BoolValue(registry.Spec.Auth.Type != "noAuth")
		if registry.Spec.ProviderType != nil {
			state.ProviderType = types.StringValue(*registry.Spec.ProviderType)
		}
		state.BaseContentPath = types.StringValue(registry.Spec.BaseContentPath)
		state.EndpointSuffix = types.StringValue(registry.Spec.BasePath)
		state.IsSynchronization = types.BoolValue(registry.Status != nil && registry.Status.SyncStatus != nil && registry.Status.SyncStatus.IsSyncSupported)

		cred := ociCredentialsModel{
			AccessKey: types.StringNull(), SecretKey: types.StringNull(), ARN: types.StringNull(),
			ExternalID: types.StringNull(), Username: types.StringNull(), Password: types.StringNull(),
		}
		// The actual auth type comes from the API response.
		switch registry.Spec.Auth.Type {
		case "noAuth":
			cred.CredentialType = types.StringValue("noAuth")
		case "basic":
			cred.CredentialType = types.StringValue("basic")
			cred.Username = explicit.refreshString("credentials.username", prior.Username, registry.Spec.Auth.Username)
			// The password is kept from state to avoid drift when the API returns it masked or in another format.
			// This applies to all provider types: helm, zarf, and pack.
			if hasPrior {
				cred.Password = prior.Password
			} else {
				cred.Password = types.StringValue(registry.Spec.Auth.Password.String())
			}
		}
		tls, d := ociTLSFromAPI(ctx, hasPrior && len(prior.TLSConfig.Elements()) > 0, priorTLS, registry.Spec.Auth.TLS)
		diags.Append(d...)
		cred.TLSConfig = tls
		creds, d := listOf(ctx, ociCredentialsAttrTypes, []ociCredentialsModel{cred})
		diags.Append(d...)
		state.Credentials = creds
		return true, diags
	}
	return true, diags
}

// ociTLSFromAPI builds the tls_config list to store in state for an OCI registry (basic or ecr).
// It returns an empty list when the block should be omitted so that configs which don't set
// tls_config produce a clean plan even though the Palette API always returns a default TLS block
// (see PLT-2300, PLT-2509).
//
// The block is kept when either the state already has a tls_config entry (round trip an explicit
// block, even if its values match the API defaults), or the API returned meaningful TLS: a
// non-empty certificate, or insecure_skip_verify=true.
func ociTLSFromAPI(ctx context.Context, hasStateTLS bool, prior ociTLSModel, api *models.V1TLSConfiguration) (types.List, diag.Diagnostics) {
	if api == nil || !(hasStateTLS || api.Certificate != "" || api.InsecureSkipVerify) {
		return listOf[ociTLSModel](ctx, ociTLSAttrTypes, nil)
	}
	return listOf(ctx, ociTLSAttrTypes, []ociTLSModel{{
		Certificate:        types.StringValue(api.Certificate),
		InsecureSkipVerify: types.BoolValue(api.InsecureSkipVerify),
	}})
}

// ociEcrSecretKeyForRead prefers secret_key from state and ignores masked values returned by the API.
func ociEcrSecretKeyForRead(prior types.String, apiSecret string) string {
	if !prior.IsNull() && !prior.IsUnknown() && prior.ValueString() != "" {
		return prior.ValueString()
	}
	if apiSecret != "" && !strings.Contains(apiSecret, "*") {
		return apiSecret
	}
	return ""
}

func (r *ociRegistryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ociRegistryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	timeout, diags := plan.Timeouts.Update(ctx, ociRegistryOperationTimeout)
	resp.Diagnostics.Append(diags...)

	// Once synchronization is enabled, it cannot be disabled.
	if state.IsSynchronization.ValueBool() && !plan.IsSynchronization.ValueBool() {
		resp.Diagnostics.AddError("cannot disable synchronization: `is_synchronization` cannot be modified during Day-2 Operations", "")
		return
	}

	c := r.client("tenant")
	uid := state.ID.ValueString()
	// A failed update returns without saving, so Terraform keeps the prior state.
	if _, d := saveOciRegistry(ctx, c, plan, uid); d.HasError() {
		resp.Diagnostics.Append(d...)
		return
	}
	plan.ID = state.ID
	// The status message of the last sync stays unless this update waits for a sync.
	if plan.WaitForStatusMessage.IsUnknown() {
		plan.WaitForStatusMessage = state.WaitForStatusMessage
	}
	resp.Diagnostics.Append(waitForOciSync(ctx, c, &plan, uid, timeout)...)
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals(ctx))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ociRegistryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ociRegistryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, ociRegistryOperationTimeout)
	resp.Diagnostics.Append(diags...)

	c := r.client("tenant")
	var err error
	switch state.Type.ValueString() {
	case "ecr":
		err = c.DeleteOciEcrRegistry(state.ID.ValueString())
	case "basic":
		err = c.DeleteOciBasicRegistry(state.ID.ValueString())
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState accepts an OCI registry UID or name.
func (r *ociRegistryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	uid, name, registryType, err := resolveOciRegistryImport(r.client("tenant"), req.ID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	// Terraform reads the registry after this, to fill in the rest of the state.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), uid)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("type"), registryType)...)
}

// resolveOciRegistryImport finds an OCI registry by UID (ECR first, then basic) or by name.
func resolveOciRegistryImport(c *client.V1Client, importID string) (uid, name, registryType string, err error) {
	if importID == "" {
		return "", "", "", fmt.Errorf("OCI registry import ID or Import Name is required")
	}

	ecrRegistry, ecrErr := c.GetOciEcrRegistry(importID)
	if ecrErr != nil && !herr.IsNotFound(ecrErr) {
		return "", "", "", fmt.Errorf("failed to retrieve ECR registry '%s': %s", importID, ecrErr)
	}
	if ecrErr == nil && ecrRegistry != nil {
		return importID, ecrRegistry.Metadata.Name, "ecr", nil
	}

	basicRegistry, basicErr := c.GetOciBasicRegistry(importID)
	if basicErr != nil && !herr.IsNotFound(basicErr) {
		return "", "", "", fmt.Errorf("failed to retrieve basic registry '%s': %s", importID, basicErr)
	}
	if basicErr == nil && basicRegistry != nil {
		return importID, basicRegistry.Metadata.Name, "basic", nil
	}

	// Not found by UID, so try the name.
	summary, nameErr := c.GetOciRegistryByName(importID)
	if nameErr != nil {
		return "", "", "", fmt.Errorf("unable to retrieve OCI registry by name or id '%s': %s", importID, nameErr)
	}
	if summary == nil || summary.Metadata == nil {
		return "", "", "", fmt.Errorf("OCI registry '%s' not found", importID)
	}
	if summary.Metadata.UID == "" {
		return "", "", "", fmt.Errorf("OCI registry with name '%s' found but has no UID", importID)
	}
	if summary.Spec == nil || summary.Spec.RegistryType == "" {
		return "", "", "", fmt.Errorf("registry summary for '%s' does not contain registry type", importID)
	}
	registryType = strings.ToLower(summary.Spec.RegistryType)
	if registryType != "basic" && registryType != "ecr" {
		return "", "", "", fmt.Errorf("unsupported registry type '%s' for registry '%s'. API returned type '%s', but only 'basic' and 'ecr' are supported", registryType, importID, summary.Spec.RegistryType)
	}
	return summary.Metadata.UID, summary.Metadata.Name, registryType, nil
}

// refreshedOptionals are the optional attributes that Read refreshes from Palette.
func (m ociRegistryModel) refreshedOptionals(ctx context.Context) map[string]attr.Value {
	creds, ok, _ := firstElement[ociCredentialsModel](ctx, m.Credentials)
	if !ok {
		return nil
	}
	return map[string]attr.Value{
		"credentials.username":    creds.Username,
		"credentials.access_key":  creds.AccessKey,
		"credentials.arn":         creds.ARN,
		"credentials.external_id": creds.ExternalID,
	}
}

func validateRegistryCred(c *client.V1Client, registryType string, providerType string, isSync bool, basicSpec *models.V1BasicOciRegistrySpec, ecrSpec *models.V1EcrRegistrySpec) error {
	if isSync && (providerType == "pack" || providerType == "helm" || providerType == "zarf") {
		switch registryType {
		case "basic":
			if basicSpec != nil {
				if err := c.ValidateOciBasicRegistry(basicSpec); err != nil {
					return err
				}
			}
		case "ecr":
			if ecrSpec != nil {
				if err := c.ValidateOciEcrRegistry(ecrSpec); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func toRegistryEcr(plan ociRegistryModel, creds ociCredentialsModel, tls ociTLSModel) *models.V1EcrRegistry {
	endpoint := plan.Endpoint.ValueString()
	isPrivate := plan.IsPrivate.ValueBool()
	providerType := plan.ProviderType.ValueString()

	return &models.V1EcrRegistry{
		Metadata: &models.V1ObjectMeta{Name: plan.Name.ValueString()},
		Spec: &models.V1EcrRegistrySpec{
			Credentials:     toRegistryAwsAccountCredential(creds),
			Endpoint:        &endpoint,
			IsPrivate:       &isPrivate,
			ProviderType:    &providerType,
			IsSyncSupported: plan.IsSynchronization.ValueBool(),
			BaseContentPath: plan.BaseContentPath.ValueString(),
			TLS: &models.V1TLSConfiguration{
				Certificate:        tls.Certificate.ValueString(),
				Enabled:            true,
				InsecureSkipVerify: tls.InsecureSkipVerify.ValueBool(),
			},
		},
	}
}

func toRegistryBasic(plan ociRegistryModel, creds ociCredentialsModel, tls ociTLSModel) *models.V1BasicOciRegistry {
	endpoint := plan.Endpoint.ValueString()
	provider := plan.ProviderType.ValueString()

	// noAuth is the default; the username and password are only set for credential_type "basic".
	authType := "noAuth"
	var username, password string
	if creds.CredentialType.ValueString() == "basic" {
		authType = "basic"
		username = creds.Username.ValueString()
		password = creds.Password.ValueString()
	}

	return &models.V1BasicOciRegistry{
		Metadata: &models.V1ObjectMeta{Name: plan.Name.ValueString()},
		Spec: &models.V1BasicOciRegistrySpec{
			Endpoint:        &endpoint,
			BasePath:        plan.EndpointSuffix.ValueString(),
			ProviderType:    &provider,
			BaseContentPath: plan.BaseContentPath.ValueString(),
			Auth: &models.V1RegistryAuth{
				Username: username,
				Password: strfmt.Password(password),
				Type:     authType,
				TLS: &models.V1TLSConfiguration{
					Certificate:        tls.Certificate.ValueString(),
					Enabled:            true,
					InsecureSkipVerify: tls.InsecureSkipVerify.ValueBool(),
				},
			},
			IsSyncSupported: plan.IsSynchronization.ValueBool(),
		},
	}
}

func toRegistryAwsAccountCredential(creds ociCredentialsModel) *models.V1AwsCloudAccount {
	account := &models.V1AwsCloudAccount{}
	switch creds.CredentialType.ValueString() {
	case "", "secret":
		account.CredentialType = models.V1AwsCloudAccountCredentialTypeSecret.Pointer()
		account.AccessKey = creds.AccessKey.ValueString()
		account.SecretKey = creds.SecretKey.ValueString()
	case "sts":
		account.CredentialType = models.V1AwsCloudAccountCredentialTypeSts.Pointer()
		account.Sts = &models.V1AwsStsCredentials{
			Arn:        creds.ARN.ValueString(),
			ExternalID: creds.ExternalID.ValueString(),
		}
	}
	return account
}

// getOciRegistrySyncStatus returns sync status using the correct API for the registry type.
func getOciRegistrySyncStatus(c *client.V1Client, uid, registryType string) (*models.V1RegistrySyncStatus, error) {
	if registryType == "ecr" {
		return c.GetOciEcrRegistrySyncStatus(uid)
	}
	return c.GetOciBasicRegistrySyncStatus(uid)
}

// resourceOciRegistrySyncRefreshFunc returns a retry.StateRefreshFunc that checks the sync status of an OCI registry
func resourceOciRegistrySyncRefreshFunc(c *client.V1Client, uid, registryType string) retry.StateRefreshFunc {
	return func() (interface{}, string, error) {
		syncStatus, err := getOciRegistrySyncStatus(c, uid, registryType)
		if err != nil {
			return nil, "", err
		}

		// If sync is not supported, consider it as successful
		if syncStatus != nil && !syncStatus.IsSyncSupported {
			return syncStatus, "Success", nil
		}

		if syncStatus == nil || syncStatus.Status == "" {
			return syncStatus, "", nil
		}

		status := syncStatus.Status

		// Map various status values to our state machine
		switch status {
		case "Success", "Completed", "success", "completed":
			return syncStatus, "Success", nil
		case "Failed", "Error", "failed", "error":
			if syncStatus.Message != "" {
				return syncStatus, status, fmt.Errorf("registry sync failed: %s", syncStatus.Message)
			}
			return syncStatus, status, fmt.Errorf("registry sync failed")
		case "InProgress", "Running", "Syncing", "inprogress", "running", "syncing":
			return syncStatus, "InProgress", nil
		default:
			// Unknown status, treat as pending
			return syncStatus, status, nil
		}
	}
}
