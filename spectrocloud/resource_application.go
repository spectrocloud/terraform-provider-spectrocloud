package spectrocloud

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"

	spectypes "github.com/spectrocloud/terraform-provider-spectrocloud/types"
)

var (
	_ resource.Resource                = &applicationResource{}
	_ resource.ResourceWithConfigure   = &applicationResource{}
	_ resource.ResourceWithImportState = &applicationResource{}
)

const applicationOperationTimeout = 60 * time.Minute

// NewApplicationResource returns the spectrocloud_application resource.
func NewApplicationResource() resource.Resource {
	return &applicationResource{}
}

type applicationResource struct {
	frameworkResource
}

type applicationModel struct {
	ID                    types.String   `tfsdk:"id"`
	Name                  types.String   `tfsdk:"name"`
	Tags                  types.Set      `tfsdk:"tags"`
	ApplicationProfileUID types.String   `tfsdk:"application_profile_uid"`
	Config                types.List     `tfsdk:"config"`
	Timeouts              timeouts.Value `tfsdk:"timeouts"`
}

type applicationConfigModel struct {
	ClusterUID      types.String `tfsdk:"cluster_uid"`
	ClusterGroupUID types.String `tfsdk:"cluster_group_uid"`
	ClusterContext  types.String `tfsdk:"cluster_context"`
	ClusterName     types.String `tfsdk:"cluster_name"`
	Limits          types.List   `tfsdk:"limits"`
}

type applicationLimitsModel struct {
	CPU     types.Int64 `tfsdk:"cpu"`
	Memory  types.Int64 `tfsdk:"memory"`
	Storage types.Int64 `tfsdk:"storage"`
}

var (
	applicationLimitsAttrTypes = map[string]attr.Type{
		"cpu":     types.Int64Type,
		"memory":  types.Int64Type,
		"storage": types.Int64Type,
	}
	applicationConfigAttrTypes = map[string]attr.Type{
		"cluster_uid":       types.StringType,
		"cluster_group_uid": types.StringType,
		"cluster_context":   types.StringType,
		"cluster_name":      types.StringType,
		"limits":            types.ListType{ElemType: types.ObjectType{AttrTypes: applicationLimitsAttrTypes}},
	}
)

var errApplicationTarget = errors.New("config block should have either 'cluster_uid' or 'cluster_group_uid' attributes specified")

func (r *applicationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_application"
}

func (r *applicationResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "Resource for managing applications deployed through Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the application being created.",
			},
			"tags": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "A set of tags to associate with the application for easier identification and categorization.",
			},
			"application_profile_uid": schema.StringAttribute{
				Required:    true,
				Description: "The unique identifier (UID) of the application profile to use for this application.",
			},
		},
		Blocks: map[string]schema.Block{
			"config": schema.ListNestedBlock{
				Description: "The configuration block for specifying cluster and resource limits for the application.",
				Validators:  atMostOne(),
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"cluster_uid": schema.StringAttribute{
							Optional:    true,
							Description: "The unique identifier (UID) of the target cluster. Either `cluster_uid` or `cluster_group_uid` can be provided.",
						},
						"cluster_group_uid": schema.StringAttribute{
							Optional:    true,
							Description: "The unique identifier (UID) of the cluster group. Either `cluster_uid` or `cluster_group_uid` can be provided.",
						},
						"cluster_context": schema.StringAttribute{
							Required:    true,
							Description: "The context for the cluster,  Either `tenant` or `project` can be provided.",
						},
						"cluster_name": schema.StringAttribute{
							Optional:    true,
							Description: "An optional name for the target cluster.",
						},
					},
					Blocks: map[string]schema.Block{
						"limits": schema.ListNestedBlock{
							Description: "Optional resource limits for the application, including CPU, memory, and storage constraints.",
							NestedObject: schema.NestedBlockObject{
								Attributes: map[string]schema.Attribute{
									"cpu": schema.Int64Attribute{
										Optional:    true,
										Description: "The CPU allocation for the application, specified in integer values.",
									},
									"memory": schema.Int64Attribute{
										Optional:    true,
										Description: "The memory allocation for the application, specified in megabytes.",
									},
									"storage": schema.Int64Attribute{
										Optional:    true,
										Description: "The storage allocation for the application, specified in gigabytes.",
									},
								},
							},
						},
					},
				},
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *applicationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func (r *applicationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan applicationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	timeout, diags := plan.Timeouts.Create(ctx, applicationOperationTimeout)
	resp.Diagnostics.Append(diags...)

	config, ok, diags := firstElement[applicationConfigModel](ctx, plan.Config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !ok {
		resp.Diagnostics.AddError(errApplicationTarget.Error(), "")
		return
	}

	c := r.client(config.ClusterContext.ValueString())
	labels, diags := tagsFromSet(ctx, plan.Tags)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var uid string
	var err error
	if config.ClusterUID.ValueString() == "" {
		if config.ClusterGroupUID.ValueString() == "" {
			resp.Diagnostics.AddError(errApplicationTarget.Error(), "")
			return
		}
		entity, d := toAppDeploymentClusterGroupEntity(ctx, plan, config, labels)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		uid, err = c.CreateApplicationWithNewSandboxCluster(entity)
	} else {
		uid, err = c.CreateApplicationWithExistingSandboxCluster(toAppDeploymentVirtualClusterEntity(plan, config, labels))
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	plan.ID = types.StringValue(uid)
	// The application exists from here on: when waiting for it fails, it is saved
	// in the state (tainted), as it was with SDK v2.
	if err := waitForApplication(ctx, c, uid, timeout); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *applicationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state applicationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	config, _, diags := firstElement[applicationConfigModel](ctx, state.Config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resourceContext := "project"
	if config.ClusterContext.ValueString() != "" {
		resourceContext = config.ClusterContext.ValueString()
	}

	app, foundIn, err := r.getApplicationInEitherContext(state.ID.ValueString(), resourceContext)
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	if app == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(flattenApplication(ctx, &state, app, foundIn)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// getApplicationInEitherContext looks for the application in the given context and,
// when that fails, in the other one. It returns the context the application was found in.
func (r *applicationResource) getApplicationInEitherContext(id, resourceContext string) (*models.V1AppDeployment, string, error) {
	app, err := r.client(resourceContext).GetApplication(id)
	if err == nil {
		return app, resourceContext, nil
	}
	other := "project"
	if resourceContext == "project" {
		other = "tenant"
	}
	app, otherErr := r.client(other).GetApplication(id)
	if otherErr == nil && app != nil {
		return app, other, nil
	}
	return nil, "", otherErr
}

// flattenApplication refreshes the state from the application. The resource limits are not
// returned by the API, so they are kept from the state.
func flattenApplication(ctx context.Context, state *applicationModel, app *models.V1AppDeployment, resourceContext string) diag.Diagnostics {
	var diags diag.Diagnostics
	if app.Metadata != nil {
		state.Name = types.StringValue(app.Metadata.Name)
		tags, d := tagsToSet(ctx, app.Metadata.Labels, state.Tags)
		diags.Append(d...)
		state.Tags = tags
	}
	if app.Spec == nil {
		return diags
	}
	if app.Spec.Profile != nil && app.Spec.Profile.Metadata != nil {
		state.ApplicationProfileUID = types.StringValue(app.Spec.Profile.Metadata.UID)
	}
	if app.Spec.Config != nil && app.Spec.Config.Target != nil {
		prior, _, d := firstElement[applicationConfigModel](ctx, state.Config)
		diags.Append(d...)
		target := app.Spec.Config.Target
		config := applicationConfigModel{
			ClusterUID:      prior.ClusterUID,
			ClusterGroupUID: prior.ClusterGroupUID,
			ClusterContext:  types.StringValue(resourceContext),
			ClusterName:     prior.ClusterName,
			Limits:          prior.Limits,
		}
		if config.Limits.IsNull() || config.Limits.IsUnknown() {
			config.Limits, d = listOf(ctx, applicationLimitsAttrTypes, []applicationLimitsModel{})
			diags.Append(d...)
		}
		if ref := target.ClusterRef; ref != nil {
			if ref.UID != "" {
				config.ClusterUID = types.StringValue(ref.UID)
			}
			if ref.Name != "" {
				config.ClusterName = types.StringValue(ref.Name)
			}
		}
		if env := target.EnvRef; env != nil && env.UID != "" {
			config.ClusterGroupUID = types.StringValue(env.UID)
		}
		list, d := listOf(ctx, applicationConfigAttrTypes, []applicationConfigModel{config})
		diags.Append(d...)
		state.Config = list
	}
	return diags
}

// Update only supports a change of the target cluster, as SDK v2 did, and even that failed
// there: the application cannot be moved to another cluster. Changes to the other attributes
// are saved in the state without calling Palette.
func (r *applicationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state applicationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, applicationOperationTimeout)
	resp.Diagnostics.Append(diags...)

	planConfig, _, diags := firstElement[applicationConfigModel](ctx, plan.Config)
	resp.Diagnostics.Append(diags...)
	stateConfig, _, diags := firstElement[applicationConfigModel](ctx, state.Config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if planConfig.ClusterUID.ValueString() != "" && planConfig.ClusterUID.ValueString() != stateConfig.ClusterUID.ValueString() {
		resp.Diagnostics.AddError(
			"Application cannot be moved to another cluster",
			"Changing `config.cluster_uid` of an existing application is not supported. Destroy and recreate the application instead.",
		)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *applicationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state applicationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, applicationOperationTimeout)
	resp.Diagnostics.Append(diags...)

	config, _, diags := firstElement[applicationConfigModel](ctx, state.Config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client(config.ClusterContext.ValueString()).DeleteApplication(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState accepts the UID or the name of the application, which is looked up in the
// project and then in the tenant context.
func (r *applicationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	idOrName := req.ID
	if idOrName == "" {
		resp.Diagnostics.AddError("application ID or name is required for import", "")
		return
	}

	for _, resourceContext := range []string{"project", "tenant"} {
		c := r.client(resourceContext)

		// 1) Try as UID
		app, err := c.GetApplication(idOrName)
		if err != nil || app == nil {
			// 2) Try as name via search
			app, err = getApplicationByName(c, idOrName)
			if err != nil {
				continue
			}
		}
		if app == nil || app.Metadata == nil {
			continue
		}
		resp.Diagnostics.Append(setApplicationImportState(ctx, resp, app, resourceContext)...)
		return
	}
	resp.Diagnostics.AddError(fmt.Sprintf("application %q not found in project or tenant context", idOrName), "")
}

func setApplicationImportState(ctx context.Context, resp *resource.ImportStateResponse, app *models.V1AppDeployment, resourceContext string) diag.Diagnostics {
	var diags diag.Diagnostics
	diags.Append(resp.State.SetAttribute(ctx, path.Root("id"), app.Metadata.UID)...)
	diags.Append(resp.State.SetAttribute(ctx, path.Root("name"), app.Metadata.Name)...)
	if app.Spec != nil && app.Spec.Profile != nil && app.Spec.Profile.Metadata != nil {
		diags.Append(resp.State.SetAttribute(ctx, path.Root("application_profile_uid"), app.Spec.Profile.Metadata.UID)...)
	}
	if app.Spec != nil && app.Spec.Config != nil && app.Spec.Config.Target != nil {
		// Terraform reads the application after this, which completes the config.
		limits, d := listOf(ctx, applicationLimitsAttrTypes, []applicationLimitsModel{})
		diags.Append(d...)
		list, d := listOf(ctx, applicationConfigAttrTypes, []applicationConfigModel{{
			ClusterUID:      types.StringNull(),
			ClusterGroupUID: types.StringNull(),
			ClusterContext:  types.StringValue(resourceContext),
			ClusterName:     types.StringNull(),
			Limits:          limits,
		}})
		diags.Append(d...)
		diags.Append(resp.State.SetAttribute(ctx, path.Root("config"), list)...)
	}
	return diags
}

// getApplicationByName finds an application by its exact name.
func getApplicationByName(c *client.V1Client, name string) (*models.V1AppDeployment, error) {
	ignoreCase := false
	summaries, err := c.SearchAppDeploymentSummaries(
		&models.V1AppDeploymentFilterSpec{
			AppDeploymentName: &models.V1FilterString{
				Eq:         &name,
				IgnoreCase: &ignoreCase,
			},
		},
		nil,
	)
	if err != nil {
		return nil, err
	}

	var uid string
	for _, s := range summaries {
		if s != nil && s.Metadata != nil && s.Metadata.Name == name {
			if uid != "" {
				return nil, fmt.Errorf("multiple applications found with name %q; use UID to import instead", name)
			}
			uid = s.Metadata.UID
		}
	}

	if uid == "" {
		return nil, nil
	}
	return c.GetApplication(uid)
}

// toAppDeploymentClusterGroupEntity is the request to deploy the application in a new sandbox cluster.
func toAppDeploymentClusterGroupEntity(ctx context.Context, plan applicationModel, config applicationConfigModel, labels map[string]string) (*models.V1AppDeploymentClusterGroupEntity, diag.Diagnostics) {
	limits, diags := toAppDeploymentTargetClusterLimits(ctx, config.Limits)
	return &models.V1AppDeploymentClusterGroupEntity{
		Metadata: &models.V1ObjectMetaInputEntity{
			Name:   plan.Name.ValueString(),
			Labels: labels,
		},
		Spec: &models.V1AppDeploymentClusterGroupSpec{
			Config: &models.V1AppDeploymentClusterGroupConfigEntity{
				TargetSpec: &models.V1AppDeploymentClusterGroupTargetSpec{
					ClusterGroupUID: spectypes.Ptr(config.ClusterGroupUID.ValueString()),
					ClusterLimits:   limits,
					ClusterName:     spectypes.Ptr(config.ClusterName.ValueString()),
				},
			},
			Profile: &models.V1AppDeploymentProfileEntity{
				AppProfileUID: spectypes.Ptr(plan.ApplicationProfileUID.ValueString()),
			},
		},
	}, diags
}

func toAppDeploymentTargetClusterLimits(ctx context.Context, list types.List) (*models.V1AppDeploymentTargetClusterLimits, diag.Diagnostics) {
	limits, ok, diags := firstElement[applicationLimitsModel](ctx, list)
	if !ok {
		return &models.V1AppDeploymentTargetClusterLimits{}, diags
	}
	return &models.V1AppDeploymentTargetClusterLimits{
		CPU:        SafeInt32(int(limits.CPU.ValueInt64())),
		MemoryMiB:  SafeInt32(int(limits.Memory.ValueInt64())),
		StorageGiB: SafeInt32(int(limits.Storage.ValueInt64())),
	}, diags
}

// toAppDeploymentVirtualClusterEntity is the request to deploy the application in an existing sandbox cluster.
func toAppDeploymentVirtualClusterEntity(plan applicationModel, config applicationConfigModel, labels map[string]string) *models.V1AppDeploymentVirtualClusterEntity {
	return &models.V1AppDeploymentVirtualClusterEntity{
		Metadata: &models.V1ObjectMetaInputEntity{
			Name:   plan.Name.ValueString(),
			Labels: labels,
		},
		Spec: &models.V1AppDeploymentVirtualClusterSpec{
			Config: &models.V1AppDeploymentVirtualClusterConfigEntity{
				TargetSpec: &models.V1AppDeploymentVirtualClusterTargetSpec{
					ClusterUID: spectypes.Ptr(config.ClusterUID.ValueString()),
				},
			},
			Profile: &models.V1AppDeploymentProfileEntity{
				AppProfileUID: spectypes.Ptr(plan.ApplicationProfileUID.ValueString()),
			},
		},
	}
}
