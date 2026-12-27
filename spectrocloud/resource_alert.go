package spectrocloud

import (
	"context"
	"fmt"
	"log"
	"net/mail"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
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
)

var (
	_ resource.Resource                = &alertResource{}
	_ resource.ResourceWithConfigure   = &alertResource{}
	_ resource.ResourceWithImportState = &alertResource{}
)

const (
	alertOperationTimeout   = 10 * time.Minute
	alertClusterHealth      = "ClusterHealth"
	alertChannelEmailType   = "email"
	alertChannelHTTPType    = "http"
	alertNotFoundFirstSetup = "Project 'ClusterHealth' alerts are not found"
)

// NewAlertResource returns the spectrocloud_alert resource.
func NewAlertResource() resource.Resource {
	return &alertResource{}
}

type alertResource struct {
	frameworkResource
}

type alertModel struct {
	ID            types.String   `tfsdk:"id"`
	Project       types.String   `tfsdk:"project"`
	IsActive      types.Bool     `tfsdk:"is_active"`
	Component     types.String   `tfsdk:"component"`
	Type          types.String   `tfsdk:"type"`
	AlertAllUsers types.Bool     `tfsdk:"alert_all_users"`
	CreatedBy     types.String   `tfsdk:"created_by"`
	Status        types.List     `tfsdk:"status"`
	Identifiers   types.Set      `tfsdk:"identifiers"`
	HTTP          types.List     `tfsdk:"http"`
	Timeouts      timeouts.Value `tfsdk:"timeouts"`
}

type alertHTTPModel struct {
	Method  types.String `tfsdk:"method"`
	URL     types.String `tfsdk:"url"`
	Body    types.String `tfsdk:"body"`
	Headers types.Map    `tfsdk:"headers"`
}

var (
	alertStatusAttrTypes = map[string]attr.Type{
		"is_succeeded": types.BoolType,
		"message":      types.StringType,
		"time":         types.StringType,
	}
	alertHTTPAttrTypes = map[string]attr.Type{
		"method":  types.StringType,
		"url":     types.StringType,
		"body":    types.StringType,
		"headers": types.MapType{ElemType: types.StringType},
	}
)

// emailAddressValidator validates that a string is an email address, using net/mail.
type emailAddressValidator struct{}

func (emailAddressValidator) Description(context.Context) string {
	return "value must be a valid email address"
}
func (v emailAddressValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (emailAddressValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := mail.ParseAddress(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid email address",
			fmt.Sprintf("%q is not a valid email address: %v", req.ConfigValue.ValueString(), err))
	}
}

func (r *alertResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_alert"
}

func (r *alertResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "Resource for managing project-level alert channels in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"project": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "The project to which the alert belongs to.",
			},
			"is_active": schema.BoolAttribute{
				Required:    true,
				Description: "Indicates whether the alert is active. Set to `true` to activate the alert, or `false` to deactivate it.",
			},
			"component": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{stringvalidator.OneOf(alertClusterHealth)},
				Description: "The component of the system that the alert is associated with. Currently, `ClusterHealth` is the only supported value.",
			},
			"type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Validators:  []validator.String{stringvalidator.OneOf("", alertChannelEmailType, alertChannelHTTPType)},
				Description: "The type of alert mechanism to use. Can be `email` for email alerts, `http` for HTTP webhooks, or empty string to auto-detect based on provided configuration.",
			},
			"alert_all_users": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "If set to `true`, the alert will be sent to all users. If `false`, it will target specific users or identifiers.",
			},
			"created_by": schema.StringAttribute{
				Optional:    true,
				Description: "The user who created the alert.",
			},
			"identifiers": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Validators:  []validator.Set{setvalidator.ValueStringsAre(emailAddressValidator{})},
				Description: "A set of unique identifiers to which the alert will be sent. This is used to target specific users or groups.",
			},
		},
		Blocks: map[string]schema.Block{
			// Status is defined here just for schema, we are not using this status. it implemented for internal logic
			"status": schema.ListNestedBlock{
				Description: "A status block representing the internal status of the alert. This is primarily for internal use and not utilized directly.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"is_succeeded": schema.BoolAttribute{
							Optional:    true,
							Description: "Whether the latest alert delivery operation succeeded.",
						},
						"message": schema.StringAttribute{
							Optional:    true,
							Description: "Status message from the latest alert delivery operation.",
						},
						"time": schema.StringAttribute{
							Optional:    true,
							Description: "Timestamp of the latest alert delivery status update.",
						},
					},
				},
			},
			"http": schema.ListNestedBlock{
				Description: "The configuration block for HTTP-based alerts. This is used when the `type` is set to `http`.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"method": schema.StringAttribute{
							Required:    true,
							Validators:  []validator.String{stringvalidator.OneOf("POST", "GET", "PUT")},
							Description: "The HTTP method to use for the alert. Supported values are `POST`, `GET`, and `PUT`.",
						},
						"url": schema.StringAttribute{
							Required:    true,
							Description: "The target URL to send the HTTP request to when the alert is triggered.",
						},
						"body": schema.StringAttribute{
							Required:    true,
							Description: "The payload to include in the HTTP request body when the alert is triggered.",
						},
						"headers": schema.MapAttribute{
							ElementType: types.StringType,
							Optional:    true,
							Description: "Optional HTTP headers to include in the request. Each header should be specified as a key-value pair.",
						},
					},
				},
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *alertResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// projectUID resolves the project name of the resource.
func (r *alertResource) projectUID(name string) (string, error) {
	if name == "" {
		return "", nil
	}
	return r.client("").GetProjectUID(name)
}

// toAlertChannels converts the model to the channels of the API. Both an email and an http
// channel are returned when both are configured.
func toAlertChannels(ctx context.Context, m alertModel) ([]*models.V1Channel, diag.Diagnostics) {
	var channels []*models.V1Channel
	identifiers, diags := stringsFromSet(ctx, m.Identifiers)
	var httpConfigs []alertHTTPModel
	if !m.HTTP.IsNull() && !m.HTTP.IsUnknown() {
		diags.Append(m.HTTP.ElementsAs(ctx, &httpConfigs, false)...)
	}
	if diags.HasError() {
		return nil, diags
	}
	alertAllUsers := m.AlertAllUsers.ValueBool()
	hasIdentifiers := len(identifiers) > 0
	hasHTTP := len(httpConfigs) > 0

	createEmail, createHTTP := false, false
	switch m.Type.ValueString() {
	case alertChannelEmailType:
		createEmail = true
	case alertChannelHTTPType:
		createHTTP = true
	case "":
		// Auto-detect based on what's configured
		createEmail = hasIdentifiers || alertAllUsers
		createHTTP = hasHTTP
	}

	if createEmail {
		emailChannel := &models.V1Channel{
			IsActive:      m.IsActive.ValueBool(),
			Type:          alertChannelEmailType,
			CreatedBy:     m.CreatedBy.ValueString(),
			AlertAllUsers: alertAllUsers,
		}
		if hasIdentifiers {
			emailChannel.Identifiers = identifiers
		}
		channels = append(channels, emailChannel)
	}
	if createHTTP {
		for _, httpConfig := range httpConfigs {
			headers := make(map[string]string)
			if !httpConfig.Headers.IsNull() && !httpConfig.Headers.IsUnknown() {
				diags.Append(httpConfig.Headers.ElementsAs(ctx, &headers, false)...)
			}
			channels = append(channels, &models.V1Channel{
				IsActive:  m.IsActive.ValueBool(),
				Type:      alertChannelHTTPType,
				CreatedBy: m.CreatedBy.ValueString(),
				HTTP: &models.V1ChannelHTTP{
					Body:    httpConfig.Body.ValueString(),
					Method:  httpConfig.Method.ValueString(),
					URL:     httpConfig.URL.ValueString(),
					Headers: headers,
				},
			})
		}
	}
	return channels, diags
}

// refreshedOptionals lists the optional attributes Read refreshes from Palette.
func (m alertModel) refreshedOptionals() map[string]attr.Value {
	return map[string]attr.Value{"identifiers": m.Identifiers}
}

func (r *alertResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan alertModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, alertOperationTimeout)
	resp.Diagnostics.Append(diags...)

	projectUID, err := r.projectUID(plan.Project.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if plan.Project.ValueString() == "" {
		resp.Diagnostics.AddError("project name is required", "")
		return
	}
	channels, diags := toAlertChannels(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if len(channels) == 0 {
		resp.Diagnostics.AddError("at least one of 'identifiers', 'alert_all_users', or 'http' block must be specified", "")
		return
	}

	component := plan.Component.ValueString()
	entity := &models.V1AlertEntity{Channels: channels}
	c := r.client("")
	if err := c.UpdateProjectAlerts(entity, projectUID, component); err != nil {
		// Handle first-time setup for ClusterHealth
		if !strings.Contains(err.Error(), alertNotFoundFirstSetup) {
			addAPIError(&resp.Diagnostics, err)
			return
		}
		if err := c.UpdateProjectAlerts(entity, projectUID, component); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
	}

	// Generate unique ID based on project and component (singleton resource)
	plan.ID = types.StringValue(fmt.Sprintf("%s:%s", projectUID, component))
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *alertResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state alertModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, alertOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if plan.Project.ValueString() == "" {
		resp.Diagnostics.AddError("project name is required", "")
		return
	}
	projectUID, err := r.projectUID(plan.Project.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	channels, diags := toAlertChannels(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if len(channels) == 0 {
		resp.Diagnostics.AddError("at least one of 'identifiers', 'alert_all_users', or 'http' block must be specified", "")
		return
	}
	// A failed update returns without saving, so Terraform keeps the prior state.
	if err := r.client("").UpdateProjectAlerts(&models.V1AlertEntity{Channels: channels}, projectUID, plan.Component.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *alertResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state alertModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, alertOperationTimeout)
	resp.Diagnostics.Append(diags...)

	projectUID, err := r.projectUID(state.Project.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	// Delete all channels by setting empty channels (singleton resource)
	empty := &models.V1AlertEntity{Channels: []*models.V1Channel{}}
	if err := r.client("").UpdateProjectAlerts(empty, projectUID, state.Component.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

func (r *alertResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state alertModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	// Like SDK v2, a refresh that cannot reach the project keeps the state.
	projectName := state.Project.ValueString()
	if projectName == "" {
		log.Printf("[WARN] Project name is empty during refresh. State preserved.")
		return
	}
	projectUID, err := r.projectUID(projectName)
	if err != nil {
		log.Printf("[WARN] Error getting project ID during refresh: %v. State preserved.", err)
		return
	}
	if projectUID == "" {
		log.Printf("[WARN] Project UID is empty during refresh. State preserved.")
		return
	}
	component := state.Component.ValueString()
	projectSpec, err := r.client("").GetProject(projectUID)
	if err != nil {
		log.Printf("[WARN] Error getting project during refresh: %v. State preserved.", err)
		return
	}

	// Find the alert entity for this component
	var channels []*models.V1Channel
	if projectSpec != nil && projectSpec.Spec != nil {
		for _, alert := range projectSpec.Spec.Alerts {
			if alert != nil && alert.Component == component && len(alert.Channels) > 0 {
				channels = alert.Channels
				break
			}
		}
	}
	if len(channels) == 0 {
		log.Printf("[DEBUG] No alerts found for component %s, clearing from state", component)
		resp.State.RemoveResource(ctx)
		return
	}

	var emailChannel, httpChannel *models.V1Channel
	for _, channel := range channels {
		switch channel.Type {
		case alertChannelEmailType:
			emailChannel = channel
		case alertChannelHTTPType:
			httpChannel = channel
		}
	}

	// Determine the effective type based on what's configured
	switch {
	case emailChannel != nil && httpChannel != nil:
		state.Type = types.StringValue("")
		state.IsActive = types.BoolValue(emailChannel.IsActive || httpChannel.IsActive)
	case emailChannel != nil:
		state.Type = types.StringValue(alertChannelEmailType)
		state.IsActive = types.BoolValue(emailChannel.IsActive)
	case httpChannel != nil:
		state.Type = types.StringValue(alertChannelHTTPType)
		state.IsActive = types.BoolValue(httpChannel.IsActive)
	default:
		log.Printf("[DEBUG] No valid channels found, clearing from state")
		resp.State.RemoveResource(ctx)
		return
	}

	explicit := loadExplicitEmpty(ctx, req.Private)
	var identifiers []string
	if emailChannel != nil {
		state.AlertAllUsers = types.BoolValue(emailChannel.AlertAllUsers)
		identifiers = emailChannel.Identifiers
	} else {
		state.AlertAllUsers = types.BoolValue(false)
	}
	var d diag.Diagnostics
	state.Identifiers, d = explicit.refreshStringSet(ctx, "identifiers", state.Identifiers, identifiers)
	resp.Diagnostics.Append(d...)

	var httpElems []alertHTTPModel
	if httpChannel != nil && httpChannel.HTTP != nil {
		headers := types.MapNull(types.StringType)
		if len(httpChannel.HTTP.Headers) > 0 {
			headers, d = types.MapValueFrom(ctx, types.StringType, httpChannel.HTTP.Headers)
			resp.Diagnostics.Append(d...)
		}
		// Headers that are empty in Palette stay as they are in state (null, or empty when configured so).
		if len(httpChannel.HTTP.Headers) == 0 {
			if prior, ok, _ := firstElement[alertHTTPModel](ctx, state.HTTP); ok && !prior.Headers.IsNull() && len(prior.Headers.Elements()) == 0 {
				headers = prior.Headers
			}
		}
		httpElems = []alertHTTPModel{{
			Method:  types.StringValue(httpChannel.HTTP.Method),
			URL:     types.StringValue(httpChannel.HTTP.URL),
			Body:    types.StringValue(httpChannel.HTTP.Body),
			Headers: headers,
		}}
	}
	state.HTTP, d = listOf(ctx, alertHTTPAttrTypes, httpElems)
	resp.Diagnostics.Append(d...)
	if state.Status.IsNull() || state.Status.IsUnknown() {
		state.Status, d = listOf[struct{}](ctx, alertStatusAttrTypes, nil)
		resp.Diagnostics.Append(d...)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ImportState imports the alert with the ID "<project UID or name>:ClusterHealth".
func (r *alertResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	idParts := strings.Split(req.ID, ":")
	if len(idParts) != 2 {
		resp.Diagnostics.AddError(fmt.Sprintf("invalid import ID format. Expected: 'projectUID:component' or 'projectName:component', got: %s", req.ID), "")
		return
	}
	projectIdentifier, component := idParts[0], idParts[1]
	if component != alertClusterHealth {
		resp.Diagnostics.AddError(fmt.Sprintf("invalid component: %s. Only 'ClusterHealth' is supported", component), "")
		return
	}

	c := r.client("")
	// Try to get project by UID first, then by name
	pjt, err := c.GetProject(projectIdentifier)
	var projectName, projectUID string
	if err != nil {
		projectUID, err = c.GetProjectUID(projectIdentifier)
		if err != nil {
			resp.Diagnostics.AddError(fmt.Sprintf("could not find project with identifier '%s': %v", projectIdentifier, err), "")
			return
		}
		pjt, err = c.GetProject(projectUID)
		if err != nil {
			resp.Diagnostics.AddError(fmt.Sprintf("could not get project details for UID '%s': %v", projectUID, err), "")
			return
		}
		projectName = pjt.Metadata.Name
	} else {
		projectName = pjt.Metadata.Name
		projectUID = pjt.Metadata.UID
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project"), projectName)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("component"), component)...)
	// Set the canonical ID format
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), fmt.Sprintf("%s:%s", projectUID, component))...)
}
