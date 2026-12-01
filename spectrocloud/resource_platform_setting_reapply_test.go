package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/spectrocloud/terraform-provider-spectrocloud/tests/mockApiServer/routes"
)

// PLT-2543: pause_agent_upgrades_reapply_trigger re-sends "lock" for the tenant, so the tenant pause
// overrides cluster and project opt-outs, without an "unlock" step.

const (
	reapplyT1 = "2026-12-01T10:00:00Z"
	reapplyT2 = "2026-12-01T11:00:00Z"
)

func platformSettingRaw(context, pause, trigger string) map[string]interface{} {
	raw := map[string]interface{}{"context": context, "pause_agent_upgrades": pause}
	if trigger != "" {
		raw["pause_agent_upgrades_reapply_trigger"] = trigger
	}
	return raw
}

// planPlatformSetting plans newRaw against an existing resource built from oldRaw, running CustomizeDiff,
// and returns the ResourceData Update would receive.
func planPlatformSetting(t *testing.T, oldRaw, newRaw map[string]interface{}) (*schema.ResourceData, error) {
	t.Helper()
	res := resourcePlatformSetting()
	oldRD := schema.TestResourceDataRaw(t, res.Schema, oldRaw)
	oldRD.SetId("platformsetting-test-tenant-uid")
	oldState := oldRD.State()

	diff, err := res.Diff(context.Background(), oldState, terraform.NewResourceConfigRaw(newRaw), nil)
	if err != nil {
		return nil, err
	}
	d, err := schema.InternalMap(res.Schema).Data(oldState, diff)
	require.NoError(t, err)
	d.SetId("platformsetting-test-tenant-uid")
	return d, nil
}

// applyPlatformSettingUpdate plans and runs Update, returning the pause values sent to Palette.
func applyPlatformSettingUpdate(t *testing.T, oldRaw, newRaw map[string]interface{}) []string {
	t.Helper()
	d, err := planPlatformSetting(t, oldRaw, newRaw)
	require.NoError(t, err)
	routes.ResetUpgradeSettingsCalls()
	diags := resourcePlatformSettingUpdate(context.Background(), d, unitTestMockAPIClient)
	require.False(t, diags.HasError(), "diags: %+v", diags)
	return routes.UpgradeSettingsCalls()
}

func TestPlatformSettingReapplyTrigger_Update(t *testing.T) {
	t.Run("only the trigger changes: one lock, no unlock", func(t *testing.T) {
		calls := applyPlatformSettingUpdate(t, platformSettingRaw("tenant", "lock", ""), platformSettingRaw("tenant", "lock", reapplyT1))
		assert.Equal(t, []string{"lock"}, calls)
	})

	t.Run("trigger changes again: one lock", func(t *testing.T) {
		calls := applyPlatformSettingUpdate(t, platformSettingRaw("tenant", "lock", reapplyT1), platformSettingRaw("tenant", "lock", reapplyT2))
		assert.Equal(t, []string{"lock"}, calls)
	})

	t.Run("trigger and unlock to lock together: a single lock", func(t *testing.T) {
		calls := applyPlatformSettingUpdate(t, platformSettingRaw("tenant", "unlock", ""), platformSettingRaw("tenant", "lock", reapplyT1))
		assert.Equal(t, []string{"lock"}, calls)
	})

	t.Run("other fields change: pause is not re-applied", func(t *testing.T) {
		oldRaw := platformSettingRaw("tenant", "lock", reapplyT1)
		newRaw := platformSettingRaw("tenant", "lock", reapplyT1)
		newRaw["session_timeout"] = 120
		calls := applyPlatformSettingUpdate(t, oldRaw, newRaw)
		assert.Empty(t, calls)
	})

	t.Run("same trigger value: no request", func(t *testing.T) {
		calls := applyPlatformSettingUpdate(t, platformSettingRaw("tenant", "lock", reapplyT1), platformSettingRaw("tenant", "lock", reapplyT1))
		assert.Empty(t, calls)
	})

	t.Run("trigger removed: no request", func(t *testing.T) {
		calls := applyPlatformSettingUpdate(t, platformSettingRaw("tenant", "lock", reapplyT1), platformSettingRaw("tenant", "lock", ""))
		assert.Empty(t, calls)
	})

	t.Run("unlock with an unchanged leftover trigger: only the unlock is sent", func(t *testing.T) {
		calls := applyPlatformSettingUpdate(t, platformSettingRaw("tenant", "lock", reapplyT1), platformSettingRaw("tenant", "unlock", reapplyT1))
		assert.Equal(t, []string{"unlock"}, calls)
	})
}

func TestPlatformSettingReapplyTrigger_PlanValidation(t *testing.T) {
	t.Run("trigger changed while unlock fails the plan", func(t *testing.T) {
		_, err := planPlatformSetting(t, platformSettingRaw("tenant", "unlock", ""), platformSettingRaw("tenant", "unlock", reapplyT1))
		require.Error(t, err)
		assert.Contains(t, err.Error(), `can only be changed when pause_agent_upgrades is "lock"`)
	})

	t.Run("trigger changed together with lock to unlock fails the plan", func(t *testing.T) {
		_, err := planPlatformSetting(t, platformSettingRaw("tenant", "lock", reapplyT1), platformSettingRaw("tenant", "unlock", reapplyT2))
		require.Error(t, err)
	})

	t.Run("project context rejects the trigger", func(t *testing.T) {
		_, err := planPlatformSetting(t, platformSettingRaw("project", "lock", ""), platformSettingRaw("project", "lock", reapplyT1))
		require.Error(t, err)
		assert.Contains(t, err.Error(), `"pause_agent_upgrades_reapply_trigger" is not allowed when context is set to 'project'`)
	})

	t.Run("invalid timestamp is rejected", func(t *testing.T) {
		_, errs := resourcePlatformSetting().Schema["pause_agent_upgrades_reapply_trigger"].ValidateFunc("now", "pause_agent_upgrades_reapply_trigger")
		assert.NotEmpty(t, errs)
	})
}

func TestPlatformSettingReapplyTrigger_CreateSendsOneLock(t *testing.T) {
	d := schema.TestResourceDataRaw(t, resourcePlatformSetting().Schema, platformSettingRaw("tenant", "lock", reapplyT1))
	routes.ResetUpgradeSettingsCalls()
	diags := resourcePlatformSettingCreate(context.Background(), d, unitTestMockAPIClient)
	require.False(t, diags.HasError(), "diags: %+v", diags)
	assert.Equal(t, []string{"lock"}, routes.UpgradeSettingsCalls())
}

func TestPlatformSettingReapplyTrigger_ReadKeepsTrigger(t *testing.T) {
	// The trigger is not read back from Palette, so a refresh never changes it and never shows drift.
	d := schema.TestResourceDataRaw(t, resourcePlatformSetting().Schema, platformSettingRaw("tenant", "lock", reapplyT1))
	d.SetId("platformsetting-test-tenant-uid")
	diags := resourcePlatformSettingRead(context.Background(), d, unitTestMockAPIClient)
	require.False(t, diags.HasError(), "diags: %+v", diags)
	assert.Equal(t, reapplyT1, d.Get("pause_agent_upgrades_reapply_trigger"))
}

func TestPlatformSettingReapplyTrigger_FailedRequestKeepsPriorState(t *testing.T) {
	d, err := planPlatformSetting(t, platformSettingRaw("tenant", "lock", reapplyT1), platformSettingRaw("tenant", "lock", reapplyT2))
	require.NoError(t, err)

	diags := resourcePlatformSettingUpdate(context.Background(), d, unitTestMockAPINegativeClient)
	require.True(t, diags.HasError(), "the negative server rejects the request")

	// What Terraform saves after the failed apply: the old trigger, so the next plan retries.
	assert.Equal(t, reapplyT1, d.State().Attributes["pause_agent_upgrades_reapply_trigger"])
}
