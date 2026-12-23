package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type namedString string

func TestGoToAttrValue(t *testing.T) {
	obj := types.ObjectType{AttrTypes: map[string]attr.Type{
		"name": types.StringType, "count": types.Int64Type, "ratio": types.Float64Type,
		"on": types.BoolType, "tags": types.MapType{ElemType: types.StringType}, "items": types.ListType{ElemType: types.StringType},
	}}

	t.Run("primitives", func(t *testing.T) {
		v, d := goToAttrValue(types.StringType, namedString("x"), true)
		require.False(t, d.HasError())
		assert.Equal(t, types.StringValue("x"), v)

		v, _ = goToAttrValue(types.Int64Type, int32(7), true)
		assert.Equal(t, types.Int64Value(7), v)
		v, _ = goToAttrValue(types.Float64Type, float32(0.5), true)
		assert.Equal(t, types.Float64Value(0.5), v)
		v, _ = goToAttrValue(types.BoolType, true, true)
		assert.Equal(t, types.BoolValue(true), v)
	})

	t.Run("nil in a nested object is the zero value", func(t *testing.T) {
		var s *string
		v, d := goToAttrValue(types.ListType{ElemType: obj}, []interface{}{map[string]interface{}{"name": s, "tags": map[string]string(nil)}}, true)
		require.False(t, d.HasError())
		elem := v.(types.List).Elements()[0].(types.Object).Attributes()
		assert.Equal(t, types.StringValue(""), elem["name"])
		assert.False(t, elem["tags"].IsNull())
		assert.Empty(t, elem["items"].(types.List).Elements())
	})

	t.Run("nil is null", func(t *testing.T) {
		var s *string
		for _, in := range []interface{}{nil, s} {
			v, d := goToAttrValue(types.StringType, in, true)
			require.False(t, d.HasError())
			assert.True(t, v.IsNull())
		}
		v, _ := goToAttrValue(types.MapType{ElemType: types.StringType}, map[string]string(nil), true)
		assert.True(t, v.IsNull(), "a nil map is null at the top level")
		v, _ = goToAttrValue(types.ListType{ElemType: types.MapType{ElemType: types.StringType}}, []interface{}{map[string]string(nil)}, true)
		assert.False(t, v.(types.List).Elements()[0].IsNull(), "a nil map inside a list is empty")
	})

	t.Run("nil slice is empty", func(t *testing.T) {
		v, d := goToAttrValue(types.ListType{ElemType: types.StringType}, []string(nil), true)
		require.False(t, d.HasError())
		assert.False(t, v.IsNull())
		assert.Empty(t, v.(types.List).Elements())
	})

	t.Run("object with a missing attribute", func(t *testing.T) {
		v, d := goToAttrValue(types.ListType{ElemType: obj}, []interface{}{
			map[string]interface{}{"name": "a", "count": 2, "items": []string{"p", "q"}, "tags": map[string]string{"k": "v"}},
		}, true)
		require.False(t, d.HasError())
		elem := v.(types.List).Elements()[0].(types.Object).Attributes()
		assert.Equal(t, types.StringValue("a"), elem["name"])
		assert.Equal(t, types.Int64Value(2), elem["count"])
		assert.Equal(t, types.Float64Value(0), elem["ratio"], "an attribute missing from the map of a nested object is its zero value")
		assert.Equal(t, types.BoolValue(false), elem["on"])
		assert.Len(t, elem["items"].(types.List).Elements(), 2)
		assert.Len(t, elem["tags"].(types.Map).Elements(), 1)
	})

	t.Run("wrong type is an error", func(t *testing.T) {
		_, d := goToAttrValue(types.StringType, 3.5, true)
		assert.True(t, d.HasError())
		_, d = goToAttrValue(types.ListType{ElemType: types.StringType}, "not a list", true)
		assert.True(t, d.HasError())
	})
}
