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
	_ resource.Resource                = &cloudAccountMaasResource{}
	_ resource.ResourceWithConfigure   = &cloudAccountMaasResource{}
	_ resource.ResourceWithImportState = &cloudAccountMaasResource{}
)

// NewCloudAccountMaasResource returns the spectrocloud_cloudaccount_maas resource.
func NewCloudAccountMaasResource() resource.Resource {
	return &cloudAccountMaasResource{}
}

type cloudAccountMaasResource struct {
	frameworkResource
}

type cloudAccountMaasResourceModel struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	Context               types.String `tfsdk:"context"`
	PrivateCloudGatewayID types.String `tfsdk:"private_cloud_gateway_id"`
	MaasAPIEndpoint       types.String `tfsdk:"maas_api_endpoint"`
	MaasAPIKey            types.String `tfsdk:"maas_api_key"`
}

func (r *cloudAccountMaasResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudaccount_maas"
}

func (r *cloudAccountMaasResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Resource for managing MaaS cloud accounts in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Name of the MAAS cloud account.",
			},
			"context": accountContextAttribute("The context of the MAAS configuration. " +
				"Allowed values are `project` or `tenant`. Default value is `project`. " + PROJECT_NAME_NUANCE),
			"private_cloud_gateway_id": schema.StringAttribute{
				Required:    true,
				Description: "ID of the private cloud gateway that is used to connect to the MAAS cloud.",
			},
			"maas_api_endpoint": schema.StringAttribute{
				Required:    true,
				Description: "Endpoint of the MAAS API used to connect to the MAAS cloud, for example `http://maas:5240/MAAS`.",
			},
			"maas_api_key": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "API key that is used to connect to the MAAS cloud.",
			},
		},
	}
}

func (r *cloudAccountMaasResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func (r *cloudAccountMaasResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan cloudAccountMaasResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	uid, err := r.client(accountContext(plan.Context)).CreateCloudAccountMaas(maasAccountEntity("", plan))
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *cloudAccountMaasResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state cloudAccountMaasResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	account, err := r.client(accountContext(state.Context)).GetCloudAccountMaas(state.ID.ValueString())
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
	state.PrivateCloudGatewayID = types.StringValue(account.Metadata.Annotations[OverlordUID])
	if account.Spec != nil && account.Spec.APIEndpoint != nil {
		state.MaasAPIEndpoint = types.StringValue(*account.Spec.APIEndpoint)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *cloudAccountMaasResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state cloudAccountMaasResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	if err := r.client(accountContext(plan.Context)).UpdateCloudAccountMaas(maasAccountEntity(state.ID.ValueString(), plan)); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *cloudAccountMaasResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state cloudAccountMaasResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	if err := r.client(accountContext(state.Context)).DeleteCloudAccountMaas(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

func (r *cloudAccountMaasResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	scope, _, err := parseAccountImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	importCloudAccountState(ctx, r.client(scope), "maas", req.ID, resp)
}

func maasAccountEntity(uid string, plan cloudAccountMaasResourceModel) *models.V1MaasAccount {
	endpoint := plan.MaasAPIEndpoint.ValueString()
	key := plan.MaasAPIKey.ValueString()
	return &models.V1MaasAccount{
		Metadata: &models.V1ObjectMeta{
			Name:        plan.Name.ValueString(),
			Annotations: map[string]string{OverlordUID: plan.PrivateCloudGatewayID.ValueString()},
			UID:         uid,
		},
		Spec: &models.V1MaasCloudAccount{
			APIEndpoint: &endpoint,
			APIKey:      &key,
		},
	}
}
