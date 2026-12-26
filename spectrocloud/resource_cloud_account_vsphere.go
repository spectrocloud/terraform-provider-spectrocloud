package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &cloudAccountVsphereResource{}
	_ resource.ResourceWithConfigure   = &cloudAccountVsphereResource{}
	_ resource.ResourceWithImportState = &cloudAccountVsphereResource{}
)

// NewCloudAccountVsphereResource returns the spectrocloud_cloudaccount_vsphere resource.
func NewCloudAccountVsphereResource() resource.Resource {
	return &cloudAccountVsphereResource{}
}

type cloudAccountVsphereResource struct {
	frameworkResource
}

type cloudAccountVsphereResourceModel struct {
	ID                         types.String `tfsdk:"id"`
	Name                       types.String `tfsdk:"name"`
	Context                    types.String `tfsdk:"context"`
	PrivateCloudGatewayID      types.String `tfsdk:"private_cloud_gateway_id"`
	VsphereVcenter             types.String `tfsdk:"vsphere_vcenter"`
	VsphereUsername            types.String `tfsdk:"vsphere_username"`
	VspherePassword            types.String `tfsdk:"vsphere_password"`
	VsphereIgnoreInsecureError types.Bool   `tfsdk:"vsphere_ignore_insecure_error"`
}

func (r *cloudAccountVsphereResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudaccount_vsphere"
}

func (r *cloudAccountVsphereResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A resource to manage a vSphere cloud account in Palette.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Name of the cloud account. This name is used to identify the cloud account in the Spectro Cloud UI.",
			},
			"context": accountContextAttribute("Context of the cloud account. Allowed values are `project` or `tenant`. " +
				"Default value is `project`. " + PROJECT_NAME_NUANCE),
			"private_cloud_gateway_id": schema.StringAttribute{
				Required:    true,
				Description: "ID of the private cloud gateway. This is the ID of the private cloud gateway that is used to connect to the vSphere cloud.",
			},
			"vsphere_vcenter": schema.StringAttribute{
				Required:    true,
				Description: "vCenter server address. This is the address of the vCenter server that is used to connect to the vSphere cloud.",
			},
			"vsphere_username": schema.StringAttribute{
				Required:    true,
				Description: "Username of the vSphere cloud. This is the username of the vSphere cloud that is used to connect to the vSphere cloud.",
			},
			"vsphere_password": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "Password of the vSphere cloud. This is the password of the vSphere cloud that is used to connect to the vSphere cloud.",
			},
			// SDK v2 stored the zero value (false) in state for this attribute when it was
			// not configured. Defaulting it to false keeps that state free of a diff.
			"vsphere_ignore_insecure_error": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Ignore insecure error. This is a boolean value that indicates whether to ignore the insecure error or not. If not specified, the default value is false.",
			},
		},
	}
}

func (r *cloudAccountVsphereResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func (r *cloudAccountVsphereResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan cloudAccountVsphereResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	uid, err := r.client(accountContext(plan.Context)).CreateCloudAccountVsphere(vsphereAccountEntity("", plan))
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *cloudAccountVsphereResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state cloudAccountVsphereResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	account, err := r.client(accountContext(state.Context)).GetCloudAccountVsphere(state.ID.ValueString())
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
	if account.Spec != nil {
		if account.Spec.VcenterServer != nil {
			state.VsphereVcenter = types.StringValue(*account.Spec.VcenterServer)
		}
		if account.Spec.Username != nil {
			state.VsphereUsername = types.StringValue(*account.Spec.Username)
		}
		state.VsphereIgnoreInsecureError = types.BoolValue(account.Spec.Insecure)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *cloudAccountVsphereResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state cloudAccountVsphereResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	if err := r.client(accountContext(plan.Context)).UpdateCloudAccountVsphere(vsphereAccountEntity(state.ID.ValueString(), plan)); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *cloudAccountVsphereResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state cloudAccountVsphereResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	if err := r.client(accountContext(state.Context)).DeleteCloudAccountVsphere(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

func (r *cloudAccountVsphereResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	scope, _, err := parseAccountImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	importCloudAccountState(ctx, r.client(scope), "vsphere", req.ID, resp)
}

func vsphereAccountEntity(uid string, plan cloudAccountVsphereResourceModel) *models.V1VsphereAccount {
	vcenter, username, password := plan.VsphereVcenter.ValueString(), plan.VsphereUsername.ValueString(), plan.VspherePassword.ValueString()
	return &models.V1VsphereAccount{
		Metadata: &models.V1ObjectMeta{
			Name: plan.Name.ValueString(),
			Annotations: map[string]string{
				"scope":     plan.Context.ValueString(),
				OverlordUID: plan.PrivateCloudGatewayID.ValueString(),
			},
			UID: uid,
		},
		Spec: &models.V1VsphereCloudAccount{
			VcenterServer: &vcenter,
			Username:      &username,
			Password:      &password,
			Insecure:      plan.VsphereIgnoreInsecureError.ValueBool(),
		},
	}
}
