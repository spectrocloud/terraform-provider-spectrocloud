package spectrocloud

import (
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

func workspaceRbacBindingType(rbac *models.V1ClusterRbac) string {
	if rbac == nil || rbac.Spec == nil || len(rbac.Spec.Bindings) == 0 {
		return ""
	}
	return rbac.Spec.Bindings[0].Type
}
