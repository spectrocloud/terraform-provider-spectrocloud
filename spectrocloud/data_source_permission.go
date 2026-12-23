package spectrocloud

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/client"
)

var (
	_ datasource.DataSource              = &permissionDataSource{}
	_ datasource.DataSourceWithConfigure = &permissionDataSource{}
)

// defaultPermissionScope is the scope used when none is configured. Data source
// schemas in the Framework have no Default, so it is applied in Read.
const defaultPermissionScope = "project"

// NewPermissionDataSource returns the spectrocloud_permission data source.
func NewPermissionDataSource() datasource.DataSource {
	return &permissionDataSource{}
}

type permissionDataSource struct {
	frameworkDataSource
}

type permissionDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	Scope       types.String `tfsdk:"scope"`
	Name        types.String `tfsdk:"name"`
	Permissions types.Set    `tfsdk:"permissions"`
}

func (d *permissionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_permission"
}

func (d *permissionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up permissions by name and scope.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
			},
			"scope": schema.StringAttribute{
				Optional:   true,
				Validators: []validator.String{stringvalidator.OneOf("project", "tenant", "resource")},
				Description: "Permission scope. Allowed permission levels are `project` or `tenant` or `resource` . " +
					"Defaults to `project`.",
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Name of the permissions. eg: `App Deployment`.",
			},
			"permissions": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "List of permissions associated with the permission name. ",
			},
		},
	}
}

func (d *permissionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *permissionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg permissionDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	scope := defaultPermissionScope
	if !cfg.Scope.IsNull() {
		scope = cfg.Scope.ValueString()
	}
	name := cfg.Name.ValueString()
	if name == "" {
		noResult(ctx, resp)
		return
	}

	permission, err := d.client("").GetPermissionByName(name, client.PermissionScope(scope))
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	// A permission with no permissions in it is treated as not found, as before.
	if permission == nil || len(permission.Permissions) == 0 {
		noResult(ctx, resp)
		return
	}

	permissions, diags := stringSet(ctx, permission.Permissions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &permissionDataSourceModel{
		ID:          types.StringValue(strings.Trim(permission.Name, " ")),
		Scope:       types.StringValue(scope),
		Name:        types.StringValue(permission.Name),
		Permissions: permissions,
	})...)
}
