package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

var (
	_ datasource.DataSource              = &teamDataSource{}
	_ datasource.DataSourceWithConfigure = &teamDataSource{}
)

// NewTeamDataSource returns the spectrocloud_team data source.
func NewTeamDataSource() datasource.DataSource {
	return &teamDataSource{}
}

type teamDataSource struct {
	frameworkDataSource
}

type teamDataSourceModel struct {
	ID      types.String `tfsdk:"id"`
	Name    types.String `tfsdk:"name"`
	RoleIDs types.List   `tfsdk:"role_ids"`
}

func (d *teamDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team"
}

func (d *teamDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up a team by ID or name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Optional:    true,
				Description: "The unique ID of the team. If provided, `name` cannot be used.",
				Validators:  []validator.String{stringvalidator.ConflictsWith(path.MatchRoot("name"))},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "The name of the team. If provided, `id` cannot be used.",
			},
			"role_ids": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The roles id's assigned to the team.",
			},
		},
	}
}

func (d *teamDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *teamDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg teamDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	c := d.client("")
	var team *models.V1Team
	var err error
	if name := cfg.Name.ValueString(); name != "" {
		team, err = c.GetTeamWithName(name)
	} else if id := cfg.ID.ValueString(); id != "" {
		team, err = c.GetTeam(id)
	}
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	if team == nil {
		noResult(ctx, resp)
		return
	}

	roles, diags := stringList(ctx, team.Spec.Roles)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &teamDataSourceModel{
		ID:      types.StringValue(team.Metadata.UID),
		Name:    types.StringValue(team.Metadata.Name),
		RoleIDs: roles,
	})...)
}
