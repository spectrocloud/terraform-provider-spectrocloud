package spectrocloud

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
)

var (
	_ resource.Resource                 = &clusterGroupResource{}
	_ resource.ResourceWithConfigure    = &clusterGroupResource{}
	_ resource.ResourceWithImportState  = &clusterGroupResource{}
	_ resource.ResourceWithUpgradeState = &clusterGroupResource{}
)

const clusterGroupOperationTimeout = 60 * time.Minute

// NewClusterGroupResource returns the spectrocloud_cluster_group resource.
func NewClusterGroupResource() resource.Resource {
	return &clusterGroupResource{}
}

type clusterGroupResource struct {
	frameworkResource
}

type clusterGroupModel struct {
	ID             types.String   `tfsdk:"id"`
	Name           types.String   `tfsdk:"name"`
	Context        types.String   `tfsdk:"context"`
	Tags           types.Set      `tfsdk:"tags"`
	Description    types.String   `tfsdk:"description"`
	Config         types.List     `tfsdk:"config"`
	ClusterProfile types.Set      `tfsdk:"cluster_profile"`
	Clusters       types.List     `tfsdk:"clusters"`
	Timeouts       timeouts.Value `tfsdk:"timeouts"`
}

type clusterGroupConfigModel struct {
	HostEndpointType        types.String `tfsdk:"host_endpoint_type"`
	CPUMillicore            types.Int64  `tfsdk:"cpu_millicore"`
	MemoryInMB              types.Int64  `tfsdk:"memory_in_mb"`
	StorageInGB             types.Int64  `tfsdk:"storage_in_gb"`
	OversubscriptionPercent types.Int64  `tfsdk:"oversubscription_percent"`
	Values                  types.String `tfsdk:"values"`
	K8sDistribution         types.String `tfsdk:"k8s_distribution"`
}

type clusterGroupClusterModel struct {
	ClusterUID types.String `tfsdk:"cluster_uid"`
	HostDNS    types.String `tfsdk:"host_dns"`
}

var clusterGroupConfigAttrTypes = map[string]attr.Type{
	"host_endpoint_type":       types.StringType,
	"cpu_millicore":            types.Int64Type,
	"memory_in_mb":             types.Int64Type,
	"storage_in_gb":            types.Int64Type,
	"oversubscription_percent": types.Int64Type,
	"values":                   types.StringType,
	"k8s_distribution":         types.StringType,
}

var clusterGroupClusterAttrTypes = map[string]attr.Type{
	"cluster_uid": types.StringType,
	"host_dns":    types.StringType,
}

func (r *clusterGroupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster_group"
}

func (r *clusterGroupResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     3,
		Description: "Resource for managing host cluster groups in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Name of the cluster group.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString("tenant"),
				Validators: []validator.String{stringvalidator.OneOf("", "project", "tenant")},
				Description: "The context of the Cluster group. Allowed values are `project` or `tenant`. " +
					"Defaults to `tenant`. " + PROJECT_NAME_NUANCE,
			},
			"tags": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "A list of tags to be applied to the cluster group. Tags must be in the form of `key:value`.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The description of the cluster. Default value is empty string.",
			},
		},
		Blocks: map[string]schema.Block{
			"config": schema.ListNestedBlock{
				Validators: exactlyOne(),
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"host_endpoint_type": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     stringdefault.StaticString("Ingress"),
							Validators:  []validator.String{stringvalidator.OneOf("Ingress", "LoadBalancer")},
							Description: "The host endpoint type. Allowed values are 'Ingress' or 'LoadBalancer'. Defaults to 'Ingress'.",
						},
						"cpu_millicore": schema.Int64Attribute{
							Optional:    true,
							Description: "The CPU limit in millicores.",
						},
						"memory_in_mb": schema.Int64Attribute{
							Optional:    true,
							Description: "The memory limit in megabytes (MB).",
						},
						"storage_in_gb": schema.Int64Attribute{
							Optional:    true,
							Description: "The storage limit in gigabytes (GB).",
						},
						"oversubscription_percent": schema.Int64Attribute{
							Optional:    true,
							Description: "The allowed oversubscription percentage.",
						},
						"values": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     stringdefault.StaticString(""),
							Description: "YAML values override string applied to the cluster group configuration.",
						},
						"k8s_distribution": schema.StringAttribute{
							Optional:      true,
							Computed:      true,
							Default:       stringdefault.StaticString("vcluster-generic"),
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Description: "The Kubernetes distribution, allowed values are `vcluster-generic`,`k3s` and `cncf_k8s`. " +
								"`k3s` is deprecated and cannot be used for new cluster groups - existing `k3s` cluster groups remain " +
								"supported and updatable, but should migrate to `vcluster-generic` or `cncf_k8s`.",
						},
					},
				},
			},
			"cluster_profile": attachedClusterProfileBlock(),
			"clusters": schema.ListNestedBlock{
				Description: "A list of clusters to include in the cluster group.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"cluster_uid": schema.StringAttribute{
							Required:    true,
							Description: "The UID of the host cluster.",
						},
						"host_dns": schema.StringAttribute{
							Optional:    true,
							Description: "The host DNS wildcard for the cluster. i.e. `*.dev` or `*test.com`",
						},
					},
				},
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *clusterGroupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// UpgradeState upgrades the state of version 2, which had the cluster profiles in a list, where
// version 3 has a set. The JSON is the same, but for the name of a profile, which older states lack.
func (r *clusterGroupResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		2: {StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
			var schemaResp resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
			upgradeJSONState(ctx, "cluster group", schemaResp.Schema, req, resp, func(raw map[string]json.RawMessage) error {
				return addNullName(raw, "cluster_profile")
			})
		}},
	}
}

// upgradeJSONState reads the state of an older schema version, as JSON, with the current schema.
func upgradeJSONState(ctx context.Context, what string, s schema.Schema, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse, fix func(map[string]json.RawMessage) error) {
	if req.RawState == nil || req.RawState.JSON == nil {
		resp.Diagnostics.AddError("The state of the "+what+" cannot be upgraded", "The state is empty.")
		return
	}
	raw := map[string]json.RawMessage{}
	if err := json.Unmarshal(req.RawState.JSON, &raw); err != nil {
		resp.Diagnostics.AddError("The state of the "+what+" cannot be upgraded", err.Error())
		return
	}
	if err := fix(raw); err != nil {
		resp.Diagnostics.AddError("The state of the "+what+" cannot be upgraded", err.Error())
		return
	}
	fixed, _ := json.Marshal(raw)
	value, err := (&tfprotov6.RawState{JSON: fixed}).Unmarshal(s.Type().TerraformType(ctx))
	if err != nil {
		resp.Diagnostics.AddError("The state of the "+what+" cannot be upgraded", err.Error())
		return
	}
	resp.State.Raw = value
}

// addNullName gives the cluster profiles of an older state the computed name they did not have.
func addNullName(raw map[string]json.RawMessage, key string) error {
	profiles, ok := raw[key]
	if !ok || string(profiles) == "null" {
		return nil
	}
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(profiles, &list); err != nil {
		return err
	}
	for _, profile := range list {
		if _, ok := profile["name"]; !ok {
			profile["name"] = json.RawMessage("null")
		}
	}
	upgraded, _ := json.Marshal(list)
	raw[key] = upgraded
	return nil
}

// validateClusterGroupK8sDistribution rejects k8s_distribution = "k3s" for
// new cluster groups. k3s support is deprecated (see PPD-1605); existing k3s
// cluster groups remain supported and updatable - k8s_distribution is
// ForceNew, so this Create-only check does not affect updates to an
// existing group (e.g. resizing limits) and cannot be bypassed by an update
// path, since changing the value already forces a replace.
func validateClusterGroupK8sDistribution(ctx context.Context, plan clusterGroupModel) error {
	config, ok, _ := firstElement[clusterGroupConfigModel](ctx, plan.Config)
	if ok && config.K8sDistribution.ValueString() == "k3s" {
		return fmt.Errorf("k8s_distribution = \"k3s\" is deprecated and cannot be used for new cluster groups; " +
			"use \"vcluster-generic\" or \"cncf_k8s\" instead. Existing k3s cluster groups remain supported and " +
			"updatable, but should migrate to one of these distributions")
	}
	return nil
}

func (r *clusterGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan clusterGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	if err := validateClusterGroupK8sDistribution(ctx, plan); err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	_, diags := plan.Timeouts.Create(ctx, clusterGroupOperationTimeout)
	resp.Diagnostics.Append(diags...)

	group, err := toClusterGroup(ctx, plan, "")
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	uid, err := r.client(plan.Context.ValueString()).CreateClusterGroup(group)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	r.save(ctx, &plan, &resp.Diagnostics, &resp.State, resp.Private)
}

// save settles what Palette assigns and the configuration does not set, and saves the state: the
// state is the plan, as the Framework requires.
func (r *clusterGroupResource) save(ctx context.Context, plan *clusterGroupModel, diags *diag.Diagnostics, state stateSetter, private privateStateWriter) {
	profiles, d := settleAttachedProfiles(ctx, plan.ClusterProfile)
	diags.Append(d...)
	plan.ClusterProfile = profiles
	diags.Append(saveExplicitEmpty(ctx, private, plan.refreshedOptionals(ctx))...)
	diags.Append(state.Set(ctx, plan)...)
}

// settleAttachedProfiles turns the computed values that are still unknown after the profiles were
// saved to Palette into null: they are never read back.
func settleAttachedProfiles(ctx context.Context, set types.Set) (types.Set, diag.Diagnostics) {
	profiles, diags := decodeAddonProfiles(ctx, set)
	if diags.HasError() {
		return set, diags
	}
	for i := range profiles {
		if profiles[i].Name.IsUnknown() {
			profiles[i].Name = types.StringNull()
		}
		packs, d := decodeClusterProfilePacks(ctx, profiles[i].Pack)
		diags.Append(d...)
		for j := range packs {
			if packs[j].UID.IsUnknown() {
				packs[j].UID = types.StringNull()
			}
			manifests, d := decodeClusterProfileManifests(ctx, packs[j].Manifest)
			diags.Append(d...)
			for k := range manifests {
				if manifests[k].UID.IsUnknown() {
					manifests[k].UID = types.StringNull()
				}
			}
			packs[j].Manifest, d = listOf(ctx, clusterProfileManifestAttrTypes, manifests)
			diags.Append(d...)
		}
		profiles[i].Pack, d = encodeClusterProfilePacks(ctx, packs)
		diags.Append(d...)
	}
	out, d := encodeAddonProfiles(ctx, profiles)
	diags.Append(d...)
	return out, diags
}

func (r *clusterGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state clusterGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	group, err := r.client(state.Context.ValueString()).GetClusterGroup(state.ID.ValueString())
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	if group == nil || group.Metadata == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(flattenClusterGroup(ctx, &state, group, loadExplicitEmpty(ctx, req.Private))...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// flattenClusterGroup refreshes the state from the cluster group. As in SDK v2, the description and
// the cluster profiles are not read from Palette.
func flattenClusterGroup(ctx context.Context, state *clusterGroupModel, group *models.V1ClusterGroup, explicit explicitEmpty) diag.Diagnostics {
	var diags diag.Diagnostics
	state.ID = types.StringValue(group.Metadata.UID)
	state.Name = types.StringValue(group.Metadata.Name)
	// SDK v2 left the description null when it was not set; the schema defaults it to "".
	if state.Description.IsNull() || state.Description.IsUnknown() {
		state.Description = types.StringValue("")
	}
	tags, d := tagsToSet(ctx, group.Metadata.Labels, state.Tags)
	diags.Append(d...)
	state.Tags = tags

	if group.Spec == nil || group.Spec.ClustersConfig == nil {
		return diags
	}
	clustersConfig := group.Spec.ClustersConfig

	if limit := clustersConfig.LimitConfig; limit != nil {
		prior, _, d := firstElement[clusterGroupConfigModel](ctx, state.Config)
		diags.Append(d...)
		config := clusterGroupConfigModel{
			HostEndpointType:        prior.HostEndpointType,
			CPUMillicore:            explicit.refreshInt64("config.cpu_millicore", prior.CPUMillicore, int64(limit.CPUMilliCore)),
			MemoryInMB:              explicit.refreshInt64("config.memory_in_mb", prior.MemoryInMB, int64(limit.MemoryMiB)),
			StorageInGB:             explicit.refreshInt64("config.storage_in_gb", prior.StorageInGB, int64(limit.StorageGiB)),
			OversubscriptionPercent: explicit.refreshInt64("config.oversubscription_percent", prior.OversubscriptionPercent, int64(limit.OverSubscription)),
			Values:                  prior.Values,
			K8sDistribution:         prior.K8sDistribution,
		}
		if clustersConfig.EndpointType != "" {
			config.HostEndpointType = types.StringValue(clustersConfig.EndpointType)
		}
		if config.HostEndpointType.IsNull() || config.HostEndpointType.IsUnknown() {
			config.HostEndpointType = types.StringValue("Ingress")
		}
		// SDK v2 never refreshed the values; a value that only differs in whitespace, or that
		// Palette does not report, is the one of the configuration.
		if v := clustersConfig.Values; v != "" && strings.TrimSpace(v) != strings.TrimSpace(prior.Values.ValueString()) {
			config.Values = types.StringValue(v)
		}
		if config.Values.IsNull() || config.Values.IsUnknown() {
			config.Values = types.StringValue("")
		}
		if distro := clustersConfig.KubernetesDistroType; distro != nil && *distro != "" {
			config.K8sDistribution = types.StringValue(string(*distro))
		}
		if config.K8sDistribution.IsNull() || config.K8sDistribution.IsUnknown() {
			config.K8sDistribution = types.StringValue("vcluster-generic")
		}
		list, d := listOf(ctx, clusterGroupConfigAttrTypes, []clusterGroupConfigModel{config})
		diags.Append(d...)
		state.Config = list
	}

	if hostConfig := clustersConfig.HostClustersConfig; hostConfig != nil {
		priorClusters, d := decodeClusterGroupClusters(ctx, state.Clusters)
		diags.Append(d...)
		prior := map[string]clusterGroupClusterModel{}
		for _, c := range priorClusters {
			prior[c.ClusterUID.ValueString()] = c
		}
		clusters := make([]clusterGroupClusterModel, 0, len(hostConfig))
		for _, cluster := range hostConfig {
			if cluster == nil {
				continue
			}
			host := ""
			if cluster.EndpointConfig != nil && cluster.EndpointConfig.IngressConfig != nil {
				host = cluster.EndpointConfig.IngressConfig.Host
			}
			clusters = append(clusters, clusterGroupClusterModel{
				ClusterUID: types.StringValue(cluster.ClusterUID),
				HostDNS:    explicit.refreshString("clusters."+cluster.ClusterUID+".host_dns", prior[cluster.ClusterUID].HostDNS, host),
			})
		}
		list, d := listOf(ctx, clusterGroupClusterAttrTypes, clusters)
		diags.Append(d...)
		state.Clusters = list
	}
	return diags
}

func decodeClusterGroupClusters(ctx context.Context, list types.List) ([]clusterGroupClusterModel, diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var clusters []clusterGroupClusterModel
	diags := list.ElementsAs(ctx, &clusters, false)
	return clusters, diags
}

// refreshedOptionals lists the optional attributes that Read refreshes from Palette, to remember
// in private state which of them the configuration set to an empty value.
func (m clusterGroupModel) refreshedOptionals(ctx context.Context) map[string]attr.Value {
	values := map[string]attr.Value{}
	if config, ok, _ := firstElement[clusterGroupConfigModel](ctx, m.Config); ok {
		values["config.cpu_millicore"] = config.CPUMillicore
		values["config.memory_in_mb"] = config.MemoryInMB
		values["config.storage_in_gb"] = config.StorageInGB
		values["config.oversubscription_percent"] = config.OversubscriptionPercent
	}
	clusters, _ := decodeClusterGroupClusters(ctx, m.Clusters)
	for _, c := range clusters {
		values["clusters."+c.ClusterUID.ValueString()+".host_dns"] = c.HostDNS
	}
	return values
}

func (r *clusterGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state clusterGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, clusterGroupOperationTimeout)
	resp.Diagnostics.Append(diags...)
	plan.ID = state.ID

	c := r.client(plan.Context.ValueString())
	group, err := toClusterGroup(ctx, plan, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	if err := c.UpdateClusterGroupMeta(group); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if !plan.Config.Equal(state.Config) || !plan.Clusters.Equal(state.Clusters) {
		if err := c.UpdateClusterGroup(group.Metadata.UID, toClusterGroupUpdate(group)); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
	}
	changed, d := attachedProfilesChanged(ctx, plan.ClusterProfile, state.ClusterProfile)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	if changed {
		profiles, d := decodeAddonProfiles(ctx, plan.ClusterProfile)
		resp.Diagnostics.Append(d...)
		entities, err := toClusterProfileEntities(ctx, nil, profiles)
		if err != nil {
			entities = []*models.V1SpectroClusterProfileEntity{}
		}
		if err := c.UpdateClusterProfileInClusterGroup(state.ID.ValueString(), &models.V1SpectroClusterProfiles{Profiles: entities}); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
	}
	r.save(ctx, &plan, &resp.Diagnostics, &resp.State, resp.Private)
}

// attachedProfilesChanged reports whether the profiles of the plan differ from the state: the computed name
// and uids are left out, and values are compared without surrounding whitespace.
func attachedProfilesChanged(ctx context.Context, plan, state types.Set) (bool, diag.Diagnostics) {
	p, diags := decodeAddonProfiles(ctx, plan)
	s, d := decodeAddonProfiles(ctx, state)
	diags.Append(d...)
	if diags.HasError() {
		return false, diags
	}
	return canonicalAddonProfiles(ctx, p) != canonicalAddonProfiles(ctx, s), diags
}

func (r *clusterGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state clusterGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, clusterGroupOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.client(state.Context.ValueString()).DeleteClusterGroup(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState accepts `uid_or_name:context`, the context being `project` or `tenant`.
func (r *clusterGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	parts := strings.Split(req.ID, ":")
	if len(parts) != 2 || (strings.TrimSpace(parts[1]) != "project" && strings.TrimSpace(parts[1]) != "tenant") {
		resp.Diagnostics.AddError(fmt.Sprintf("invalid import ID format: expected NAME_or_UID:CONTEXT (context must be project or tenant), got %q", req.ID), "")
		return
	}
	idOrName := strings.TrimSpace(parts[0])
	resourceContext := strings.TrimSpace(parts[1])
	group, err := r.resolveClusterGroup(r.client(resourceContext), idOrName, resourceContext)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}

	// Terraform reads the cluster group after this, to fill in the rest of the state.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), group.Metadata.UID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), group.Metadata.Name)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("context"), group.Metadata.Annotations["scope"])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("description"), "")...)
}

// resolveClusterGroup finds the cluster group by its UID, and then by its name.
func (r *clusterGroupResource) resolveClusterGroup(c *client.V1Client, idOrName, resourceContext string) (*models.V1ClusterGroup, error) {
	if group, err := c.GetClusterGroup(idOrName); err == nil && group != nil && group.Metadata != nil {
		return group, nil
	}
	summary, err := c.GetClusterGroupSummaryByName(idOrName)
	if err != nil {
		return nil, fmt.Errorf("unable to look up cluster group by name %q: %w", idOrName, err)
	}
	if summary == nil {
		return nil, fmt.Errorf("cluster group %q not found in context %q", idOrName, resourceContext)
	}
	// The full object has the annotation `scope`, which the summary lacks.
	group, err := c.GetClusterGroupWithoutStatus(summary.Metadata.UID)
	if err != nil {
		return nil, fmt.Errorf("unable to retrieve cluster group data for %q: %w", idOrName, err)
	}
	if group == nil || group.Metadata == nil {
		return nil, fmt.Errorf("cluster group %q resolved by name but could not be retrieved", idOrName)
	}
	return group, nil
}

// toClusterGroup builds the request that creates or updates the cluster group.
func toClusterGroup(ctx context.Context, plan clusterGroupModel, uid string) (*models.V1ClusterGroupEntity, error) {
	labels, diags := tagsFromSet(ctx, plan.Tags)
	if diags.HasError() {
		return nil, fmt.Errorf("cannot read the tags")
	}
	clusters, diags := decodeClusterGroupClusters(ctx, plan.Clusters)
	if diags.HasError() {
		return nil, fmt.Errorf("cannot read the clusters")
	}

	clusterRefs := make([]*models.V1ClusterGroupClusterRef, 0, len(clusters))
	var hostClusterConfigs []*models.V1ClusterGroupHostClusterConfig
	for _, c := range clusters {
		clusterRefs = append(clusterRefs, &models.V1ClusterGroupClusterRef{ClusterUID: c.ClusterUID.ValueString()})
		hostClusterConfigs = append(hostClusterConfigs, &models.V1ClusterGroupHostClusterConfig{
			ClusterUID: c.ClusterUID.ValueString(),
			EndpointConfig: &models.V1HostClusterEndpointConfig{
				IngressConfig: &models.V1IngressConfig{Host: c.HostDNS.ValueString()},
			},
		})
	}

	var limitConfig *models.V1ClusterGroupLimitConfig
	var values, k8sDistro string
	endpointType := "Ingress" // default endpoint type is ingress
	if config, ok, d := firstElement[clusterGroupConfigModel](ctx, plan.Config); ok {
		limitConfig = &models.V1ClusterGroupLimitConfig{
			CPUMilliCore:     SafeInt32(int(config.CPUMillicore.ValueInt64())),
			MemoryMiB:        SafeInt32(int(config.MemoryInMB.ValueInt64())),
			StorageGiB:       SafeInt32(int(config.StorageInGB.ValueInt64())),
			OverSubscription: SafeInt32(int(config.OversubscriptionPercent.ValueInt64())),
		}
		values = config.Values.ValueString()
		if config.HostEndpointType.ValueString() != "" {
			endpointType = config.HostEndpointType.ValueString()
		}
		k8sDistro = config.K8sDistribution.ValueString()
	} else if d.HasError() {
		return nil, fmt.Errorf("cannot read the config")
	}

	group := &models.V1ClusterGroupEntity{
		Metadata: &models.V1ObjectMeta{
			Name:        plan.Name.ValueString(),
			UID:         uid,
			Labels:      labels,
			Annotations: map[string]string{"description": plan.Description.ValueString()},
		},
		Spec: &models.V1ClusterGroupSpecEntity{
			Type:           "hostCluster",
			ClusterRefs:    clusterRefs,
			ClustersConfig: GetClusterGroupConfig(limitConfig, hostClusterConfigs, endpointType, values, k8sDistro),
		},
	}

	profiles, diags := decodeAddonProfiles(ctx, plan.ClusterProfile)
	if diags.HasError() {
		return nil, fmt.Errorf("cannot read the cluster profiles")
	}
	// As in SDK v2, profiles that cannot be converted are left out.
	if entities, err := toClusterProfileEntities(ctx, nil, profiles); err == nil && len(entities) > 0 {
		group.Spec.Profiles = entities
	}
	return group, nil
}

func GetClusterGroupConfig(clusterGroupLimitConfig *models.V1ClusterGroupLimitConfig, hostClusterConfig []*models.V1ClusterGroupHostClusterConfig, endpointType, values, k8Distro string) *models.V1ClusterGroupClustersConfig {
	if values != "" {
		return &models.V1ClusterGroupClustersConfig{
			EndpointType:         endpointType,
			LimitConfig:          clusterGroupLimitConfig,
			HostClustersConfig:   hostClusterConfig,
			Values:               values,
			KubernetesDistroType: models.V1ClusterKubernetesDistroType(k8Distro).Pointer(),
		}
	}
	return &models.V1ClusterGroupClustersConfig{
		EndpointType:         endpointType,
		LimitConfig:          clusterGroupLimitConfig,
		HostClustersConfig:   hostClusterConfig,
		KubernetesDistroType: models.V1ClusterKubernetesDistroType(k8Distro).Pointer(),
	}
}

func toClusterGroupUpdate(clusterGroupEntity *models.V1ClusterGroupEntity) *models.V1ClusterGroupHostClusterEntity {
	return &models.V1ClusterGroupHostClusterEntity{
		ClusterRefs:    clusterGroupEntity.Spec.ClusterRefs,
		ClustersConfig: clusterGroupEntity.Spec.ClustersConfig,
	}
}
