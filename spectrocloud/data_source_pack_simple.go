package spectrocloud

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &packSimpleDataSource{}
	_ datasource.DataSourceWithConfigure = &packSimpleDataSource{}
)

// defaultPackContext is the context used when none is configured. Data source
// schemas in the Framework have no Default, so it is applied in Read.
const defaultPackContext = "project"

// defaultPackVersion is the version looked up when none is given.
const defaultPackVersion = "1.0.0"

// NewPackSimpleDataSource returns the spectrocloud_pack_simple data source.
func NewPackSimpleDataSource() datasource.DataSource {
	return &packSimpleDataSource{}
}

type packSimpleDataSource struct {
	frameworkDataSource
}

type packSimpleDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Version     types.String `tfsdk:"version"`
	Context     types.String `tfsdk:"context"`
	RegistryUID types.String `tfsdk:"registry_uid"`
	Type        types.String `tfsdk:"type"`
	Values      types.String `tfsdk:"values"`
}

func (d *packSimpleDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pack_simple"
}

func (d *packSimpleDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This data resource provides a simpler user experience for searching for a pack in Palette registries.",
		Attributes: map[string]schema.Attribute{
			// The SDK v2 provider added `id` to every schema, as optional and computed.
			"id": schema.StringAttribute{
				Optional: true,
				Computed: true,
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the pack.",
			},
			"version": schema.StringAttribute{
				Optional:    true,
				Description: "The version of the pack.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Validators: []validator.String{stringvalidator.OneOf("system", "project", "tenant")},
				Description: "Indicates in which context registry should be searched for the pack values. " +
					"Allowed values are `system`, `project` or `tenant`. Defaults to `project`." + PROJECT_NAME_NUANCE,
			},
			"registry_uid": schema.StringAttribute{
				Optional:    true,
				Description: "The unique identifier (UID) of the registry where the pack is located. Specify `registry_uid` to search within a specific registry.",
			},
			"type": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{stringvalidator.OneOf("helm", "manifest", "container", "operator-instance")},
				Description: "The type of Pack. Allowed values are `helm`, `manifest`, `container` or `operator-instance`.",
			},
			"values": schema.StringAttribute{
				Computed:    true,
				Description: "This is a stringified YAML object containing the pack configuration details. ",
			},
		},
	}
}

func (d *packSimpleDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *packSimpleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg packSimpleDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	packContext := defaultPackContext
	if !cfg.Context.IsNull() {
		packContext = cfg.Context.ValueString()
	}
	c := d.client(packContext)

	registryUID := ""
	if packType := cfg.Type.ValueString(); packType != "" {
		if packType == "manifest" {
			noResult(ctx, resp) // manifest packs have no registry to look in
			return
		}
		regUID := cfg.RegistryUID.ValueString()
		if regUID == "" {
			resp.Diagnostics.AddError("No registry uid provided.",
				fmt.Sprintf("Registry uid is required for pack name:%s, type:%s ", cfg.Name.ValueString(), packType))
			return
		}
		registryUID = regUID
		registry, err := c.GetHelmRegistry(regUID)
		if err != nil {
			readFailed(ctx, resp, err)
			return
		}
		if registry.Spec.IsPrivate {
			noResult(ctx, resp)
			return
		}
	}

	// Cluster profiles allow duplicate packs; their names have the form
	// "<random>--<pack name>", so the pack is looked up by the part after the "--".
	packName := ""
	if name := cfg.Name.ValueString(); name != "" {
		if strings.Contains(name, "--") {
			name = strings.Split(name, "--")[1]
		}
		packName = name
	}

	pack, err := c.GetPacksByNameAndRegistry(packName, registryUID)
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}

	version := defaultPackVersion
	if v := cfg.Version.ValueString(); v != "" {
		version = v
	}
	for _, tag := range pack.Tags {
		if tag.Version != version {
			continue
		}
		for _, value := range pack.PackValues {
			if value.PackUID == tag.PackUID {
				resp.Diagnostics.Append(resp.State.Set(ctx, &packSimpleDataSourceModel{
					ID:          types.StringValue(tag.PackUID),
					Name:        types.StringValue(pack.Name),
					Version:     types.StringValue(tag.Version),
					Context:     types.StringValue(packContext),
					RegistryUID: types.StringValue(pack.RegistryUID),
					Type:        cfg.Type,
					Values:      types.StringValue(value.Values),
				})...)
				return
			}
		}
		resp.Diagnostics.AddError("No values for pack found.",
			fmt.Sprintf("Values not found for pack name:%s, version:%s ", pack.Name, tag.Version))
		return
	}

	resp.Diagnostics.AddError("No version for pack found.",
		fmt.Sprintf("Version not found for pack name:%s, version:%s ", cfg.Name.ValueString(), cfg.Version.ValueString()))
}
