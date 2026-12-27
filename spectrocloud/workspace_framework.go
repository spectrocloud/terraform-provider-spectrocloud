package spectrocloud

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"

	"github.com/spectrocloud/terraform-provider-spectrocloud/spectrocloud/constants"
)

type workspaceModel struct {
	ID                 types.String `tfsdk:"id"`
	Name               types.String `tfsdk:"name"`
	Tags               types.Set    `tfsdk:"tags"`
	Description        types.String `tfsdk:"description"`
	WorkspaceQuota     types.List   `tfsdk:"workspace_quota"`
	Clusters           types.Set    `tfsdk:"clusters"`
	BackupPolicy       types.List   `tfsdk:"backup_policy"`
	ClusterRBACBinding types.List   `tfsdk:"cluster_rbac_binding"`
	Namespaces         types.Set    `tfsdk:"namespaces"`
}

type workspaceQuotaModel struct {
	CPU    types.Int64 `tfsdk:"cpu"`
	Memory types.Int64 `tfsdk:"memory"`
	GPU    types.Int64 `tfsdk:"gpu"`
}

type workspaceClusterModel struct {
	UID         types.String `tfsdk:"uid"`
	ClusterName types.String `tfsdk:"cluster_name"`
}

type workspaceBackupModel struct {
	Prefix                      types.String `tfsdk:"prefix"`
	BackupLocationID            types.String `tfsdk:"backup_location_id"`
	Schedule                    types.String `tfsdk:"schedule"`
	ExpiryInHour                types.Int64  `tfsdk:"expiry_in_hour"`
	IncludeDisks                types.Bool   `tfsdk:"include_disks"`
	IncludeClusterResources     types.Bool   `tfsdk:"include_cluster_resources"`
	IncludeClusterResourcesMode types.String `tfsdk:"include_cluster_resources_mode"`
	Namespaces                  types.Set    `tfsdk:"namespaces"`
	ClusterUIDs                 types.Set    `tfsdk:"cluster_uids"`
	IncludeAllClusters          types.Bool   `tfsdk:"include_all_clusters"`
}

type workspaceRBACModel struct {
	Type      types.String `tfsdk:"type"`
	Namespace types.String `tfsdk:"namespace"`
	Role      types.Map    `tfsdk:"role"`
	Subjects  types.List   `tfsdk:"subjects"`
}

type workspaceSubjectModel struct {
	Type      types.String `tfsdk:"type"`
	Name      types.String `tfsdk:"name"`
	Namespace types.String `tfsdk:"namespace"`
}

type workspaceNamespaceModel struct {
	Name                       types.String `tfsdk:"name"`
	ResourceAllocation         types.Map    `tfsdk:"resource_allocation"`
	ClusterResourceAllocations types.List   `tfsdk:"cluster_resource_allocations"`
	ImagesBlacklist            types.List   `tfsdk:"images_blacklist"`
}

type workspaceClusterAllocationModel struct {
	UID                types.String `tfsdk:"uid"`
	ResourceAllocation types.Map    `tfsdk:"resource_allocation"`
}

var (
	workspaceQuotaAttrTypes = map[string]attr.Type{
		"cpu": types.Int64Type, "memory": types.Int64Type, "gpu": types.Int64Type,
	}
	workspaceClusterAttrTypes = map[string]attr.Type{
		"uid": types.StringType, "cluster_name": types.StringType,
	}
	workspaceBackupAttrTypes = map[string]attr.Type{
		"prefix":                         types.StringType,
		"backup_location_id":             types.StringType,
		"schedule":                       types.StringType,
		"expiry_in_hour":                 types.Int64Type,
		"include_disks":                  types.BoolType,
		"include_cluster_resources":      types.BoolType,
		"include_cluster_resources_mode": types.StringType,
		"namespaces":                     types.SetType{ElemType: types.StringType},
		"cluster_uids":                   types.SetType{ElemType: types.StringType},
		"include_all_clusters":           types.BoolType,
	}
	workspaceSubjectAttrTypes = map[string]attr.Type{
		"type": types.StringType, "name": types.StringType, "namespace": types.StringType,
	}
	workspaceRBACAttrTypes = map[string]attr.Type{
		"type":      types.StringType,
		"namespace": types.StringType,
		"role":      types.MapType{ElemType: types.StringType},
		"subjects":  types.ListType{ElemType: types.ObjectType{AttrTypes: workspaceSubjectAttrTypes}},
	}
	workspaceClusterAllocationAttrTypes = map[string]attr.Type{
		"uid":                 types.StringType,
		"resource_allocation": types.MapType{ElemType: types.StringType},
	}
	workspaceNamespaceAttrTypes = map[string]attr.Type{
		"name":                         types.StringType,
		"resource_allocation":          types.MapType{ElemType: types.StringType},
		"cluster_resource_allocations": types.ListType{ElemType: types.ObjectType{AttrTypes: workspaceClusterAllocationAttrTypes}},
		"images_blacklist":             types.ListType{ElemType: types.StringType},
	}
)

func decodeList[T any](ctx context.Context, list types.List) ([]T, diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var out []T
	diags := list.ElementsAs(ctx, &out, false)
	return out, diags
}

func decodeSet[T any](ctx context.Context, set types.Set) ([]T, diag.Diagnostics) {
	if set.IsNull() || set.IsUnknown() {
		return nil, nil
	}
	var out []T
	diags := set.ElementsAs(ctx, &out, false)
	return out, diags
}

func modelSet[T any](ctx context.Context, attrTypes map[string]attr.Type, elems []T) (types.Set, diag.Diagnostics) {
	if elems == nil {
		elems = []T{}
	}
	return types.SetValueFrom(ctx, types.ObjectType{AttrTypes: attrTypes}, elems)
}

func stringMap(ctx context.Context, m types.Map) map[string]string {
	out := map[string]string{}
	if !m.IsNull() && !m.IsUnknown() {
		_ = m.ElementsAs(ctx, &out, false)
	}
	return out
}

// ---- requests ----

// resolveWorkspaceClusters gives every cluster its name: the one it has, or the one of Palette.
// A name that cannot be read is empty.
func resolveWorkspaceClusters(ctx context.Context, c *client.V1Client, set types.Set) ([]workspaceClusterModel, []*models.V1WorkspaceClusterRef, diag.Diagnostics) {
	clusters, diags := decodeSet[workspaceClusterModel](ctx, set)
	refs := make([]*models.V1WorkspaceClusterRef, 0, len(clusters))
	for i := range clusters {
		name := ""
		if !clusters[i].ClusterName.IsNull() && !clusters[i].ClusterName.IsUnknown() {
			name = clusters[i].ClusterName.ValueString()
		}
		if name == "" && c != nil {
			if details, err := c.GetCluster(clusters[i].UID.ValueString()); err == nil && details != nil && details.Metadata != nil {
				name = details.Metadata.Name
			}
		}
		clusters[i].ClusterName = types.StringValue(name)
		refs = append(refs, &models.V1WorkspaceClusterRef{ClusterUID: clusters[i].UID.ValueString(), ClusterName: name})
	}
	return clusters, refs, diags
}

func workspaceAnnotations(m workspaceModel) map[string]string {
	annotations := make(map[string]string)
	if len(m.Description.ValueString()) > 0 {
		annotations["description"] = m.Description.ValueString()
	}
	return annotations
}

func toWorkspaceQuota(ctx context.Context, list types.List) (*models.V1WorkspaceQuota, error) {
	quotas, diags := decodeList[workspaceQuotaModel](ctx, list)
	if diags.HasError() {
		return nil, errors.New("cannot read the workspace_quota")
	}
	if len(quotas) == 0 {
		return &models.V1WorkspaceQuota{
			ResourceAllocation: &models.V1WorkspaceResourceAllocation{CPUCores: 0, MemoryMiB: 0},
		}, nil
	}
	q := quotas[0]
	allocation := &models.V1WorkspaceResourceAllocation{
		CPUCores:  float64(q.CPU.ValueInt64()),
		MemoryMiB: float64(q.Memory.ValueInt64()),
	}
	if gpu := int(q.GPU.ValueInt64()); gpu > 0 {
		if gpu > constants.Int32MaxValue {
			return nil, fmt.Errorf("gpu value %d is out of range for int32", gpu)
		}
		provider := "nvidia" // the only supported provider
		allocation.GpuConfig = &models.V1GpuConfig{Limit: SafeInt32(gpu), Provider: &provider}
	}
	return &models.V1WorkspaceQuota{ResourceAllocation: allocation}, nil
}

func toWorkspaceNamespaces(ctx context.Context, set types.Set) ([]*models.V1WorkspaceClusterNamespace, error) {
	namespaces, diags := decodeSet[workspaceNamespaceModel](ctx, set)
	if diags.HasError() {
		return nil, errors.New("cannot read the namespaces")
	}
	out := make([]*models.V1WorkspaceClusterNamespace, 0, len(namespaces))
	for _, n := range namespaces {
		if ns := toWorkspaceNamespace(ctx, n); ns != nil {
			out = append(out, ns)
		}
	}
	return out, nil
}

func stringMapToAny(m map[string]string) map[string]interface{} {
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// toWorkspaceNamespace is nil for a namespace without a valid resource allocation, as in SDK v2.
func toWorkspaceNamespace(ctx context.Context, n workspaceNamespaceModel) *models.V1WorkspaceClusterNamespace {
	if n.ResourceAllocation.IsNull() || n.ResourceAllocation.IsUnknown() {
		return nil
	}
	defaultAlloc, err := toWorkspaceResourceAllocation(stringMapToAny(stringMap(ctx, n.ResourceAllocation)))
	if err != nil {
		return nil
	}

	var clusterAllocations []*models.V1ClusterResourceAllocation
	allocs, _ := decodeList[workspaceClusterAllocationModel](ctx, n.ClusterResourceAllocations)
	for _, a := range allocs {
		if a.ResourceAllocation.IsNull() || a.ResourceAllocation.IsUnknown() {
			continue
		}
		alloc, err := toWorkspaceResourceAllocation(stringMapToAny(stringMap(ctx, a.ResourceAllocation)))
		if err != nil {
			continue // invalid allocations are skipped
		}
		clusterAllocations = append(clusterAllocations, &models.V1ClusterResourceAllocation{
			ClusterUID:         a.UID.ValueString(),
			ResourceAllocation: alloc,
		})
	}

	blacklist := make([]string, 0)
	if !n.ImagesBlacklist.IsNull() && !n.ImagesBlacklist.IsUnknown() {
		_ = n.ImagesBlacklist.ElementsAs(ctx, &blacklist, false)
	}

	name := n.Name.ValueString()
	return &models.V1WorkspaceClusterNamespace{
		Image:   &models.V1WorkspaceNamespaceImage{BlackListedImages: blacklist},
		Name:    name,
		IsRegex: IsRegex(name),
		NamespaceResourceAllocation: &models.V1WorkspaceNamespaceResourceAllocation{
			ClusterResourceAllocations: clusterAllocations,
			DefaultResourceAllocation:  defaultAlloc,
		},
	}
}

func toWorkspaceRBACs(ctx context.Context, list types.List) ([]*models.V1ClusterRbac, error) {
	rbacs, diags := decodeList[workspaceRBACModel](ctx, list)
	if diags.HasError() {
		return nil, errors.New("cannot read the cluster_rbac_binding")
	}
	bindings := make([]*models.V1ClusterRbacBinding, 0, len(rbacs))
	for _, r := range rbacs {
		subjects, diags := decodeList[workspaceSubjectModel](ctx, r.Subjects)
		if diags.HasError() {
			return nil, errors.New("cannot read the subjects of the cluster_rbac_binding")
		}
		subs := make([]*models.V1ClusterRbacSubjects, 0, len(subjects))
		for _, s := range subjects {
			subs = append(subs, &models.V1ClusterRbacSubjects{
				Name:      s.Name.ValueString(),
				Namespace: s.Namespace.ValueString(),
				Type:      s.Type.ValueString(),
			})
		}
		role := stringMap(ctx, r.Role)
		bindings = append(bindings, &models.V1ClusterRbacBinding{
			Type:      r.Type.ValueString(),
			Role:      &models.V1ClusterRoleRef{Kind: role["kind"], Name: role["name"]},
			Namespace: r.Namespace.ValueString(),
			Subjects:  subs,
		})
	}
	out := make([]*models.V1ClusterRbac, 0)
	for _, rbac := range toRbacInputEntities(toClusterRbac(bindings)) {
		out = append(out, &models.V1ClusterRbac{Spec: rbac.Spec})
	}
	return out, nil
}

// toWorkspaceBackup is nil when the workspace has no backup policy.
func toWorkspaceBackup(ctx context.Context, list types.List) (*models.V1WorkspaceBackupConfigEntity, error) {
	policies, diags := decodeList[workspaceBackupModel](ctx, list)
	if diags.HasError() {
		return nil, errors.New("cannot read the backup_policy")
	}
	if len(policies) == 0 {
		return nil, nil
	}
	p := policies[0]

	namespaces, _ := stringsFromSet(ctx, p.Namespaces)
	includeMode := models.V1IncludeClusterResourceMode("Auto") // default value
	if v := p.IncludeClusterResourcesMode.ValueString(); v != "" {
		includeMode = convertIncludeResourceMode(v)
	} else if !p.IncludeClusterResources.IsNull() && !p.IncludeClusterResources.IsUnknown() {
		if p.IncludeClusterResources.ValueBool() {
			includeMode = convertIncludeResourceMode("Always")
		} else {
			includeMode = convertIncludeResourceMode("Never")
		}
	}

	uids, _ := stringsFromSet(ctx, p.ClusterUIDs)
	var clusterUIDs []string
	if len(uids) > 0 {
		clusterUIDs = uids
	}
	return &models.V1WorkspaceBackupConfigEntity{
		BackupConfig: &models.V1ClusterBackupConfig{
			BackupLocationUID:          p.BackupLocationID.ValueString(),
			BackupPrefix:               p.Prefix.ValueString(),
			DurationInHours:            p.ExpiryInHour.ValueInt64(),
			IncludeAllDisks:            p.IncludeDisks.ValueBool(),
			IncludeClusterResourceMode: includeMode,
			Namespaces:                 append([]string{}, namespaces...),
			Schedule:                   &models.V1ClusterFeatureSchedule{ScheduledRunTime: p.Schedule.ValueString()},
		},
		ClusterUids:        clusterUIDs,
		IncludeAllClusters: p.IncludeAllClusters.ValueBool(),
	}, nil
}

func toWorkspaceEntity(ctx context.Context, plan workspaceModel, refs []*models.V1WorkspaceClusterRef) (*models.V1WorkspaceEntity, error) {
	labels, diags := tagsFromSet(ctx, plan.Tags)
	if diags.HasError() {
		return nil, errors.New("cannot read the tags")
	}
	quota, err := toWorkspaceQuota(ctx, plan.WorkspaceQuota)
	if err != nil {
		return nil, err
	}
	namespaces, err := toWorkspaceNamespaces(ctx, plan.Namespaces)
	if err != nil {
		return nil, err
	}
	rbacs, err := toWorkspaceRBACs(ctx, plan.ClusterRBACBinding)
	if err != nil {
		return nil, err
	}
	backup, err := toWorkspaceBackup(ctx, plan.BackupPolicy)
	if err != nil {
		return nil, err
	}
	var policies *models.V1WorkspacePolicies
	if backup != nil {
		policies = &models.V1WorkspacePolicies{BackupPolicy: backup}
	}
	return &models.V1WorkspaceEntity{
		Metadata: &models.V1ObjectMeta{
			Name:        plan.Name.ValueString(),
			Labels:      labels,
			Annotations: workspaceAnnotations(plan),
		},
		Spec: &models.V1WorkspaceSpec{
			ClusterNamespaces: namespaces,
			ClusterRbacs:      rbacs,
			ClusterRefs:       refs,
			Policies:          policies,
			Quota:             quota,
		},
	}, nil
}

func toUpdateWorkspaceNamespaces(ctx context.Context, plan workspaceModel, refs []*models.V1WorkspaceClusterRef) (*models.V1WorkspaceClusterNamespacesEntity, error) {
	quota, err := toWorkspaceQuota(ctx, plan.WorkspaceQuota)
	if err != nil {
		return nil, err
	}
	namespaces, err := toWorkspaceNamespaces(ctx, plan.Namespaces)
	if err != nil {
		return nil, err
	}
	return &models.V1WorkspaceClusterNamespacesEntity{
		ClusterNamespaces: namespaces,
		ClusterRefs:       refs,
		Quota:             quota,
	}, nil
}

// ---- refresh ----

// flattenWorkspaceQuota is null when nothing is limited, as in SDK v2.
func flattenWorkspaceQuotaModel(ctx context.Context, workspace *models.V1Workspace, prior types.List, explicit explicitEmpty) (types.List, diag.Diagnostics) {
	quota := flattenWorkspaceQuota(workspace)
	if len(quota) == 0 {
		return listOf(ctx, workspaceQuotaAttrTypes, []workspaceQuotaModel{})
	}
	q := quota[0].(map[string]interface{})
	old, _, _ := firstElement[workspaceQuotaModel](ctx, prior)
	return listOf(ctx, workspaceQuotaAttrTypes, []workspaceQuotaModel{{
		CPU:    explicit.refreshInt64("workspace_quota.cpu", old.CPU, toInt64(q["cpu"])),
		Memory: explicit.refreshInt64("workspace_quota.memory", old.Memory, toInt64(q["memory"])),
		GPU:    explicit.refreshInt64("workspace_quota.gpu", old.GPU, toInt64(q["gpu"])),
	}})
}

func toInt64(v interface{}) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int32:
		return int64(n)
	case int64:
		return n
	case float64:
		return int64(n)
	}
	return 0
}

func flattenWorkspaceClusterModels(ctx context.Context, c *client.V1Client, workspace *models.V1Workspace) (types.Set, diag.Diagnostics) {
	clusters := []workspaceClusterModel{}
	if workspace.Spec != nil {
		for _, ref := range workspace.Spec.ClusterRefs {
			if ref == nil {
				continue
			}
			name := ""
			if c != nil {
				if details, err := c.GetCluster(ref.ClusterUID); err == nil && details != nil && details.Metadata != nil {
					name = details.Metadata.Name
				}
			}
			clusters = append(clusters, workspaceClusterModel{UID: types.StringValue(ref.ClusterUID), ClusterName: types.StringValue(name)})
		}
	}
	return modelSet(ctx, workspaceClusterAttrTypes, clusters)
}

func flattenWorkspaceBackupModel(ctx context.Context, backup *models.V1WorkspaceBackup, prior types.List, explicit explicitEmpty) (types.List, bool, diag.Diagnostics) {
	if backup == nil || backup.Spec == nil || backup.Spec.Config == nil || backup.Spec.Config.BackupConfig == nil {
		return prior, false, nil
	}
	var diags diag.Diagnostics
	cfg := backup.Spec.Config
	policy := cfg.BackupConfig
	old, _, d := firstElement[workspaceBackupModel](ctx, prior)
	diags.Append(d...)

	m := workspaceBackupModel{
		BackupLocationID: types.StringValue(policy.BackupLocationUID),
		Prefix:           types.StringValue(policy.BackupPrefix),
		ExpiryInHour:     types.Int64Value(policy.DurationInHours),
		IncludeDisks:     types.BoolValue(policy.IncludeAllDisks),
		IncludeAllClusters: explicit.refreshBool("backup_policy.include_all_clusters", old.IncludeAllClusters,
			cfg.IncludeAllClusters),
		IncludeClusterResourcesMode: old.IncludeClusterResourcesMode,
	}
	if policy.Schedule != nil {
		m.Schedule = types.StringValue(policy.Schedule.ScheduledRunTime)
	} else {
		m.Schedule = types.StringValue("")
	}
	m.Namespaces, d = explicit.refreshStringSet(ctx, "backup_policy.namespaces", old.Namespaces, policy.Namespaces)
	diags.Append(d...)
	m.ClusterUIDs, d = explicit.refreshStringSet(ctx, "backup_policy.cluster_uids", old.ClusterUIDs, cfg.ClusterUids)
	diags.Append(d...)
	if v := old.IncludeClusterResourcesMode.ValueString(); v != "" {
		m.IncludeClusterResourcesMode = types.StringValue(strings.ToLower(string(policy.IncludeClusterResourceMode)))
		m.IncludeClusterResources = types.BoolValue(true)
	} else {
		m.IncludeClusterResourcesMode = types.StringNull()
		m.IncludeClusterResources = types.BoolValue(flattenIncludeResourceMode(policy.IncludeClusterResourceMode))
	}
	list, d := listOf(ctx, workspaceBackupAttrTypes, []workspaceBackupModel{m})
	diags.Append(d...)
	return list, true, diags
}

func flattenWorkspaceRBACModels(ctx context.Context, items []*models.V1ClusterRbac, prior types.List, explicit explicitEmpty) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	old, _ := decodeList[workspaceRBACModel](ctx, prior)
	out := []workspaceRBACModel{}
	i := 0
	for _, rbac := range items {
		if rbac == nil || rbac.Spec == nil {
			continue
		}
		for _, binding := range rbac.Spec.Bindings {
			var prev workspaceRBACModel
			if i < len(old) {
				prev = old[i]
			}
			prevSubjects, _ := decodeList[workspaceSubjectModel](ctx, prev.Subjects)

			role := map[string]string{}
			if binding.Role != nil {
				role["kind"], role["name"] = binding.Role.Kind, binding.Role.Name
			}
			roleMap := types.MapNull(types.StringType)
			if role["kind"] != "" || role["name"] != "" || (!prev.Role.IsNull() && !prev.Role.IsUnknown()) {
				var d diag.Diagnostics
				roleMap, d = types.MapValueFrom(ctx, types.StringType, role)
				diags.Append(d...)
			}
			subjects := make([]workspaceSubjectModel, 0, len(binding.Subjects))
			for j, s := range binding.Subjects {
				var prevSub workspaceSubjectModel
				if j < len(prevSubjects) {
					prevSub = prevSubjects[j]
				}
				subjects = append(subjects, workspaceSubjectModel{
					Type:      types.StringValue(s.Type),
					Name:      types.StringValue(s.Name),
					Namespace: explicit.refreshString(fmt.Sprintf("cluster_rbac_binding.%d.subjects.%d.namespace", i, j), prevSub.Namespace, s.Namespace),
				})
			}
			subjectList, d := listOf(ctx, workspaceSubjectAttrTypes, subjects)
			diags.Append(d...)
			out = append(out, workspaceRBACModel{
				Type:      types.StringValue(binding.Type),
				Namespace: explicit.refreshString(fmt.Sprintf("cluster_rbac_binding.%d.namespace", i), prev.Namespace, binding.Namespace),
				Role:      roleMap,
				Subjects:  subjectList,
			})
			i++
		}
	}
	list, d := listOf(ctx, workspaceRBACAttrTypes, out)
	diags.Append(d...)
	return list, diags
}

// normalizeAllocation leaves out of a resource allocation of Palette what the configuration does not
// set and is the default: a gpu of 0, and no or the default gpu provider. The map of SDK v2 was hashed
// without them.
func normalizeAllocation(api map[string]string, prior map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range api {
		out[k] = v
	}
	if _, ok := prior["gpu"]; !ok && out["gpu"] == "0" {
		delete(out, "gpu")
	}
	if _, ok := prior["gpu_provider"]; !ok && (out["gpu_provider"] == "" || out["gpu_provider"] == "nvidia") {
		delete(out, "gpu_provider")
	}
	return out
}

func flattenWorkspaceNamespaceModels(ctx context.Context, items []*models.V1WorkspaceClusterNamespace, prior types.Set, explicit explicitEmpty) (types.Set, diag.Diagnostics) {
	var diags diag.Diagnostics
	oldList, _ := decodeSet[workspaceNamespaceModel](ctx, prior)
	oldByName := map[string]workspaceNamespaceModel{}
	for _, o := range oldList {
		oldByName[o.Name.ValueString()] = o
	}

	out := make([]workspaceNamespaceModel, 0, len(items))
	for _, ns := range items {
		if ns == nil {
			continue
		}
		old := oldByName[ns.Name]
		oldAlloc := stringMap(ctx, old.ResourceAllocation)
		oldClusterAllocs, _ := decodeList[workspaceClusterAllocationModel](ctx, old.ClusterResourceAllocations)
		oldClusterByUID := map[string]workspaceClusterAllocationModel{}
		for _, a := range oldClusterAllocs {
			oldClusterByUID[a.UID.ValueString()] = a
		}

		m := workspaceNamespaceModel{Name: types.StringValue(ns.Name), ResourceAllocation: types.MapNull(types.StringType)}
		if ns.NamespaceResourceAllocation != nil && ns.NamespaceResourceAllocation.DefaultResourceAllocation != nil {
			flat := toStringMap(flattenWorkspaceResourceAllocation(ns.NamespaceResourceAllocation.DefaultResourceAllocation, true))
			var d diag.Diagnostics
			m.ResourceAllocation, d = types.MapValueFrom(ctx, types.StringType, normalizeAllocation(flat, oldAlloc))
			diags.Append(d...)
		}

		allocs := []workspaceClusterAllocationModel{}
		if ns.NamespaceResourceAllocation != nil {
			for _, a := range ns.NamespaceResourceAllocation.ClusterResourceAllocations {
				if a == nil {
					continue
				}
				item := workspaceClusterAllocationModel{UID: types.StringValue(a.ClusterUID), ResourceAllocation: types.MapNull(types.StringType)}
				if a.ResourceAllocation != nil {
					flat := toStringMap(flattenWorkspaceResourceAllocation(a.ResourceAllocation, false))
					var d diag.Diagnostics
					item.ResourceAllocation, d = types.MapValueFrom(ctx, types.StringType, normalizeAllocation(flat, stringMap(ctx, oldClusterByUID[a.ClusterUID].ResourceAllocation)))
					diags.Append(d...)
				}
				allocs = append(allocs, item)
			}
		}
		var d diag.Diagnostics
		m.ClusterResourceAllocations, d = listOf(ctx, workspaceClusterAllocationAttrTypes, allocs)
		diags.Append(d...)

		m.ImagesBlacklist = types.ListNull(types.StringType)
		if ns.Image != nil && len(ns.Image.BlackListedImages) > 0 {
			m.ImagesBlacklist, d = stringList(ctx, ns.Image.BlackListedImages)
			diags.Append(d...)
		} else if explicit["namespaces."+ns.Name+".images_blacklist"] && !old.ImagesBlacklist.IsNull() && !old.ImagesBlacklist.IsUnknown() && len(old.ImagesBlacklist.Elements()) == 0 {
			m.ImagesBlacklist = old.ImagesBlacklist // configured as an empty list
		}
		out = append(out, m)
	}
	set, d := modelSet(ctx, workspaceNamespaceAttrTypes, out)
	diags.Append(d...)
	return set, diags
}

func toStringMap(m map[string]interface{}) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = fmt.Sprint(v)
	}
	return out
}
