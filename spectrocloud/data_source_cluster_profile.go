package spectrocloud

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
)

var (
	_ datasource.DataSource                     = &clusterProfileDataSource{}
	_ datasource.DataSourceWithConfigure        = &clusterProfileDataSource{}
	_ datasource.DataSourceWithConfigValidators = &clusterProfileDataSource{}
)

// defaultClusterProfileVersion is the version looked up when none is given.
const defaultClusterProfileVersion = "1.0.0"

// clusterProfilePackType is one entry of the `pack` attribute.
var clusterProfilePackType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"type":         types.StringType,
	"registry_uid": types.StringType,
	"uid":          types.StringType,
	"name":         types.StringType,
	"manifest": types.ListType{ElemType: types.ObjectType{AttrTypes: map[string]attr.Type{
		"uid":     types.StringType,
		"name":    types.StringType,
		"content": types.StringType,
	}}},
	"tag":    types.StringType,
	"values": types.StringType,
}}

// NewClusterProfileDataSource returns the spectrocloud_cluster_profile data source.
func NewClusterProfileDataSource() datasource.DataSource {
	return &clusterProfileDataSource{}
}

type clusterProfileDataSource struct {
	frameworkDataSource
}

type clusterProfileDataSourceModel struct {
	ID      types.String `tfsdk:"id"`
	Name    types.String `tfsdk:"name"`
	Version types.String `tfsdk:"version"`
	Context types.String `tfsdk:"context"`
	Pack    types.List   `tfsdk:"pack"`
}

func (d *clusterProfileDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster_profile"
}

func (d *clusterProfileDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up a cluster profile by ID or name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The unique ID of the cluster profile. Either `id` or `name` must be provided, but not both.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the cluster profile. Either `id` or `name` must be provided, but not both.",
			},
			"version": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The version of the cluster profile.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Validators: []validator.String{stringvalidator.OneOf("", "project", "tenant", "system")},
				Description: "Cluster profile context. Allowed values are `project` or `tenant`. " +
					"Defaults to `project`." + PROJECT_NAME_NUANCE,
			},
			"pack": schema.ListAttribute{
				Computed:    true,
				ElementType: clusterProfilePackType,
			},
		},
	}
}

func (d *clusterProfileDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return cloudAccountConfigValidators() // exactly one of id and name
}

func (d *clusterProfileDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *clusterProfileDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg clusterProfileDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	profileContext := defaultConfigContext
	if v := cfg.Context.ValueString(); v != "" {
		profileContext = v
	}
	c := d.client(profileContext)

	profiles, err := c.GetClusterProfiles()
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}

	version := defaultClusterProfileVersion
	if v := cfg.Version.ValueString(); v != "" {
		version = v
	}
	name := cfg.Name.ValueString()

	profile, err := findClusterProfile(profiles, cfg.ID.ValueString(), name, version, profileContext, c)
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	if profile == nil || profile.Metadata == nil {
		resp.Diagnostics.AddError("Unable to find cluster profile",
			fmt.Sprintf("Unable to find the specified cluster profile name: %s, version: %s", name, version))
		return
	}

	values := map[string]interface{}{
		"id":      profile.Metadata.UID,
		"name":    profile.Metadata.Name,
		"version": profile.Spec.Version,
		"context": profile.Metadata.Annotations["scope"],
	}
	if profile.Spec.Published != nil && len(profile.Spec.Published.Packs) > 0 {
		packManifests, err := clusterProfilePackManifests(c, profile.Metadata.UID, profile.Spec.Published.Packs)
		if err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
		// A data source has no configured packs, so none of the registry details the
		// resource keeps from its configuration apply here.
		packs, err := flattenPacksWithRegistryMaps(c, []*models.V1PackManifestEntity{}, profile.Spec.Published.Packs, packManifests, map[string]bool{}, map[string]bool{})
		if err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
		values["pack"] = packs
	}
	resp.Diagnostics.Append(setStateFromMap(ctx, &resp.State, values)...)
}

// clusterProfilePackManifests returns the content of the manifests of each pack of a
// profile, by pack UID and then manifest name.
func clusterProfilePackManifests(c *client.V1Client, profileUID string, packs []*models.V1PackRef) (map[string]map[string]string, error) {
	contents := make(map[string]map[string]string)
	for _, p := range packs {
		if len(p.Manifests) == 0 {
			continue
		}
		manifests, err := c.GetClusterProfileManifestPack(profileUID, *p.Name)
		if err != nil {
			return nil, err
		}
		if len(manifests) > 0 {
			byName := make(map[string]string, len(manifests))
			for _, m := range manifests {
				byName[m.Metadata.Name] = m.Spec.Published.Content
			}
			contents[p.PackUID] = byName
		}
	}
	return contents, nil
}

// findClusterProfile returns the profile with the given id, or the one with the given name,
// version and context.
func findClusterProfile(profiles []*models.V1ClusterProfileMetadata, id, name, version, profileContext string, c *client.V1Client) (*models.V1ClusterProfile, error) {
	for _, p := range profiles {
		if id != "" && id == p.Metadata.UID {
			return c.GetClusterProfile(p.Metadata.UID)
		} else if name != "" && name == p.Metadata.Name {
			if p.Spec.Version == version || (p.Spec.Version == "" && version == defaultClusterProfileVersion) {
				fullProfile, err := c.GetClusterProfile(p.Metadata.UID)
				if err != nil {
					return nil, err
				}
				if profileContext == fullProfile.Metadata.Annotations["scope"] {
					return fullProfile, nil
				}
			}
		}
	}
	return nil, fmt.Errorf("cluster profile not found: name: %s, version: %s, context: %s", name, version, profileContext)
}
