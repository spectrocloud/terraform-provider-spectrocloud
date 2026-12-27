package spectrocloud

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
)

// The Plugin Framework deliberately cannot set the minimum and maximum number of
// a nested block (MinItems and MaxItems in the Terraform protocol); the advice is
// to use validators. But the provider schema must not change when a resource or
// data source moves from SDK v2 to the Framework: Terraform checks the limits
// before it calls the provider, and the Crossplane provider reads them from the
// schema to decide whether a block is one object or a list of objects.
//
// So a block that had MaxItems (or MinItems) is declared here, and the Framework
// server is wrapped to put the limits back into the schema it reports. Declare the
// block in its Framework schema too, with a size validator, which keeps the check
// when the provider is used without Terraform's static check.

type blockLimitKind string

const (
	resourceLimit   blockLimitKind = "resource"
	dataSourceLimit blockLimitKind = "data source"
)

// blockLimit is the MinItems and MaxItems of one nested block.
type blockLimit struct {
	kind     blockLimitKind
	typeName string // for example "spectrocloud_pack"
	path     string // the block, as dot separated block names: "outer.inner"
	min, max int64
}

// frameworkBlockLimits lists every nested block, in the Framework half of the
// provider, whose SDK v2 schema had MinItems or MaxItems.
var frameworkBlockLimits = []blockLimit{
	{kind: dataSourceLimit, typeName: "spectrocloud_pack", path: "advance_filters", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_application", path: "config", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_application_profile", path: "pack", min: 1, max: 0},
	{kind: resourceLimit, typeName: "spectrocloud_audit_trail", path: "cloudwatch", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_audit_trail", path: "splunk", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_audit_trail", path: "splunk.tls_config", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_backup_storage_location", path: "s3", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_backup_storage_location", path: "gcp_storage_config", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_backup_storage_location", path: "azure_storage_config", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_cluster_config_template", path: "policy", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_cluster_group", path: "config", min: 1, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_cluster_profile", path: "profile_variables", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_cluster_profile", path: "profile_variables.variable", min: 1, max: 0},
	{kind: resourceLimit, typeName: "spectrocloud_filter", path: "metadata", min: 1, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_filter", path: "spec", min: 1, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_filter", path: "spec.filter_group", min: 1, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_filter", path: "spec.filter_group.filters", min: 1, max: 0},
	{kind: resourceLimit, typeName: "spectrocloud_sso", path: "oidc", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_sso", path: "oidc.user_info_endpoint", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_sso", path: "saml", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_platform_setting", path: "login_banner", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_registry_helm", path: "credentials", min: 1, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_registry_helm", path: "credentials.tls_config", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_registry_oci", path: "credentials", min: 1, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_registry_oci", path: "credentials.tls_config", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_registry_pack", path: "credentials", min: 1, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_registry_pack", path: "credentials.tls_config", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_user", path: "workspace_role.workspace", min: 1, max: 0},
	{kind: resourceLimit, typeName: "spectrocloud_workspace", path: "backup_policy", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_workspace", path: "workspace_quota", min: 0, max: 1},
	{kind: resourceLimit, typeName: "spectrocloud_workspace", path: "clusters", min: 1, max: 0},
	{kind: resourceLimit, typeName: "spectrocloud_workspace", path: "namespaces", min: 1, max: 0},
	{kind: resourceLimit, typeName: "spectrocloud_workspace", path: "namespaces.cluster_resource_allocations", min: 0, max: 1},
}

// blockLimitServer wraps a provider server and restores block limits in the
// provider schema it reports.
type blockLimitServer struct {
	tfprotov5.ProviderServer
	limits []blockLimit
}

func withBlockLimits(newServer func() tfprotov5.ProviderServer, limits []blockLimit) func() tfprotov5.ProviderServer {
	return func() tfprotov5.ProviderServer {
		return &blockLimitServer{ProviderServer: newServer(), limits: limits}
	}
}

func (s *blockLimitServer) GetProviderSchema(ctx context.Context, req *tfprotov5.GetProviderSchemaRequest) (*tfprotov5.GetProviderSchemaResponse, error) {
	resp, err := s.ProviderServer.GetProviderSchema(ctx, req)
	if err != nil || resp == nil {
		return resp, err
	}
	for _, limit := range s.limits {
		schemas := resp.ResourceSchemas
		if limit.kind == dataSourceLimit {
			schemas = resp.DataSourceSchemas
		}
		var block *tfprotov5.SchemaNestedBlock
		if schema := schemas[limit.typeName]; schema != nil {
			block = findNestedBlock(schema.Block, strings.Split(limit.path, "."))
		}
		if block == nil {
			resp.Diagnostics = append(resp.Diagnostics, &tfprotov5.Diagnostic{
				Severity: tfprotov5.DiagnosticSeverityError,
				Summary:  "Block limit for an unknown block",
				Detail:   fmt.Sprintf("No block %q in the %s %q. This is a bug in the provider.", limit.path, limit.kind, limit.typeName),
			})
			continue
		}
		block.MinItems, block.MaxItems = limit.min, limit.max
	}
	return resp, nil
}

func findNestedBlock(block *tfprotov5.SchemaBlock, path []string) *tfprotov5.SchemaNestedBlock {
	for block != nil && len(path) > 0 {
		var next *tfprotov5.SchemaNestedBlock
		for _, nested := range block.BlockTypes {
			if nested.TypeName == path[0] {
				next = nested
				break
			}
		}
		if next == nil {
			return nil
		}
		if len(path) == 1 {
			return next
		}
		block, path = next.Block, path[1:]
	}
	return nil
}
