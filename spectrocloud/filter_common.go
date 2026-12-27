package spectrocloud

import (
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

func flattenFilterGroup(filterGroup *models.V1TagFilterGroup) []interface{} {
	if filterGroup == nil {
		return []interface{}{}
	}

	// Return filters as []interface{} - Terraform will handle conversion
	// to *schema.Set automatically if the schema is TypeSet
	var filtersList []interface{}
	if filterGroup.Filters != nil && len(filterGroup.Filters) > 0 {
		filtersList = make([]interface{}, len(filterGroup.Filters))
		for i, filter := range filterGroup.Filters {
			filtersList[i] = map[string]interface{}{
				"key":      filter.Key,
				"negation": filter.Negation,
				"operator": string(filter.Operator),
				"values":   filter.Values,
			}
		}
	}

	conjunction := ""
	if filterGroup.Conjunction != nil {
		conjunction = string(*filterGroup.Conjunction)
	}

	m := map[string]interface{}{
		"conjunction": conjunction,
		"filters":     filtersList, // Return []interface{} instead of *schema.Set
	}

	return []interface{}{m}
}
