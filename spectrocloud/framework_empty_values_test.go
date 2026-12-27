package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakePrivate struct{ data map[string][]byte }

func (f *fakePrivate) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return f.data[key], nil
}

func (f *fakePrivate) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	if f.data == nil {
		f.data = map[string][]byte{}
	}
	f.data[key] = value
	return nil
}

func TestExplicitEmptyRoundTrip(t *testing.T) {
	ctx := context.Background()
	p := &fakePrivate{}
	diags := saveExplicitEmpty(ctx, p, map[string]attr.Value{
		"empty_string": types.StringValue(""),
		"set_string":   types.StringValue("x"),
		"null_string":  types.StringNull(),
		"unknown":      types.StringUnknown(),
		"empty_set":    types.SetValueMust(types.StringType, nil),
		"full_set":     types.SetValueMust(types.StringType, []attr.Value{types.StringValue("a")}),
		"null_set":     types.SetNull(types.StringType),
		"empty_list":   types.ListValueMust(types.StringType, nil),
		"empty_map":    types.MapValueMust(types.StringType, nil),
		"false_bool":   types.BoolValue(false),
		"true_bool":    types.BoolValue(true),
		"zero":         types.Int64Value(0),
		"number":       types.Int64Value(3),
		"null_number":  types.Int64Null(),
	})
	require.False(t, diags.HasError())

	got := loadExplicitEmpty(ctx, p)
	assert.Equal(t, explicitEmpty{"empty_string": true, "empty_set": true, "empty_list": true, "empty_map": true, "zero": true, "false_bool": true}, got)
}

func TestExplicitEmptyWithoutPrivateState(t *testing.T) {
	ctx := context.Background()
	assert.Empty(t, loadExplicitEmpty(ctx, &fakePrivate{}), "state written by SDK v2 has no private state")
	assert.Empty(t, loadExplicitEmpty(ctx, &fakePrivate{data: map[string][]byte{explicitEmptyKey: []byte("not json")}}))

	var nilPrivate *fakePrivate
	assert.Empty(t, loadExplicitEmpty(ctx, nilPrivate), "a nil pointer is not used")
	assert.False(t, saveExplicitEmpty(ctx, nilPrivate, map[string]attr.Value{"a": types.StringValue("")}).HasError())
}

func TestRefreshExplicitEmptyString(t *testing.T) {
	none := explicitEmpty{}
	marked := explicitEmpty{"name": true}

	assert.Equal(t, "value", none.refreshString("name", types.StringNull(), "value").ValueString())
	assert.True(t, none.refreshString("name", types.StringNull(), "").IsNull(), "unset stays null")
	assert.True(t, none.refreshString("name", types.StringValue(""), "").IsNull(), `SDK v2 stored "" for an unset attribute`)
	assert.True(t, none.refreshString("name", types.StringUnknown(), "").IsNull())
	assert.Equal(t, types.StringValue(""), marked.refreshString("name", types.StringValue(""), ""), `an explicit "" stays`)
	assert.True(t, marked.refreshString("name", types.StringNull(), "").IsNull(), "the marker does not turn null into an empty string")
	assert.Equal(t, "drift", marked.refreshString("name", types.StringValue(""), "drift").ValueString())
}

func TestRefreshExplicitEmptySet(t *testing.T) {
	ctx := context.Background()
	empty := types.SetValueMust(types.StringType, nil)

	got, diags := explicitEmpty{}.refreshStringSet(ctx, "s", empty, nil)
	require.False(t, diags.HasError())
	assert.True(t, got.IsNull(), "SDK v2 stored an unset set as empty")

	got, _ = explicitEmpty{"s": true}.refreshStringSet(ctx, "s", empty, []string{})
	assert.False(t, got.IsNull())
	assert.Empty(t, got.Elements())

	got, _ = explicitEmpty{}.refreshStringSet(ctx, "s", types.SetNull(types.StringType), nil)
	assert.True(t, got.IsNull())

	got, _ = explicitEmpty{}.refreshStringSet(ctx, "s", types.SetNull(types.StringType), []string{"a", "b"})
	assert.Len(t, got.Elements(), 2)
}

func TestRefreshExplicitEmptyInt64(t *testing.T) {
	none := explicitEmpty{}
	marked := explicitEmpty{"n": true}

	assert.Equal(t, int64(6), none.refreshInt64("n", types.Int64Null(), 6).ValueInt64())
	assert.True(t, none.refreshInt64("n", types.Int64Null(), 0).IsNull(), "unset stays null")
	assert.True(t, none.refreshInt64("n", types.Int64Value(0), 0).IsNull(), "SDK v2 stored 0 for an unset attribute")
	assert.True(t, none.refreshInt64("n", types.Int64Unknown(), 0).IsNull())
	assert.Equal(t, types.Int64Value(0), marked.refreshInt64("n", types.Int64Value(0), 0), "an explicit 0 stays")
	assert.True(t, marked.refreshInt64("n", types.Int64Null(), 0).IsNull(), "the marker does not turn null into 0")
	assert.Equal(t, int64(4), marked.refreshInt64("n", types.Int64Value(0), 4).ValueInt64())
}

func TestRefreshExplicitEmptyBool(t *testing.T) {
	none := explicitEmpty{}
	marked := explicitEmpty{"b": true}

	assert.True(t, none.refreshBool("b", types.BoolNull(), true).ValueBool())
	assert.True(t, none.refreshBool("b", types.BoolNull(), false).IsNull(), "unset stays null")
	assert.True(t, none.refreshBool("b", types.BoolValue(false), false).IsNull(), "SDK v2 stored false for an unset attribute")
	assert.True(t, none.refreshBool("b", types.BoolUnknown(), false).IsNull())
	assert.Equal(t, types.BoolValue(false), marked.refreshBool("b", types.BoolValue(false), false), "an explicit false stays")
	assert.True(t, marked.refreshBool("b", types.BoolNull(), false).IsNull(), "the marker does not turn null into false")
	assert.True(t, marked.refreshBool("b", types.BoolValue(false), true).ValueBool())

	assert.True(t, isExplicitEmpty(types.BoolValue(false)))
	assert.False(t, isExplicitEmpty(types.BoolValue(true)))
}
