package spectrocloud

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/go-openapi/strfmt"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &registrationTokenResource{}
	_ resource.ResourceWithConfigure   = &registrationTokenResource{}
	_ resource.ResourceWithImportState = &registrationTokenResource{}
)

const (
	registrationTokenOperationTimeout = 10 * time.Minute
	registrationTokenDateLayout       = "2006-01-02"
)

// NewRegistrationTokenResource returns the spectrocloud_registration_token resource.
func NewRegistrationTokenResource() resource.Resource {
	return &registrationTokenResource{}
}

type registrationTokenResource struct {
	frameworkResource
}

type registrationTokenModel struct {
	ID          types.String   `tfsdk:"id"`
	Name        types.String   `tfsdk:"name"`
	Description types.String   `tfsdk:"description"`
	ProjectUID  types.String   `tfsdk:"project_uid"`
	ExpiryDate  types.String   `tfsdk:"expiry_date"`
	Status      types.String   `tfsdk:"status"`
	Token       types.String   `tfsdk:"token"`
	Timeouts    timeouts.Value `tfsdk:"timeouts"`
}

func (r *registrationTokenResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_registration_token"
}

func (r *registrationTokenResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "Resource for managing registration tokens in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the registration token.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "A brief description of the registration token.",
			},
			"project_uid": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The unique identifier of the project associated with the registration token.",
			},
			"expiry_date": schema.StringAttribute{
				Required: true,
				Validators: []validator.String{stringvalidator.RegexMatches(
					regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`),
					"expiry_date must be in YYYY-MM-DD format",
				)},
				Description: "The expiration date of the registration token in `YYYY-MM-DD` format.",
			},
			"status": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("active"),
				Validators:  []validator.String{stringvalidator.OneOf("active", "inactive")},
				Description: "The status of the registration token. Allowed values are `active` or `inactive`. Default is `active`.",
			},
			"token": schema.StringAttribute{
				Computed:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Description:   "Generated registration token (credential). Anyone with this value can enroll hosts against the token scope; treat as a secret.",
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *registrationTokenResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// StateConvertBool converts the active flag of Palette to the `status` value.
func StateConvertBool(isActive bool) string {
	if isActive {
		return "active"
	}
	return "inactive"
}

func stateConvertString(state string) bool {
	return state == "active"
}

func parseRegistrationTokenExpiry(date string) (models.V1Time, error) {
	parsedTime, err := time.Parse(registrationTokenDateLayout, date)
	if err != nil {
		return models.V1Time{}, err
	}
	return models.V1Time(strfmt.DateTime(parsedTime)), nil
}

func toRegistrationTokenCreate(m registrationTokenModel) (*models.V1EdgeTokenEntity, error) {
	expiry, err := parseRegistrationTokenExpiry(m.ExpiryDate.ValueString())
	if err != nil {
		return nil, err
	}
	return &models.V1EdgeTokenEntity{
		Metadata: &models.V1ObjectMeta{
			Name: m.Name.ValueString(),
			Annotations: map[string]string{
				"description": m.Description.ValueString(),
			},
		},
		Spec: &models.V1EdgeTokenSpecEntity{
			DefaultProjectUID: m.ProjectUID.ValueString(),
			Expiry:            expiry,
		},
	}, nil
}

func toRegistrationTokenUpdate(m registrationTokenModel, uid string) (*models.V1EdgeTokenUpdate, error) {
	expiry, err := parseRegistrationTokenExpiry(m.ExpiryDate.ValueString())
	if err != nil {
		return nil, err
	}
	return &models.V1EdgeTokenUpdate{
		Metadata: &models.V1ObjectMeta{
			Name: m.Name.ValueString(),
			Annotations: map[string]string{
				"description": m.Description.ValueString(),
			},
			UID: uid,
		},
		Spec: &models.V1EdgeTokenSpecUpdate{
			DefaultProjectUID: m.ProjectUID.ValueString(),
			Expiry:            expiry,
		},
	}, nil
}

// flattenRegistrationToken sets the attributes Palette reports. The description and project are
// only reported when they are set; otherwise the value in state stays, and is "" after an import.
func flattenRegistrationToken(m *registrationTokenModel, tokenEntity *models.V1EdgeToken) {
	if tokenEntity.Metadata != nil {
		m.Name = types.StringValue(tokenEntity.Metadata.Name)
		if desc, exists := tokenEntity.Metadata.Annotations["description"]; exists {
			m.Description = types.StringValue(desc)
		}
	}
	if m.Description.IsNull() || m.Description.IsUnknown() {
		m.Description = types.StringValue("")
	}
	if tokenEntity.Spec != nil {
		if tokenEntity.Spec.DefaultProject != nil {
			m.ProjectUID = types.StringValue(tokenEntity.Spec.DefaultProject.UID)
		}
		m.ExpiryDate = types.StringValue(time.Time(strfmt.DateTime(tokenEntity.Spec.Expiry)).Format(registrationTokenDateLayout))
		m.Token = types.StringValue(tokenEntity.Spec.Token)
	}
	if m.ProjectUID.IsNull() || m.ProjectUID.IsUnknown() {
		m.ProjectUID = types.StringValue("")
	}
	isActive := false
	if tokenEntity.Status != nil {
		isActive = tokenEntity.Status.IsActive
	}
	m.Status = types.StringValue(StateConvertBool(isActive))
}

func (r *registrationTokenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan registrationTokenModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, registrationTokenOperationTimeout)
	resp.Diagnostics.Append(diags...)

	tokenEntity, err := toRegistrationTokenCreate(plan)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	c := r.client(tenantString)
	uid, token, err := c.CreateRegistrationToken(tokenEntity.Metadata.Name, tokenEntity)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	plan.Token = types.StringValue(token)
	// The token exists now: save it before the status update, so a failure leaves it tainted
	// and it is replaced on the next apply.
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	active := stateConvertString(plan.Status.ValueString())
	if err := c.UpdateRegistrationTokenState(uid, &models.V1EdgeTokenActiveState{IsActive: active}); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

func (r *registrationTokenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state registrationTokenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	regToken, err := r.client(tenantString).GetRegistrationTokenByUID(state.ID.ValueString())
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	flattenRegistrationToken(&state, regToken)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *registrationTokenResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state registrationTokenModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, registrationTokenOperationTimeout)
	resp.Diagnostics.Append(diags...)

	// A failed update returns without saving, so Terraform keeps the prior state.
	c := r.client(tenantString)
	uid := state.ID.ValueString()
	if !plan.Status.Equal(state.Status) {
		active := stateConvertString(plan.Status.ValueString())
		if err := c.UpdateRegistrationTokenState(uid, &models.V1EdgeTokenActiveState{IsActive: active}); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
	}
	if !plan.Name.Equal(state.Name) || !plan.Description.Equal(state.Description) ||
		!plan.ExpiryDate.Equal(state.ExpiryDate) || !plan.ProjectUID.Equal(state.ProjectUID) {
		update, err := toRegistrationTokenUpdate(plan, uid)
		if err != nil {
			resp.Diagnostics.AddError(err.Error(), "")
			return
		}
		if err := c.UpdateRegistrationTokenByUID(uid, update); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
	}
	plan.ID = state.ID
	plan.Token = state.Token
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *registrationTokenResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state registrationTokenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, registrationTokenOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.client(tenantString).DeleteRegistrationToken(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState imports a registration token by UID or by name.
func (r *registrationTokenResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	idOrName := req.ID
	if idOrName == "" {
		resp.Diagnostics.AddError("registration token import ID or name is required", "")
		return
	}
	c := r.client(tenantString)

	// Try lookup by UID first
	tokenEntity, err := c.GetRegistrationTokenByUID(idOrName)
	if err != nil && !herr.IsNotFound(err) {
		resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve registration token '%s': %v", idOrName, err), "")
		return
	}

	// Fall back to lookup by name
	if err != nil || tokenEntity == nil {
		tokenEntity, err = c.GetRegistrationTokenByName(idOrName)
		if err != nil {
			resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve registration token by name '%s': %v", idOrName, err), "")
			return
		}
		if tokenEntity == nil {
			resp.Diagnostics.AddError(fmt.Sprintf("registration token with id or name '%s' not found", idOrName), "")
			return
		}
	}

	// Always set the ID to the resolved UID for stable resource identity
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), tokenEntity.Metadata.UID)...)
}
