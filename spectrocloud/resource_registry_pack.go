package spectrocloud

import (
	"context"
	"fmt"
	"log"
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
	_ resource.Resource                = &packRegistryResource{}
	_ resource.ResourceWithConfigure   = &packRegistryResource{}
	_ resource.ResourceWithImportState = &packRegistryResource{}
)

const packRegistryOperationTimeout = 10 * time.Minute

// NewRegistryPackResource returns the spectrocloud_registry_pack resource. It manages Spectro Cloud Pack
// registries (Tenant Settings > Registries > Pack Registries), the counterpart of spectrocloud_registry_helm and
// spectrocloud_registry_oci. Pack registries only support basic (username and password) authentication. The API
// shares the Helm registry's credential model (V1RegistryAuth).
func NewRegistryPackResource() resource.Resource {
	return &packRegistryResource{}
}

type packRegistryResource struct {
	frameworkResource
}

type packRegistryModel struct {
	ID          types.String   `tfsdk:"id"`
	Name        types.String   `tfsdk:"name"`
	Endpoint    types.String   `tfsdk:"endpoint"`
	Credentials types.List     `tfsdk:"credentials"`
	WaitForSync types.Bool     `tfsdk:"wait_for_sync"`
	Timeouts    timeouts.Value `tfsdk:"timeouts"`
}

type packCredentialsModel struct {
	CredentialType types.String `tfsdk:"credential_type"`
	Username       types.String `tfsdk:"username"`
	Password       types.String `tfsdk:"password"`
	TLSConfig      types.List   `tfsdk:"tls_config"`
}

var packCredentialsAttrTypes = map[string]attr.Type{
	"credential_type": types.StringType,
	"username":        types.StringType,
	"password":        types.StringType,
	"tls_config":      types.ListType{ElemType: types.ObjectType{AttrTypes: registryTLSAttrTypes}},
}

func (r *packRegistryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_registry_pack"
}

func (r *packRegistryResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Resource for managing Pack registries in Spectro Cloud. Pack registries host Spectro Cloud packs " +
			"that Palette synchronizes and makes available to cluster profiles. This is a tenant-level resource.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "The name of the Pack registry. This must be unique. Changing the name creates a new registry.",
			},
			"endpoint": schema.StringAttribute{
				Required:    true,
				Description: "The URL of the Pack registry, for example `https://registry.example.com:5000`.",
			},
			"wait_for_sync": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "If `true`, Terraform waits for Palette to finish synchronizing the Pack registry before marking the resource as created or updated. Default value is `false`.",
			},
		},
		Blocks: map[string]schema.Block{
			"credentials": schema.ListNestedBlock{
				Description: "Authentication credentials for accessing the Pack registry. Pack registries support username and password (`basic`) authentication only.",
				Validators:  exactlyOne(),
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"credential_type": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     stringdefault.StaticString("basic"),
							Validators:  []validator.String{stringvalidator.OneOf("basic")},
							Description: "The type of authentication used for the Pack registry. The only supported value is `basic` (username and password), which is also the default.",
						},
						"username": schema.StringAttribute{
							Required:    true,
							Description: "The username for the Pack registry.",
						},
						"password": schema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The password for the Pack registry.",
						},
					},
					Blocks: map[string]schema.Block{
						"tls_config": registryTLSBlock(registryTLSDescriptions{
							Block:              "TLS configuration for the registry. If omitted, no TLS configuration is sent.",
							Enabled:            "Whether TLS is enabled for the connection to the Pack registry. Default value is `true`.",
							CA:                 "The certificate authority (CA) certificate, in PEM format, used to validate the Pack registry's TLS certificate.",
							Certificate:        "The client certificate, in PEM format, used for mutual TLS (mTLS) authentication with the Pack registry.",
							Key:                "The private key, in PEM format, for the client certificate used for mutual TLS (mTLS) authentication with the Pack registry.",
							InsecureSkipVerify: "Disables TLS certificate verification when set to `true`. ⚠️ WARNING: this makes connections vulnerable to man-in-the-middle attacks. Only use it for registries with self-signed certificates in trusted networks.",
						}),
					},
				},
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *packRegistryResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func (r *packRegistryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan packRegistryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	timeout, diags := plan.Timeouts.Create(ctx, packRegistryOperationTimeout)
	resp.Diagnostics.Append(diags...)

	c := r.client("tenant")
	registry, d := packRegistryEntity(ctx, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The Palette UI validates the endpoint and credentials before saving; do the same so a registry Palette cannot
	// reach fails here with Palette's reason instead of being created and never syncing.
	if err := c.ValidatePackRegistry(registry.Spec); err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("pack registry %q failed validation: %s", plan.Name.ValueString(), err), "")
		return
	}
	uid, err := c.CreatePackRegistry(registry)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)

	// The registry exists from here on. If the wait fails, the resource is saved so that
	// Terraform marks it tainted, as SDK v2 did.
	if plan.WaitForSync.ValueBool() {
		d, _ := packRegistrySyncWaiter(c, uid).wait(ctx, timeout)
		resp.Diagnostics.Append(d...)
	}
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals(ctx))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *packRegistryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state packRegistryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	registry, err := r.client("tenant").GetPackRegistryByUID(state.ID.ValueString())
	if err != nil {
		if herr.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		log.Printf("[DEBUG] Received error: %#v", err)
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if registry == nil {
		// Deleted - Terraform will recreate it
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(flattenRegistryPack(ctx, &state, registry, loadExplicitEmpty(ctx, req.Private))...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *packRegistryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state packRegistryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	timeout, diags := plan.Timeouts.Update(ctx, packRegistryOperationTimeout)
	resp.Diagnostics.Append(diags...)

	c := r.client("tenant")
	uid := state.ID.ValueString()
	registry, d := packRegistryEntity(ctx, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !plan.Endpoint.Equal(state.Endpoint) || !plan.Credentials.Equal(state.Credentials) {
		if err := c.ValidatePackRegistry(registry.Spec); err != nil {
			resp.Diagnostics.AddError(fmt.Sprintf("pack registry %q failed validation: %s", plan.Name.ValueString(), err), "")
			return
		}
	}
	registry.Metadata.UID = uid
	// A failed update returns without saving, so Terraform keeps the prior state.
	if err := c.UpdatePackRegistry(uid, registry); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	plan.ID = state.ID
	if plan.WaitForSync.ValueBool() {
		d, _ := packRegistrySyncWaiter(c, uid).wait(ctx, timeout)
		resp.Diagnostics.Append(d...)
	}
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals(ctx))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *packRegistryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state packRegistryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, packRegistryOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.client("tenant").DeletePackRegistry(state.ID.ValueString()); err != nil && !herr.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState accepts a Pack registry UID or name.
func (r *packRegistryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	uid, err := resolvePackRegistryImportID(r.client("tenant"), req.ID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	// Terraform reads the registry after this, to fill in the rest of the state.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), uid)...)
}

func resolvePackRegistryImportID(c *client.V1Client, importID string) (string, error) {
	if importID == "" {
		return "", fmt.Errorf("pack registry import ID or name is required")
	}
	registry, err := c.GetPackRegistryByUID(importID)
	if err == nil && registry != nil {
		return importID, nil
	}
	if err != nil && !herr.IsNotFound(err) {
		return "", fmt.Errorf("unable to retrieve Pack registry '%s': %w", importID, err)
	}
	registry, err = c.GetPackRegistryByName(importID)
	if err != nil {
		return "", fmt.Errorf("unable to retrieve Pack registry by name or id '%s': %w", importID, err)
	}
	if registry == nil || registry.Metadata == nil || registry.Metadata.UID == "" {
		return "", fmt.Errorf("pack registry '%s' not found", importID)
	}
	return registry.Metadata.UID, nil
}

// refreshedOptionals are the optional attributes that Read refreshes from Palette.
func (m packRegistryModel) refreshedOptionals(ctx context.Context) map[string]attr.Value {
	creds, ok, _ := firstElement[packCredentialsModel](ctx, m.Credentials)
	if !ok {
		return nil
	}
	return registryTLSExplicit(ctx, creds.TLSConfig)
}

func packRegistryEntity(ctx context.Context, plan packRegistryModel) (*models.V1PackRegistry, diag.Diagnostics) {
	creds, _, diags := firstElement[packCredentialsModel](ctx, plan.Credentials)
	tls, d := registryTLSToAPI(ctx, creds.TLSConfig)
	diags = append(diags, d...)
	endpoint := plan.Endpoint.ValueString()
	name := plan.Name.ValueString()
	auth := &models.V1RegistryAuth{
		Type:     "basic",
		Username: creds.Username.ValueString(),
		Password: strfmt.Password(creds.Password.ValueString()),
		TLS:      tls,
	}
	return &models.V1PackRegistry{
		Metadata: &models.V1ObjectMeta{Name: name},
		Spec: &models.V1PackRegistrySpec{
			Name:     name,
			Endpoint: &endpoint,
			Auth:     auth,
		},
	}, diags
}

// flattenRegistryPack refreshes the state from the registry.
func flattenRegistryPack(ctx context.Context, state *packRegistryModel, registry *models.V1PackRegistry, explicit explicitEmpty) diag.Diagnostics {
	var diags diag.Diagnostics
	if registry.Metadata != nil {
		state.Name = types.StringValue(registry.Metadata.Name)
	}
	if registry.Spec == nil {
		return diags
	}
	if registry.Spec.Endpoint != nil {
		state.Endpoint = types.StringValue(*registry.Spec.Endpoint)
	}
	if state.WaitForSync.IsNull() || state.WaitForSync.IsUnknown() {
		state.WaitForSync = types.BoolValue(false)
	}

	auth := registry.Spec.Auth
	if auth == nil {
		auth = &models.V1RegistryAuth{}
	}
	prior, hasPrior, d := firstElement[packCredentialsModel](ctx, state.Credentials)
	diags.Append(d...)
	// Palette does not return the password in clear text; keep the configured value so it does not show as drift.
	password := types.StringValue(auth.Password.String())
	if hasPrior {
		password = prior.Password
	}
	tls, d := registryTLSFromAPI(ctx, explicit, prior.TLSConfig, auth.TLS)
	diags.Append(d...)
	creds, d := listOf(ctx, packCredentialsAttrTypes, []packCredentialsModel{{
		// Pack registries only support basic authentication.
		CredentialType: types.StringValue("basic"),
		Username:       types.StringValue(auth.Username),
		Password:       password,
		TLSConfig:      tls,
	}})
	diags.Append(d...)
	state.Credentials = creds
	return diags
}

func packRegistrySyncWaiter(c *client.V1Client, uid string) registrySyncWaiter {
	return registrySyncWaiter{
		label:          "Pack",
		refresh:        resourcePackRegistrySyncRefreshFunc(c, uid),
		status:         func() (*models.V1RegistrySyncStatus, error) { return c.GetPackRegistrySyncStatus(uid) },
		failureIsError: true,
	}
}

// resourcePackRegistrySyncRefreshFunc returns a retry.StateRefreshFunc that checks the sync status of a Pack registry.
func resourcePackRegistrySyncRefreshFunc(c *client.V1Client, uid string) retry.StateRefreshFunc {
	return func() (interface{}, string, error) {
		syncStatus, err := c.GetPackRegistrySyncStatus(uid)
		if err != nil {
			return nil, "", err
		}

		// If sync is not supported, consider it as successful
		if syncStatus != nil && !syncStatus.IsSyncSupported {
			log.Printf("[DEBUG] Pack registry sync is not supported, considering as completed")
			return syncStatus, "Success", nil
		}

		if syncStatus == nil || syncStatus.Status == "" {
			log.Printf("[DEBUG] Pack registry sync status is empty, treating as pending")
			return syncStatus, "", nil
		}

		status := syncStatus.Status
		log.Printf("[DEBUG] Pack registry sync status: %s", status)

		switch status {
		case "Success", "Completed", "success", "completed":
			return syncStatus, "Success", nil
		case "Failed", "Error", "failed", "error":
			if syncStatus.Message != "" {
				return syncStatus, status, fmt.Errorf("pack registry sync failed: %s", syncStatus.Message)
			}
			return syncStatus, status, fmt.Errorf("pack registry sync failed")
		case "InProgress", "Running", "Syncing", "inprogress", "running", "syncing":
			return syncStatus, "InProgress", nil
		default:
			// Unknown status, treat as pending
			log.Printf("[DEBUG] Unknown pack registry sync status '%s', treating as pending", status)
			return syncStatus, status, nil
		}
	}
}
