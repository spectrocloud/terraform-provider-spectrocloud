package spectrocloud

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func resourceClusterEdgeNativeImport(ctx context.Context, d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	c, err := GetCommonCluster(d, m)
	if err != nil {
		return nil, err
	}

	diags := resourceClusterEdgeNativeRead(ctx, d, m)
	if diags.HasError() {
		return nil, fmt.Errorf("could not read cluster for import: %v", diags)
	}

	// cluster profile and common default cluster attribute is get set here
	err = flattenCommonAttributeForClusterImport(c, d)
	if err != nil {
		return nil, err
	}

	// Return the resource data. In most cases, this method is only used to
	// import one resource at a time, so you should return the resource data
	// in a slice with a single element.
	return []*schema.ResourceData{d}, nil
}

func ParseResourceID(d *schema.ResourceData) (string, string, error) {
	return parseScopedID(d.Id())
}

// parseScopedID parses an import ID of the form "<id>:<scope>", where scope is `tenant` or `project`.
// For example, `terraform import spectrocloud_cluster.my_cluster cluster456:project`.
func parseScopedID(id string) (string, string, error) {
	parts := strings.Split(id, ":")
	// if 2 parts - last part should be `tenant` or `project`
	scope := "invalid"
	resourceID := ""
	if len(parts) == 2 && (parts[1] == "tenant" || parts[1] == "project") {
		resourceID, scope = parts[0], parts[1]
	}
	if scope == "invalid" {
		return "", "", fmt.Errorf("invalid cluster ID format specified for import %s", id)
	}
	return scope, resourceID, nil
}
