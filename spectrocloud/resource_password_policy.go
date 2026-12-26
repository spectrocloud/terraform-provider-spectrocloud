package spectrocloud

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

var (
	_ resource.Resource                = &passwordPolicyResource{}
	_ resource.ResourceWithConfigure   = &passwordPolicyResource{}
	_ resource.ResourceWithImportState = &passwordPolicyResource{}
	_ resource.ResourceWithModifyPlan  = &passwordPolicyResource{}
)

const (
	passwordPolicyID               = "default-password-policy-id"
	passwordPolicyOperationTimeout = 10 * time.Minute

	defaultPasswordExpiryDays   = 999
	defaultPasswordReminderDays = 5
	defaultPasswordMinLength    = 6
)

// NewPasswordPolicyResource returns the spectrocloud_password_policy resource.
func NewPasswordPolicyResource() resource.Resource {
	return &passwordPolicyResource{}
}

type passwordPolicyResource struct {
	frameworkResource
}

type passwordPolicyModel struct {
	ID                   types.String   `tfsdk:"id"`
	PasswordRegex        types.String   `tfsdk:"password_regex"`
	PasswordExpiryDays   types.Int64    `tfsdk:"password_expiry_days"`
	FirstReminderDays    types.Int64    `tfsdk:"first_reminder_days"`
	MinPasswordLength    types.Int64    `tfsdk:"min_password_length"`
	MinUppercaseLetters  types.Int64    `tfsdk:"min_uppercase_letters"`
	MinDigits            types.Int64    `tfsdk:"min_digits"`
	MinLowercaseLetters  types.Int64    `tfsdk:"min_lowercase_letters"`
	MinSpecialCharacters types.Int64    `tfsdk:"min_special_characters"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

func (r *passwordPolicyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_password_policy"
}

func (r *passwordPolicyResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "Resource for managing tenant password policy settings in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"password_regex": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "A regular expression (regex) to define custom password patterns, such as enforcing specific characters or sequences in the password.",
			},
			"password_expiry_days": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(defaultPasswordExpiryDays),
				Validators:  []validator.Int64{int64validator.Between(1, 1000)},
				Description: "The number of days before the password expires. Must be between 1 and 1000 days. Defines how often passwords must be changed.  Default is `999` days for expiry. Conflicts with `min_password_length`, `min_uppercase_letters`, `min_digits`, `min_lowercase_letters`, `min_special_characters`",
			},
			"first_reminder_days": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(defaultPasswordReminderDays),
				Description: "The number of days before the password expiry to send the first reminder to the user. Default is `5` days before expiry.",
			},
			"min_password_length": schema.Int64Attribute{
				Optional:    true,
				Description: "The minimum length required for the password. Enforces a stronger password policy by ensuring a minimum number of characters.  Default minimum length is `6`.",
			},
			"min_uppercase_letters": schema.Int64Attribute{
				Optional:    true,
				Description: "The minimum number of uppercase letters (A-Z) required in the password. Helps ensure password complexity with a mix of case-sensitive characters. Minimum length of upper case should be `1`.",
			},
			"min_digits": schema.Int64Attribute{
				Optional:    true,
				Description: "The minimum number of numeric digits (0-9) required in the password. Ensures that passwords contain numerical characters. Minimum length of digit should be `1`.",
			},
			"min_lowercase_letters": schema.Int64Attribute{
				Optional:    true,
				Description: "The minimum number of lowercase letters (a-z) required in the password. Ensures that lowercase characters are included for password complexity. Minimum length of lower case should be `1`.",
			},
			"min_special_characters": schema.Int64Attribute{
				Optional:    true,
				Description: "The minimum number of special characters (e.g., !, @, #, $, %) required in the password. This increases the password's security level by including symbols. Minimum special characters should be `1`.",
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *passwordPolicyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// minimums are the individual requirements, which conflict with a password_regex.
func (m passwordPolicyModel) minimums() []struct {
	name  string
	value types.Int64
} {
	return []struct {
		name  string
		value types.Int64
	}{
		{"min_password_length", m.MinPasswordLength},
		{"min_uppercase_letters", m.MinUppercaseLetters},
		{"min_digits", m.MinDigits},
		{"min_lowercase_letters", m.MinLowercaseLetters},
		{"min_special_characters", m.MinSpecialCharacters},
	}
}

// refreshedOptionals are the optional attributes Read refreshes from Palette.
func (m passwordPolicyModel) refreshedOptionals() map[string]attr.Value {
	out := map[string]attr.Value{}
	for _, field := range m.minimums() {
		out[field.name] = field.value
	}
	return out
}

// validatePasswordPolicy ports the SDK v2 CustomizeDiff: a password_regex cannot be combined with
// the individual minimums, and needs an expiry and a reminder.
func validatePasswordPolicy(m passwordPolicyModel) error {
	if m.PasswordRegex.IsUnknown() || m.PasswordRegex.ValueString() == "" {
		return nil
	}
	for _, field := range m.minimums() {
		if field.value.IsUnknown() {
			continue
		}
		if field.value.ValueInt64() != 0 {
			return fmt.Errorf("password_regex cannot be used together with %s. Use either password_regex for custom patterns or the individual minimum requirements", field.name)
		}
	}
	// When using password_regex, password_expiry_days and first_reminder_days are required
	if !m.PasswordExpiryDays.IsUnknown() && m.PasswordExpiryDays.ValueInt64() == 0 {
		return fmt.Errorf("password_expiry_days is required when using password_regex")
	}
	if !m.FirstReminderDays.IsUnknown() && m.FirstReminderDays.ValueInt64() == 0 {
		return fmt.Errorf("first_reminder_days is required when using password_regex")
	}
	return nil
}

func (r *passwordPolicyResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var plan passwordPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := validatePasswordPolicy(plan); err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
	}
}

func toPasswordPolicy(m passwordPolicyModel) *models.V1TenantPasswordPolicyEntity {
	if m.PasswordRegex.ValueString() != "" {
		return &models.V1TenantPasswordPolicyEntity{
			IsRegex:              true,
			Regex:                m.PasswordRegex.ValueString(),
			ExpiryDurationInDays: m.PasswordExpiryDays.ValueInt64(),
			FirstReminderInDays:  m.FirstReminderDays.ValueInt64(),
		}
	}
	return &models.V1TenantPasswordPolicyEntity{
		ExpiryDurationInDays:      m.PasswordExpiryDays.ValueInt64(),
		FirstReminderInDays:       m.FirstReminderDays.ValueInt64(),
		IsRegex:                   false,
		MinLength:                 m.MinPasswordLength.ValueInt64(),
		MinNumOfBlockLetters:      m.MinUppercaseLetters.ValueInt64(),
		MinNumOfDigits:            m.MinDigits.ValueInt64(),
		MinNumOfSmallLetters:      m.MinLowercaseLetters.ValueInt64(),
		MinNumOfSpecialCharacters: m.MinSpecialCharacters.ValueInt64(),
		Regex:                     "",
	}
}

func toPasswordPolicyDefault() *models.V1TenantPasswordPolicyEntity {
	return &models.V1TenantPasswordPolicyEntity{
		ExpiryDurationInDays:      defaultPasswordExpiryDays,
		FirstReminderInDays:       defaultPasswordReminderDays,
		IsRegex:                   false,
		MinLength:                 defaultPasswordMinLength,
		MinNumOfBlockLetters:      1,
		MinNumOfDigits:            1,
		MinNumOfSmallLetters:      1,
		MinNumOfSpecialCharacters: 1,
		Regex:                     "",
	}
}

// flattenPasswordPolicy sets the attributes Palette reports. A policy based on a regex reports no
// individual minimums, and one based on minimums no regex: those attributes keep their value in
// state. A minimum of 0 means it is not required, and stays null unless configured as 0.
func flattenPasswordPolicy(m *passwordPolicyModel, policy *models.V1TenantPasswordPolicyEntity, explicit explicitEmpty) {
	if policy.Regex != "" {
		m.PasswordRegex = types.StringValue(policy.Regex)
	} else {
		m.MinPasswordLength = explicit.refreshInt64("min_password_length", m.MinPasswordLength, policy.MinLength)
		m.MinUppercaseLetters = explicit.refreshInt64("min_uppercase_letters", m.MinUppercaseLetters, policy.MinNumOfBlockLetters)
		m.MinDigits = explicit.refreshInt64("min_digits", m.MinDigits, policy.MinNumOfDigits)
		m.MinLowercaseLetters = explicit.refreshInt64("min_lowercase_letters", m.MinLowercaseLetters, policy.MinNumOfSmallLetters)
		m.MinSpecialCharacters = explicit.refreshInt64("min_special_characters", m.MinSpecialCharacters, policy.MinNumOfSpecialCharacters)
	}
	// After an import there is no regex in state, which matches the "" default.
	if m.PasswordRegex.IsNull() || m.PasswordRegex.IsUnknown() {
		m.PasswordRegex = types.StringValue("")
	}
	m.PasswordExpiryDays = types.Int64Value(policy.ExpiryDurationInDays)
	m.FirstReminderDays = types.Int64Value(policy.FirstReminderInDays)
}

// apply writes the policy to Palette. The password policy cannot be created: it is always an update.
func (r *passwordPolicyResource) apply(policy *models.V1TenantPasswordPolicyEntity) error {
	c := r.client(tenantString)
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		return err
	}
	return c.UpdatePasswordPolicy(tenantUID, policy)
}

func (r *passwordPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan passwordPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, passwordPolicyOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.apply(toPasswordPolicy(plan)); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(passwordPolicyID)
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *passwordPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state passwordPolicyModel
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
	policy, err := c.GetPasswordPolicy(tenantUID)
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	// handling case for cross-plane for singleton resource
	if state.ID.ValueString() != passwordPolicyID {
		resp.State.RemoveResource(ctx)
		return
	}
	flattenPasswordPolicy(&state, policy, loadExplicitEmpty(ctx, req.Private))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *passwordPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state passwordPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, passwordPolicyOperationTimeout)
	resp.Diagnostics.Append(diags...)

	// A failed update returns without saving, so Terraform keeps the prior state.
	if err := r.apply(toPasswordPolicy(plan)); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete resets the policy to the defaults, since the base password policy cannot be deleted.
func (r *passwordPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state passwordPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, passwordPolicyOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.apply(toPasswordPolicyDefault()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState imports the password policy of the tenant by tenant UID or organization name.
func (r *passwordPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	r.importTenantSingleton(ctx, req, resp, passwordPolicyID)
}
