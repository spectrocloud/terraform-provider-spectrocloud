package spectrocloud

import (
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

// The data source reads the template with these SDK-style set helpers.

// Hash functions for sets

func resourceClusterConfigTemplateProfileHash(v interface{}) int {
	var buf strings.Builder
	m := v.(map[string]interface{})

	if id, ok := m["id"].(string); ok {
		buf.WriteString(fmt.Sprintf("%s-", id))
	}
	if variablesSet, ok := m["variables"].(*schema.Set); ok && variablesSet.Len() > 0 {
		hashes := make([]int, 0, variablesSet.Len())
		for _, v := range variablesSet.List() {
			hashes = append(hashes, resourceClusterConfigTemplateVariableHash(v))
		}
		sort.Ints(hashes)
		for _, h := range hashes {
			buf.WriteString(fmt.Sprintf("%d-", h))
		}
	}

	return schema.HashString(buf.String())
}

func resourceClusterConfigTemplateVariableHash(v interface{}) int {
	var buf strings.Builder
	m := v.(map[string]interface{})

	if name, ok := m["name"].(string); ok {
		buf.WriteString(fmt.Sprintf("%s-", name))
	}
	if value, ok := m["value"].(string); ok {
		buf.WriteString(fmt.Sprintf("%s-", value))
	}
	if strategy, ok := m["assign_strategy"].(string); ok {
		buf.WriteString(fmt.Sprintf("%s-", strategy))
	}
	if clusterIDs, ok := m["cluster_ids"].(*schema.Set); ok && clusterIDs.Len() > 0 {
		ids := make([]string, 0, clusterIDs.Len())
		for _, id := range clusterIDs.List() {
			ids = append(ids, id.(string))
		}
		sort.Strings(ids)
		buf.WriteString(fmt.Sprintf("%s-", strings.Join(ids, ",")))
	}

	return schema.HashString(buf.String())
}

func flattenClusterTemplateProfiles(profiles []*models.V1ClusterTemplateProfile) *schema.Set {
	if profiles == nil {
		return schema.NewSet(resourceClusterConfigTemplateProfileHash, []interface{}{})
	}

	result := make([]interface{}, len(profiles))
	for i, profile := range profiles {
		profileMap := map[string]interface{}{
			"id": profile.UID,
		}

		// Flatten variables if present (now returns a set)
		if len(profile.Variables) > 0 {
			profileMap["variables"] = flattenClusterTemplateProfileVariables(profile.Variables)
		} else {
			profileMap["variables"] = schema.NewSet(resourceClusterConfigTemplateVariableHash, []interface{}{})
		}

		result[i] = profileMap
	}

	return schema.NewSet(resourceClusterConfigTemplateProfileHash, result)
}

func flattenClusterTemplateProfileVariables(variables []*models.V1ClusterTemplateVariable) *schema.Set {
	if variables == nil {
		return schema.NewSet(resourceClusterConfigTemplateVariableHash, []interface{}{})
	}

	result := make([]interface{}, 0, len(variables))
	for _, variable := range variables {
		if variable == nil {
			continue
		}

		// The backend treats an empty assign strategy as "cluster".
		assignStrategy := variable.AssignStrategy
		if assignStrategy == "" {
			assignStrategy = "cluster"
		}

		value := variable.Value
		clusterIDs := make([]interface{}, 0, len(variable.Clusters))
		for _, cluster := range variable.Clusters {
			if cluster == nil || cluster.UID == "" {
				continue
			}
			clusterIDs = append(clusterIDs, cluster.UID)
			if value == "" {
				value = cluster.Value
			}
		}

		result = append(result, map[string]interface{}{
			"name":            variable.Name,
			"value":           value,
			"assign_strategy": assignStrategy,
			"cluster_ids":     schema.NewSet(schema.HashString, clusterIDs),
		})
	}

	return schema.NewSet(resourceClusterConfigTemplateVariableHash, result)
}

func flattenClusterTemplatePolicies(policies []*models.V1PolicyRef) []interface{} {
	if policies == nil {
		return []interface{}{}
	}

	result := make([]interface{}, len(policies))
	for i, policy := range policies {
		result[i] = map[string]interface{}{
			"id":   policy.UID,
			"kind": policy.Kind,
		}
	}

	return result
}

func flattenAttachedClusters(clusters map[string]models.V1ClusterTemplateSpcRef) []interface{} {
	if len(clusters) == 0 {
		return []interface{}{}
	}

	result := make([]interface{}, 0, len(clusters))
	for _, cluster := range clusters {
		result = append(result, map[string]interface{}{
			"cluster_uid": cluster.ClusterUID,
			"name":        cluster.Name,
		})
	}

	return result
}
