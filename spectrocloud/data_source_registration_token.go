package spectrocloud

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

var (
	_ datasource.DataSource                     = &registrationTokenDataSource{}
	_ datasource.DataSourceWithConfigure        = &registrationTokenDataSource{}
	_ datasource.DataSourceWithConfigValidators = &registrationTokenDataSource{}
)

// NewRegistrationTokenDataSource returns the spectrocloud_registration_token data source.
func NewRegistrationTokenDataSource() datasource.DataSource {
	return &registrationTokenDataSource{}
}

type registrationTokenDataSource struct {
	frameworkDataSource
}

type registrationTokenDataSourceModel struct {
	ID         types.String `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	ProjectUID types.String `tfsdk:"project_uid"`
	ExpiryDate types.String `tfsdk:"expiry_date"`
	Status     types.String `tfsdk:"status"`
	Token      types.String `tfsdk:"token"`
}

func (d *registrationTokenDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_registration_token"
}

func (d *registrationTokenDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up a registration token by name or UID.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Optional:    true,
				Description: "The UID of the registration token.",
				Validators:  []validator.String{stringvalidator.ConflictsWith(path.MatchRoot("name"))},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "The name of the registration token.",
			},
			"project_uid": schema.StringAttribute{
				Computed:    true,
				Description: "The unique identifier of the project associated with the registration token.",
			},
			"expiry_date": schema.StringAttribute{
				Computed:    true,
				Description: "The expiration date of the registration token in `YYYY-MM-DD` format.",
			},
			"status": schema.StringAttribute{
				Computed:    true,
				Description: "The status of the registration token. Allowed values are `active` or `inactive`. Default is `active`.",
			},
			"token": schema.StringAttribute{
				Computed:    true,
				Sensitive:   true,
				Description: "Registration token value (credential). Treat as a secret.",
			},
		},
	}
}

func (d *registrationTokenDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.AtLeastOneOf(path.MatchRoot("name"), path.MatchRoot("id")),
	}
}

func (d *registrationTokenDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *registrationTokenDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg registrationTokenDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	c := d.client(tenantString)
	var token *models.V1EdgeToken
	var err error
	if name := cfg.Name.ValueString(); name != "" {
		token, err = c.GetRegistrationTokenByName(name)
	} else if id := cfg.ID.ValueString(); id != "" {
		token, err = c.GetRegistrationTokenByUID(id)
	}
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	if token == nil {
		// Reached only when both name and id are empty. The message, including the
		// empty list at its end, is what the SDK v2 data source reported.
		resp.Diagnostics.AddError("could not find registration token: []", "")
		return
	}

	state := registrationTokenDataSourceModel{
		ID:         types.StringValue(token.Metadata.UID),
		Name:       types.StringValue(token.Metadata.Name),
		ProjectUID: types.StringNull(),
		ExpiryDate: types.StringValue(time.Time(token.Spec.Expiry).Format("2006-01-02")),
		Status:     types.StringValue(StateConvertBool(token.Status.IsActive)),
		Token:      types.StringValue(token.Spec.Token),
	}
	if token.Spec.DefaultProject != nil {
		state.ProjectUID = types.StringValue(token.Spec.DefaultProject.UID)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
