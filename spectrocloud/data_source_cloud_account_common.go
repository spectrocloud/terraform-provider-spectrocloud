package spectrocloud

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

// Shared by the spectrocloud_cloudaccount_* data sources, which all find one
// cloud account in the list of accounts of a cloud type by `id` or by `name`,
// with `context` to tell apart a project and a tenant account of the same name.

// cloudAccountContextValidators validates the `context` attribute. The empty
// string is allowed and means no context.
func cloudAccountContextValidators() []validator.String {
	return []validator.String{stringvalidator.OneOf("", "project", "tenant")}
}

// cloudAccountContextState returns the context to store: null when it is unset or
// empty. The SDK v2 provider defaulted it to "" and stored that as null.
func cloudAccountContextState(context types.String) types.String {
	if context.ValueString() == "" {
		return types.StringNull()
	}
	return context
}

// cloudAccountConfigValidators requires exactly one of `id` and `name`.
func cloudAccountConfigValidators() []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

// privateCloudGatewayID returns the Private Cloud Gateway an account belongs to,
// from its annotations, or "" when there is none.
func privateCloudGatewayID(meta *models.V1ObjectMeta) string {
	if meta != nil && meta.Annotations != nil {
		if v, ok := meta.Annotations[OverlordUID]; ok {
			return v
		}
	}
	return ""
}

// derefString returns the string a pointer points to, or "" for nil.
func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// cloudAccountLookup picks the requested account out of a list. Messages differ per
// cloud type, so each data source supplies its own.
type cloudAccountLookup[T any] struct {
	meta            func(T) *models.V1ObjectMeta
	multipleSummary string
	multipleDetail  string // has one %s, for the name
	notFoundSummary string
	notFoundDetail  string
}

// find returns the account with the given id, or the one with the given name. If
// several have that name, accContext (their `scope` annotation) picks one, and
// without it that is an error. It adds an error and returns false when nothing matches.
func (l cloudAccountLookup[T]) find(accounts []T, id, name, accContext string, diags *diag.Diagnostics) (T, bool) {
	var zero T
	var sameName []T
	for _, a := range accounts {
		m := l.meta(a)
		if m == nil {
			continue
		}
		if id != "" && id == m.UID {
			return a, true
		} else if name != "" && name == m.Name {
			sameName = append(sameName, a)
		}
	}

	switch {
	case len(sameName) > 1:
		if accContext == "" {
			diags.AddError(l.multipleSummary, fmt.Sprintf(l.multipleDetail, name))
			return zero, false
		}
		for _, a := range sameName {
			if l.meta(a).Annotations["scope"] == accContext {
				return a, true
			}
		}
	case len(sameName) == 1:
		return sameName[0], true
	}

	diags.AddError(l.notFoundSummary, l.notFoundDetail)
	return zero, false
}
