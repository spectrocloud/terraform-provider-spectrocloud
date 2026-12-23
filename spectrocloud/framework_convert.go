package spectrocloud

import (
	"context"
	"fmt"
	"reflect"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// The SDK v2 provider built nested state out of plain Go values (maps, slices,
// strings, numbers) with ResourceData.Set, and the flatten functions that do this
// are shared with resources. These helpers turn the same values into Framework
// values, so a data source can keep using those functions and returns exactly the
// state the SDK v2 provider returned.

// goToAttrValue converts a Go value, as accepted by ResourceData.Set, into a value
// of the given attribute type.
//
// Like ResourceData.Set: at the top level a nil interface or nil pointer is null and
// a nil map is null; inside a list, set or object the SDK stores the zero value for
// anything nil or missing, so an object attribute that is missing from its map, or
// nil, is "" (string), false, 0, or an empty list, set, map or object. A nil slice is
// an empty list or set. Named string, bool and number types are accepted. top is true
// for the value of a top-level attribute.
func goToAttrValue(t attr.Type, v interface{}, top bool) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	null := func() (attr.Value, diag.Diagnostics) {
		if top {
			return nullAttrValue(t), nil
		}
		return zeroAttrValue(t), nil
	}

	if v == nil {
		return null()
	}
	rv := reflect.ValueOf(v)
	// An SDK v2 *schema.Set is a set of values; use its list. It is matched by its
	// List method so this file does not depend on the SDK.
	if set, ok := v.(interface{ List() []interface{} }); ok {
		v = set.List()
		rv = reflect.ValueOf(v)
	}
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return null()
		}
		rv = rv.Elem()
	}

	switch typ := t.(type) {
	case basetypes.StringType:
		if rv.Kind() == reflect.String {
			return types.StringValue(rv.String()), nil
		}
	case basetypes.BoolType:
		if rv.Kind() == reflect.Bool {
			return types.BoolValue(rv.Bool()), nil
		}
	case basetypes.Int64Type:
		switch rv.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			return types.Int64Value(rv.Int()), nil
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			return types.Int64Value(int64(rv.Uint())), nil // #nosec G115 -- API counts are small
		}
	case basetypes.Float64Type:
		switch rv.Kind() {
		case reflect.Float32, reflect.Float64:
			return types.Float64Value(rv.Float()), nil
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			return types.Float64Value(float64(rv.Int())), nil
		}
	case basetypes.ListType:
		if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
			elems, d := goSliceToValues(typ.ElemType, rv)
			diags.Append(d...)
			if diags.HasError() {
				return null()
			}
			list, d := types.ListValue(typ.ElemType, elems)
			diags.Append(d...)
			return list, diags
		}
	case basetypes.SetType:
		if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
			elems, d := goSliceToValues(typ.ElemType, rv)
			diags.Append(d...)
			if diags.HasError() {
				return null()
			}
			set, d := types.SetValue(typ.ElemType, elems)
			diags.Append(d...)
			return set, diags
		}
	case basetypes.MapType:
		if rv.Kind() == reflect.Map && rv.Type().Key().Kind() == reflect.String {
			if rv.IsNil() && top {
				return null()
			}
			elems := make(map[string]attr.Value, rv.Len())
			for _, key := range rv.MapKeys() {
				elem, d := goToAttrValue(typ.ElemType, rv.MapIndex(key).Interface(), false)
				diags.Append(d...)
				elems[key.String()] = elem
			}
			if diags.HasError() {
				return null()
			}
			m, d := types.MapValue(typ.ElemType, elems)
			diags.Append(d...)
			return m, diags
		}
	case basetypes.ObjectType:
		if rv.Kind() == reflect.Map && rv.Type().Key().Kind() == reflect.String {
			attrs := make(map[string]attr.Value, len(typ.AttrTypes))
			for name, attrType := range typ.AttrTypes {
				if item := rv.MapIndex(reflect.ValueOf(name)); item.IsValid() {
					value, d := goToAttrValue(attrType, item.Interface(), false)
					diags.Append(d...)
					attrs[name] = value
				} else {
					attrs[name] = zeroAttrValue(attrType)
				}
			}
			if diags.HasError() {
				return null()
			}
			obj, d := types.ObjectValue(typ.AttrTypes, attrs)
			diags.Append(d...)
			return obj, diags
		}
	}

	diags.AddError("Unsupported value", fmt.Sprintf("Cannot convert a %T to %s. This is a bug in the provider.", v, t))
	return nullAttrValue(t), diags
}

func goSliceToValues(elemType attr.Type, rv reflect.Value) ([]attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	elems := make([]attr.Value, 0, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		elem, d := goToAttrValue(elemType, rv.Index(i).Interface(), false)
		diags.Append(d...)
		elems = append(elems, elem)
	}
	return elems, diags
}

// zeroAttrValue returns the zero value of an attribute type: "", false, 0, or an
// empty collection or object.
func zeroAttrValue(t attr.Type) attr.Value {
	switch typ := t.(type) {
	case basetypes.StringType:
		return types.StringValue("")
	case basetypes.BoolType:
		return types.BoolValue(false)
	case basetypes.Int64Type:
		return types.Int64Value(0)
	case basetypes.Float64Type:
		return types.Float64Value(0)
	case basetypes.ListType:
		return types.ListValueMust(typ.ElemType, []attr.Value{})
	case basetypes.SetType:
		return types.SetValueMust(typ.ElemType, []attr.Value{})
	case basetypes.MapType:
		return types.MapValueMust(typ.ElemType, map[string]attr.Value{})
	case basetypes.ObjectType:
		attrs := make(map[string]attr.Value, len(typ.AttrTypes))
		for name, attrType := range typ.AttrTypes {
			attrs[name] = zeroAttrValue(attrType)
		}
		return types.ObjectValueMust(typ.AttrTypes, attrs)
	}
	return nullAttrValue(t)
}

// nullAttrValue returns the null value of an attribute type.
func nullAttrValue(t attr.Type) attr.Value {
	ctx := context.Background()
	v, err := t.ValueFromTerraform(ctx, tftypes.NewValue(t.TerraformType(ctx), nil))
	if err != nil {
		return types.StringNull() // unreachable for a null of a valid type
	}
	return v
}

// setStateFromMap writes a data source's state from the attribute values a SDK v2
// Read would have passed to ResourceData.Set. Attributes not in values are null.
func setStateFromMap(ctx context.Context, state *tfsdk.State, values map[string]interface{}) diag.Diagnostics {
	var diags diag.Diagnostics
	objType, ok := state.Schema.Type().(basetypes.ObjectType)
	if !ok {
		diags.AddError("Unexpected schema type", "The data source schema is not an object. This is a bug in the provider.")
		return diags
	}
	attrs := make(map[string]attr.Value, len(objType.AttrTypes))
	for name, attrType := range objType.AttrTypes {
		value, ok := values[name]
		if !ok {
			attrs[name] = nullAttrValue(attrType)
			continue
		}
		converted, d := goToAttrValue(attrType, value, true)
		diags.Append(d...)
		attrs[name] = converted
	}
	if diags.HasError() {
		return diags
	}
	obj, d := types.ObjectValue(objType.AttrTypes, attrs)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	diags.Append(state.Set(ctx, obj)...)
	return diags
}
