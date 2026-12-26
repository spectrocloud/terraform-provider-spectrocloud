package spectrocloud

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/terraform-provider-spectrocloud/spectrocloud/constants"
)

var (
	_ resource.Resource                = &developerSettingResource{}
	_ resource.ResourceWithConfigure   = &developerSettingResource{}
	_ resource.ResourceWithImportState = &developerSettingResource{}
)

const (
	developerSettingID               = "default-dev-setting-id"
	developerSettingOperationTimeout = 10 * time.Minute

	defaultDeveloperCPU            = 12
	defaultDeveloperMemory         = 16
	defaultDeveloperStorage        = 20
	defaultDeveloperVirtualCluster = 2
)

// NewDeveloperSettingResource returns the spectrocloud_developer_setting resource.
func NewDeveloperSettingResource() resource.Resource {
	return &developerSettingResource{}
}

type developerSettingResource struct {
	frameworkResource
}

type developerSettingModel struct {
	ID                     types.String   `tfsdk:"id"`
	VirtualClustersLimit   types.Int64    `tfsdk:"virtual_clusters_limit"`
	CPU                    types.Int64    `tfsdk:"cpu"`
	Memory                 types.Int64    `tfsdk:"memory"`
	Storage                types.Int64    `tfsdk:"storage"`
	HideSystemClusterGroup types.Bool     `tfsdk:"hide_system_cluster_group"`
	Timeouts               timeouts.Value `tfsdk:"timeouts"`
}

func (r *developerSettingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_developer_setting"
}

func (r *developerSettingResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "Resource for managing tenant-level developer quota settings in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"virtual_clusters_limit": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(defaultDeveloperVirtualCluster),
				Validators:  []validator.Int64{int64validator.Between(1, 1000)},
				Description: "Specifies the number of virtual clusters to be created.",
			},
			"cpu": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(defaultDeveloperCPU),
				Validators:  []validator.Int64{int64validator.Between(4, 1000)},
				Description: "Defines the number of CPU cores allocated to the cluster.",
			},
			"memory": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(defaultDeveloperMemory),
				Validators:  []validator.Int64{int64validator.Between(4, 1000)},
				Description: "Specifies the amount of memory (in GiB) allocated to the cluster.",
			},
			"storage": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(defaultDeveloperStorage),
				Validators:  []validator.Int64{int64validator.Between(2, 100000)},
				Description: "Defines the storage capacity (in GiB) allocated to the cluster.",
			},
			"hide_system_cluster_group": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "If set to `true`, hides the system cluster.",
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *developerSettingResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func toDeveloperSetting(m developerSettingModel) (*models.V1DeveloperCredit, *models.V1TenantEnableClusterGroup) {
	cpu, memory, storage, limit := m.CPU.ValueInt64(), m.Memory.ValueInt64(), m.Storage.ValueInt64(), m.VirtualClustersLimit.ValueInt64()

	// Check bounds for int32 conversion
	if cpu > constants.Int32MaxValue || memory > constants.Int32MaxValue || storage > constants.Int32MaxValue || limit > constants.Int32MaxValue {
		// Return default values if any value is out of range
		return toDeveloperSettingDefault()
	}
	return &models.V1DeveloperCredit{
		CPU:                  SafeInt32(int(cpu)),
		MemoryGiB:            SafeInt32(int(memory)),
		StorageGiB:           SafeInt32(int(storage)),
		VirtualClustersLimit: SafeInt32(int(limit)),
	}, &models.V1TenantEnableClusterGroup{
		HideSystemClusterGroups: m.HideSystemClusterGroup.ValueBool(),
	}
}

func toDeveloperSettingDefault() (*models.V1DeveloperCredit, *models.V1TenantEnableClusterGroup) {
	return &models.V1DeveloperCredit{
		CPU:                  defaultDeveloperCPU,
		MemoryGiB:            defaultDeveloperMemory,
		StorageGiB:           defaultDeveloperStorage,
		VirtualClustersLimit: defaultDeveloperVirtualCluster,
	}, &models.V1TenantEnableClusterGroup{
		HideSystemClusterGroups: false,
	}
}

func flattenDeveloperSetting(m *developerSettingModel, devSetting *models.V1DeveloperCredit, sysClusterGroupPref *models.V1TenantEnableClusterGroup) {
	m.VirtualClustersLimit = types.Int64Value(int64(devSetting.VirtualClustersLimit))
	m.CPU = types.Int64Value(int64(devSetting.CPU))
	m.Memory = types.Int64Value(int64(devSetting.MemoryGiB))
	m.Storage = types.Int64Value(int64(devSetting.StorageGiB))
	m.HideSystemClusterGroup = types.BoolValue(sysClusterGroupPref.HideSystemClusterGroups)
}

// apply writes the settings to Palette. Developer settings cannot be created: it is always an update.
func (r *developerSettingResource) apply(devSettings *models.V1DeveloperCredit, sysClusterGroupPref *models.V1TenantEnableClusterGroup) error {
	c := r.client(tenantString)
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		return err
	}
	if err := c.UpdateDeveloperSetting(tenantUID, devSettings); err != nil {
		return err
	}
	return c.UpdateSystemClusterGroupPreference(tenantUID, sysClusterGroupPref)
}

func (r *developerSettingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan developerSettingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, developerSettingOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.apply(toDeveloperSetting(plan)); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(developerSettingID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *developerSettingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state developerSettingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	c := r.client(tenantString)
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	devSettings, err := c.GetDeveloperSetting(tenantUID)
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	sysClusterGroupPref, err := c.GetSystemClusterGroupPreference(tenantUID)
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	// handling case for cross-plane for singleton resource
	if state.ID.ValueString() != developerSettingID {
		resp.State.RemoveResource(ctx)
		return
	}
	flattenDeveloperSetting(&state, devSettings, sysClusterGroupPref)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *developerSettingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state developerSettingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, developerSettingOperationTimeout)
	resp.Diagnostics.Append(diags...)

	// A failed update returns without saving, so Terraform keeps the prior state.
	if err := r.apply(toDeveloperSetting(plan)); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete resets the settings to the defaults, since the base developer setting cannot be deleted.
func (r *developerSettingResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state developerSettingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, developerSettingOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.apply(toDeveloperSettingDefault()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState imports the developer settings of the tenant by tenant UID or organization name.
func (r *developerSettingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	r.importTenantSingleton(ctx, req, resp, developerSettingID)
}
