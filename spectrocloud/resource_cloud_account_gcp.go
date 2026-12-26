package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &cloudAccountGcpResource{}
	_ resource.ResourceWithConfigure   = &cloudAccountGcpResource{}
	_ resource.ResourceWithImportState = &cloudAccountGcpResource{}
)

// NewCloudAccountGcpResource returns the spectrocloud_cloudaccount_gcp resource.
func NewCloudAccountGcpResource() resource.Resource {
	return &cloudAccountGcpResource{}
}

type cloudAccountGcpResource struct {
	frameworkResource
}

type cloudAccountGcpResourceModel struct {
	ID                 types.String `tfsdk:"id"`
	Name               types.String `tfsdk:"name"`
	Context            types.String `tfsdk:"context"`
	GcpJSONCredentials types.String `tfsdk:"gcp_json_credentials"`
}

func (r *cloudAccountGcpResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudaccount_gcp"
}

func (r *cloudAccountGcpResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Resource for managing GCP cloud account credentials in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the GCP account.",
			},
			"context": accountContextAttribute("The context of the GCP configuration. " +
				"Allowed values are `project` or `tenant`. Default value is `project`. " + PROJECT_NAME_NUANCE),
			"gcp_json_credentials": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The GCP credentials in JSON format. These credentials are required to authenticate and manage.",
			},
		},
	}
}

func (r *cloudAccountGcpResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func (r *cloudAccountGcpResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan cloudAccountGcpResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	uid, err := r.client(accountContext(plan.Context)).CreateCloudAccountGcp(gcpAccountEntity("", plan))
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *cloudAccountGcpResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state cloudAccountGcpResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	account, err := r.client(accountContext(state.Context)).GetCloudAccountGcp(state.ID.ValueString())
	if err != nil {
		if herr.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if account == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	state.Name = types.StringValue(account.Metadata.Name)
	if scope, ok := account.Metadata.Annotations["scope"]; ok {
		state.Context = types.StringValue(scope)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *cloudAccountGcpResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state cloudAccountGcpResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	if err := r.client(accountContext(plan.Context)).UpdateCloudAccountGcp(gcpAccountEntity(state.ID.ValueString(), plan)); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *cloudAccountGcpResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state cloudAccountGcpResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	if err := r.client(accountContext(state.Context)).DeleteCloudAccountGcp(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

func (r *cloudAccountGcpResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	// The import ID carries the scope, which selects the client; it is "id_or_name:scope".
	scope, _, err := parseAccountImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	importCloudAccountState(ctx, r.client(scope), "gcp", req.ID, resp)
}

func gcpAccountEntity(uid string, plan cloudAccountGcpResourceModel) *models.V1GcpAccountEntity {
	return &models.V1GcpAccountEntity{
		Metadata: &models.V1ObjectMeta{
			Name: plan.Name.ValueString(),
			UID:  uid,
		},
		Spec: &models.V1GcpAccountEntitySpec{
			JSONCredentials: plan.GcpJSONCredentials.ValueString(),
		},
	}
}
