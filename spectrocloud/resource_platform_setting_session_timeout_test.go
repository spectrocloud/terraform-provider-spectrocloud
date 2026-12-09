package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// PLT-2580: Read always stores Palette's session timeout, so omitting session_timeout
// must keep that value in state instead of planning it to null on every run.

func platformSettingSessionTimeoutDiff(t *testing.T, state map[string]interface{}, cfg map[string]interface{}) (*terraform.InstanceDiff, error) {
	r := resourcePlatformSetting()
	d := schema.TestResourceDataRaw(t, r.Schema, state)
	d.SetId("tenant-uid")
	prior := d.State()
	// Terraform passes the raw configuration with the prior state; the unit harness does not.
	prior.RawConfig = rawPlatformSettingConfig(t, r, cfg)
	return r.Diff(context.Background(), prior, terraform.NewResourceConfigRaw(cfg), nil)
}

func rawPlatformSettingConfig(t *testing.T, r *schema.Resource, cfg map[string]interface{}) cty.Value {
	ty := r.CoreConfigSchema().ImpliedType()
	attrs := make(map[string]cty.Value, len(ty.AttributeTypes()))
	for name, attrTy := range ty.AttributeTypes() {
		attrs[name] = cty.NullVal(attrTy)
	}
	for name, v := range cfg {
		switch val := v.(type) {
		case string:
			attrs[name] = cty.StringVal(val)
		case int:
			attrs[name] = cty.NumberIntVal(int64(val))
		default:
			t.Fatalf("unsupported raw config value for %s", name)
		}
	}
	return cty.ObjectVal(attrs)
}

func TestResourcePlatformSetting_SessionTimeoutOmittedPlansClean(t *testing.T) {
	diff, err := platformSettingSessionTimeoutDiff(t,
		map[string]interface{}{"context": "tenant", "pause_agent_upgrades": "lock", "session_timeout": 240},
		map[string]interface{}{"context": "tenant", "pause_agent_upgrades": "lock"},
	)
	require.NoError(t, err)
	if diff != nil {
		for k, a := range diff.Attributes {
			assert.Failf(t, "unexpected diff", "%s: %q -> %q", k, a.Old, a.New)
		}
	}
}

func TestResourcePlatformSetting_SessionTimeoutChangePlans(t *testing.T) {
	diff, err := platformSettingSessionTimeoutDiff(t,
		map[string]interface{}{"context": "tenant", "pause_agent_upgrades": "lock", "session_timeout": 240},
		map[string]interface{}{"context": "tenant", "pause_agent_upgrades": "lock", "session_timeout": 60},
	)
	require.NoError(t, err)
	require.NotNil(t, diff)
	attr, ok := diff.Attributes["session_timeout"]
	require.True(t, ok, "session_timeout change must be planned")
	assert.Equal(t, "240", attr.Old)
	assert.Equal(t, "60", attr.New)
}

func TestResourcePlatformSetting_SessionTimeoutStillRejectedInProjectContext(t *testing.T) {
	_, err := platformSettingSessionTimeoutDiff(t,
		map[string]interface{}{"context": "project", "pause_agent_upgrades": "lock"},
		map[string]interface{}{"context": "project", "pause_agent_upgrades": "lock", "session_timeout": 60},
	)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"session_timeout" is not allowed`)
}

// Switching from tenant to project replaces the resource; the session_timeout left in
// state by the tenant read must not trip the project-context check.
func TestResourcePlatformSetting_TenantToProjectWithStoredSessionTimeout(t *testing.T) {
	diff, err := platformSettingSessionTimeoutDiff(t,
		map[string]interface{}{"context": "tenant", "pause_agent_upgrades": "lock", "session_timeout": 240},
		map[string]interface{}{"context": "project", "pause_agent_upgrades": "lock"},
	)
	require.NoError(t, err)
	require.NotNil(t, diff)
	assert.True(t, diff.RequiresNew())
}
