package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

func boolVal(b bool) tftypes.Value { return tftypes.NewValue(tftypes.Bool, b) }

func mapOfStringsVal(m map[string]string) tftypes.Value {
	values := map[string]tftypes.Value{}
	for k, v := range m {
		values[k] = strVal(v)
	}
	return tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, values)
}

// attrBool returns a bool attribute of a state; false when null.
func attrBool(t *testing.T, state tfsdk.State, name string) bool {
	t.Helper()
	var v *bool
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &v).HasError())
	return v != nil && *v
}
