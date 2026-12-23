package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

var (
	_ datasource.DataSource                     = &backupStorageLocationDataSource{}
	_ datasource.DataSourceWithConfigure        = &backupStorageLocationDataSource{}
	_ datasource.DataSourceWithConfigValidators = &backupStorageLocationDataSource{}
)

// NewBackupStorageLocationDataSource returns the spectrocloud_backup_storage_location data source.
func NewBackupStorageLocationDataSource() datasource.DataSource {
	return &backupStorageLocationDataSource{}
}

type backupStorageLocationDataSource struct {
	frameworkDataSource
}

type backupStorageLocationDataSourceModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
}

func (d *backupStorageLocationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_backup_storage_location"
}

func (d *backupStorageLocationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up a backup storage location by ID or name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The unique ID of the backup storage location. This is an optional field, but if provided, it will be used to retrieve the specific backup storage location.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the backup storage location. This is an optional field, but if provided, it will be used to retrieve the specific backup storage location.",
			},
		},
	}
}

func (d *backupStorageLocationDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return cloudAccountConfigValidators() // exactly one of id and name
}

func (d *backupStorageLocationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *backupStorageLocationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg backupStorageLocationDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	locations, err := d.client("project").ListBackupStorageLocation()
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}

	id, name := cfg.ID.ValueString(), cfg.Name.ValueString()
	var location *models.V1UserAssetsLocation
	for _, l := range locations {
		if id != "" && id == l.Metadata.UID {
			location = l
			break
		} else if name != "" && name == l.Metadata.Name {
			location = l
			break
		}
	}
	if location == nil {
		resp.Diagnostics.AddError("Unable to find backup storage location", "Unable to find the specified backup storage location")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &backupStorageLocationDataSourceModel{
		ID:   types.StringValue(location.Metadata.UID),
		Name: types.StringValue(location.Metadata.Name),
	})...)
}
