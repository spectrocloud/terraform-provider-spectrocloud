package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &registryDataSource{}
	_ datasource.DataSourceWithConfigure = &registryDataSource{}
)

// NewRegistryDataSource returns the spectrocloud_registry data source.
func NewRegistryDataSource() datasource.DataSource {
	return &registryDataSource{}
}

type registryDataSource struct {
	frameworkDataSource
}

type registryDataSourceModel struct {
	ID         types.String `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	Type       types.String `tfsdk:"type"`
	SyncStatus types.String `tfsdk:"sync_status"`
}

func (d *registryDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_registry"
}

func (d *registryDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up an OCI, Helm, or Spectro registry by name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				Optional: true,
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Name of the registry to look up.",
			},
			"type": schema.StringAttribute{
				Optional:    true,
				Description: "The type of the registry. Possible values are 'oci', 'helm', or 'spectro'. If not provided, the registry type will be inferred from the registry name.",
				Validators:  []validator.String{stringvalidator.OneOf("", "oci", "helm", "spectro")},
			},
			"sync_status": schema.StringAttribute{
				Computed:    true,
				Description: "The synchronization status of the registry. Possible values: 'Completed', 'InProgress', 'Failed', 'Error', etc. Available for Helm registries only.",
			},
		},
	}
}

func (d *registryDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *registryDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg registryDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	name := cfg.Name.ValueString()
	if name == "" {
		noResult(ctx, resp)
		return
	}

	c := d.client("")
	var uid, registryName string
	syncStatus := types.StringNull()

	switch cfg.Type.ValueString() {
	case "oci":
		registry, err := c.GetOciRegistryByName(name)
		if err != nil {
			// Unlike the default case, a registry that is not found is an error here.
			addAPIError(&resp.Diagnostics, err)
			return
		}
		uid, registryName = registry.Metadata.UID, registry.Metadata.Name
	case "helm":
		registry, err := c.GetHelmRegistryByName(name)
		if err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
		uid, registryName = registry.Metadata.UID, registry.Metadata.Name
		// The sync status is optional: a failure to read it leaves it null.
		if status, statusErr := c.GetHelmRegistrySyncStatus(uid); statusErr == nil && status != nil {
			syncStatus = types.StringValue(status.Status)
		}
	default: // "" or "spectro"
		registry, err := c.GetPackRegistryCommonByName(name)
		if err != nil {
			readFailed(ctx, resp, err)
			return
		}
		uid, registryName = registry.UID, registry.Name
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &registryDataSourceModel{
		ID:         types.StringValue(uid),
		Name:       types.StringValue(registryName),
		Type:       nullIfEmpty(cfg.Type),
		SyncStatus: syncStatus,
	})...)
}
