package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMacrosDataSourceRead(t *testing.T) {
	for _, macroContext := range []string{"", "tenant", "project"} {
		t.Run("context "+macroContext, func(t *testing.T) {
			config := map[string]tftypes.Value{}
			want := macroContext
			if macroContext == "" {
				want = "tenant"
			} else {
				config["context"] = strVal(macroContext)
			}
			resp := readFrameworkDataSource(t, NewMacrosDataSource(), unitTestMockAPIClient, config)

			requireNoDiags(t, resp)
			assert.NotEmpty(t, stateString(t, resp, "id"))
			assert.Equal(t, want, stateString(t, resp, "context"))

			var macros map[string]string
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("macros_map"), &macros).HasError())
			assert.NotEmpty(t, macros)
		})
	}
}

func TestMacrosDataSourceReadByName(t *testing.T) {
	all := readFrameworkDataSource(t, NewMacrosDataSource(), unitTestMockAPIClient, nil)
	var macros map[string]string
	require.False(t, all.State.GetAttribute(context.Background(), path.Root("macros_map"), &macros).HasError())
	require.NotEmpty(t, macros)

	for name, value := range macros {
		resp := readFrameworkDataSource(t, NewMacrosDataSource(), unitTestMockAPIClient,
			map[string]tftypes.Value{"macro_name": strVal(name)})
		requireNoDiags(t, resp)
		assert.Equal(t, value, stateString(t, resp, "macro_value"))
		assert.Equal(t, name, stateString(t, resp, "macro_name"))
		break
	}

	resp := readFrameworkDataSource(t, NewMacrosDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"macro_name": strVal("no-such-macro")})
	requireErrorSummary(t, resp, "macro with name 'no-such-macro' not found")
}
