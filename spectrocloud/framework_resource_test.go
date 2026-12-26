package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

// resourceHarness runs a Framework resource's operations the way Terraform does:
// it applies the schema, configures the resource with meta and builds the config,
// plan and state values the operations receive.
type resourceHarness struct {
	t       *testing.T
	r       resource.Resource
	schema  resource.SchemaResponse
	objType tftypes.Object
}

func newResourceHarness(t *testing.T, r resource.Resource, meta any) *resourceHarness {
	t.Helper()
	ctx := context.Background()
	h := &resourceHarness{t: t, r: r}
	r.Schema(ctx, resource.SchemaRequest{}, &h.schema)
	require.False(t, h.schema.Diagnostics.HasError(), "%v", h.schema.Diagnostics)

	if meta != nil {
		var cfgResp resource.ConfigureResponse
		r.(resource.ResourceWithConfigure).Configure(ctx, resource.ConfigureRequest{ProviderData: meta}, &cfgResp)
		require.False(t, cfgResp.Diagnostics.HasError(), "%v", cfgResp.Diagnostics)
	}
	obj, ok := h.schema.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	h.objType = obj
	return h
}

// value builds an object value: attributes not in attrs are null.
func (h *resourceHarness) value(attrs map[string]tftypes.Value) tftypes.Value {
	h.t.Helper()
	values := map[string]tftypes.Value{}
	for name, typ := range h.objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range attrs {
		require.Contains(h.t, values, name, "unknown attribute %q in test value", name)
		values[name] = v
	}
	return tftypes.NewValue(h.objType, values)
}

// plan turns a configuration into the plan Terraform would send: every computed
// attribute that is not configured is unknown.
func (h *resourceHarness) plan(config map[string]tftypes.Value) tftypes.Value {
	h.t.Helper()
	attrs := map[string]tftypes.Value{}
	for name, v := range config {
		attrs[name] = v
	}
	for name, a := range h.schema.Schema.Attributes {
		if _, set := config[name]; !set && a.IsComputed() {
			attrs[name] = tftypes.NewValue(h.objType.AttributeTypes[name], tftypes.UnknownValue)
		}
	}
	return h.value(attrs)
}

func (h *resourceHarness) tfState(raw tftypes.Value) tfsdk.State {
	return tfsdk.State{Schema: h.schema.Schema, Raw: raw}
}

func (h *resourceHarness) create(config map[string]tftypes.Value) *resource.CreateResponse {
	h.t.Helper()
	plan := h.plan(config)
	req := resource.CreateRequest{
		Config: tfsdk.Config{Schema: h.schema.Schema, Raw: h.value(config)},
		Plan:   tfsdk.Plan{Schema: h.schema.Schema, Raw: plan},
	}
	resp := &resource.CreateResponse{State: h.tfState(tftypes.NewValue(h.objType, nil))}
	h.r.Create(context.Background(), req, resp)
	return resp
}

func (h *resourceHarness) read(state tftypes.Value) *resource.ReadResponse {
	h.t.Helper()
	resp := &resource.ReadResponse{State: h.tfState(state)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.tfState(state)}, resp)
	return resp
}

func (h *resourceHarness) update(config map[string]tftypes.Value, state tftypes.Value) *resource.UpdateResponse {
	h.t.Helper()
	req := resource.UpdateRequest{
		Config: tfsdk.Config{Schema: h.schema.Schema, Raw: h.value(config)},
		Plan:   tfsdk.Plan{Schema: h.schema.Schema, Raw: h.plan(config)},
		State:  h.tfState(state),
	}
	resp := &resource.UpdateResponse{State: h.tfState(state)}
	h.r.Update(context.Background(), req, resp)
	return resp
}

func (h *resourceHarness) delete(state tftypes.Value) *resource.DeleteResponse {
	h.t.Helper()
	resp := &resource.DeleteResponse{State: h.tfState(state)}
	h.r.Delete(context.Background(), resource.DeleteRequest{State: h.tfState(state)}, resp)
	return resp
}

func (h *resourceHarness) importState(id string) *resource.ImportStateResponse {
	h.t.Helper()
	resp := &resource.ImportStateResponse{State: h.tfState(tftypes.NewValue(h.objType, nil))}
	h.r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
	return resp
}

// attrString returns a string attribute of a state; "" when null.
func attrString(t *testing.T, state tfsdk.State, name string) string {
	t.Helper()
	var v *string
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &v).HasError())
	if v == nil {
		return ""
	}
	return *v
}

// attrStrings returns the elements of a set or list attribute of a state; nil when null.
func attrStrings(t *testing.T, state tfsdk.State, name string) []string {
	t.Helper()
	var v []string
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &v).HasError())
	return v
}

func stringsValue(elem tftypes.Type, setNotList bool, values ...string) tftypes.Value {
	elems := make([]tftypes.Value, len(values))
	for i, v := range values {
		elems[i] = tftypes.NewValue(elem, v)
	}
	if setNotList {
		return tftypes.NewValue(tftypes.Set{ElementType: elem}, elems)
	}
	return tftypes.NewValue(tftypes.List{ElementType: elem}, elems)
}

func setOfStrings(values ...string) tftypes.Value {
	return stringsValue(tftypes.String, true, values...)
}

func requireNoResourceDiags(t *testing.T, diags interface{ HasError() bool }) {
	t.Helper()
	require.False(t, diags.HasError(), "%v", diags)
}

func intVal(n int64) tftypes.Value { return tftypes.NewValue(tftypes.Number, n) }

// attrInt returns an integer attribute of a state; 0 when null.
func attrInt(t *testing.T, state tfsdk.State, name string) int64 {
	t.Helper()
	var v *int64
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &v).HasError())
	if v == nil {
		return 0
	}
	return *v
}

// attrIsNull reports whether an attribute of a state is null.
func attrIsNull(t *testing.T, state tfsdk.State, name string) bool {
	t.Helper()
	var v attr.Value
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &v).HasError())
	return v.IsNull()
}
