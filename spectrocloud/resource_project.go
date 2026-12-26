package spectrocloud

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &projectResource{}
	_ resource.ResourceWithConfigure   = &projectResource{}
	_ resource.ResourceWithImportState = &projectResource{}
)

const projectOperationTimeout = 10 * time.Minute

// NewProjectResource returns the spectrocloud_project resource.
func NewProjectResource() resource.Resource {
	return &projectResource{}
}

type projectResource struct {
	frameworkResource
}

type projectResourceModel struct {
	ID          types.String   `tfsdk:"id"`
	Name        types.String   `tfsdk:"name"`
	Tags        types.Set      `tfsdk:"tags"`
	Description types.String   `tfsdk:"description"`
	Timeouts    timeouts.Value `tfsdk:"timeouts"`
}

func (r *projectResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (r *projectResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2. This resource never had a state upgrader,
		// so state written by any earlier release is at this version already.
		Version:     2,
		Description: "Create and manage projects in Palette.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the project.",
			},
			"tags": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Set of tag strings to assign to the project.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "The description of the project.",
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *projectResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func (r *projectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan projectResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	// The Palette client takes no context, so a timeout cannot cancel the call; as with
	// SDK v2 it is only checked here, so that an unparsable value is reported.
	_, diags := plan.Timeouts.Create(ctx, projectOperationTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	entity, diags := projectEntity(ctx, "", plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	uid, err := r.client("").CreateProject(entity)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	// As with SDK v2, the state after create is the plan plus the id; it is not read back.
	plan.ID = types.StringValue(uid)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *projectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state projectResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	project, err := r.client("").GetProject(state.ID.ValueString())
	if err != nil {
		if herr.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if project == nil {
		// Deleted outside Terraform: it will be planned for creation again.
		resp.State.RemoveResource(ctx)
		return
	}

	state.Name = types.StringValue(project.Metadata.Name)
	if description, found := project.Metadata.Annotations["description"]; found {
		state.Description = types.StringValue(description)
	}
	tags, diags := tagsToSet(ctx, project.Metadata.Labels, state.Tags)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Tags = tags
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *projectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state projectResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, projectOperationTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	entity, diags := projectEntity(ctx, state.ID.ValueString(), plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client("").UpdateProject(state.ID.ValueString(), entity); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *projectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state projectResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, projectOperationTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client("").DeleteProject(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState accepts the UID or the name of a project.
func (r *projectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client("")

	importID := req.ID
	if importID == "" {
		resp.Diagnostics.AddError("project import ID or name is required", "")
		return
	}

	// Try the UID first, then the name.
	project, err := c.GetProject(importID)
	switch {
	case err == nil && project != nil:
		// importID is the UID.
	case err == nil:
		resp.Diagnostics.AddError(fmt.Sprintf("project '%s' not found", importID), "")
		return
	case !herr.IsNotFound(err):
		resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve project '%s': %s", importID, err), "")
		return
	default:
		uid, nameErr := c.GetProjectUID(importID)
		if nameErr != nil {
			resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve project by name or id '%s': %s", importID, nameErr), "")
			return
		}
		if uid == "" {
			resp.Diagnostics.AddError(fmt.Sprintf("project '%s' not found", importID), "")
			return
		}
		importID = uid
	}

	// Terraform reads the project after this, to fill in the rest of the state.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), importID)...)
}

// projectEntity builds the API body for a project from the plan.
func projectEntity(ctx context.Context, uid string, plan projectResourceModel) (*models.V1ProjectEntity, diag.Diagnostics) {
	labels, diags := tagsFromSet(ctx, plan.Tags)
	annotations := make(map[string]string)
	if description := plan.Description.ValueString(); len(description) > 0 {
		annotations["description"] = description
	}
	return &models.V1ProjectEntity{
		Metadata: &models.V1ObjectMeta{
			Name:        plan.Name.ValueString(),
			UID:         uid,
			Labels:      labels,
			Annotations: annotations,
		},
	}, diags
}
