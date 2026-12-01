package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

// readFrameworkDataSource runs a Framework data source's Read the way Terraform
// does: it applies the schema, configures the data source with meta (nil leaves
// it unconfigured) and reads with the given configuration. Attributes not in
// config are null.
func readFrameworkDataSource(t *testing.T, ds datasource.DataSource, meta any, config map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	if meta != nil {
		var cfgResp datasource.ConfigureResponse
		ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: meta}, &cfgResp)
		require.False(t, cfgResp.Diagnostics.HasError(), "%v", cfgResp.Diagnostics)
	}

	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range config {
		require.Contains(t, values, name, "unknown attribute %q in test config", name)
		values[name] = v
	}

	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, values)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

func strVal(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }

// stateString returns a string attribute of the data source's state; "" when null.
func stateString(t *testing.T, resp *datasource.ReadResponse, name string) string {
	t.Helper()
	var v *string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root(name), &v).HasError())
	if v == nil {
		return ""
	}
	return *v
}

func requireNoDiags(t *testing.T, resp *datasource.ReadResponse) {
	t.Helper()
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func requireErrorSummary(t *testing.T, resp *datasource.ReadResponse, summary string) {
	t.Helper()
	require.True(t, resp.Diagnostics.HasError(), "expected an error")
	require.Equal(t, summary, resp.Diagnostics.Errors()[0].Summary())
}

// stateStrings returns the elements of a set or list attribute in the state.
func stateStrings(t *testing.T, resp *datasource.ReadResponse, name string) []string {
	t.Helper()
	var v []string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root(name), &v).HasError())
	return v
}

// requireNoResult asserts the data source returned an empty result: no error and
// an object whose attributes are all null, which is what the SDK v2 data sources
// returned when they found nothing or looked nothing up.
func requireNoResult(t *testing.T, resp *datasource.ReadResponse) {
	t.Helper()
	requireNoDiags(t, resp)
	require.False(t, resp.State.Raw.IsNull(), "an empty result must be an object of nulls, not a null object")
	var attrs map[string]tftypes.Value
	require.NoError(t, resp.State.Raw.As(&attrs))
	for name, v := range attrs {
		require.True(t, v.IsNull(), "attribute %q should be null", name)
	}
}

// requireErrorContains asserts the first error's summary contains text. API errors
// carry the raw response, so some messages are only matched by a fragment.
func requireErrorContains(t *testing.T, resp *datasource.ReadResponse, text string) {
	t.Helper()
	require.True(t, resp.Diagnostics.HasError(), "expected an error")
	require.Contains(t, resp.Diagnostics.Errors()[0].Summary(), text)
}

// stateList returns the elements of a list attribute in the state.
func stateList(t *testing.T, resp *datasource.ReadResponse, name string) []attr.Value {
	t.Helper()
	var l types.List
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root(name), &l).HasError())
	require.False(t, l.IsNull(), "list %q is null", name)
	return l.Elements()
}

// objectAttrs returns the attributes of an object value.
func objectAttrs(t *testing.T, v attr.Value) map[string]attr.Value {
	t.Helper()
	obj, ok := v.(types.Object)
	require.True(t, ok, "expected an object, got %T", v)
	return obj.Attributes()
}
