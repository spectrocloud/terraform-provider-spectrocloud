package spectrocloud

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
)

var (
	_ resource.Resource                = &hardenedImagesResource{}
	_ resource.ResourceWithConfigure   = &hardenedImagesResource{}
	_ resource.ResourceWithImportState = &hardenedImagesResource{}
)

// hardenedImagesID is the fixed identifier for the tenant hardened images singleton resource.
const hardenedImagesID = "default-hardened-images-id"

// hardenedImagesPageSize is the maximum page size the propagation status API accepts.
const hardenedImagesPageSize int64 = 50

// hardenedImagesMaxPages bounds the paging loop so a server that fails to advance its offset
// cannot spin forever. At 50 clusters per page this covers 50,000 clusters.
const hardenedImagesMaxPages = 1000

const hardenedImagesOperationTimeout = 10 * time.Minute

// NewHardenedImagesResource returns the spectrocloud_hardened_images resource.
func NewHardenedImagesResource() resource.Resource {
	return &hardenedImagesResource{}
}

type hardenedImagesResource struct {
	frameworkResource
}

type hardenedImagesModel struct {
	ID                  types.String   `tfsdk:"id"`
	ExcludedClusterUIDs types.Set      `tfsdk:"excluded_cluster_uids"`
	State               types.String   `tfsdk:"state"`
	FailedClustersCount types.Int64    `tfsdk:"failed_clusters_count"`
	Clusters            types.List     `tfsdk:"clusters"`
	Timeouts            timeouts.Value `tfsdk:"timeouts"`
}

func (r *hardenedImagesResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hardened_images"
}

func (r *hardenedImagesResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version: 1,
		Description: "Resource for managing hardened image adoption across a tenant in Spectro Cloud. " +
			"Palette propagates the Spectro Cloud registry image pull secret to every managed workload cluster so " +
			"that clusters can pull hardened images. Use this resource to opt individual clusters out of that " +
			"propagation and to observe the rollout status across the tenant.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"excluded_cluster_uids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Validators:  []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
				Description: "Unique identifiers of the clusters that must not receive the hardened image pull " +
					"secret. Palette keeps every other cluster in the tenant enrolled. Dropping an identifier from " +
					"this set re-enrolls that cluster on the next apply.",
			},
			"state": schema.StringAttribute{
				Computed: true,
				Description: "Aggregated rollout progress for the tenant. Palette reports `Completed` once every " +
					"enrolled cluster holds the secret, `InProgress` while the rollout is running, and `Failed` " +
					"when at least one cluster could not be updated.",
			},
			"failed_clusters_count": schema.Int64Attribute{
				Computed: true,
				Description: "Number of enrolled clusters that Palette could not deliver the image pull secret to. " +
					"Inspect the `clusters` attribute for the per-cluster failure reason.",
			},
			"clusters": schema.ListAttribute{
				Computed:    true,
				ElementType: hardenedImagesClusterType,
				Description: "One entry per cluster in the tenant, reporting how far the hardened image pull " +
					"secret rollout has progressed on that cluster. Clusters that are currently opted out are " +
					"listed too.",
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *hardenedImagesResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// getHardenedImagesStatus walks every page of the tenant propagation status API and returns the
// aggregate state together with the full cluster list. clusterName and projectUID are optional
// server-side filters; pass empty strings to retrieve the whole tenant.
func getHardenedImagesStatus(c *client.V1Client, clusterName, projectUID string) (*models.V1ImagePullSecretTenantPropagationStatus, error) {
	aggregate := &models.V1ImagePullSecretTenantPropagationStatus{}

	var offset int64
	for page := 0; page < hardenedImagesMaxPages; page++ {
		status, err := c.GetImagePullSecretStatus(clusterName, projectUID, hardenedImagesPageSize, offset)
		if err != nil {
			return nil, err
		}
		if status == nil {
			break
		}

		// The tenant-wide fields are identical on every page, so the last page read wins.
		aggregate.State = status.State
		aggregate.Clusters = status.Clusters
		aggregate.Items = append(aggregate.Items, status.Items...)

		if int64(len(status.Items)) < hardenedImagesPageSize {
			return aggregate, nil
		}
		offset += int64(len(status.Items))
	}

	return nil, fmt.Errorf("hardened image propagation status exceeded %d pages; refusing to keep paging", hardenedImagesMaxPages)
}

// flattenHardenedImagesClusters converts the API rollout report into the `clusters` attribute shape.
func flattenHardenedImagesClusters(items []*models.V1ImagePullSecretTenantPropagationClusterStatus) []interface{} {
	clusters := make([]interface{}, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		cluster := map[string]interface{}{
			"exclude": item.Exclude,
			"state":   string(item.State),
			"reason":  item.Reason,
			"message": item.Message,
		}
		if item.Cluster != nil {
			cluster["uid"] = item.Cluster.UID
			cluster["name"] = item.Cluster.Name
		}
		if item.Project != nil {
			cluster["project_uid"] = item.Project.UID
			cluster["project_name"] = item.Project.Name
		}
		clusters = append(clusters, cluster)
	}
	return clusters
}

// excludedClusterUIDs returns the identifiers of the clusters the API currently reports as opted out.
func excludedClusterUIDs(items []*models.V1ImagePullSecretTenantPropagationClusterStatus) []string {
	uids := make([]string, 0)
	for _, item := range items {
		if item == nil || !item.Exclude || item.Cluster == nil {
			continue
		}
		uids = append(uids, item.Cluster.UID)
	}
	return uids
}

// flattenHardenedImagesStatus writes the rollout report of Palette into the computed attributes.
func flattenHardenedImagesStatus(m *hardenedImagesModel, status *models.V1ImagePullSecretTenantPropagationStatus) diag.Diagnostics {
	m.State = types.StringValue(string(status.State))
	var failed int64
	if status.Clusters != nil {
		failed = status.Clusters.Failed
	}
	m.FailedClustersCount = types.Int64Value(failed)

	clusters, diags := goToAttrValue(types.ListType{ElemType: hardenedImagesClusterType}, flattenHardenedImagesClusters(status.Items), true)
	if diags.HasError() {
		return diags
	}
	m.Clusters = clusters.(types.List)
	return diags
}

// clearHardenedImagesStatus leaves the computed attributes empty when the rollout report cannot be read.
func clearHardenedImagesStatus(m *hardenedImagesModel) {
	m.State = types.StringNull()
	m.FailedClustersCount = types.Int64Null()
	m.Clusters = types.ListNull(hardenedImagesClusterType)
}

// applyHardenedImagesExclusions converges the tenant on the given exclusion set. It reads the current
// server-side set, excludes the clusters that were added, and re-enrolls the clusters that were dropped.
func applyHardenedImagesExclusions(desiredUIDs []string, c *client.V1Client) error {
	status, err := getHardenedImagesStatus(c, "", "")
	if err != nil {
		return err
	}

	current := make(map[string]bool)
	for _, uid := range excludedClusterUIDs(status.Items) {
		current[uid] = true
	}

	desired := make(map[string]bool)
	for _, uid := range desiredUIDs {
		desired[uid] = true
	}

	toExclude := make([]string, 0)
	for uid := range desired {
		if !current[uid] {
			toExclude = append(toExclude, uid)
		}
	}

	toInclude := make([]string, 0)
	for uid := range current {
		if !desired[uid] {
			toInclude = append(toInclude, uid)
		}
	}

	if len(toExclude) > 0 {
		if err := c.UpdateImagePullSecretClusterExclusion(toExclude, true); err != nil {
			return err
		}
	}
	if len(toInclude) > 0 {
		if err := c.UpdateImagePullSecretClusterExclusion(toInclude, false); err != nil {
			return err
		}
	}
	return nil
}

// apply converges Palette on the planned exclusions and reads the rollout report. It returns the
// planned model with the computed attributes set. applied is true once the exclusions are in place:
// a later error only means the report could not be read, and Create still saves the resource.
func (r *hardenedImagesResource) apply(ctx context.Context, plan hardenedImagesModel) (model hardenedImagesModel, applied bool, err error) {
	desired, diags := stringsFromSet(ctx, plan.ExcludedClusterUIDs)
	if diags.HasError() {
		return plan, false, fmt.Errorf("invalid excluded_cluster_uids: %v", diags)
	}
	c := r.client(tenantString)
	// Hardened image propagation is always on for a tenant, so this only applies the exclusions.
	if err := applyHardenedImagesExclusions(desired, c); err != nil {
		return plan, false, err
	}
	plan.ID = types.StringValue(hardenedImagesID)
	status, err := getHardenedImagesStatus(c, "", "")
	if err != nil {
		clearHardenedImagesStatus(&plan)
		return plan, true, err
	}
	if diags := flattenHardenedImagesStatus(&plan, status); diags.HasError() {
		clearHardenedImagesStatus(&plan)
		return plan, true, fmt.Errorf("invalid rollout report: %v", diags)
	}
	return plan, true, nil
}

func (r *hardenedImagesResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan hardenedImagesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, hardenedImagesOperationTimeout)
	resp.Diagnostics.Append(diags...)

	model, applied, err := r.apply(ctx, plan)
	if !applied {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, model.refreshedOptionals())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
	if err != nil {
		// The resource exists, so it is saved and marked as tainted.
		addAPIError(&resp.Diagnostics, err)
	}
}

func (r *hardenedImagesResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state hardenedImagesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	status, err := getHardenedImagesStatus(r.client(tenantString), "", "")
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	// handling case for cross-plane for singleton resource
	if state.ID.ValueString() != hardenedImagesID {
		resp.State.RemoveResource(ctx)
		return
	}
	excluded, d := loadExplicitEmpty(ctx, req.Private).refreshStringSet(ctx, "excluded_cluster_uids", state.ExcludedClusterUIDs, excludedClusterUIDs(status.Items))
	resp.Diagnostics.Append(d...)
	state.ExcludedClusterUIDs = excluded
	resp.Diagnostics.Append(flattenHardenedImagesStatus(&state, status)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *hardenedImagesResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state hardenedImagesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, hardenedImagesOperationTimeout)
	resp.Diagnostics.Append(diags...)

	// A failed update returns without saving, so Terraform keeps the prior state.
	model, _, err := r.apply(ctx, plan)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, model.refreshedOptionals())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Delete only removes the resource from state. Palette has no delete operation for hardened image
// propagation, and destroying this resource deliberately leaves the tenant exactly as it is: clusters
// that were opted out stay opted out. This differs from the other tenant singletons, which reset to the
// Palette defaults on destroy. Re-enroll a cluster by dropping it from excluded_cluster_uids and applying
// before destroying.
func (r *hardenedImagesResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

// ImportState imports the hardened images configuration of the tenant by tenant UID or organization name.
func (r *hardenedImagesResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	r.importTenantSingleton(ctx, req, resp, hardenedImagesID)
}

// refreshedOptionals are the optional attributes Read refreshes from Palette.
func (m hardenedImagesModel) refreshedOptionals() map[string]attr.Value {
	return map[string]attr.Value{"excluded_cluster_uids": m.ExcludedClusterUIDs}
}
