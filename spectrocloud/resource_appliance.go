package spectrocloud

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/go-openapi/strfmt"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
)

var (
	_ resource.Resource                = &applianceResource{}
	_ resource.ResourceWithConfigure   = &applianceResource{}
	_ resource.ResourceWithImportState = &applianceResource{}
	_ resource.ResourceWithModifyPlan  = &applianceResource{}
)

const (
	applianceCreateTimeout = 20 * time.Minute
	applianceUpdateTimeout = 10 * time.Minute
	applianceDeleteTimeout = 10 * time.Minute
)

// NewApplianceResource returns the spectrocloud_appliance resource.
func NewApplianceResource() resource.Resource {
	return &applianceResource{}
}

type applianceResource struct {
	frameworkResource
}

type applianceModel struct {
	ID                        types.String   `tfsdk:"id"`
	UID                       types.String   `tfsdk:"uid"`
	ArchType                  types.String   `tfsdk:"arch_type"`
	Tags                      types.Map      `tfsdk:"tags"`
	PairingKey                types.String   `tfsdk:"pairing_key"`
	RemoteShell               types.String   `tfsdk:"remote_shell"`
	TemporaryShellCredentials types.String   `tfsdk:"temporary_shell_credentials"`
	Wait                      types.Bool     `tfsdk:"wait"`
	Timeouts                  timeouts.Value `tfsdk:"timeouts"`
}

func (r *applianceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_appliance"
}

func (r *applianceResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	enabledDisabled := []validator.String{stringvalidator.OneOf("enabled", "disabled")}
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "A resource for creating and managing appliances for Edge Native cluster provisioning.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"uid": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "The unique identifier (UID) for the appliance. Note: This field is required and must be unique across all appliances in the tenant.",
			},
			"arch_type": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString("amd64"),
				Validators:    []validator.String{stringvalidator.OneOf("amd64", "arm64")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "Architecture type of the machine pool. Allowed values are `amd64` and `arm64`. Default is `amd64`.",
			},
			"tags": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "A set of key-value pairs that can be used to organize and categorize the appliance.",
			},
			"pairing_key": schema.StringAttribute{
				Optional:           true,
				DeprecationMessage: "This field is deprecated in Palette and will be removed in a future release. Do not set it.",
				Description:        "The pairing key used for appliance pairing. Palette no longer uses this field and plans to remove it in Palette 4.11.a.",
			},
			"remote_shell": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("disabled"),
				Validators:  enabledDisabled,
				Description: "Activate remote shell access to troubleshoot edge hosts by initiating an SSH connection from Palette using the configured credentials. See https://docs.spectrocloud.com/clusters/edge/cluster-management/remote-shell/.",
			},
			"temporary_shell_credentials": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("disabled"),
				Validators:  enabledDisabled,
				Description: "Enable the creation of a temporary user on the edge host with sudo privileges for SSH access from Palette. These credentials will be embedded in the SSH connection string for auto login, and the temporary user is deleted upon deactivation.",
			},
			"wait": schema.BoolAttribute{
				Optional:      true,
				PlanModifiers: []planmodifier.Bool{replaceWhenWaitChanges{}},
				Description:   "If set to `true`, the resource creation will wait for the appliance provisioning process to complete before returning. Defaults to `false`.",
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *applianceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// ModifyPlan ports the CustomizeDiff of the SDK v2 resource.
func (r *applianceResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var plan applianceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.RemoteShell.IsUnknown() || plan.TemporaryShellCredentials.IsUnknown() {
		return
	}
	if plan.TemporaryShellCredentials.ValueString() == "enabled" && plan.RemoteShell.ValueString() == "disabled" {
		resp.Diagnostics.AddError("temporary_shell_credentials can only be set to 'enabled' when remote_shell is also enabled", "")
	}
}

var applianceCreatePendingStates = []string{"unpaired_", "ready_"}

func (r *applianceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan applianceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	timeout, diags := plan.Timeouts.Create(ctx, applianceCreateTimeout)
	resp.Diagnostics.Append(diags...)

	c := r.client("")
	tags, d := applianceTags(ctx, plan.Tags)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	uid, err := c.CreateAppliance(toApplianceEntity(plan, tags))
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)

	// The appliance exists from here on. When a later step fails the resource is saved, so that
	// Terraform marks it tainted, as SDK v2 did.
	save := func() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
	if plan.Wait.ValueBool() {
		stateConf := &retry.StateChangeConf{
			Pending:    applianceCreatePendingStates,
			Target:     []string{"ready_healthy"},
			Refresh:    applianceStateRefreshFunc(c, uid),
			Timeout:    timeout - 1*time.Minute,
			MinTimeout: 10 * time.Second,
			Delay:      resolveWaitDelay(30 * time.Second),
		}
		if _, err := stateConf.WaitForStateContext(ctx); err != nil {
			addAPIError(&resp.Diagnostics, err)
			save()
			return
		}
	}

	// A new appliance always gets its tunnel configuration; the tags only when there are some.
	if len(tags) > 0 {
		if err := c.UpdateApplianceMeta(uid, toApplianceMeta(uid, tags)); err != nil {
			addAPIError(&resp.Diagnostics, err)
			save()
			return
		}
	}
	if err := c.UpdateEdgeHostTunnelConfig(uid, plan.RemoteShell.ValueString(), plan.TemporaryShellCredentials.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
		save()
		return
	}
	save()
}

func applianceStateRefreshFunc(c *client.V1Client, id string) retry.StateRefreshFunc {
	return func() (interface{}, string, error) {
		appliance, err := c.GetAppliance(id)
		if err != nil {
			return nil, "", err
		} else if appliance == nil {
			return nil, "Deleted", nil
		}
		status, health := "", ""
		if appliance.Status != nil {
			status = appliance.Status.State
			if appliance.Status.Health != nil {
				health = appliance.Status.Health.State
			}
		}
		state := status + "_" + health
		log.Printf("Appliance state (%s): %s", id, state)

		return appliance, state, nil
	}
}

func (r *applianceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state applianceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	applianceID := state.ID.ValueString()
	if uid := state.UID.ValueString(); uid != "" {
		applianceID = uid
	}
	if applianceID == "" {
		return
	}

	appliance, err := r.client("").GetAppliance(applianceID)
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	if appliance == nil || appliance.Metadata == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	state.ID = types.StringValue(appliance.Metadata.UID)
	state.UID = types.StringValue(appliance.Metadata.UID)
	tags, d := flattenApplianceTags(ctx, state.Tags, appliance.Metadata.Labels)
	resp.Diagnostics.Append(d...)
	state.Tags = tags
	remoteShell, temporaryShellCredentials := flattenApplianceTunnelConfig(appliance.Spec)
	state.RemoteShell = types.StringValue(remoteShell)
	state.TemporaryShellCredentials = types.StringValue(temporaryShellCredentials)
	state.ArchType = types.StringValue(flattenApplianceArchType(appliance))
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// flattenApplianceTags returns the tags to keep in state: null when Palette reports none,
// unless the configuration set an empty map.
func flattenApplianceTags(ctx context.Context, prior types.Map, labels map[string]string) (types.Map, diag.Diagnostics) {
	tags := flattenTagsMap(labels)
	if len(tags) == 0 {
		if !prior.IsNull() && !prior.IsUnknown() && len(prior.Elements()) == 0 {
			return prior, nil
		}
		return types.MapNull(types.StringType), nil
	}
	return stringMapValue(ctx, tags)
}

func flattenApplianceArchType(appliance *models.V1EdgeHostDevice) string {
	if appliance != nil && appliance.Spec != nil && appliance.Spec.Device != nil &&
		appliance.Spec.Device.ArchType != nil && *appliance.Spec.Device.ArchType != "" {
		return *appliance.Spec.Device.ArchType
	}
	return "amd64"
}

func flattenApplianceTunnelConfig(spec *models.V1EdgeHostDeviceSpec) (remoteShell, temporaryShellCredentials string) {
	remoteShell = models.V1SpectroTunnelConfigRemoteSSHDisabled
	temporaryShellCredentials = models.V1SpectroTunnelConfigRemoteSSHTempUserDisabled
	if spec == nil || spec.TunnelConfig == nil {
		return remoteShell, temporaryShellCredentials
	}
	if spec.TunnelConfig.RemoteSSH != nil && *spec.TunnelConfig.RemoteSSH != "" {
		remoteShell = *spec.TunnelConfig.RemoteSSH
	}
	if spec.TunnelConfig.RemoteSSHTempUser != nil && *spec.TunnelConfig.RemoteSSHTempUser != "" {
		temporaryShellCredentials = *spec.TunnelConfig.RemoteSSHTempUser
	}
	return remoteShell, temporaryShellCredentials
}

func (r *applianceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state applianceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, applianceUpdateTimeout)
	resp.Diagnostics.Append(diags...)

	c := r.client("")
	uid := state.ID.ValueString()
	planTags, d := applianceTags(ctx, plan.Tags)
	resp.Diagnostics.Append(d...)
	stateTags, d := applianceTags(ctx, state.Tags)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	// A failed update returns without saving, so Terraform keeps the prior state.
	if !equalStringMaps(planTags, stateTags) {
		if err := c.UpdateApplianceMeta(uid, toApplianceMeta(uid, planTags)); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
	}
	if plan.RemoteShell.ValueString() != state.RemoteShell.ValueString() ||
		plan.TemporaryShellCredentials.ValueString() != state.TemporaryShellCredentials.ValueString() {
		if err := c.UpdateEdgeHostTunnelConfig(uid, plan.RemoteShell.ValueString(), plan.TemporaryShellCredentials.ValueString()); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *applianceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state applianceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, applianceDeleteTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.client("").DeleteAppliance(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState accepts an appliance UID or name.
func (r *applianceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client("")

	idOrName := req.ID
	if idOrName == "" {
		resp.Diagnostics.AddError("appliance import ID or name is required", "")
		return
	}
	appliance, err := c.GetAppliance(idOrName)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve appliance: %s", err), "")
		return
	}
	if appliance == nil {
		// Not found by UID, so try the name.
		appliance, err = c.GetApplianceByName(idOrName, nil, "", "", "")
		if err != nil {
			resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve appliance by name '%s': %s", idOrName, err), "")
			return
		}
		if appliance == nil || appliance.Metadata == nil {
			resp.Diagnostics.AddError(fmt.Sprintf("appliance with id or name '%s' not found", idOrName), "")
			return
		}
	}

	// Terraform reads the appliance after this, to fill in the rest of the state.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), appliance.Metadata.UID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("uid"), appliance.Metadata.UID)...)
}

// applianceTags converts the tags attribute to the labels of the API: an empty value
// becomes the placeholder tag value Palette uses.
func applianceTags(ctx context.Context, tags types.Map) (map[string]string, diag.Diagnostics) {
	out := map[string]string{}
	if tags.IsNull() || tags.IsUnknown() {
		return out, nil
	}
	var configured map[string]string
	diags := tags.ElementsAs(ctx, &configured, false)
	for k, v := range configured {
		if v != "" && v != "spectro__tag" {
			out[k] = v
		} else {
			out[k] = "spectro__tag"
		}
	}
	return out, diags
}

func equalStringMaps(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

func toApplianceEntity(plan applianceModel, tags map[string]string) *models.V1EdgeHostDeviceEntity {
	id := plan.UID.ValueString()
	arch := models.V1ArchType("amd64")
	if v := plan.ArchType.ValueString(); v != "" {
		arch = models.V1ArchType(v)
	}
	return &models.V1EdgeHostDeviceEntity{
		Metadata: &models.V1ObjectTagsEntity{
			UID:    id,
			Name:   id,
			Labels: tags,
		},
		Spec: &models.V1EdgeHostDeviceSpecEntity{
			HostPairingKey: strfmt.Password(plan.PairingKey.ValueString()),
			ArchType:       &arch,
		},
	}
}

func toApplianceMeta(uid string, tags map[string]string) *models.V1EdgeHostDeviceMetaUpdateEntity {
	if len(tags) == 0 {
		return &models.V1EdgeHostDeviceMetaUpdateEntity{}
	}
	return &models.V1EdgeHostDeviceMetaUpdateEntity{
		Metadata: &models.V1ObjectTagsEntity{
			Labels: tags,
			Name:   uid,
			UID:    uid,
		},
	}
}

// replaceWhenWaitChanges replaces the appliance when `wait` changes, like ForceNew in SDK v2. An
// unset `wait` and `false` are the same: SDK v2 stored false for an imported appliance, and
// that must not replace it.
type replaceWhenWaitChanges struct{}

func (replaceWhenWaitChanges) Description(context.Context) string {
	return "Requires replacement when the value changes. An unset value is the same as false."
}

func (m replaceWhenWaitChanges) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (replaceWhenWaitChanges) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() || req.PlanValue.IsUnknown() {
		return // create or destroy
	}
	if req.PlanValue.ValueBool() != req.StateValue.ValueBool() {
		resp.RequiresReplace = true
	}
}
