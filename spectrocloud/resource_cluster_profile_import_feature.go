package spectrocloud

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource              = &clusterProfileImportResource{}
	_ resource.ResourceWithConfigure = &clusterProfileImportResource{}
)

// NewClusterProfileImportResource returns the spectrocloud_cluster_profile_import resource.
func NewClusterProfileImportResource() resource.Resource {
	return &clusterProfileImportResource{}
}

type clusterProfileImportResource struct {
	frameworkResource
}

type clusterProfileImportModel struct {
	ID         types.String `tfsdk:"id"`
	ImportFile types.String `tfsdk:"import_file"`
	Context    types.String `tfsdk:"context"`
}

func (r *clusterProfileImportResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster_profile_import"
}

func (r *clusterProfileImportResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// SDK v2 had schema version 0.
		Version:     0,
		Description: "Resource for importing a cluster profile definition from a local file into Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			// An update imports the file again, which gives the profile a new id, so unlike
			// the id of the other resources this one is not kept from the state.
			"id": schema.StringAttribute{
				Optional: true,
				Computed: true,
			},
			"import_file": schema.StringAttribute{
				Required:    true,
				Description: "Absolute path to the cluster profile import file on the local filesystem.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString("project"),
				Validators: []validator.String{stringvalidator.OneOf("", "project", "tenant", "system")},
				Description: "Allowed values are `project`, `tenant` or `system`. " +
					"Defaults to `project`. " + PROJECT_NAME_NUANCE,
			},
		},
	}
}

func (r *clusterProfileImportResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func (r *clusterProfileImportResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan clusterProfileImportModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client(plan.Context.ValueString())

	importFile, err := openClusterProfileImportFile(plan.ImportFile.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	defer func() { _ = importFile.Close() }()
	uid, err := c.CreateClusterProfileImport(importFile)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read only checks that the profile still exists: the state holds the name of the file, not the
// content of the profile.
func (r *clusterProfileImportResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state clusterProfileImportModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client(state.Context.ValueString())

	if _, err := c.ClusterProfileExport(state.ID.ValueString()); err != nil {
		resourceReadFailed(ctx, resp, err)
	}
}

// Update deletes the profile and imports the file again.
func (r *clusterProfileImportResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state clusterProfileImportModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client(plan.Context.ValueString())

	importFile, err := openClusterProfileImportFile(plan.ImportFile.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	defer func() { _ = importFile.Close() }()
	if err := c.DeleteClusterProfile(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	uid, err := c.CreateClusterProfileImport(importFile)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *clusterProfileImportResource) Delete(_ context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state clusterProfileImportModel
	resp.Diagnostics.Append(req.State.Get(context.Background(), &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	if err := r.client(state.Context.ValueString()).DeleteClusterProfile(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

func openClusterProfileImportFile(importFilePath string) (*os.File, error) {
	// Validate file path to prevent directory traversal attacks
	if !isValidFilePath(importFilePath) {
		return nil, fmt.Errorf("invalid file path: %s", importFilePath)
	}
	// #nosec G304
	importFile, err := os.Open(importFilePath)
	if err != nil {
		return nil, fmt.Errorf("error opening import file: %s", err)
	}
	return importFile, nil
}

// isValidFilePath checks if the file path is safe and doesn't contain directory traversal attempts
func isValidFilePath(filePath string) bool {
	// Check for directory traversal patterns
	if strings.Contains(filePath, "..") || strings.Contains(filePath, "//") {
		return false
	}

	// Ensure the path is absolute or relative to current directory
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		return false
	}

	// Check if the resolved path is within the current working directory
	cwd, err := os.Getwd()
	if err != nil {
		return false
	}

	return strings.HasPrefix(absPath, cwd)
}
