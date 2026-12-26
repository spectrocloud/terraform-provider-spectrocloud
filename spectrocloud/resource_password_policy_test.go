package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newPasswordPolicyHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewPasswordPolicyResource(), meta)
}

// passwordPolicyConfig mirrors the policy served by tests/mockApiServer/routes/mockPasswordPolicy.go,
// so a Create → Read round trip has no drift.
func passwordPolicyConfig() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"password_regex":         strVal(""),
		"password_expiry_days":   intVal(90),
		"first_reminder_days":    intVal(10),
		"min_password_length":    intVal(8),
		"min_uppercase_letters":  intVal(1),
		"min_digits":             intVal(1),
		"min_lowercase_letters":  intVal(1),
		"min_special_characters": intVal(1),
	}
}

func passwordPolicyState(h *resourceHarness, id string) tftypes.Value {
	attrs := passwordPolicyConfig()
	attrs["id"] = strVal(id)
	return h.value(attrs)
}

func TestPasswordPolicySchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewPasswordPolicyResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_password_policy", meta.TypeName)

	h := newPasswordPolicyHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
	for _, name := range []string{"password_regex", "password_expiry_days", "first_reminder_days"} {
		a := h.schema.Schema.Attributes[name]
		assert.True(t, a.IsOptional() && a.IsComputed(), name)
	}
	for _, name := range []string{"min_password_length", "min_uppercase_letters", "min_digits", "min_lowercase_letters", "min_special_characters"} {
		a := h.schema.Schema.Attributes[name]
		assert.True(t, a.IsOptional() && !a.IsComputed(), name)
	}
}

func TestToPasswordPolicy(t *testing.T) {
	t.Run("password regex defined", func(t *testing.T) {
		got := toPasswordPolicy(passwordPolicyModel{
			PasswordRegex:      types.StringValue("^(?=.*[A-Z])(?=.*[a-z])(?=.*\\d).+$"),
			PasswordExpiryDays: types.Int64Value(90),
			FirstReminderDays:  types.Int64Value(10),
		})
		assert.Equal(t, &models.V1TenantPasswordPolicyEntity{
			IsRegex:              true,
			Regex:                "^(?=.*[A-Z])(?=.*[a-z])(?=.*\\d).+$",
			ExpiryDurationInDays: 90,
			FirstReminderInDays:  10,
		}, got)
	})

	t.Run("no regex, full policy specified", func(t *testing.T) {
		got := toPasswordPolicy(passwordPolicyModel{
			PasswordRegex:        types.StringValue(""),
			PasswordExpiryDays:   types.Int64Value(90),
			FirstReminderDays:    types.Int64Value(10),
			MinPasswordLength:    types.Int64Value(12),
			MinUppercaseLetters:  types.Int64Value(2),
			MinDigits:            types.Int64Value(3),
			MinLowercaseLetters:  types.Int64Value(4),
			MinSpecialCharacters: types.Int64Value(1),
		})
		assert.Equal(t, &models.V1TenantPasswordPolicyEntity{
			ExpiryDurationInDays:      90,
			FirstReminderInDays:       10,
			MinLength:                 12,
			MinNumOfBlockLetters:      2,
			MinNumOfDigits:            3,
			MinNumOfSmallLetters:      4,
			MinNumOfSpecialCharacters: 1,
		}, got)
	})

	t.Run("unset minimums are sent as 0", func(t *testing.T) {
		got := toPasswordPolicy(passwordPolicyModel{
			PasswordRegex:      types.StringValue(""),
			PasswordExpiryDays: types.Int64Value(90),
			FirstReminderDays:  types.Int64Value(10),
		})
		assert.Equal(t, int64(0), got.MinLength)
		assert.Equal(t, int64(0), got.MinNumOfDigits)
	})
}

func TestToPasswordPolicyDefault(t *testing.T) {
	assert.Equal(t, &models.V1TenantPasswordPolicyEntity{
		ExpiryDurationInDays:      999,
		FirstReminderInDays:       5,
		IsRegex:                   false,
		MinLength:                 6,
		MinNumOfBlockLetters:      1,
		MinNumOfDigits:            1,
		MinNumOfSmallLetters:      1,
		MinNumOfSpecialCharacters: 1,
		Regex:                     "",
	}, toPasswordPolicyDefault())
}

func TestFlattenPasswordPolicy(t *testing.T) {
	t.Run("minimums", func(t *testing.T) {
		var m passwordPolicyModel
		flattenPasswordPolicy(&m, &models.V1TenantPasswordPolicyEntity{
			ExpiryDurationInDays:      90,
			FirstReminderInDays:       10,
			MinLength:                 12,
			MinNumOfBlockLetters:      2,
			MinNumOfDigits:            3,
			MinNumOfSmallLetters:      4,
			MinNumOfSpecialCharacters: 1,
		}, explicitEmpty{})
		assert.Equal(t, "", m.PasswordRegex.ValueString())
		assert.False(t, m.PasswordRegex.IsNull(), "an unset regex is the empty default")
		assert.Equal(t, int64(90), m.PasswordExpiryDays.ValueInt64())
		assert.Equal(t, int64(10), m.FirstReminderDays.ValueInt64())
		assert.Equal(t, int64(12), m.MinPasswordLength.ValueInt64())
		assert.Equal(t, int64(2), m.MinUppercaseLetters.ValueInt64())
		assert.Equal(t, int64(3), m.MinDigits.ValueInt64())
		assert.Equal(t, int64(4), m.MinLowercaseLetters.ValueInt64())
		assert.Equal(t, int64(1), m.MinSpecialCharacters.ValueInt64())
	})

	t.Run("a minimum of 0 stays null unless configured as 0", func(t *testing.T) {
		policy := &models.V1TenantPasswordPolicyEntity{ExpiryDurationInDays: 90, FirstReminderInDays: 10, MinLength: 8}

		// State written by SDK v2 held 0 for the minimums that were not set.
		m := passwordPolicyModel{MinDigits: types.Int64Value(0)}
		flattenPasswordPolicy(&m, policy, explicitEmpty{})
		assert.True(t, m.MinDigits.IsNull())
		assert.True(t, m.MinUppercaseLetters.IsNull())
		assert.Equal(t, int64(8), m.MinPasswordLength.ValueInt64())

		m = passwordPolicyModel{MinDigits: types.Int64Value(0)}
		flattenPasswordPolicy(&m, policy, explicitEmpty{"min_digits": true})
		assert.Equal(t, types.Int64Value(0), m.MinDigits)
	})

	// The regex branch must leave the individual minimums alone: a silent write would cause drift.
	t.Run("regex leaves the minimums untouched", func(t *testing.T) {
		m := passwordPolicyModel{MinPasswordLength: types.Int64Value(42)}
		flattenPasswordPolicy(&m, &models.V1TenantPasswordPolicyEntity{
			Regex:                "^whatever$",
			ExpiryDurationInDays: 30,
			FirstReminderInDays:  3,
		}, explicitEmpty{})
		assert.Equal(t, "^whatever$", m.PasswordRegex.ValueString())
		assert.Equal(t, int64(42), m.MinPasswordLength.ValueInt64())
		assert.Equal(t, int64(30), m.PasswordExpiryDays.ValueInt64())
		assert.Equal(t, int64(3), m.FirstReminderDays.ValueInt64())
	})
}

func TestPasswordPolicyCreate(t *testing.T) {
	h := newPasswordPolicyHarness(t, unitTestMockAPIClient)
	resp := h.create(passwordPolicyConfig())
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, passwordPolicyID, attrString(t, resp.State, "id"))
	assert.Equal(t, int64(8), attrInt(t, resp.State, "min_password_length"))
}

func TestPasswordPolicyRead(t *testing.T) {
	h := newPasswordPolicyHarness(t, unitTestMockAPIClient)

	t.Run("refreshes the values", func(t *testing.T) {
		state := passwordPolicyConfig()
		state["id"] = strVal(passwordPolicyID)
		state["password_expiry_days"] = intVal(1)
		resp := h.read(h.value(state))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, int64(90), attrInt(t, resp.State, "password_expiry_days"))
		assert.Equal(t, int64(10), attrInt(t, resp.State, "first_reminder_days"))
		assert.Equal(t, int64(8), attrInt(t, resp.State, "min_password_length"))
	})

	// A different ID means the state belongs to another provider (cross-plane singleton).
	t.Run("non-canonical ID removes the resource", func(t *testing.T) {
		resp := h.read(passwordPolicyState(h, "some-random-id"))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
}

func TestPasswordPolicyUpdate(t *testing.T) {
	h := newPasswordPolicyHarness(t, unitTestMockAPIClient)
	cfg := passwordPolicyConfig()
	cfg["password_expiry_days"] = intVal(30)
	resp := h.update(cfg, passwordPolicyState(h, passwordPolicyID))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, passwordPolicyID, attrString(t, resp.State, "id"))
	assert.Equal(t, int64(30), attrInt(t, resp.State, "password_expiry_days"))
}

func TestPasswordPolicyDelete(t *testing.T) {
	h := newPasswordPolicyHarness(t, unitTestMockAPIClient)
	requireNoResourceDiags(t, h.delete(passwordPolicyState(h, passwordPolicyID)).Diagnostics)
}

// Read's negative path is not tested: palette-sdk-go GetPasswordPolicy dereferences resp.Payload
// before checking err, so a failing read would panic in the SDK, not the provider.
func TestPasswordPolicyErrors(t *testing.T) {
	h := newPasswordPolicyHarness(t, unitTestMockAPINegativeClient)

	t.Run("Create", func(t *testing.T) {
		resp := h.create(passwordPolicyConfig())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Invalid password policy")
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("Update keeps the prior state", func(t *testing.T) {
		prior := passwordPolicyState(h, passwordPolicyID)
		resp := h.update(passwordPolicyConfig(), prior)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Invalid password policy")
		assert.True(t, resp.State.Raw.Equal(prior))
	})

	t.Run("Delete", func(t *testing.T) {
		resp := h.delete(passwordPolicyState(h, passwordPolicyID))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Invalid password policy")
	})
}

// modifyPasswordPolicyPlan runs the plan validation, which replaces the SDK v2 CustomizeDiff, on a plan with the
// defaults applied.
func modifyPasswordPolicyPlan(t *testing.T, plan map[string]tftypes.Value) *resource.ModifyPlanResponse {
	t.Helper()
	h := newPasswordPolicyHarness(t, nil)
	raw := h.value(plan)
	req := resource.ModifyPlanRequest{Plan: tfsdk.Plan{Raw: raw, Schema: h.schema.Schema}}
	resp := &resource.ModifyPlanResponse{Plan: req.Plan}
	NewPasswordPolicyResource().(resource.ResourceWithModifyPlan).ModifyPlan(context.Background(), req, resp)
	return resp
}

// TestPasswordPolicyModifyPlan pins each branch of the validation: the "regex + individual
// minimums" conflict, the "regex requires expiry" and "regex requires reminder" checks, and the
// passthrough (no regex → no error).
func TestPasswordPolicyModifyPlan(t *testing.T) {
	regexPlan := func(extra map[string]tftypes.Value) map[string]tftypes.Value {
		plan := map[string]tftypes.Value{
			"password_regex":       strVal("^[a-z]+$"),
			"password_expiry_days": intVal(999),
			"first_reminder_days":  intVal(5),
		}
		for k, v := range extra {
			plan[k] = v
		}
		return plan
	}

	t.Run("regex conflicts with a minimum", func(t *testing.T) {
		for _, name := range []string{"min_password_length", "min_uppercase_letters", "min_digits", "min_lowercase_letters", "min_special_characters"} {
			resp := modifyPasswordPolicyPlan(t, regexPlan(map[string]tftypes.Value{name: intVal(8)}))
			require.True(t, resp.Diagnostics.HasError(), name)
			assert.Equal(t, "password_regex cannot be used together with "+name+
				". Use either password_regex for custom patterns or the individual minimum requirements",
				resp.Diagnostics[0].Summary())
		}
	})

	t.Run("regex with a minimum of 0 is fine", func(t *testing.T) {
		resp := modifyPasswordPolicyPlan(t, regexPlan(map[string]tftypes.Value{"min_digits": intVal(0)}))
		assert.False(t, resp.Diagnostics.HasError())
	})

	t.Run("regex requires password_expiry_days", func(t *testing.T) {
		resp := modifyPasswordPolicyPlan(t, regexPlan(map[string]tftypes.Value{"password_expiry_days": intVal(0)}))
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "password_expiry_days is required when using password_regex", resp.Diagnostics[0].Summary())
	})

	t.Run("regex requires first_reminder_days", func(t *testing.T) {
		resp := modifyPasswordPolicyPlan(t, regexPlan(map[string]tftypes.Value{"first_reminder_days": intVal(0)}))
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "first_reminder_days is required when using password_regex", resp.Diagnostics[0].Summary())
	})

	t.Run("regex alone is valid", func(t *testing.T) {
		assert.False(t, modifyPasswordPolicyPlan(t, regexPlan(nil)).Diagnostics.HasError())
	})

	t.Run("no regex allows minimums", func(t *testing.T) {
		resp := modifyPasswordPolicyPlan(t, map[string]tftypes.Value{
			"password_regex":      strVal(""),
			"min_password_length": intVal(8),
		})
		assert.False(t, resp.Diagnostics.HasError())
	})

	t.Run("unknown values are not validated", func(t *testing.T) {
		unknown := tftypes.NewValue(tftypes.Number, tftypes.UnknownValue)
		resp := modifyPasswordPolicyPlan(t, regexPlan(map[string]tftypes.Value{"min_digits": unknown, "first_reminder_days": unknown}))
		assert.False(t, resp.Diagnostics.HasError())
	})

	t.Run("destroy is not validated", func(t *testing.T) {
		h := newPasswordPolicyHarness(t, nil)
		req := resource.ModifyPlanRequest{Plan: tfsdk.Plan{Raw: tftypes.NewValue(h.objType, nil), Schema: h.schema.Schema}}
		resp := &resource.ModifyPlanResponse{Plan: req.Plan}
		NewPasswordPolicyResource().(resource.ResourceWithModifyPlan).ModifyPlan(context.Background(), req, resp)
		assert.False(t, resp.Diagnostics.HasError())
	})
}

// TestResourcePasswordPolicyImport covers the happy path (matching tenant UID resolves) and the
// mismatch guard (tenant UID differs → error).
func TestPasswordPolicyImport(t *testing.T) {
	h := newPasswordPolicyHarness(t, unitTestMockAPIClient)

	t.Run("uid matches tenant", func(t *testing.T) {
		resp := h.importState("test-tenant-uid") // matches getMockUserInfoPayload().tenantUid
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, passwordPolicyID, attrString(t, resp.State, "id"), "import should set the canonical singleton ID")
	})

	t.Run("uid mismatch errors", func(t *testing.T) {
		resp := h.importState("some-other-tenant-uid")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "does not match")
	})
}
