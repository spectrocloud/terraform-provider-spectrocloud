// Package schemasnapshot renders the provider schema, as Terraform sees it, into
// a stable line-oriented text form and compares two renderings.
//
// It exists to guard the SDK v2 to Plugin Framework migration: moving a resource
// or data source between the two must not change what Terraform sees, and the
// Crossplane provider (provider-palette) builds its CRDs from this same schema.
//
// The snapshot is structural. It records attribute names and types, whether each
// is required, optional, computed, sensitive, deprecated or write-only, nested
// block shape and limits, and the schema version of every resource. Descriptions
// are left out because the generated docs already cover them.
//
// What the protocol schema cannot show: ForceNew / RequiresReplace, plan
// modifiers, defaults, validators and CustomizeDiff. Those need tests.
package schemasnapshot

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const sep = " | "

// FromServer asks a provider server for its schema and renders it.
func FromServer(ctx context.Context, server tfprotov5.ProviderServer) (string, error) {
	resp, err := server.GetProviderSchema(ctx, &tfprotov5.GetProviderSchemaRequest{})
	if err != nil {
		return "", fmt.Errorf("get provider schema: %w", err)
	}
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov5.DiagnosticSeverityError {
			return "", fmt.Errorf("get provider schema: %s: %s", d.Summary, d.Detail)
		}
	}
	return Render(resp), nil
}

// Render turns a provider schema into sorted "key | value" lines, one per
// attribute, nested block and resource version.
func Render(resp *tfprotov5.GetProviderSchemaResponse) string {
	var lines []string
	if resp.Provider != nil {
		lines = append(lines, renderSchema("provider", resp.Provider)...)
	}
	for name, s := range resp.ResourceSchemas {
		lines = append(lines, renderSchema("resource "+name, s)...)
	}
	for name, s := range resp.DataSourceSchemas {
		lines = append(lines, renderSchema("data_source "+name, s)...)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n") + "\n"
}

func renderSchema(prefix string, s *tfprotov5.Schema) []string {
	lines := []string{fmt.Sprintf("%s :: @version%s%d", prefix, sep, s.Version)}
	return append(lines, renderBlock(prefix, "", s.Block)...)
}

func renderBlock(prefix, path string, b *tfprotov5.SchemaBlock) []string {
	if b == nil {
		return nil
	}
	var lines []string
	for _, a := range b.Attributes {
		lines = append(lines, fmt.Sprintf("%s :: %s%s%s %s", prefix, join(path, a.Name), sep, typeName(a.Type), attrFlags(a)))
	}
	for _, nb := range b.BlockTypes {
		p := join(path, nb.TypeName)
		lines = append(lines, fmt.Sprintf("%s :: %s{}%s%s min=%d max=%d", prefix, p, sep, nesting(nb.Nesting), nb.MinItems, nb.MaxItems))
		lines = append(lines, renderBlock(prefix, p, nb.Block)...)
	}
	return lines
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

func typeName(t tftypes.Type) string {
	return strings.ReplaceAll(t.String(), "tftypes.", "")
}

func attrFlags(a *tfprotov5.SchemaAttribute) string {
	var f []string
	for _, flag := range []struct {
		on   bool
		name string
	}{
		{a.Required, "required"}, {a.Optional, "optional"}, {a.Computed, "computed"},
		{a.Sensitive, "sensitive"}, {a.Deprecated, "deprecated"}, {a.WriteOnly, "write_only"},
	} {
		if flag.on {
			f = append(f, flag.name)
		}
	}
	return strings.Join(f, ",")
}

func nesting(n tfprotov5.SchemaNestedBlockNestingMode) string {
	switch n {
	case tfprotov5.SchemaNestedBlockNestingModeSingle:
		return "single"
	case tfprotov5.SchemaNestedBlockNestingModeList:
		return "list"
	case tfprotov5.SchemaNestedBlockNestingModeSet:
		return "set"
	case tfprotov5.SchemaNestedBlockNestingModeMap:
		return "map"
	case tfprotov5.SchemaNestedBlockNestingModeGroup:
		return "group"
	default:
		return "invalid(" + strconv.Itoa(int(n)) + ")"
	}
}

// Diff lists the differences between two renderings as human-readable lines:
// "added", "removed" or "changed", each with the full key. It returns nil when
// the renderings are equal.
func Diff(want, got string) []string {
	w, g := parse(want), parse(got)
	var out []string
	for _, k := range sortedKeys(w) {
		gv, ok := g[k]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("removed: %s (was %s)", k, w[k]))
		case gv != w[k]:
			out = append(out, fmt.Sprintf("changed: %s (%s -> %s)", k, w[k], gv))
		}
	}
	for _, k := range sortedKeys(g) {
		if _, ok := w[k]; !ok {
			out = append(out, fmt.Sprintf("added: %s (%s)", k, g[k]))
		}
	}
	return out
}

func parse(s string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		if line == "" {
			continue
		}
		k, v, _ := strings.Cut(line, sep)
		m[k] = v
	}
	return m
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
