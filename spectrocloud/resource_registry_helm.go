package spectrocloud

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/go-openapi/strfmt"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/boolvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &helmRegistryResource{}
	_ resource.ResourceWithConfigure   = &helmRegistryResource{}
	_ resource.ResourceWithImportState = &helmRegistryResource{}
)

const helmRegistryOperationTimeout = 10 * time.Minute

// NewRegistryHelmResource returns the spectrocloud_registry_helm resource.
func NewRegistryHelmResource() resource.Resource {
	return &helmRegistryResource{}
}

type helmRegistryResource struct {
	frameworkResource
}

type helmRegistryModel struct {
	ID                types.String   `tfsdk:"id"`
	Name              types.String   `tfsdk:"name"`
	IsPrivate         types.Bool     `tfsdk:"is_private"`
	IsSynchronization types.Bool     `tfsdk:"is_synchronization"`
	Endpoint          types.String   `tfsdk:"endpoint"`
	Credentials       types.List     `tfsdk:"credentials"`
	WaitForSync       types.Bool     `tfsdk:"wait_for_sync"`
	Timeouts          timeouts.Value `tfsdk:"timeouts"`
}

type helmCredentialsModel struct {
	CredentialType types.String `tfsdk:"credential_type"`
	Username       types.String `tfsdk:"username"`
	Password       types.String `tfsdk:"password"`
	Token          types.String `tfsdk:"token"`
	TLSConfig      types.List   `tfsdk:"tls_config"`
}

var helmCredentialsAttrTypes = map[string]attr.Type{
	"credential_type": types.StringType,
	"username":        types.StringType,
	"password":        types.StringType,
	"token":           types.StringType,
	"tls_config":      types.ListType{ElemType: types.ObjectType{AttrTypes: registryTLSAttrTypes}},
}

func (r *helmRegistryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_registry_helm"
}

func (r *helmRegistryResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	exactlyOneOf := []validator.Bool{
		boolvalidator.ExactlyOneOf(path.MatchRoot("is_private"), path.MatchRoot("is_synchronization")),
	}
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "Resource for managing Helm registries in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "The name of the Helm registry. This must be unique.",
			},
			// is_private and is_synchronization mirror each other: Read writes both, so whichever one is
			// not configured is computed. They must not use UseStateForUnknown, because switching the
			// configured one changes the other.
			"is_private": schema.BoolAttribute{
				Optional:           true,
				Computed:           true,
				Validators:         exactlyOneOf,
				PlanModifiers:      []planmodifier.Bool{mirrorBool{other: "is_synchronization"}},
				DeprecationMessage: "Use `is_synchronization` instead. This field is retained for backward compatibility and will be removed in a future release.",
				Description:        "Specifies whether the Helm registry is private or public. When set to `true`, the registry is treated as private, requires authentication, and Palette will **not** synchronize it. **Deprecated:** use `is_synchronization` instead.",
			},
			"is_synchronization": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Validators:    exactlyOneOf,
				PlanModifiers: []planmodifier.Bool{mirrorBool{other: "is_private"}},
				Description:   "Specifies whether Palette synchronizes the Helm registry. When set to `true`, the registry is treated as public and Palette synchronizes it, reading the Helm charts in the repository so their details are shown in the cluster profile section when adding layers using Helm. When set to `false`, the registry is treated as private and is **not** synchronized — set this to `false` when the repository is not reachable by Palette. Mutually exclusive with `is_private` — set only one.",
			},
			"endpoint": schema.StringAttribute{
				Required:    true,
				Description: "The URL endpoint of the Helm registry where the charts are hosted.",
			},
			"wait_for_sync": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "If `true`, Terraform will wait for the Helm registry to complete its initial synchronization before marking the resource as created or updated. Default value is `false`.",
			},
		},
		Blocks: map[string]schema.Block{
			"credentials": schema.ListNestedBlock{
				Description: "Authentication credentials for accessing the Helm registry.",
				Validators:  exactlyOne(),
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"credential_type": schema.StringAttribute{
							Required:    true,
							Validators:  []validator.String{stringvalidator.OneOf("noAuth", "basic", "token")},
							Description: "The type of authentication used for the Helm registry. Supported values are 'noAuth' for no authentication, 'basic' for username/password, and 'token' for token-based authentication.",
						},
						"username": schema.StringAttribute{
							Optional:    true,
							Description: "The username for basic authentication. Required if 'credential_type' is set to 'basic'.",
						},
						"password": schema.StringAttribute{
							Optional:    true,
							Sensitive:   true,
							Description: "Password for basic auth (credential). Required when credential_type is `basic`.",
						},
						"token": schema.StringAttribute{
							Optional:    true,
							Sensitive:   true,
							Description: "Auth token (credential). Required when credential_type is `token`.",
						},
					},
					Blocks: map[string]schema.Block{
						"tls_config": registryTLSBlock(registryTLSDescriptions{
							Block:              "TLS configuration for the registry. If omitted, no TLS configuration is sent.",
							Enabled:            "Specifies whether TLS is enabled for the connection to the Helm registry. Default value is `true`.",
							CA:                 "The certificate authority (CA) certificate, in PEM format, used to validate the Helm registry's TLS certificate.",
							Certificate:        "The client certificate, in PEM format, used for mutual TLS (mTLS) authentication with the Helm registry.",
							Key:                "The private key, in PEM format, corresponding to the client certificate used for mutual TLS (mTLS) authentication with the Helm registry.",
							InsecureSkipVerify: "Disables TLS certificate verification when set to true. ⚠️ WARNING: Setting this to true disables SSL certificate verification and makes connections vulnerable to man-in-the-middle attacks. Only use this when connecting to registries with self-signed certificates in trusted networks.",
						}),
					},
				},
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *helmRegistryResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// resolveIsPrivate resolves the single `isPrivate` API value from whichever of `is_private`
// (deprecated) or `is_synchronization` is configured. `is_synchronization` is the inverse of
// isPrivate (Palette only synchronizes public registries), not an alias of it.
func resolveHelmIsPrivate(config helmRegistryModel) bool {
	if !config.IsSynchronization.IsNull() && !config.IsSynchronization.IsUnknown() {
		return !config.IsSynchronization.ValueBool()
	}
	return config.IsPrivate.ValueBool()
}

func (r *helmRegistryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config helmRegistryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	timeout, diags := plan.Timeouts.Create(ctx, helmRegistryOperationTimeout)
	resp.Diagnostics.Append(diags...)

	c := r.client("tenant")
	isPrivate := resolveHelmIsPrivate(config)
	auth, d := helmRegistryAuth(ctx, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	endpoint := plan.Endpoint.ValueString()
	uid, err := c.CreateHelmRegistry(&models.V1HelmRegistryEntity{
		Metadata: &models.V1ObjectMeta{Name: plan.Name.ValueString()},
		Spec: &models.V1HelmRegistrySpecEntity{
			Name:      plan.Name.ValueString(),
			Auth:      auth,
			Endpoint:  &endpoint,
			IsPrivate: isPrivate,
		},
	})
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	plan.IsPrivate = types.BoolValue(isPrivate)
	plan.IsSynchronization = types.BoolValue(!isPrivate)

	// The registry exists from here on. If the wait fails, the resource is saved so that
	// Terraform marks it tainted, as SDK v2 did.
	if plan.WaitForSync.ValueBool() {
		d, _ := helmRegistrySyncWaiter(c, uid).wait(ctx, timeout)
		resp.Diagnostics.Append(d...)
	}
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals(ctx))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *helmRegistryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state helmRegistryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	registry, err := r.client("tenant").GetHelmRegistry(state.ID.ValueString())
	if err != nil {
		if herr.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		log.Printf("[DEBUG] Received error: %#v", err)
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if registry == nil || registry.Metadata == nil || registry.Spec == nil {
		// Deleted - Terraform will recreate it
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(flattenRegistryHelm(ctx, &state, registry, loadExplicitEmpty(ctx, req.Private))...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// flattenRegistryHelm refreshes the state from the registry.
func flattenRegistryHelm(ctx context.Context, state *helmRegistryModel, registry *models.V1HelmRegistry, explicit explicitEmpty) diag.Diagnostics {
	var diags diag.Diagnostics
	state.Name = types.StringValue(registry.Metadata.Name)
	state.IsPrivate = types.BoolValue(registry.Spec.IsPrivate)
	// is_synchronization is the inverse of is_private: Palette only synchronizes public
	// registries. Both are written, so the one that is not configured is never a diff.
	state.IsSynchronization = types.BoolValue(!registry.Spec.IsPrivate)
	if registry.Spec.Endpoint != nil {
		state.Endpoint = types.StringValue(*registry.Spec.Endpoint)
	}
	if state.WaitForSync.IsNull() || state.WaitForSync.IsUnknown() {
		state.WaitForSync = types.BoolValue(false)
	}

	auth := registry.Spec.Auth
	if auth == nil {
		return diags
	}
	prior, hasPrior, d := firstElement[helmCredentialsModel](ctx, state.Credentials)
	diags.Append(d...)
	tls, d := registryTLSFromAPI(ctx, explicit, prior.TLSConfig, auth.TLS)
	diags.Append(d...)

	cred := helmCredentialsModel{
		CredentialType: types.StringValue(auth.Type),
		Username:       types.StringNull(),
		Password:       types.StringNull(),
		Token:          types.StringNull(),
		TLSConfig:      tls,
	}
	// Palette's GET does not echo back the plaintext secret (empty or masked), so the secret in
	// state is kept instead of the value the API returned, or it would show as perpetual drift.
	secret := func(prior types.String, api string) types.String {
		if hasPrior {
			return prior
		}
		return types.StringValue(api)
	}
	switch auth.Type {
	case "noAuth":
	case "basic":
		cred.Username = explicit.refreshString("credentials.username", prior.Username, auth.Username)
		cred.Password = secret(prior.Password, auth.Password.String())
	case "token":
		cred.Username = explicit.refreshString("credentials.username", prior.Username, auth.Username)
		cred.Token = secret(prior.Token, auth.Token.String())
	default:
		// An authentication type this provider does not know leaves the credentials as they are.
		return diags
	}
	creds, d := listOf(ctx, helmCredentialsAttrTypes, []helmCredentialsModel{cred})
	diags.Append(d...)
	state.Credentials = creds
	return diags
}

func (r *helmRegistryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, config helmRegistryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	timeout, diags := plan.Timeouts.Update(ctx, helmRegistryOperationTimeout)
	resp.Diagnostics.Append(diags...)

	c := r.client("tenant")
	uid := state.ID.ValueString()
	isPrivate := resolveHelmIsPrivate(config)
	auth, d := helmRegistryAuth(ctx, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	endpoint := plan.Endpoint.ValueString()
	// A failed update returns without saving, so Terraform keeps the prior state.
	if err := c.UpdateHelmRegistry(uid, &models.V1HelmRegistry{
		Metadata: &models.V1ObjectMeta{Name: plan.Name.ValueString()},
		Spec: &models.V1HelmRegistrySpec{
			Name:      plan.Name.ValueString(),
			Auth:      auth,
			Endpoint:  &endpoint,
			IsPrivate: isPrivate,
		},
	}); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	plan.ID = state.ID
	plan.IsPrivate = types.BoolValue(isPrivate)
	plan.IsSynchronization = types.BoolValue(!isPrivate)
	if plan.WaitForSync.ValueBool() {
		d, _ := helmRegistrySyncWaiter(c, uid).wait(ctx, timeout)
		resp.Diagnostics.Append(d...)
	}
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals(ctx))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *helmRegistryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state helmRegistryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, helmRegistryOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.client("tenant").DeleteHelmRegistry(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState accepts a Helm registry UID or name.
func (r *helmRegistryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client("tenant")

	importID := req.ID
	if importID == "" {
		resp.Diagnostics.AddError("helm registry import ID or name is required", "")
		return
	}

	// Try to get by UID first.
	registry, err := c.GetHelmRegistry(importID)
	uid := importID
	if err != nil {
		if !herr.IsNotFound(err) {
			resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve Helm registry '%s': %s", importID, err), "")
			return
		}
		registry = nil
	}
	if registry == nil {
		// Not found by UID, so try the name.
		var nameErr error
		registry, nameErr = c.GetHelmRegistryByName(importID)
		if nameErr != nil {
			resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve Helm registry by name or id '%s': %s", importID, nameErr), "")
			return
		}
		if registry == nil || registry.Metadata == nil {
			resp.Diagnostics.AddError(fmt.Sprintf("helm registry '%s' not found", importID), "")
			return
		}
		uid = registry.Metadata.UID
		if uid == "" {
			resp.Diagnostics.AddError(fmt.Sprintf("helm registry with name '%s' found but has no UID", importID), "")
			return
		}
	}

	// Terraform reads the registry after this, to fill in the rest of the state.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), uid)...)
}

// refreshedOptionals are the optional attributes that Read refreshes from Palette.
func (m helmRegistryModel) refreshedOptionals(ctx context.Context) map[string]attr.Value {
	creds, ok, _ := firstElement[helmCredentialsModel](ctx, m.Credentials)
	if !ok {
		return nil
	}
	return mergeAttrValues(
		map[string]attr.Value{"credentials.username": creds.Username},
		registryTLSExplicit(ctx, creds.TLSConfig),
	)
}

// helmRegistryAuth builds the authentication of the API from the credentials block.
func helmRegistryAuth(ctx context.Context, plan helmRegistryModel) (*models.V1RegistryAuth, diag.Diagnostics) {
	creds, _, diags := firstElement[helmCredentialsModel](ctx, plan.Credentials)
	auth := &models.V1RegistryAuth{Type: "noAuth"}
	switch creds.CredentialType.ValueString() {
	case "basic":
		auth.Type = "basic"
		auth.Username = creds.Username.ValueString()
		auth.Password = strfmt.Password(creds.Password.ValueString())
	case "token":
		auth.Type = "token"
		auth.Username = creds.Username.ValueString()
		auth.Token = strfmt.Password(creds.Token.ValueString())
	}
	// TLS is only sent when configured, so existing configs are unaffected.
	tls, d := registryTLSToAPI(ctx, creds.TLSConfig)
	auth.TLS = tls
	return auth, append(diags, d...)
}

func helmRegistrySyncWaiter(c *client.V1Client, uid string) registrySyncWaiter {
	return registrySyncWaiter{
		label:          "Helm",
		refresh:        resourceRegistrySyncRefreshFunc(c, uid),
		status:         func() (*models.V1RegistrySyncStatus, error) { return c.GetHelmRegistrySyncStatus(uid) },
		failureIsError: true,
	}
}

// resourceRegistrySyncRefreshFunc returns a retry.StateRefreshFunc that checks the sync status of a Helm registry
func resourceRegistrySyncRefreshFunc(c *client.V1Client, uid string) retry.StateRefreshFunc {
	return func() (interface{}, string, error) {
		syncStatus, err := c.GetHelmRegistrySyncStatus(uid)
		if err != nil {
			return nil, "", err
		}

		// If sync is not supported, consider it as successful
		if syncStatus != nil && !syncStatus.IsSyncSupported {
			log.Printf("[DEBUG] Registry sync is not supported, considering as completed")
			return syncStatus, "Success", nil
		}

		if syncStatus == nil || syncStatus.Status == "" {
			log.Printf("[DEBUG] Registry sync status is empty, treating as pending")
			return syncStatus, "", nil
		}

		status := syncStatus.Status
		log.Printf("[DEBUG] Registry sync status: %s", status)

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
			log.Printf("[DEBUG] Unknown registry sync status '%s', treating as pending", status)
			return syncStatus, status, nil
		}
	}
}
