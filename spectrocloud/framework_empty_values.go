package spectrocloud

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// SDK v2 stored an optional attribute that is not configured as the zero value when
// Read set it from Palette: "" for a string, 0 for a number, an empty collection for a set. A Framework
// attribute that is null in the configuration and "" in state is a difference, and
// Terraform would plan an in-place update for every resource whose state was written by
// the SDK. To avoid it, Read keeps such an attribute null when Palette reports nothing,
// unless the configuration set it to the empty value explicitly. Create and Update
// remember the attributes configured that way in private state, which SDK-written
// state does not have.

const explicitEmptyKey = "explicit_empty_attributes"

type explicitEmpty map[string]bool

type privateStateReader interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
}

type privateStateWriter interface {
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

// loadExplicitEmpty returns the attributes the last Create or Update stored as an
// explicit empty value. It is empty for state written by SDK v2 and after an import.
func loadExplicitEmpty(ctx context.Context, p privateStateReader) explicitEmpty {
	out := explicitEmpty{}
	if isNilPointer(p) {
		return out
	}
	raw, _ := p.GetKey(ctx, explicitEmptyKey)
	var names []string
	if len(raw) == 0 || json.Unmarshal(raw, &names) != nil {
		return out
	}
	for _, n := range names {
		out[n] = true
	}
	return out
}

// saveExplicitEmpty stores which of the given attributes are set to an empty value.
func saveExplicitEmpty(ctx context.Context, p privateStateWriter, values map[string]attr.Value) diag.Diagnostics {
	if isNilPointer(p) {
		return nil
	}
	names := []string{}
	for name, v := range values {
		if isExplicitEmpty(v) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	raw, _ := json.Marshal(names)
	return p.SetKey(ctx, explicitEmptyKey, raw)
}

func isExplicitEmpty(v attr.Value) bool {
	if v == nil || v.IsNull() || v.IsUnknown() {
		return false
	}
	switch t := v.(type) {
	case types.String:
		return t.ValueString() == ""
	case types.Set:
		return len(t.Elements()) == 0
	case types.List:
		return len(t.Elements()) == 0
	case types.Map:
		return len(t.Elements()) == 0
	case types.Int64:
		return t.ValueInt64() == 0
	case types.Bool:
		return !t.ValueBool()
	}
	return false
}

// isNilPointer reports whether a private state value is a nil pointer, which the
// Framework only passes in unit tests.
func isNilPointer(v interface{}) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Pointer && rv.IsNil()
}

// refreshString returns the value to keep in state for an optional string attribute that
// Read refreshes from Palette. An empty value stays null, unless the configuration set
// the attribute to "" explicitly.
func (e explicitEmpty) refreshString(name string, prior types.String, fromAPI string) types.String {
	if fromAPI != "" {
		return types.StringValue(fromAPI)
	}
	if !prior.IsNull() && !prior.IsUnknown() && prior.ValueString() == "" && e[name] {
		return prior
	}
	return types.StringNull()
}

// refreshStringSet is refreshString for an optional set of strings.
func (e explicitEmpty) refreshStringSet(ctx context.Context, name string, prior types.Set, fromAPI []string) (types.Set, diag.Diagnostics) {
	if len(fromAPI) == 0 {
		if !prior.IsNull() && !prior.IsUnknown() && len(prior.Elements()) == 0 && e[name] {
			return prior, nil
		}
		return types.SetNull(types.StringType), nil
	}
	return types.SetValueFrom(ctx, types.StringType, fromAPI)
}

// refreshInt64 is refreshString for an optional number: 0 stays null, unless the
// configuration set the attribute to 0 explicitly.
func (e explicitEmpty) refreshInt64(name string, prior types.Int64, fromAPI int64) types.Int64 {
	if fromAPI != 0 {
		return types.Int64Value(fromAPI)
	}
	if !prior.IsNull() && !prior.IsUnknown() && prior.ValueInt64() == 0 && e[name] {
		return prior
	}
	return types.Int64Null()
}

// refreshBool is refreshString for an optional bool: false stays null, unless the
// configuration set the attribute to false explicitly.
func (e explicitEmpty) refreshBool(name string, prior types.Bool, fromAPI bool) types.Bool {
	if fromAPI {
		return types.BoolValue(true)
	}
	if !prior.IsNull() && !prior.IsUnknown() && !prior.ValueBool() && e[name] {
		return prior
	}
	return types.BoolNull()
}
