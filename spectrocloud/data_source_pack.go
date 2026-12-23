package spectrocloud

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/Masterminds/semver/v3"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
	pkgtypes "github.com/spectrocloud/terraform-provider-spectrocloud/types"
)

var AllowedPackLayers = []string{
	string(models.V1PackLayerKernel),
	string(models.V1PackLayerOs),
	string(models.V1PackLayerK8s),
	string(models.V1PackLayerCni),
	string(models.V1PackLayerCsi),
	string(models.V1PackLayerAddon),
}

var AllowedAddonType = []string{"load balancer", "ingress", "logging", "monitoring", "security", "authentication",
	"servicemesh", "system app", "app services", "registry", "csi", "cni", "integration", ""}

var AllowedEnvs = []string{
	"all", "aws", "eks", "gcp", "gke", "vsphere",
	"maas", "edge-native", "aks", "azure",
}

var AllowedPackType = []string{string(models.V1PackTypeSpectro), string(models.V1PackTypeHelm), string(models.V1PackTypeManifest), string(models.V1PackTypeOci)}

var (
	_ datasource.DataSource              = &packDataSource{}
	_ datasource.DataSourceWithConfigure = &packDataSource{}
)

// NewPackDataSource returns the spectrocloud_pack data source.
func NewPackDataSource() datasource.DataSource {
	return &packDataSource{}
}

type packDataSource struct {
	frameworkDataSource
}

type packDataSourceModel struct {
	Filters        types.String `tfsdk:"filters"`
	AdvanceFilters types.List   `tfsdk:"advance_filters"`
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	Cloud          types.Set    `tfsdk:"cloud"`
	Version        types.String `tfsdk:"version"`
	RegistryUID    types.String `tfsdk:"registry_uid"`
	Type           types.String `tfsdk:"type"`
	Values         types.String `tfsdk:"values"`
	Source         types.String `tfsdk:"source"`
}

func (d *packDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pack"
}

func (d *packDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	stringSetOf := func(allowed []string) []validator.Set {
		return []validator.Set{setvalidator.ValueStringsAre(stringvalidator.OneOf(allowed...))}
	}
	resp.Schema = schema.Schema{
		Description: "This data resource provides the ability to search for a pack in the Palette registries. It supports more advanced search criteria than the `pack_simple` data source.",
		Attributes: map[string]schema.Attribute{
			"filters": schema.StringAttribute{
				Optional:    true,
				Description: "Filters to apply when searching for a pack. This is a string of the form 'key1=value1' with 'AND', 'OR` operators. Refer to the Palette API [pack search API endpoint documentation](https://docs.spectrocloud.com/api/v1/v-1-packs-search/) for filter examples. The filter attribute will be deprecated soon; use `advance_filter` instead.",
				Validators: []validator.String{stringvalidator.ConflictsWith(
					path.MatchRoot("id"), path.MatchRoot("cloud"), path.MatchRoot("name"), path.MatchRoot("version"), path.MatchRoot("registry_uid"))},
			},
			"id": schema.StringAttribute{
				Computed:    true,
				Optional:    true,
				Description: "The UID of the pack returned.",
				Validators: []validator.String{stringvalidator.ConflictsWith(
					path.MatchRoot("filters"), path.MatchRoot("cloud"), path.MatchRoot("name"), path.MatchRoot("version"), path.MatchRoot("registry_uid"))},
			},
			"name": schema.StringAttribute{
				Description: "The name of the pack to search for.",
				Computed:    true,
				Optional:    true,
			},
			"cloud": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "Set of cloud type strings used to filter results. If not provided, all cloud types are returned.",
			},
			"version": schema.StringAttribute{
				Description: "Specify the version of the pack to search for. If not set, the latest available version from the specified registry will be used.",
				Computed:    true,
				Optional:    true,
			},
			"registry_uid": schema.StringAttribute{
				Description: "The unique identifier (UID) of the registry where the pack is located. Specify `registry_uid` to search within a specific registry.",
				Computed:    true,
				Optional:    true,
			},
			"type": schema.StringAttribute{
				Description: "The type of pack to search for. Supported values are `helm`, `manifest`, `container`, `operator-instance`.",
				Computed:    true,
				Optional:    true,
			},
			"values": schema.StringAttribute{
				Description: "The YAML values of the pack returned as string.",
				Computed:    true,
			},
			"source": schema.StringAttribute{
				Description: "The source of the pack version returned: `spectrocloud` (Verified), `community` or `partner` (maintained by a Spectro Cloud partner). Empty if Palette does not report a source for the pack.",
				Computed:    true,
			},
		},
		Blocks: map[string]schema.Block{
			"advance_filters": schema.ListNestedBlock{
				Description: "A set of advanced filters to refine the selection of packs. These filters allow users to specify criteria such as pack type, add-on type, pack layer, and environment.",
				Validators: []validator.List{
					listvalidator.SizeAtMost(1),
					listvalidator.ConflictsWith(path.MatchRoot("id"), path.MatchRoot("cloud"), path.MatchRoot("filters")),
				},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"pack_type": schema.SetAttribute{
							Optional:    true,
							ElementType: types.StringType,
							Description: "Specify the type of pack. Allowed values are `helm`, `spectro`, `oci`, and `manifest`. If not specified, all options will be set by default.",
							Validators:  stringSetOf(AllowedPackType),
						},
						"addon_type": schema.SetAttribute{
							Optional:    true,
							ElementType: types.StringType,
							Description: "Set of add-on type strings to filter by. Allowed values are `load balancer`, `ingress`, `logging`, `monitoring`, `security`, `authentication`, `servicemesh`, `system app`, `app services`, `registry`, and `integration`. If not specified, all options are included. For `storage` and `network`, set `pack_layer` to `csi` or `cni` respectively.",
							Validators:  stringSetOf(AllowedAddonType),
						},
						"pack_layer": schema.SetAttribute{
							Optional:    true,
							ElementType: types.StringType,
							Description: "Indicates the pack layer, such as `kernel`, `os`, `k8s`, `cni`, `csi`, or `addon`. If not specified, all options will be set by default.",
							Validators:  stringSetOf(AllowedPackLayers),
						},
						"environment": schema.SetAttribute{
							Optional:    true,
							ElementType: types.StringType,
							Description: "Defines the environment where the pack will be deployed. Options include `all`, `aws`, `eks`, `azure`, `aks`, `gcp`, `gke`, `vsphere`, `maas` and `edge-native`. If not specified, all options will be set by default.",
							Validators:  stringSetOf(AllowedEnvs),
						},
						"is_fips": schema.BoolAttribute{
							Optional:    true,
							Description: "Indicates whether the pack is FIPS-compliant. If `true`, only FIPS-compliant components will be used.",
						},
						"pack_source": schema.SetAttribute{
							Optional:    true,
							ElementType: types.StringType,
							Description: "Specify the source of the pack. Allowed values are `spectrocloud` (Verified packs), `community` and `partner` (packs maintained by Spectro Cloud partners). If not specified, all options will be set by default. When set, pack versions that Palette does not report a source for are excluded.",
							Validators:  stringSetOf([]string{"spectrocloud", "community", "partner"}),
						},
					},
				},
			},
		},
	}
}

func (d *packDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

// packFilters are the criteria of an `advance_filters` block.
type packFilters struct {
	packTypes, addonTypes, packLayers, environments, packSources []string
	isFips                                                       bool
}

// readAdvanceFilters extracts the first `advance_filters` block, if there is one.
func readAdvanceFilters(ctx context.Context, blocks types.List) (*packFilters, diag.Diagnostics) {
	var diags diag.Diagnostics
	if blocks.IsNull() || len(blocks.Elements()) == 0 {
		return nil, diags
	}
	attrs := blocks.Elements()[0].(types.Object).Attributes()
	setStrings := func(name string) []string {
		set, ok := attrs[name].(types.Set)
		if !ok || set.IsNull() {
			return nil
		}
		var values []string
		diags.Append(set.ElementsAs(ctx, &values, false)...)
		sort.Strings(values)
		return values
	}
	f := &packFilters{
		packTypes:    setStrings("pack_type"),
		addonTypes:   setStrings("addon_type"),
		packLayers:   setStrings("pack_layer"),
		environments: setStrings("environment"),
		packSources:  setStrings("pack_source"),
	}
	if b, ok := attrs["is_fips"].(types.Bool); ok {
		f.isFips = b.ValueBool()
	}
	return f, diags
}

// spec builds the search criteria for a pack.
func (f *packFilters) spec(packName, registryUID string) *models.V1PackFilterSpec {
	var registryList []string
	if registryUID != "" {
		registryList = []string{registryUID}
	}
	var packTypes []*models.V1PackType
	for _, v := range f.packTypes {
		packType := models.V1PackType(v)
		packTypes = append(packTypes, &packType)
	}
	var layers []models.V1PackLayer
	addonLayer := false
	for _, v := range f.packLayers {
		layers = append(layers, models.V1PackLayer(v))
		if v == "addon" {
			addonLayer = true
		}
	}
	addonTypes := append([]string{}, f.addonTypes...)
	if len(addonTypes) == 0 && addonLayer {
		addonTypes = AllowedAddonType
	}
	return &models.V1PackFilterSpec{
		Name:        &models.V1FilterString{Eq: StringPtr(packName)},
		Type:        packTypes,
		Layer:       layers,
		Environment: append([]string{}, f.environments...),
		AddOnType:   addonTypes,
		RegistryUID: registryList,
		IsFips:      f.isFips,
		Source:      append([]string{}, f.packSources...),
	}
}

func (d *packDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg packDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := d.client("")

	// Some pack types have no registry to look in: nothing is returned for them.
	registryUID := cfg.RegistryUID.ValueString()
	switch cfg.Type.ValueString() {
	case "manifest":
		noResult(ctx, resp)
		return
	case "helm":
		if registryUID != "" {
			registry, err := c.GetHelmRegistry(registryUID)
			if err != nil {
				readFailed(ctx, resp, err)
				return
			}
			if registry.Spec.IsPrivate {
				noResult(ctx, resp)
				return
			}
		}
	case "oci":
		// There is no way to list the charts of an OCI basic registry, so the registry
		// is not validated here; that is left to profile creation.
		if registryUID != "" {
			noResult(ctx, resp)
			return
		}
	}

	packName := ""
	filters := make([]string, 0)
	advance, diags := readAdvanceFilters(ctx, cfg.AdvanceFilters)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	var advanceFilterSpec *models.V1PackFilterSpec

	switch {
	case cfg.Filters.ValueString() != "":
		filters = append(filters, cfg.Filters.ValueString())
	case cfg.ID.ValueString() != "":
		filters = append(filters, fmt.Sprintf("metadata.uid=%s", cfg.ID.ValueString()))
	case advance != nil:
		packName = cfg.Name.ValueString()
		advanceFilterSpec = advance.spec(packName, registryUID)
	default:
		if name := cfg.Name.ValueString(); name != "" {
			// Cluster profiles allow duplicate packs; their names have the form
			// "<random>--<pack name>", so the pack is looked up by the part after the "--".
			if strings.Contains(name, "--") {
				name = strings.Split(name, "--")[1]
			}
			packName = name
			filters = append(filters, fmt.Sprintf("spec.name=%s", name))
		}
		if version := cfg.Version.ValueString(); version != "" {
			filters = append(filters, fmt.Sprintf("spec.version=%s", version))
		} else if latest := setLatestPackVersionToFilters(packName, registryUID, c); latest != "" {
			filters = append(filters, fmt.Sprintf("spec.version=%s", latest))
		}
		if !cfg.Cloud.IsNull() {
			var clouds []string
			resp.Diagnostics.Append(cfg.Cloud.ElementsAs(ctx, &clouds, false)...)
			sort.Strings(clouds)
			if len(clouds) > 0 {
				if !stringContains(clouds, "all") {
					clouds = append(clouds, "all")
				}
				filters = append(filters, fmt.Sprintf("spec.cloudTypes_in_%s", strings.Join(clouds, ",")))
			}
		}
	}

	if advance != nil {
		found, err := c.SearchPacks(advanceFilterSpec, nil)
		if err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
		if len(found) == 0 {
			resp.Diagnostics.AddError("no matching packs for advance_filters", "No packs matching criteria found")
			return
		}
		if len(found) > 1 {
			resp.Diagnostics.AddError("multiple packs returned for specified advance_filter",
				fmt.Sprintf("Found %d matching packs. Restrict packs criteria to a single match.", len(found)))
			return
		}
		switch registries := len(found[0].Spec.Registries); {
		case registries == 0:
			resp.Diagnostics.AddError("no matching packs for advance_filters", "No packs matching criteria found")
			return
		case registries > 1:
			resp.Diagnostics.AddError("packs available in multiple registries for given advance_filter",
				fmt.Sprintf("Packs found in %d registries. Restrict packs criteria to a single match.", registries))
			return
		}

		supported, err := c.GetPacksByNameAndRegistry(packName, registryUID)
		if err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
		var candidateTags []*models.V1PackTags
		if supported != nil {
			candidateTags = filterPackTagsBySource(supported, advance.packSources)
		}
		if version := cfg.Version.ValueString(); version != "" {
			for _, tag := range candidateTags {
				if tag.Version == version {
					filters = []string{fmt.Sprintf("metadata.uid=%s", tag.PackUID)}
					break
				}
			}
			if len(filters) == 0 {
				resp.Diagnostics.AddError("no matching packs for advance_filters", "No packs matching criteria found")
				return
			}
		} else if supported != nil {
			if len(candidateTags) == 0 {
				resp.Diagnostics.AddError("no matching packs for advance_filters", "No packs matching criteria found")
				return
			}
			if latest, _ := GetLatestPackTag(candidateTags); latest != nil {
				filters = []string{fmt.Sprintf("metadata.uid=%s", latest.PackUID)}
			} else {
				filters = []string{fmt.Sprintf("metadata.uid=%s", candidateTags[len(candidateTags)-1].PackUID)}
			}
		}
	}

	packs, err := c.GetPacks(filters, registryUID)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	name := "unknown"
	if v := cfg.Name.ValueString(); v != "" {
		name = v
	}
	switch {
	case len(packs) == 0:
		resp.Diagnostics.AddError(fmt.Sprintf("%s: no matching packs", name), "No packs matching criteria found")
		return
	case len(packs) > 1:
		byRegistry := make(map[string]string, len(packs))
		for _, pack := range packs {
			byRegistry[pack.Spec.RegistryUID] = pack.Spec.Name
		}
		resp.Diagnostics.AddError(fmt.Sprintf("%s: Multiple packs returned", name),
			fmt.Sprintf("Found %d matching packs. Restrict packs criteria to a single match. %s", len(packs), byRegistry))
		return
	}

	pack := packs[0]

	if advance != nil && !packSourceAllowed(packSource(pack.Spec), advance.packSources) {
		resp.Diagnostics.AddError("no matching packs for advance_filters",
			fmt.Sprintf("Pack %s version %s has source %q, which is not in pack_source.", pack.Spec.Name, pack.Spec.Version, packSource(pack.Spec)))
		return
	}

	clouds := make([]string, 0, len(pack.Spec.CloudTypes))
	for _, cloudType := range pack.Spec.CloudTypes {
		clouds = append(clouds, string(cloudType))
	}
	cloud, diags := stringSet(ctx, clouds)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Known difference from SDK v2: without an advance_filters block the state holds
	// an empty list, where SDK v2 held null. The Framework turns a null block list into
	// an empty one when it sends the state to Terraform.
	resp.Diagnostics.Append(resp.State.Set(ctx, &packDataSourceModel{
		Filters:        cfg.Filters,
		AdvanceFilters: cfg.AdvanceFilters,
		ID:             types.StringValue(pack.Metadata.UID),
		Name:           types.StringValue(pack.Spec.Name),
		Cloud:          cloud,
		Version:        types.StringValue(pack.Spec.Version),
		RegistryUID:    types.StringValue(pack.Spec.RegistryUID),
		Type:           cfg.Type,
		Values:         types.StringValue(pack.Spec.Values),
		Source:         types.StringValue(packSource(pack.Spec)),
	})...)
}

// packSource returns the pack version's source (spectrocloud, community or partner), which Palette reports as the
// "source" annotation on the pack.
func packSource(spec *models.V1PackSummarySpec) string {
	if spec == nil {
		return ""
	}
	return spec.Annotations["source"]
}

// packSourceAllowed reports whether a pack version with the given source annotation
// satisfies pack_source. An empty pack_source allows everything. When pack_source is set,
// a version with no source annotation is not allowed, matching Palette's pack search.
func packSourceAllowed(source string, packSources []string) bool {
	if len(packSources) == 0 {
		return true
	}
	if source == "" {
		return false
	}
	for _, s := range packSources {
		if strings.EqualFold(s, source) {
			return true
		}
	}
	return false
}

// filterPackTagsBySource drops the tags whose pack version has no source annotation,
// or one that is not in pack_source. The source is read from the matching PackValues entry.
func filterPackTagsBySource(entity *models.V1PackTagEntity, packSources []string) []*models.V1PackTags {
	if entity == nil {
		return nil
	}
	if len(packSources) == 0 {
		return entity.Tags
	}
	sourceByUID := make(map[string]string, len(entity.PackValues))
	for _, pv := range entity.PackValues {
		if pv != nil && pv.PackUID != "" {
			sourceByUID[pv.PackUID] = pv.Annotations["source"]
		}
	}
	tags := make([]*models.V1PackTags, 0, len(entity.Tags))
	for _, tag := range entity.Tags {
		if tag == nil {
			continue
		}
		if packSourceAllowed(sourceByUID[tag.PackUID], packSources) {
			tags = append(tags, tag)
		}
	}
	return tags
}

func setLatestPackVersionToFilters(packName string, registryUID string, c *client.V1Client) string {
	var packLayers = []models.V1PackLayer{models.V1PackLayerKernel, models.V1PackLayerOs, models.V1PackLayerK8s, models.V1PackLayerCni, models.V1PackLayerCsi, models.V1PackLayerAddon}

	var packTypes = []*models.V1PackType{
		pkgtypes.Ptr(models.V1PackTypeSpectro),
		pkgtypes.Ptr(models.V1PackTypeHelm),
		pkgtypes.Ptr(models.V1PackTypeManifest),
		pkgtypes.Ptr(models.V1PackTypeOci),
	}

	newFilter := &models.V1PackFilterSpec{
		Name: &models.V1FilterString{
			Eq: StringPtr(packName),
		},
		Type:        packTypes,
		Layer:       packLayers,
		Environment: []string{"all"},
		AddOnType:   AllowedAddonType,
	}
	if registryUID != "" {
		newFilter.RegistryUID = []string{registryUID}
	}
	var newSort []*models.V1PackSortSpec
	latestVersion := ""
	packsResults, _ := c.SearchPacks(newFilter, newSort)
	if len(packsResults) == 1 {
		latestVersion, _ = getLatestVersion(packsResults[0].Spec.Registries)
		return latestVersion
	}
	return ""
}

// getLatestVersion returns the latest version from a list of version strings.
func getLatestVersion(versions []*models.V1RegistryPackMetadata) (string, error) {
	if len(versions) == 0 {
		return "", fmt.Errorf("no versions provided")
	}
	semverVersions := make([]*semver.Version, len(versions))
	for i, v := range versions {
		ver, err := semver.NewVersion(v.LatestVersion)
		if err != nil {
			return "", fmt.Errorf("invalid version %q: %w", v, err)
		}
		semverVersions[i] = ver
	}
	sort.Sort(semver.Collection(semverVersions))

	return semverVersions[len(semverVersions)-1].Original(), nil
}

func GetLatestPackTag(tags []*models.V1PackTags) (*models.V1PackTags, error) {
	var latest *models.V1PackTags
	var latestVersion *semver.Version

	for _, tag := range tags {
		if tag == nil || tag.Version == "" {
			continue
		}

		v, err := semver.NewVersion(tag.Version)
		if err != nil {
			return nil, fmt.Errorf("invalid version: %s (%v)", tag.Version, err)
		}

		if latestVersion == nil || v.GreaterThan(latestVersion) {
			latest = tag
			latestVersion = v
		}
	}

	if latest == nil {
		return nil, fmt.Errorf("no valid versions found")
	}

	return latest, nil
}

// convertToStringSlice converts a list of values, as SDK v2 returns for a set or list,
// to strings; an entry that is not a string becomes "".
func convertToStringSlice(input []interface{}) []string {
	result := make([]string, len(input))
	for i, v := range input {
		if str, ok := v.(string); ok {
			result[i] = str
		}
	}
	return result
}
