package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &cloudAccountApacheCloudStackResource{}
	_ resource.ResourceWithConfigure   = &cloudAccountApacheCloudStackResource{}
	_ resource.ResourceWithImportState = &cloudAccountApacheCloudStackResource{}
)

// NewCloudAccountApacheCloudStackResource returns the spectrocloud_cloudaccount_apache_cloudstack resource.
func NewCloudAccountApacheCloudStackResource() resource.Resource {
	return &cloudAccountApacheCloudStackResource{}
}

type cloudAccountApacheCloudStackResource struct {
	frameworkResource
}

type cloudAccountApacheCloudStackResourceModel struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	Context               types.String `tfsdk:"context"`
	PrivateCloudGatewayID types.String `tfsdk:"private_cloud_gateway_id"`
	APIURL                types.String `tfsdk:"api_url"`
	APIKey                types.String `tfsdk:"api_key"`
	SecretKey             types.String `tfsdk:"secret_key"`
	Domain                types.String `tfsdk:"domain"`
	Insecure              types.Bool   `tfsdk:"insecure"`
}

func (r *cloudAccountApacheCloudStackResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudaccount_apache_cloudstack"
}

func (r *cloudAccountApacheCloudStackResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Resource for managing Apache CloudStack cloud accounts in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Name of the Apache CloudStack cloud account.",
			},
			"context": accountContextAttribute("The context of the Apache CloudStack configuration. " +
				"Allowed values are `project` or `tenant`. Default value is `project`. " + PROJECT_NAME_NUANCE),
			"private_cloud_gateway_id": schema.StringAttribute{
				Required:    true,
				Description: "ID of the private cloud gateway that is used to connect to the Apache CloudStack cloud.",
			},
			"api_url": schema.StringAttribute{
				Required:    true,
				Description: "The API URL of the Apache CloudStack management server. For example: https://cloudstack.example.com:8080/client/api.",
			},
			"api_key": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The API key for Apache CloudStack authentication.",
			},
			"secret_key": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The secret key for Apache CloudStack authentication.",
			},
			"domain": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The domain for the Apache CloudStack account. Optional, for multi-domain CloudStack environments. Default is empty (ROOT domain).",
			},
			"insecure": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Skip SSL certificate verification. Default is `false`. Note: Apache CloudStack must have valid SSL certificates from a trusted CA if this is false.",
			},
		},
	}
}

func (r *cloudAccountApacheCloudStackResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func (r *cloudAccountApacheCloudStackResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan cloudAccountApacheCloudStackResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	c := r.client(accountContext(plan.Context))
	uid, err := c.CreateCloudAccountCloudStack(apacheCloudStackAccountEntity(c, "", plan))
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *cloudAccountApacheCloudStackResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state cloudAccountApacheCloudStackResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	account, err := r.client(accountContext(state.Context)).GetCloudAccountCloudStack(state.ID.ValueString())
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
	if account.Spec != nil {
		if account.Spec.APIURL != nil {
			state.APIURL = types.StringValue(*account.Spec.APIURL)
		}
		state.Domain = types.StringValue(account.Spec.Domain)
		state.Insecure = types.BoolValue(account.Spec.Insecure)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *cloudAccountApacheCloudStackResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state cloudAccountApacheCloudStackResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	c := r.client(accountContext(plan.Context))
	if err := c.UpdateCloudAccountCloudStack(apacheCloudStackAccountEntity(c, state.ID.ValueString(), plan)); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *cloudAccountApacheCloudStackResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state cloudAccountApacheCloudStackResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	if err := r.client(accountContext(state.Context)).DeleteCloudAccountCloudStack(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

func (r *cloudAccountApacheCloudStackResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	scope, _, err := parseAccountImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	importCloudAccountState(ctx, r.client(scope), "apache-cloudstack", req.ID, resp)
}

// apacheCloudStackAccountEntity builds the account. An account that uses the System
// Private Gateway is marked as a system account.
func apacheCloudStackAccountEntity(c *client.V1Client, uid string, plan cloudAccountApacheCloudStackResourceModel) *models.V1CloudStackAccount {
	apiURL, apiKey, secretKey := plan.APIURL.ValueString(), plan.APIKey.ValueString(), plan.SecretKey.ValueString()
	account := &models.V1CloudStackAccount{
		Metadata: &models.V1ObjectMeta{
			Name:        plan.Name.ValueString(),
			Annotations: map[string]string{OverlordUID: plan.PrivateCloudGatewayID.ValueString()},
			UID:         uid,
		},
		Spec: &models.V1CloudStackCloudAccount{
			APIURL:    &apiURL,
			APIKey:    &apiKey,
			SecretKey: &secretKey,
			Domain:    plan.Domain.ValueString(),
			Insecure:  plan.Insecure.ValueBool(),
		},
	}
	if pcg, _ := c.GetPCGByID(plan.PrivateCloudGatewayID.ValueString()); pcg != nil && pcg.Metadata != nil && pcg.Metadata.Name == "System Private Gateway" {
		account.Metadata.Annotations["overlordType"] = "system"
	}
	return account
}
