package spectrocloud

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &cloudAccountCustomResource{}
	_ resource.ResourceWithConfigure   = &cloudAccountCustomResource{}
	_ resource.ResourceWithImportState = &cloudAccountCustomResource{}
)

// NewCloudAccountCustomResource returns the spectrocloud_cloudaccount_custom resource.
func NewCloudAccountCustomResource() resource.Resource {
	return &cloudAccountCustomResource{}
}

type cloudAccountCustomResource struct {
	frameworkResource
}

type cloudAccountCustomResourceModel struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	Cloud                 types.String `tfsdk:"cloud"`
	Context               types.String `tfsdk:"context"`
	PrivateCloudGatewayID types.String `tfsdk:"private_cloud_gateway_id"`
	Credentials           types.Map    `tfsdk:"credentials"`
}

func (r *cloudAccountCustomResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudaccount_custom"
}

func (r *cloudAccountCustomResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	contextAttr := accountContextAttribute("The context of the custom cloud configuration. Allowed values are `project` or `tenant`. " +
		"Default value is `project`. " + PROJECT_NAME_NUANCE)
	contextAttr.PlanModifiers = []planmodifier.String{stringplanmodifier.RequiresReplace()}

	resp.Schema = schema.Schema{
		Description: "Resource for managing custom cloud accounts in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the cloud account.",
			},
			"cloud": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "The cloud provider name.",
			},
			"context": contextAttr,
			"private_cloud_gateway_id": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "ID of the private cloud gateway, which serves as the connection point to establish connectivity with the cloud infrastructure.",
			},
			"credentials": schema.MapAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Sensitive:   true,
				Description: "Map of credential key to credential value strings required for accessing the cloud.",
			},
		},
	}
}

func (r *cloudAccountCustomResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func (r *cloudAccountCustomResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan cloudAccountCustomResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	c := r.client(accountContext(plan.Context))
	cloudType := plan.Cloud.ValueString()

	// For custom cloud we need to validate that the cloud type is a custom one.
	if err := c.ValidateCustomCloudType(cloudType); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	account, err := customCloudAccountEntity(ctx, plan)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	uid, err := c.CreateAccountCustomCloud(account, cloudType)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *cloudAccountCustomResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state cloudAccountCustomResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	account, err := r.client(accountContext(state.Context)).GetCustomCloudAccount(state.ID.ValueString(), state.Cloud.ValueString())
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
	state.PrivateCloudGatewayID = types.StringValue(account.Metadata.Annotations[OverlordUID])
	state.Cloud = types.StringValue(account.Kind)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *cloudAccountCustomResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state cloudAccountCustomResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	account, err := customCloudAccountEntity(ctx, plan)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if err := r.client(accountContext(plan.Context)).UpdateAccountCustomCloud(state.ID.ValueString(), account, plan.Cloud.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *cloudAccountCustomResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state cloudAccountCustomResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	if err := r.client(accountContext(state.Context)).DeleteCloudAccountCustomCloud(state.ID.ValueString(), state.Cloud.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState imports by "id_or_name:scope:custom_cloud_name".
func (r *cloudAccountCustomResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	accountID, scope, customCloudName, err := parseCustomCloudImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("cloud"), customCloudName)...)
	importCloudAccountState(ctx, r.client(scope), customCloudName, accountID+":"+scope, resp)
}

func customCloudAccountEntity(ctx context.Context, plan cloudAccountCustomResourceModel) (*models.V1CustomAccountEntity, error) {
	// Credentials are required for create and update.
	if plan.Credentials.IsNull() || plan.Credentials.IsUnknown() {
		return nil, fmt.Errorf("credentials are required for custom cloud account operations")
	}
	credentials := map[string]string{}
	if diags := plan.Credentials.ElementsAs(ctx, &credentials, false); diags.HasError() {
		return nil, fmt.Errorf("credentials must be a map of string values")
	}
	if len(credentials) == 0 {
		return nil, fmt.Errorf("credentials cannot be empty - at least one credential key-value pair is required")
	}

	return &models.V1CustomAccountEntity{
		Metadata: &models.V1ObjectMetaInputEntity{
			Annotations: map[string]string{
				OverlordUID: plan.PrivateCloudGatewayID.ValueString(),
			},
			Name: plan.Name.ValueString(),
		},
		Spec: &models.V1CustomCloudAccount{
			Credentials: credentials,
		},
	}, nil
}
