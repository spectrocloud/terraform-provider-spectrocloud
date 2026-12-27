package spectrocloud

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"

	spectypes "github.com/spectrocloud/terraform-provider-spectrocloud/types"
)

var (
	_ resource.Resource                = &applicationProfileResource{}
	_ resource.ResourceWithConfigure   = &applicationProfileResource{}
	_ resource.ResourceWithImportState = &applicationProfileResource{}
)

// The timeouts are declared, but no operation waits on them.
const applicationProfileOperationTimeout = 20 * time.Second

// NewApplicationProfileResource returns the spectrocloud_application_profile resource.
func NewApplicationProfileResource() resource.Resource {
	return &applicationProfileResource{}
}

type applicationProfileResource struct {
	frameworkResource
}

type applicationProfileModel struct {
	ID          types.String   `tfsdk:"id"`
	Name        types.String   `tfsdk:"name"`
	Version     types.String   `tfsdk:"version"`
	Context     types.String   `tfsdk:"context"`
	Tags        types.Set      `tfsdk:"tags"`
	Description types.String   `tfsdk:"description"`
	Cloud       types.String   `tfsdk:"cloud"`
	Pack        types.List     `tfsdk:"pack"`
	Timeouts    timeouts.Value `tfsdk:"timeouts"`
}

type applicationProfilePackModel struct {
	Type          types.String `tfsdk:"type"`
	SourceAppTier types.String `tfsdk:"source_app_tier"`
	RegistryUID   types.String `tfsdk:"registry_uid"`
	RegistryName  types.String `tfsdk:"registry_name"`
	UID           types.String `tfsdk:"uid"`
	Name          types.String `tfsdk:"name"`
	Properties    types.Map    `tfsdk:"properties"`
	InstallOrder  types.Int64  `tfsdk:"install_order"`
	Manifest      types.List   `tfsdk:"manifest"`
	Tag           types.String `tfsdk:"tag"`
	Values        types.String `tfsdk:"values"`
}

type applicationProfileManifestModel struct {
	UID     types.String `tfsdk:"uid"`
	Name    types.String `tfsdk:"name"`
	Content types.String `tfsdk:"content"`
}

var (
	applicationProfileManifestAttrTypes = map[string]attr.Type{
		"uid":     types.StringType,
		"name":    types.StringType,
		"content": types.StringType,
	}
	applicationProfilePackAttrTypes = map[string]attr.Type{
		"type":            types.StringType,
		"source_app_tier": types.StringType,
		"registry_uid":    types.StringType,
		"registry_name":   types.StringType,
		"uid":             types.StringType,
		"name":            types.StringType,
		"properties":      types.MapType{ElemType: types.StringType},
		"install_order":   types.Int64Type,
		"manifest":        types.ListType{ElemType: types.ObjectType{AttrTypes: applicationProfileManifestAttrTypes}},
		"tag":             types.StringType,
		"values":          types.StringType,
	}
)

func (r *applicationProfileResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_application_profile"
}

func (r *applicationProfileResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// SDK v2 had schema version 0.
		Version: 0,
		Description: "Provisions an Application Profile. App Profiles are templates created with preconfigured services. " +
			"You can create as many profiles as required, with multiple tiers serving different functionalities per use case.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Readable name for the application profile.",
			},
			"version": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("1.0.0"), // default as in UI
				Description: "Version of the profile. Default value is 1.0.0. Must be a valid semantic " +
					"version (e.g. `1.2.3`) or a short/coerced form (e.g. `1`, `1.2`, `v1.2.3`) - malformed " +
					"versions (e.g. `1.2.3.beta`, `V1.2.3`, `chart-v1.2.3`) are rejected by the API on " +
					"create and update.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString("project"),
				Validators: []validator.String{stringvalidator.OneOf("", "project", "tenant", "system")},
				Description: "Context of the profile. Allowed values are `project`, `cluster`, or `namespace`. " +
					"Default value is `project`." + PROJECT_NAME_NUANCE,
			},
			"tags": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "A list of tags to be applied to the application profile. Tags must be in the form of `key:value`.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "Description of the profile.",
			},
			"cloud": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("all"),
				Description: "The cloud provider the profile is eligible for. Default value is `all`.",
			},
		},
		Blocks: map[string]schema.Block{
			"pack": schema.ListNestedBlock{
				Description: "A list of packs to be applied to the application profile.",
				Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"type": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     stringdefault.StaticString("spectro"),
							Description: "The type of Pack. Allowed values are `container`, `helm`, `manifest`, or `operator-instance`.",
						},
						"source_app_tier": schema.StringAttribute{
							Optional:    true,
							Description: "The unique id of the pack to be used as the source for the pack.",
						},
						"registry_uid": schema.StringAttribute{
							Optional:    true,
							Description: "The unique id of the registry to be used for the pack. Either `registry_uid` or `registry_name` can be specified, but not both.",
						},
						"registry_name": schema.StringAttribute{
							Optional:    true,
							Description: "The name of the registry to be used for the pack. This can be used instead of `registry_uid` for better readability. Either `registry_uid` or `registry_name` can be specified, but not both.",
						},
						"uid": schema.StringAttribute{
							Optional:      true,
							Computed:      true,
							PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
							Description:   "The unique id of the pack. This is a computed field and is not required to be set.",
						},
						"name": schema.StringAttribute{
							Required:    true,
							Description: "The name of the specified pack.",
						},
						"properties": schema.MapAttribute{
							Optional:    true,
							ElementType: types.StringType,
							Description: "Map of property name to string value required by the pack tier (for example, `databaseName` or `databaseVolumeSize`).",
						},
						"install_order": schema.Int64Attribute{
							Optional: true,
							Computed: true,
							Default:  int64default.StaticInt64(0),
							Description: "The installation priority order of the app profile. The order of priority goes from lowest number to highest number. " +
								"For example, a value of `-3` would be installed before an app profile with a higher number value. " +
								"No upper and lower limits exist, and you may specify positive and negative integers. The default value is `0`. ",
						},
						"tag": schema.StringAttribute{
							Optional:    true,
							Description: "The identifier or version to label the pack.",
						},
						"values": schema.StringAttribute{
							Optional:    true,
							Description: "The values to be used for the pack. This is a stringified JSON object.",
						},
					},
					Blocks: map[string]schema.Block{
						"manifest": schema.ListNestedBlock{
							Description: "The manifest of the pack.",
							NestedObject: schema.NestedBlockObject{
								Attributes: map[string]schema.Attribute{
									"uid": schema.StringAttribute{
										Computed:      true,
										PlanModifiers: []planmodifier.String{keepManifestUIDOfSameName{}},
									},
									"name": schema.StringAttribute{
										Required:    true,
										Description: "The name of the manifest.",
									},
									"content": schema.StringAttribute{
										Required:    true,
										Description: "The content of the manifest.",
									},
								},
							},
						},
					},
				},
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

// keepManifestUIDOfSameName keeps the uid of a manifest across updates while the manifest, and
// the pack that holds it, are still the ones at the same position in the state: Palette keeps
// the uid of a manifest it updates, but the Framework marks every computed attribute of a
// nested block unknown as soon as anything in the resource changes.
type keepManifestUIDOfSameName struct{}

func (keepManifestUIDOfSameName) Description(context.Context) string {
	return "Keeps the uid of a manifest that has the same name, in a pack that has the same name, as in the state."
}

func (m keepManifestUIDOfSameName) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (keepManifestUIDOfSameName) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() || !req.PlanValue.IsUnknown() || req.State.Raw.IsNull() {
		return
	}
	manifest := req.Path.ParentPath()
	pack := manifest.ParentPath().ParentPath()
	same := func(p path.Path) bool {
		var planName, stateName types.String
		if req.Plan.GetAttribute(ctx, p, &planName).HasError() || req.State.GetAttribute(ctx, p, &stateName).HasError() {
			return false
		}
		return !planName.IsNull() && !planName.IsUnknown() && planName.Equal(stateName)
	}
	if same(manifest.AtName("name")) && same(pack.AtName("name")) {
		resp.PlanValue = req.StateValue
	}
}

func (r *applicationProfileResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func (r *applicationProfileResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan applicationProfileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, applicationProfileOperationTimeout)
	resp.Diagnostics.Append(diags...)
	c := r.client(plan.Context.ValueString())

	entity, diags := toApplicationProfileCreate(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	uid, err := c.CreateApplicationProfile(entity)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)

	// The uids of the packs and manifests are assigned by Palette.
	resp.Diagnostics.Append(resolveApplicationProfileUIDs(ctx, c, &plan)...)
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals(ctx))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *applicationProfileResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state applicationProfileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client(state.Context.ValueString())

	profile, err := c.GetApplicationProfile(state.ID.ValueString())
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	if profile == nil || profile.Metadata == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	tiers, err := c.GetApplicationProfileTiers(state.ID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}

	explicit := loadExplicitEmpty(ctx, req.Private)
	resp.Diagnostics.Append(flattenApplicationProfile(ctx, c, &state, profile, tiers, explicit)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update only calls Palette when the name, the tags or the packs changed, as SDK v2 did: a
// change to the description, version, cloud or context is saved in the state only.
func (r *applicationProfileResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state applicationProfileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, applicationProfileOperationTimeout)
	resp.Diagnostics.Append(diags...)
	c := r.client(plan.Context.ValueString())
	plan.ID = state.ID

	packsChanged, diags := applicationProfilePacksChanged(ctx, plan.Pack, state.Pack)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !plan.Name.Equal(state.Name) || !plan.Tags.Equal(state.Tags) || packsChanged {
		// A failed update returns without saving, so Terraform keeps the prior state.
		resp.Diagnostics.Append(r.updateTiers(ctx, c, plan)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	resp.Diagnostics.Append(resolveApplicationProfileUIDs(ctx, c, &plan)...)
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals(ctx))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *applicationProfileResource) updateTiers(ctx context.Context, c *client.V1Client, plan applicationProfileModel) diag.Diagnostics {
	var diags diag.Diagnostics
	id := plan.ID.ValueString()

	tiersCreate, tiersUpdateMap, tiersDeleteIds, d := toApplicationTiersUpdate(ctx, c, plan)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	metadata, d := toApplicationProfilePatch(ctx, plan)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}

	if err := c.CreateApplicationProfileTiers(id, tiersCreate); err != nil {
		addAPIError(&diags, err)
		return diags
	}
	for tierUID, tier := range tiersUpdateMap {
		if err := c.UpdateApplicationProfileTiers(id, tierUID, tier); err != nil {
			addAPIError(&diags, err)
			return diags
		}
	}
	if err := c.DeleteApplicationProfileTiers(id, tiersDeleteIds); err != nil {
		addAPIError(&diags, err)
		return diags
	}
	if err := c.PatchApplicationProfile(id, metadata); err != nil {
		addAPIError(&diags, err)
	}
	return diags
}

func (r *applicationProfileResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state applicationProfileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, applicationProfileOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.client(state.Context.ValueString()).DeleteApplicationProfile(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState resolves an application profile from the import ID, which supports three formats:
//
//	NAME_or_UID                        — context defaults to "project", version defaults to "1.0.0"
//	NAME_or_UID:CONTEXT                — version defaults to "1.0.0"
//	NAME_or_UID:CONTEXT:VERSION
func (r *applicationProfileResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	importID := req.ID
	if importID == "" {
		resp.Diagnostics.AddError("application profile import ID is required", "")
		return
	}

	parts := strings.Split(importID, ":")
	if len(parts) > 3 {
		resp.Diagnostics.AddError(fmt.Sprintf("invalid import ID format: expected NAME_or_UID, NAME_or_UID:CONTEXT, or NAME_or_UID:CONTEXT:VERSION, got %q", importID), "")
		return
	}

	idOrName := strings.TrimSpace(parts[0])
	resourceContext := "project"
	version := "1.0.0"

	if len(parts) >= 2 && strings.TrimSpace(parts[1]) != "" {
		resourceContext = strings.TrimSpace(parts[1])
	}
	if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
		version = strings.TrimSpace(parts[2])
	}

	validContexts := map[string]bool{"project": true, "tenant": true, "system": true}
	if !validContexts[resourceContext] {
		resp.Diagnostics.AddError(fmt.Sprintf("invalid context %q: must be one of project, tenant, or system", resourceContext), "")
		return
	}

	c := r.client(resourceContext)

	// 1) Try treating the ID as a UID first (backward-compatible with existing imports)
	appProfile, err := c.GetApplicationProfile(idOrName)
	if err == nil && appProfile != nil && appProfile.Metadata != nil {
		resolvedVersion := ""
		if appProfile.Spec != nil {
			resolvedVersion = appProfile.Spec.Version
		}
		// If user explicitly provided a version, validate it matches
		if len(parts) == 3 && resolvedVersion != version {
			resp.Diagnostics.AddError(fmt.Sprintf("application profile version mismatch: requested %q but profile UID %q has version %q", version, idOrName, resolvedVersion), "")
			return
		}
		resp.Diagnostics.Append(setApplicationProfileImportState(ctx, resp, appProfile.Metadata.Name, resolvedVersion, resourceContext, appProfile.Metadata.UID)...)
		return
	}

	// 2) Treat as NAME: look up by name + version using the SDK helper
	profile, profileUID, resolvedVersion, err := c.GetApplicationProfileByNameAndVersion(idOrName, version)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("application profile %q with version %q not found in context %q: %s", idOrName, version, resourceContext, err), "")
		return
	}
	if profile == nil || profile.Metadata == nil {
		resp.Diagnostics.AddError(fmt.Sprintf("application profile %q not found in context %q", idOrName, resourceContext), "")
		return
	}
	resp.Diagnostics.Append(setApplicationProfileImportState(ctx, resp, profile.Metadata.Name, resolvedVersion, resourceContext, profileUID)...)
}

func setApplicationProfileImportState(ctx context.Context, resp *resource.ImportStateResponse, name, version, resourceContext, uid string) diag.Diagnostics {
	var diags diag.Diagnostics
	// Terraform reads the profile after this, to fill in the rest of the state.
	diags.Append(resp.State.SetAttribute(ctx, path.Root("id"), uid)...)
	diags.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
	diags.Append(resp.State.SetAttribute(ctx, path.Root("version"), version)...)
	diags.Append(resp.State.SetAttribute(ctx, path.Root("context"), resourceContext)...)
	diags.Append(resp.State.SetAttribute(ctx, path.Root("cloud"), "all")...)
	return diags
}

// refreshedOptionals lists the optional attributes that Read refreshes from Palette, to
// remember in private state which of them the configuration set to an empty value.
func (m applicationProfileModel) refreshedOptionals(ctx context.Context) map[string]attr.Value {
	values := map[string]attr.Value{}
	packs, _ := decodeApplicationProfilePacks(ctx, m.Pack)
	for _, p := range packs {
		prefix := "pack." + p.Name.ValueString() + "."
		values[prefix+"source_app_tier"] = p.SourceAppTier
		values[prefix+"registry_uid"] = p.RegistryUID
		values[prefix+"registry_name"] = p.RegistryName
		values[prefix+"tag"] = p.Tag
		values[prefix+"properties"] = p.Properties
		values[prefix+"values"] = p.Values
	}
	return values
}

func decodeApplicationProfilePacks(ctx context.Context, list types.List) ([]applicationProfilePackModel, diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var packs []applicationProfilePackModel
	diags := list.ElementsAs(ctx, &packs, false)
	return packs, diags
}

func encodeApplicationProfilePacks(ctx context.Context, packs []applicationProfilePackModel) (types.List, diag.Diagnostics) {
	return listOf(ctx, applicationProfilePackAttrTypes, packs)
}

func decodeApplicationProfileManifests(ctx context.Context, list types.List) ([]applicationProfileManifestModel, diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var manifests []applicationProfileManifestModel
	diags := list.ElementsAs(ctx, &manifests, false)
	return manifests, diags
}

// flattenApplicationProfile refreshes the state from the profile and its tiers. The description,
// version, cloud and context are not returned by the API as such and stay as they are.
func flattenApplicationProfile(ctx context.Context, c *client.V1Client, state *applicationProfileModel, profile *models.V1AppProfile, tiers []*models.V1AppTier, explicit explicitEmpty) diag.Diagnostics {
	var diags diag.Diagnostics

	tags, d := tagsToSet(ctx, profile.Metadata.Labels, state.Tags)
	diags.Append(d...)
	state.Tags = tags
	state.Name = types.StringValue(profile.Metadata.Name)

	priorPacks, d := decodeApplicationProfilePacks(ctx, state.Pack)
	diags.Append(d...)
	if !applicationProfilePacksRefreshable(priorPacks) {
		// SDK v2 skipped the refresh of the packs, and only that, when it could not convert
		// them to a request: see applicationProfilePacksRefreshable. The packs stay as they
		// are, except that the empty strings SDK v2 stored for what is not set become null.
		normalised, d := nullEmptyApplicationProfilePackValues(ctx, priorPacks, explicit)
		diags.Append(d...)
		state.Pack = normalised
		return diags
	}
	priorByName := map[string]applicationProfilePackModel{}
	for _, p := range priorPacks {
		priorByName[p.Name.ValueString()] = p
	}

	packs := make([]applicationProfilePackModel, 0, len(tiers))
	for _, tier := range tiers {
		if tier == nil || tier.Metadata == nil || tier.Spec == nil {
			continue
		}
		p, d := flattenApplicationProfilePack(ctx, c, state.ID.ValueString(), tier, priorByName, explicit)
		diags.Append(d...)
		if diags.HasError() {
			return diags
		}
		packs = append(packs, p)
	}
	list, d := encodeApplicationProfilePacks(ctx, packs)
	diags.Append(d...)
	state.Pack = list
	return diags
}

// nullEmptyApplicationProfilePackValues turns the optional values of the packs that are "" or
// {} into null, unless the configuration set them that way.
func nullEmptyApplicationProfilePackValues(ctx context.Context, packs []applicationProfilePackModel, explicit explicitEmpty) (types.List, diag.Diagnostics) {
	out := make([]applicationProfilePackModel, len(packs))
	for i, p := range packs {
		key := "pack." + p.Name.ValueString() + "."
		p.RegistryUID = explicit.refreshString(key+"registry_uid", p.RegistryUID, p.RegistryUID.ValueString())
		p.RegistryName = explicit.refreshString(key+"registry_name", p.RegistryName, p.RegistryName.ValueString())
		p.Tag = explicit.refreshString(key+"tag", p.Tag, p.Tag.ValueString())
		p.SourceAppTier = explicit.refreshString(key+"source_app_tier", p.SourceAppTier, p.SourceAppTier.ValueString())
		p.Values = explicit.refreshString(key+"values", p.Values, p.Values.ValueString())
		if !p.Properties.IsNull() && !p.Properties.IsUnknown() && len(p.Properties.Elements()) == 0 && !explicit[key+"properties"] {
			p.Properties = types.MapNull(types.StringType)
		}
		out[i] = p
	}
	return encodeApplicationProfilePacks(ctx, out)
}

func flattenApplicationProfilePack(ctx context.Context, c *client.V1Client, profileUID string, tier *models.V1AppTier, priorByName map[string]applicationProfilePackModel, explicit explicitEmpty) (applicationProfilePackModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	name := tier.Metadata.Name
	prior, hasPrior := priorByName[name]
	key := "pack." + name + "."
	tierType := ""
	if tier.Spec.Type != nil {
		tierType = string(*tier.Spec.Type)
	}

	p := applicationProfilePackModel{
		Name:         types.StringValue(name),
		RegistryUID:  types.StringNull(),
		RegistryName: types.StringNull(),
	}

	// Preserve a `uid` supplied in the configuration so state does not drift: users
	// typically supply a pack catalog UID here, whereas tier.Metadata.UID is the
	// freshly-minted UID of the tier inside this profile (PLT-2297).
	if hasPrior && !prior.UID.IsNull() && !prior.UID.IsUnknown() && prior.UID.ValueString() != "" {
		p.UID = prior.UID
	} else {
		p.UID = types.StringValue(tier.Metadata.UID)
	}

	// Registry: report the name or the uid, whichever the configuration used.
	usesRegistryName := hasPrior && prior.RegistryName.ValueString() != ""
	usesRegistryUID := hasPrior && prior.RegistryUID.ValueString() != ""
	registryUID := tier.Spec.RegistryUID
	if registryUID == "" && (usesRegistryName || usesRegistryUID) && tier.Spec.Type != nil {
		registryUID = c.GetPackRegistry(tier.Metadata.UID, tierType)
	}
	if usesRegistryName {
		if registryUID != "" {
			registryName, err := resolveRegistryUIDToName(c, registryUID)
			if err == nil && registryName != "" {
				p.RegistryName = types.StringValue(registryName)
			} else {
				// Fall back to the UID if name resolution fails
				p.RegistryUID = types.StringValue(registryUID)
			}
		}
	} else if usesRegistryUID && registryUID != "" {
		p.RegistryUID = types.StringValue(registryUID)
	}

	// PLT-2297: populate tag and install_order into state on read.
	p.Tag = explicit.refreshString(key+"tag", prior.Tag, tier.Spec.Version)
	p.InstallOrder = types.Int64Value(int64(tier.Spec.InstallOrder))
	if tier.Spec.Type != nil {
		p.Type = types.StringValue(tierType)
	} else if hasPrior && !prior.Type.IsNull() && !prior.Type.IsUnknown() {
		p.Type = prior.Type
	} else {
		p.Type = types.StringValue("spectro")
	}
	p.SourceAppTier = explicit.refreshString(key+"source_app_tier", prior.SourceAppTier, tier.Spec.SourceAppTierUID)

	// Properties: Palette masks the sensitive ones, so those keep their value from the state.
	priorProps := map[string]string{}
	if hasPrior && !prior.Properties.IsNull() && !prior.Properties.IsUnknown() {
		_ = prior.Properties.ElementsAs(ctx, &priorProps, false)
	}
	props := map[string]string{}
	for _, pt := range tier.Spec.Properties {
		if pt == nil {
			continue
		}
		if pt.Value != "********" {
			props[pt.Name] = pt.Value
		} else {
			props[pt.Name] = priorProps[pt.Name]
		}
	}
	if len(props) == 0 {
		if hasPrior && !prior.Properties.IsNull() && !prior.Properties.IsUnknown() && len(prior.Properties.Elements()) == 0 && explicit[key+"properties"] {
			p.Properties = prior.Properties
		} else {
			p.Properties = types.MapNull(types.StringType)
		}
	} else {
		m, d := types.MapValueFrom(ctx, types.StringType, props)
		diags.Append(d...)
		p.Properties = m
	}

	// Values: Palette only returns them for container tiers. Palette strips the trailing
	// newline the UI strips too, so a value that only differs in surrounding whitespace is kept.
	if tierType == "container" {
		if hasPrior && !prior.Values.IsNull() && !prior.Values.IsUnknown() && strings.TrimSpace(prior.Values.ValueString()) == strings.TrimSpace(tier.Spec.Values) {
			p.Values = prior.Values
		} else {
			p.Values = explicit.refreshString(key+"values", prior.Values, tier.Spec.Values)
		}
	} else if hasPrior {
		p.Values = explicit.refreshString(key+"values", prior.Values, prior.Values.ValueString())
	} else {
		p.Values = types.StringNull()
	}

	// Manifests of helm and manifest tiers.
	priorManifests, d := decodeApplicationProfileManifests(ctx, prior.Manifest)
	diags.Append(d...)
	manifests := []applicationProfileManifestModel{}
	if (tierType == "helm" || tierType == "manifest") && len(tier.Spec.Manifests) > 0 {
		for _, m := range tier.Spec.Manifests {
			if m == nil {
				continue
			}
			content, err := c.GetApplicationProfileTierManifestContent(profileUID, tier.Metadata.UID, m.UID)
			if err != nil {
				addAPIError(&diags, err)
				return p, diags
			}
			for _, pm := range priorManifests {
				if pm.Name.ValueString() == m.Name && !pm.Content.IsNull() && !pm.Content.IsUnknown() &&
					strings.TrimSpace(pm.Content.ValueString()) == strings.TrimSpace(content) {
					content = pm.Content.ValueString()
					break
				}
			}
			manifests = append(manifests, applicationProfileManifestModel{
				UID:     types.StringValue(m.UID),
				Name:    types.StringValue(m.Name),
				Content: types.StringValue(content),
			})
		}
	} else {
		manifests = priorManifests
	}
	list, d := listOf(ctx, applicationProfileManifestAttrTypes, manifests)
	diags.Append(d...)
	p.Manifest = list
	return p, diags
}

// resolveApplicationProfileUIDs fills in the uids of the packs and manifests that are still
// unknown after the profile was created or updated. Palette assigns them.
func resolveApplicationProfileUIDs(ctx context.Context, c *client.V1Client, plan *applicationProfileModel) diag.Diagnostics {
	var diags diag.Diagnostics
	packs, d := decodeApplicationProfilePacks(ctx, plan.Pack)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}

	manifestsOf := make([][]applicationProfileManifestModel, len(packs))
	unknown := false
	for i, p := range packs {
		if p.UID.IsUnknown() {
			unknown = true
		}
		manifestsOf[i], d = decodeApplicationProfileManifests(ctx, p.Manifest)
		diags.Append(d...)
		for _, m := range manifestsOf[i] {
			if m.UID.IsUnknown() {
				unknown = true
			}
		}
	}
	if !unknown || diags.HasError() {
		return diags
	}

	var tiers []*models.V1AppTier
	if applicationProfilePacksRefreshable(packs) {
		var err error
		tiers, err = c.GetApplicationProfileTiers(plan.ID.ValueString())
		if err != nil {
			diags.AddWarning("Unable to read the application profile tiers", err.Error())
			tiers = nil
		}
	}
	tierByName := map[string]*models.V1AppTier{}
	for _, t := range tiers {
		if t != nil && t.Metadata != nil {
			tierByName[t.Metadata.Name] = t
		}
	}

	for i := range packs {
		tier := tierByName[packs[i].Name.ValueString()]
		if packs[i].UID.IsUnknown() {
			packs[i].UID = types.StringNull()
			if tier != nil {
				packs[i].UID = types.StringValue(tier.Metadata.UID)
			}
		}
		for j := range manifestsOf[i] {
			if !manifestsOf[i][j].UID.IsUnknown() {
				continue
			}
			manifestsOf[i][j].UID = types.StringNull()
			if tier == nil || tier.Spec == nil {
				continue
			}
			for _, m := range tier.Spec.Manifests {
				if m != nil && m.Name == manifestsOf[i][j].Name.ValueString() {
					manifestsOf[i][j].UID = types.StringValue(m.UID)
					break
				}
			}
		}
		packs[i].Manifest, d = listOf(ctx, applicationProfileManifestAttrTypes, manifestsOf[i])
		diags.Append(d...)
	}
	plan.Pack, d = encodeApplicationProfilePacks(ctx, packs)
	diags.Append(d...)
	return diags
}

// applicationProfilePacksRefreshable reports whether Read refreshes the packs from Palette.
// SDK v2 converted the packs to a cluster profile request first, and when that failed it
// returned without refreshing them. The conversion fails for a pack that has both registry_uid
// and registry_name, and for a pack that is not a manifest pack, has no uid and does not give
// a tag and a registry. As the uid is only known once the packs have been refreshed, a pack
// that is not configured with its uid, or a tag and a registry, has never been refreshed.
func applicationProfilePacksRefreshable(packs []applicationProfilePackModel) bool {
	for _, p := range packs {
		if p.RegistryUID.ValueString() != "" && p.RegistryName.ValueString() != "" {
			return false
		}
		if p.Type.ValueString() == "manifest" || p.UID.ValueString() != "" {
			continue
		}
		if p.Name.ValueString() == "" || p.Tag.ValueString() == "" ||
			(p.RegistryUID.ValueString() == "" && p.RegistryName.ValueString() == "") {
			return false
		}
	}
	return true
}

// applicationProfilePacksChanged compares the packs as configured: the uids are computed, and a
// value or manifest content that only differs in surrounding whitespace is not a change.
func applicationProfilePacksChanged(ctx context.Context, plan, state types.List) (bool, diag.Diagnostics) {
	normalise := func(list types.List) (types.List, diag.Diagnostics) {
		packs, diags := decodeApplicationProfilePacks(ctx, list)
		for i := range packs {
			packs[i].UID = types.StringNull()
			if !packs[i].Values.IsNull() && !packs[i].Values.IsUnknown() {
				packs[i].Values = types.StringValue(strings.TrimSpace(packs[i].Values.ValueString()))
			}
			manifests, d := decodeApplicationProfileManifests(ctx, packs[i].Manifest)
			diags.Append(d...)
			for j := range manifests {
				manifests[j].UID = types.StringNull()
				if !manifests[j].Content.IsNull() && !manifests[j].Content.IsUnknown() {
					manifests[j].Content = types.StringValue(strings.TrimSpace(manifests[j].Content.ValueString()))
				}
			}
			packs[i].Manifest, d = listOf(ctx, applicationProfileManifestAttrTypes, manifests)
			diags.Append(d...)
		}
		out, d := encodeApplicationProfilePacks(ctx, packs)
		diags.Append(d...)
		return out, diags
	}
	p, diags := normalise(plan)
	s, d := normalise(state)
	diags.Append(d...)
	if diags.HasError() {
		return false, diags
	}
	return !p.Equal(s), diags
}

func toApplicationProfileCreate(ctx context.Context, plan applicationProfileModel) (*models.V1AppProfileEntity, diag.Diagnostics) {
	labels, diags := tagsFromSet(ctx, plan.Tags)
	entity := &models.V1AppProfileEntity{
		Metadata: &models.V1ObjectMetaInputEntity{
			Name: plan.Name.ValueString(),
			Annotations: map[string]string{
				"description": plan.Description.ValueString(),
			},
			Labels: labels,
		},
		Spec: &models.V1AppProfileEntitySpec{
			Template: &models.V1AppProfileTemplateEntity{},
			Version:  plan.Version.ValueString(),
		},
	}

	packs, d := decodeApplicationProfilePacks(ctx, plan.Pack)
	diags.Append(d...)
	tiers := make([]*models.V1AppTierEntity, 0, len(packs))
	for _, pack := range packs {
		tier, d := toApplicationProfilePackCreate(ctx, pack)
		diags.Append(d...)
		if d.HasError() {
			return nil, diags
		}
		tiers = append(tiers, tier)
	}
	entity.Spec.Template.AppTiers = tiers
	return entity, diags
}

func toApplicationProfilePackCreate(ctx context.Context, p applicationProfilePackModel) (*models.V1AppTierEntity, diag.Diagnostics) {
	var diags diag.Diagnostics
	pName := p.Name.ValueString()

	// Validate that both registry_uid and registry_name are not provided together
	if p.RegistryUID.ValueString() != "" && p.RegistryName.ValueString() != "" {
		diags.AddError(fmt.Sprintf("pack %s: only one of 'registry_uid' or 'registry_name' can be specified, not both", pName), "")
		return nil, diags
	}

	pType := models.V1AppTierType(p.Type.ValueString())
	// PLT-2297: propagate install_order to the API on create.
	tier := &models.V1AppTierEntity{
		Name:             spectypes.Ptr(pName),
		Version:          p.Tag.ValueString(),
		SourceAppTierUID: p.SourceAppTier.ValueString(),
		RegistryUID:      p.RegistryUID.ValueString(),
		Type:             &pType,
		InstallOrder:     SafeInt32(int(p.InstallOrder.ValueInt64())),
		// UI strips a single newline, so we should do the same
		Values:     strings.TrimSpace(p.Values.ValueString()),
		Properties: toPropertiesTier(ctx, p.Properties),
	}

	manifests, d := decodeApplicationProfileManifests(ctx, p.Manifest)
	diags.Append(d...)
	tier.Manifests = make([]*models.V1ManifestInputEntity, 0, len(manifests))
	for _, m := range manifests {
		tier.Manifests = append(tier.Manifests, &models.V1ManifestInputEntity{
			Content: strings.TrimSpace(m.Content.ValueString()),
			Name:    m.Name.ValueString(),
		})
	}
	return tier, diags
}

// toApplicationTiersUpdate splits the packs into those to create, to update and to delete, based
// on the tiers the profile has now.
func toApplicationTiersUpdate(ctx context.Context, c *client.V1Client, plan applicationProfileModel) ([]*models.V1AppTierEntity, map[string]*models.V1AppTierUpdateEntity, []string, diag.Diagnostics) {
	var diags diag.Diagnostics
	previousTiers, err := c.GetApplicationProfileTiers(plan.ID.ValueString())
	if err != nil {
		addAPIError(&diags, err)
		return nil, nil, nil, diags
	}

	previousTiersMap := map[string]*models.V1AppTier{}
	for _, tier := range previousTiers {
		previousTiersMap[tier.Metadata.Name] = tier
	}

	packs, d := decodeApplicationProfilePacks(ctx, plan.Pack)
	diags.Append(d...)

	var createTiers []*models.V1AppTierEntity
	updateTiersMap := map[string]*models.V1AppTierUpdateEntity{}
	createTiersMap := map[string]*models.V1AppTierEntity{}
	for _, pack := range packs {
		if _, found := previousTiersMap[pack.Name.ValueString()]; found {
			t, d := toApplicationProfilePackUpdate(ctx, pack)
			diags.Append(d...)
			updateTiersMap[t.Name] = t
		} else {
			t, d := toApplicationProfilePackCreate(ctx, pack)
			diags.Append(d...)
			if d.HasError() {
				return nil, nil, nil, diags
			}
			createTiers = append(createTiers, t)
			createTiersMap[*t.Name] = t
		}
	}

	updateTiersMapID := map[string]*models.V1AppTierUpdateEntity{}
	var deleteTiers []string
	for _, tier := range previousTiers {
		_, create := createTiersMap[tier.Metadata.Name]
		_, update := updateTiersMap[tier.Metadata.Name]
		if !create && !update {
			deleteTiers = append(deleteTiers, tier.Metadata.UID)
		}
		if update {
			updateTiersMapID[tier.Metadata.UID] = updateTiersMap[tier.Metadata.Name]
		}
	}
	return createTiers, updateTiersMapID, deleteTiers, diags
}

func toApplicationProfilePatch(ctx context.Context, plan applicationProfileModel) (*models.V1AppProfileMetaEntity, diag.Diagnostics) {
	labels, diags := tagsFromSet(ctx, plan.Tags)
	return &models.V1AppProfileMetaEntity{
		Metadata: &models.V1AppProfileMetaUpdateEntity{
			Annotations: map[string]string{
				"description": plan.Description.ValueString(),
			},
			Labels: labels,
		},
	}, diags
}

func toPropertiesTier(ctx context.Context, properties types.Map) []*models.V1AppTierPropertyEntity {
	pProperties := make([]*models.V1AppTierPropertyEntity, 0)
	if properties.IsNull() || properties.IsUnknown() {
		return pProperties
	}
	values := map[string]string{}
	_ = properties.ElementsAs(ctx, &values, false)
	names := make([]string, 0, len(values))
	for k := range values {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		pProperties = append(pProperties, &models.V1AppTierPropertyEntity{Name: k, Value: values[k]})
	}
	return pProperties
}

func toApplicationProfilePackUpdate(ctx context.Context, p applicationProfilePackModel) (*models.V1AppTierUpdateEntity, diag.Diagnostics) {
	manifests, diags := decodeApplicationProfileManifests(ctx, p.Manifest)
	entities := make([]*models.V1ManifestRefUpdateEntity, 0, len(manifests))
	for _, m := range manifests {
		entities = append(entities, &models.V1ManifestRefUpdateEntity{
			Content: strings.TrimSpace(m.Content.ValueString()),
			Name:    spectypes.Ptr(m.Name.ValueString()),
		})
	}
	// PLT-2297: propagate install_order on updates too, so re-ordering packs in HCL reaches the API.
	return &models.V1AppTierUpdateEntity{
		Name:         p.Name.ValueString(),
		Version:      p.Tag.ValueString(),
		Manifests:    entities,
		InstallOrder: SafeInt32(int(p.InstallOrder.ValueInt64())),
		// UI strips a single newline, so we should do the same
		Values:     strings.TrimSpace(p.Values.ValueString()),
		Properties: toPropertiesTier(ctx, p.Properties),
	}, diags
}
