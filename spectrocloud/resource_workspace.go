package spectrocloud

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/boolvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                 = &workspaceResource{}
	_ resource.ResourceWithConfigure    = &workspaceResource{}
	_ resource.ResourceWithImportState  = &workspaceResource{}
	_ resource.ResourceWithUpgradeState = &workspaceResource{}
)

// NewWorkspaceResource returns the spectrocloud_workspace resource.
func NewWorkspaceResource() resource.Resource {
	return &workspaceResource{}
}

type workspaceResource struct {
	frameworkResource
}

func (r *workspaceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workspace"
}

func (r *workspaceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     3,
		Description: "Resource for managing workspaces in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Name of the workspace.",
			},
			"tags": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Set of tag strings in the form `key:value` applied to the workspace.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "Description of the workspace.",
			},
		},
		Blocks: map[string]schema.Block{
			"workspace_quota": schema.ListNestedBlock{
				Description: "Workspace quota default limits assigned to the namespace.",
				Validators:  atMostOne(),
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"cpu": schema.Int64Attribute{
							Optional:    true,
							Description: "CPU that the entire workspace is allowed to consume. The default value is 0, which imposes no limit.",
						},
						"memory": schema.Int64Attribute{
							Optional:    true,
							Description: "Memory in Mib that the entire workspace is allowed to consume. The default value is 0, which imposes no limit.",
						},
						"gpu": schema.Int64Attribute{
							Optional:    true,
							Description: "GPU that the entire workspace is allowed to consume. The default value is 0, which imposes no limit.",
						},
					},
				},
			},
			"clusters": schema.SetNestedBlock{
				Validators: []validator.Set{setvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"uid": schema.StringAttribute{
							Required:    true,
							Description: "UID of the cluster attached to this workspace.",
						},
						"cluster_name": schema.StringAttribute{
							Computed: true,
						},
					},
				},
			},
			"backup_policy": schema.ListNestedBlock{
				Description: "The backup policy for the cluster. If not specified, no backups will be taken.",
				Validators:  atMostOne(),
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"prefix": schema.StringAttribute{
							Required:    true,
							Description: "Prefix for the backup name. The backup name will be of the format <prefix>-<cluster-name>-<timestamp>.",
						},
						"backup_location_id": schema.StringAttribute{
							Required:    true,
							Description: "The ID of the backup location to use for the backup.",
						},
						"schedule": schema.StringAttribute{
							Required:    true,
							Description: "The schedule for the backup. The schedule is specified in cron format. For example, to run the backup every day at 1:00 AM, the schedule should be set to `0 1 * * *`.",
						},
						"expiry_in_hour": schema.Int64Attribute{
							Required:    true,
							Description: "The number of hours after which the backup will be deleted. For example, if the expiry is set to 24, the backup will be deleted after 24 hours.",
						},
						"include_disks": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(true),
							Description: "Whether to include the disks in the backup. If set to false, only the cluster configuration will be backed up.",
						},
						"include_cluster_resources": schema.BoolAttribute{
							Optional: true,
							Computed: true,
							Default:  booldefault.StaticBool(true),
							Validators: []validator.Bool{
								boolvalidator.ConflictsWith(path.MatchRelative().AtParent().AtName("include_cluster_resources_mode")),
							},
							Description: "Indicates whether to include cluster resources in the backup. If set to false, only the cluster configuration and disks will be backed up. (Note: Starting with Palette version 4.6, the include_cluster_resources attribute will be deprecated, and a new attribute, include_cluster_resources_mode, will be introduced.)",
						},
						"include_cluster_resources_mode": schema.StringAttribute{
							Optional:    true,
							Validators:  []validator.String{stringvalidator.OneOf("always", "never", "auto")},
							Description: "Specifies whether to include the cluster resources in the backup. Supported values are `always`, `never`, and `auto`.",
						},
						"namespaces": schema.SetAttribute{
							Optional:    true,
							ElementType: types.StringType,
							Description: "The list of Kubernetes namespaces to include in the backup. If not specified, all namespaces will be included.",
						},
						"cluster_uids": schema.SetAttribute{
							Optional:    true,
							ElementType: types.StringType,
							Description: "The list of cluster UIDs to include in the backup. If `include_all_clusters` is set to `true`, then all clusters will be included.",
						},
						"include_all_clusters": schema.BoolAttribute{
							Optional:    true,
							Description: "Whether to include all clusters in the backup. If set to false, only the clusters specified in `cluster_uids` will be included.",
						},
					},
				},
			},
			"cluster_rbac_binding": schema.ListNestedBlock{
				Description: "The RBAC binding for the cluster.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"type": schema.StringAttribute{
							Required:    true,
							Validators:  []validator.String{stringvalidator.OneOf("RoleBinding", "ClusterRoleBinding")},
							Description: "The type of the RBAC binding. Can be one of the following values: `RoleBinding`, or `ClusterRoleBinding`.",
						},
						"namespace": schema.StringAttribute{
							Optional:    true,
							Description: "The Kubernetes namespace of the RBAC binding. Required if 'type' is set to 'RoleBinding'.",
						},
						"role": schema.MapAttribute{
							Optional:    true,
							ElementType: types.StringType,
							Description: "The role of the RBAC binding. Required if 'type' is set to 'RoleBinding'. Must include 'name' and 'kind' fields.",
						},
					},
					Blocks: map[string]schema.Block{
						"subjects": schema.ListNestedBlock{
							NestedObject: schema.NestedBlockObject{
								Attributes: map[string]schema.Attribute{
									"type": schema.StringAttribute{
										Required:    true,
										Validators:  []validator.String{stringvalidator.OneOf("User", "Group", "ServiceAccount")},
										Description: "The type of the subject. Can be one of the following values: `User`, `Group`, or `ServiceAccount`.",
									},
									"name": schema.StringAttribute{
										Required:    true,
										Description: "The name of the subject. Required if 'type' is set to 'User' or 'Group'.",
									},
									"namespace": schema.StringAttribute{
										Optional:    true,
										Description: "The Kubernetes namespace of the subject. Required if 'type' is set to 'ServiceAccount'.",
									},
								},
							},
						},
					},
				},
			},
			"namespaces": schema.SetNestedBlock{
				Description: "The namespaces for the cluster.",
				Validators:  []validator.Set{setvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Required:    true,
							Description: "Name of the namespace. This is the name of the Kubernetes namespace in the cluster.",
						},
						"resource_allocation": schema.MapAttribute{
							Required:    true,
							ElementType: types.StringType,
							Description: "Resource allocation for the namespace. This is a map containing the resource type and the resource value. Only the following field names are supported for resource configuration: `cpu_cores`, `memory_MiB`, `gpu`, and `gpu_provider`. Any other field names will not be honored by the system. For example, `{cpu_cores: '2', memory_MiB: '2048', gpu: '1', gpu_provider: 'nvidia'}`",
						},
						"images_blacklist": schema.ListAttribute{
							Optional:    true,
							ElementType: types.StringType,
							Description: "List of images to disallow for the namespace. For example, `['nginx:latest', 'redis:latest']`",
						},
					},
					Blocks: map[string]schema.Block{
						"cluster_resource_allocations": schema.ListNestedBlock{
							Validators: []validator.List{listvalidator.SizeAtMost(1)},
							NestedObject: schema.NestedBlockObject{
								Attributes: map[string]schema.Attribute{
									"uid": schema.StringAttribute{
										Required:    true,
										Description: "UID of the cluster for this namespace-specific resource allocation.",
									},
									"resource_allocation": schema.MapAttribute{
										Required:    true,
										ElementType: types.StringType,
										Description: "Resource allocation for the cluster. This is a map containing the resource type and the resource value. Only the following field names are supported for resource configuration: `cpu_cores`, `memory_MiB`, `gpu`. Any other field names will not be honored by the system. For example, `{cpu_cores: '2', memory_MiB: '2048', gpu: '1'}`. Note: gpu_provider is not supported here; use the default resource_allocation for GPU provider configuration.",
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (r *workspaceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// UpgradeState upgrades the state of version 2, which had the namespaces in a list, where version 3
// has a set. The JSON is the same.
func (r *workspaceResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		2: {StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
			var schemaResp resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
			upgradeJSONState(ctx, "workspace", schemaResp.Schema, req, resp, func(map[string]json.RawMessage) error { return nil })
		}},
	}
}

func (r *workspaceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan workspaceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client("")

	clusters, refs, diags := resolveWorkspaceClusters(ctx, c, plan.Clusters)
	resp.Diagnostics.Append(diags...)
	workspace, err := toWorkspaceEntity(ctx, plan, refs)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	uid, err := c.CreateWorkspace(workspace)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	set, d := modelSet(ctx, workspaceClusterAttrTypes, clusters)
	resp.Diagnostics.Append(d...)
	plan.Clusters = set
	r.save(ctx, &plan, &resp.Diagnostics, &resp.State, resp.Private)
}

// save saves the state: the state is the plan, as the Framework requires.
func (r *workspaceResource) save(ctx context.Context, plan *workspaceModel, diags *diag.Diagnostics, state stateSetter, private privateStateWriter) {
	diags.Append(saveExplicitEmpty(ctx, private, plan.refreshedOptionals(ctx))...)
	diags.Append(state.Set(ctx, plan)...)
}

func (r *workspaceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state workspaceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client("")
	uid := state.ID.ValueString()

	workspace, err := c.GetWorkspace(uid)
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	if workspace == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	explicit := loadExplicitEmpty(ctx, req.Private)
	var backup *models.V1WorkspaceBackup
	backup, err = c.GetWorkspaceBackup(uid)
	if err != nil && !strings.Contains(err.Error(), "Backup not configured") {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	resp.Diagnostics.Append(flattenWorkspace(ctx, c, &state, workspace, backup, explicit)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// flattenWorkspace refreshes the state from the workspace. As in SDK v2, the name, the tags and the
// description are not refreshed, but those of an imported workspace, which has none yet.
func flattenWorkspace(ctx context.Context, c *client.V1Client, state *workspaceModel, workspace *models.V1Workspace, backup *models.V1WorkspaceBackup, explicit explicitEmpty) diag.Diagnostics {
	var diags diag.Diagnostics
	if state.Name.IsNull() && workspace.Metadata != nil {
		state.Name = types.StringValue(workspace.Metadata.Name)
		tags, d := tagsToSet(ctx, workspace.Metadata.Labels, types.SetNull(types.StringType))
		diags.Append(d...)
		state.Tags = tags
		state.Description = types.StringNull()
		if desc := workspace.Metadata.Annotations["description"]; desc != "" {
			state.Description = types.StringValue(desc)
		}
	} else {
		// SDK v2 stored "" and an empty set for what is not set.
		state.Description = explicit.refreshString("description", state.Description, state.Description.ValueString())
		var d diag.Diagnostics
		var tags []string
		if !state.Tags.IsNull() && !state.Tags.IsUnknown() {
			tags, d = stringsFromSet(ctx, state.Tags)
			diags.Append(d...)
		}
		state.Tags, d = explicit.refreshStringSet(ctx, "tags", state.Tags, tags)
		diags.Append(d...)
	}

	quota, d := flattenWorkspaceQuotaModel(ctx, workspace, state.WorkspaceQuota, explicit)
	diags.Append(d...)
	state.WorkspaceQuota = quota

	clusters, d := flattenWorkspaceClusterModels(ctx, c, workspace)
	diags.Append(d...)
	state.Clusters = clusters

	if list, found, d := flattenWorkspaceBackupModel(ctx, backup, state.BackupPolicy, explicit); found {
		diags.Append(d...)
		state.BackupPolicy = list
	}

	var rbacs []*models.V1ClusterRbac
	var namespaces []*models.V1WorkspaceClusterNamespace
	if workspace.Spec != nil {
		rbacs = workspace.Spec.ClusterRbacs
		namespaces = workspace.Spec.ClusterNamespaces
	}
	rbac, d := flattenWorkspaceRBACModels(ctx, rbacs, state.ClusterRBACBinding, explicit)
	diags.Append(d...)
	state.ClusterRBACBinding = rbac

	ns, d := flattenWorkspaceNamespaceModels(ctx, namespaces, state.Namespaces, explicit)
	diags.Append(d...)
	state.Namespaces = ns
	return diags
}

func flattenWorkspaceQuota(workspace *models.V1Workspace) []interface{} {
	if workspace == nil || workspace.Spec == nil || workspace.Spec.Quota == nil {
		return nil
	}
	resourceAllocation := workspace.Spec.Quota.ResourceAllocation
	if resourceAllocation == nil {
		return nil
	}

	cpu := resourceAllocation.CPUCores
	memory := resourceAllocation.MemoryMiB
	gpu := 0
	if resourceAllocation.GpuConfig != nil {
		gpu = int(resourceAllocation.GpuConfig.Limit)
	}

	// Zero means "no limit" per schema; omit the block so optional config stays unset.
	if cpu == 0 && memory == 0 && gpu == 0 {
		return nil
	}

	return []interface{}{
		map[string]interface{}{
			"cpu":    cpu,
			"memory": memory,
			"gpu":    gpu,
		},
	}
}

// refreshedOptionals lists the optional attributes that Read refreshes, to remember in private
// state which of them the configuration set to an empty value.
func (m workspaceModel) refreshedOptionals(ctx context.Context) map[string]attr.Value {
	values := map[string]attr.Value{
		"description": m.Description,
		"tags":        m.Tags,
	}
	if q, ok, _ := firstElement[workspaceQuotaModel](ctx, m.WorkspaceQuota); ok {
		values["workspace_quota.cpu"] = q.CPU
		values["workspace_quota.memory"] = q.Memory
		values["workspace_quota.gpu"] = q.GPU
	}
	if b, ok, _ := firstElement[workspaceBackupModel](ctx, m.BackupPolicy); ok {
		values["backup_policy.namespaces"] = b.Namespaces
		values["backup_policy.cluster_uids"] = b.ClusterUIDs
		values["backup_policy.include_all_clusters"] = b.IncludeAllClusters
	}
	namespaces, _ := decodeSet[workspaceNamespaceModel](ctx, m.Namespaces)
	for _, n := range namespaces {
		values["namespaces."+n.Name.ValueString()+".images_blacklist"] = n.ImagesBlacklist
	}
	rbacs, _ := decodeList[workspaceRBACModel](ctx, m.ClusterRBACBinding)
	for i, rbac := range rbacs {
		values[fmt.Sprintf("cluster_rbac_binding.%d.namespace", i)] = rbac.Namespace
		subjects, _ := decodeList[workspaceSubjectModel](ctx, rbac.Subjects)
		for j, s := range subjects {
			values[fmt.Sprintf("cluster_rbac_binding.%d.subjects.%d.namespace", i, j)] = s.Namespace
		}
	}
	return values
}

func (r *workspaceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state workspaceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client("")
	plan.ID = state.ID
	uid := state.ID.ValueString()

	workspace, err := c.GetWorkspace(uid)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if workspace == nil || workspace.Metadata == nil {
		resp.Diagnostics.AddError(fmt.Sprintf("workspace %s not found", uid), "")
		return
	}

	clusters, refs, diags := resolveWorkspaceClusters(ctx, c, plan.Clusters)
	resp.Diagnostics.Append(diags...)
	set, d := modelSet(ctx, workspaceClusterAttrTypes, clusters)
	resp.Diagnostics.Append(d...)
	plan.Clusters = set

	if plan.Description.ValueString() != state.Description.ValueString() || !sameStringSets(ctx, plan.Tags, state.Tags) {
		labels, d := tagsFromSet(ctx, plan.Tags)
		resp.Diagnostics.Append(d...)
		meta := &models.V1ObjectMeta{
			Name:        plan.Name.ValueString(),
			UID:         uid,
			Labels:      labels,
			Annotations: workspaceAnnotations(plan),
		}
		if err := c.UpdateWorkspaceMetadata(workspace.Metadata.UID, meta); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
	}

	clustersChanged := !sameClusterUIDs(ctx, plan.Clusters, state.Clusters)
	if clustersChanged || !plan.WorkspaceQuota.Equal(state.WorkspaceQuota) {
		// resource allocation should go first because clusters are inside.
		namespaces, err := toUpdateWorkspaceNamespaces(ctx, plan, refs)
		if err != nil {
			resp.Diagnostics.AddError(err.Error(), "")
			return
		}
		if err := c.UpdateWorkspaceResourceAllocation(uid, namespaces); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
		if !r.updateWorkspaceRBACs(ctx, c, uid, plan, workspace, &resp.Diagnostics) {
			return
		}
	} else {
		if !plan.ClusterRBACBinding.Equal(state.ClusterRBACBinding) {
			if !r.updateWorkspaceRBACs(ctx, c, uid, plan, workspace, &resp.Diagnostics) {
				return
			}
		}
		if !plan.Namespaces.Equal(state.Namespaces) {
			namespaces, err := toUpdateWorkspaceNamespaces(ctx, plan, refs)
			if err != nil {
				resp.Diagnostics.AddError(err.Error(), "")
				return
			}
			if err := c.UpdateWorkspaceResourceAllocation(uid, namespaces); err != nil {
				addAPIError(&resp.Diagnostics, err)
				return
			}
		}
	}

	if !plan.BackupPolicy.Equal(state.BackupPolicy) {
		oldCount, newCount := len(state.BackupPolicy.Elements()), len(plan.BackupPolicy.Elements())
		switch {
		case newCount == 0:
			resp.Diagnostics.AddError("backup configuration cannot be removed, but the schedule can be disabled", "")
			return
		default:
			policy, err := toWorkspaceBackup(ctx, plan.BackupPolicy)
			if err != nil {
				resp.Diagnostics.AddError(err.Error(), "")
				return
			}
			if newCount > oldCount {
				err = c.CreateWorkspaceBackupConfig(uid, policy)
			} else {
				err = c.UpdateWorkspaceBackupConfig(uid, policy)
			}
			if err != nil {
				addAPIError(&resp.Diagnostics, err)
				return
			}
		}
	}
	r.save(ctx, &plan, &resp.Diagnostics, &resp.State, resp.Private)
}

// updateWorkspaceRBACs updates the bindings of the workspace, and reports whether it succeeded.
func (r *workspaceResource) updateWorkspaceRBACs(ctx context.Context, c *client.V1Client, uid string, plan workspaceModel, workspace *models.V1Workspace, diags *diag.Diagnostics) bool {
	desired, err := toWorkspaceRBACs(ctx, plan.ClusterRBACBinding)
	if err != nil {
		diags.AddError(err.Error(), "")
		return false
	}

	existingByType := make(map[string]*models.V1ClusterRbac)
	if workspace.Spec != nil {
		for _, rbac := range workspace.Spec.ClusterRbacs {
			bindingType := workspaceRbacBindingType(rbac)
			if bindingType == "" {
				continue
			}
			existingByType[bindingType] = rbac
		}
	}

	for _, rbac := range desired {
		bindingType := workspaceRbacBindingType(rbac)
		if bindingType == "" {
			continue
		}
		if existing, ok := existingByType[bindingType]; ok {
			if existing.Metadata == nil || existing.Metadata.UID == "" {
				diags.AddError(fmt.Sprintf("existing workspace RBAC for type %q is missing metadata UID", bindingType), "")
				return false
			}
			if err := c.UpdateWorkspaceRBACS(uid, existing.Metadata.UID, rbac); err != nil {
				addAPIError(diags, err)
				return false
			}
			delete(existingByType, bindingType)
			continue
		}
		if _, err := c.CreateWorkspaceRBACS(uid, rbac); err != nil {
			addAPIError(diags, err)
			return false
		}
	}

	for _, rbac := range existingByType {
		if rbac.Metadata == nil || rbac.Metadata.UID == "" {
			continue
		}
		if err := c.DeleteWorkspaceRBACS(uid, rbac.Metadata.UID); err != nil {
			addAPIError(diags, err)
			return false
		}
	}
	return true
}

// sameStringSets compares two optional sets of strings; null and empty are the same.
func sameStringSets(ctx context.Context, a, b types.Set) bool {
	x, _ := stringsFromSet(ctx, a)
	y, _ := stringsFromSet(ctx, b)
	if len(x) != len(y) {
		return false
	}
	seen := map[string]bool{}
	for _, v := range x {
		seen[v] = true
	}
	for _, v := range y {
		if !seen[v] {
			return false
		}
	}
	return true
}

// sameClusterUIDs compares the clusters of the workspace by uid, as the name is computed.
func sameClusterUIDs(ctx context.Context, a, b types.Set) bool {
	uids := func(set types.Set) []string {
		clusters, _ := decodeSet[workspaceClusterModel](ctx, set)
		out := make([]string, 0, len(clusters))
		for _, c := range clusters {
			out = append(out, c.UID.ValueString())
		}
		return out
	}
	x, y := uids(a), uids(b)
	if len(x) != len(y) {
		return false
	}
	seen := map[string]bool{}
	for _, v := range x {
		seen[v] = true
	}
	for _, v := range y {
		if !seen[v] {
			return false
		}
	}
	return true
}

func (r *workspaceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state workspaceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	if err := r.client("").DeleteWorkspace(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// isWorkspaceNotFound returns true if the error indicates the workspace was not found,
// so the importer can fall back to name lookup (same pattern as project/user import).
func isWorkspaceNotFound(err error) bool {
	if err == nil {
		return false
	}
	if herr.IsNotFound(err) {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "not found") || strings.Contains(s, "NotFound") || strings.Contains(s, "WorkspaceNotFound")
}

// ImportState accepts the UID or the name of the workspace.
func (r *workspaceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client("")
	importID := req.ID
	if importID == "" {
		resp.Diagnostics.AddError("workspace import ID or name is required", "")
		return
	}

	uid := importID
	// Try to get by UID first (same pattern as resource_project_import)
	workspace, err := c.GetWorkspace(importID)
	if err != nil && !isWorkspaceNotFound(err) {
		resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve workspace '%s': %s", importID, err), "")
		return
	}
	if err != nil || workspace == nil {
		// Not found by UID: try by name.
		byName, nameErr := c.GetWorkspaceByName(importID)
		if nameErr != nil {
			resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve workspace by name or id '%s': %s", importID, nameErr), "")
			return
		}
		if byName == nil || byName.Metadata == nil || byName.Metadata.UID == "" {
			resp.Diagnostics.AddError(fmt.Sprintf("workspace '%s' not found", importID), "")
			return
		}
		uid = byName.Metadata.UID
	}
	// Terraform reads the workspace after this, to fill in the rest of the state.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), uid)...)
}
