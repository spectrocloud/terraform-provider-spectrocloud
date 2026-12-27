package spectrocloud

import (
	"context"
	"fmt"
	"log"
	"reflect"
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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
)

var (
	_ resource.Resource                = &clusterProfileResource{}
	_ resource.ResourceWithConfigure   = &clusterProfileResource{}
	_ resource.ResourceWithImportState = &clusterProfileResource{}
	_ resource.ResourceWithModifyPlan  = &clusterProfileResource{}
)

// The timeouts are declared, but no operation waits on them.
const clusterProfileOperationTimeout = 20 * time.Second

const immutableClusterProfilesFlag = "immutable-clusterprofiles"

// NewClusterProfileResource returns the spectrocloud_cluster_profile resource.
func NewClusterProfileResource() resource.Resource {
	return &clusterProfileResource{}
}

type clusterProfileResource struct {
	frameworkResource
}

func (r *clusterProfileResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster_profile"
}

func (r *clusterProfileResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// SDK v2 had schema version 0.
		Version:     0,
		Description: "The Cluster Profile resource allows you to create and manage cluster profiles.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Name of the cluster profile.",
			},
			"version": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("1.0.0"), // default as in UI
				Description: "Version of the cluster profile. Defaults to '1.0.0'. Must be a valid " +
					"semantic version (e.g. `1.2.3`) or a short/coerced form (e.g. `1`, `1.2`, `v1.2.3`) - " +
					"malformed versions (e.g. `1.2.3.beta`, `V1.2.3`, `chart-v1.2.3`) are rejected by the API " +
					"on create and update. " +
					"\n\n" +
					"Default behavior (no feature flag set): changing this value on an existing " +
					"profile updates the version in place via `PUT /v1/clusterprofiles/{uid}`, " +
					"which destroys the previous version. This is the legacy behavior preserved " +
					"for backward compatibility. " +
					"\n\n" +
					"When the `immutable-clusterprofiles` feature_preview flag is enabled, " +
					"changing this value triggers a Terraform resource **replacement** " +
					"instead of an in-place update. Combined with " +
					"`skip_destroy = true` and `lifecycle { create_before_destroy = true }`, " +
					"the new version is created by cloning from the existing Palette lineage " +
					"while the previous version is preserved untouched in Palette. The Terraform " +
					"resource id is set once at Create time and never mutates mid-update, " +
					"so outputs that reference `.id` always reflect the current " +
					"version without needing `terraform apply -refresh-only`.",
			},
			"skip_destroy": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
				Description: "When `true`, `terraform destroy` removes the cluster profile from " +
					"Terraform state without calling the Palette delete API, leaving the " +
					"underlying profile version intact in Palette. " +
					"\n\n" +
					"This is the standard Terraform preservation pattern for " +
					"immutable-versioned resources. Combined with the `immutable-clusterprofiles` " +
					"feature_preview flag and `lifecycle { create_before_destroy = true }`, it " +
					"lets you bump the `version` field as a normal in-HCL edit while every " +
					"previous version stays preserved in Palette -- Terraform's state advances " +
					"cleanly to the new version while older versions remain immutable in Palette. " +
					"Defaults to `false`.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString("project"),
				Validators: []validator.String{stringvalidator.OneOf("", "project", "tenant", "system")},
				Description: "The context of the cluster profile. Allowed values are `project` or `tenant`. " +
					"Default value is `project`. " + PROJECT_NAME_NUANCE,
			},
			"tags": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "A list of tags to be applied to the cluster. Tags must be in the form of `key:value`.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "Description of the cluster profile.",
			},
			"cloud": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString("all"),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				// Removing validation to support custom clouds
				Description: "Specify the infrastructure provider the cluster profile is for. Only Palette supported infrastructure providers can be used. The supported cloud types are - `all, aws, azure, gcp, vsphere, maas, virtual, baremetal, eks, aks, edge-native, generic, and gke` or any custom cloud provider registered in Palette, e.g., `nutanix`." +
					"If the value is set to `all`, then the type must be set to `add-on`. Otherwise, the cluster profile may be incompatible with other providers. Default value is `all`.",
			},
			"type": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString("add-on"),
				Validators:    []validator.String{stringvalidator.OneOf("add-on", "cluster", "infra", "system")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "Specify the cluster profile type to use. Allowed values are `cluster`, `infra`, `add-on`, and `system`. These values map to the following User Interface (UI) labels. Use the value ' cluster ' for a **Full** cluster profile." + "For an Infrastructure cluster profile, use the value `infra`; for an Add-on cluster profile, use the value `add-on`." + "System cluster profiles can be specified using the value `system`. To learn more about cluster profiles, refer to the [Cluster Profile](https://docs.spectrocloud.com/cluster-profiles) documentation. Default value is `add-on`.",
			},
		},
		Blocks: map[string]schema.Block{
			"profile_variables": schema.ListNestedBlock{
				Validators: atMostOne(),
				Description: "List of variables for the cluster profile. During Day 2 operations, variable updates are prioritized over pack updates due to variable reference constraints. " +
					"Any additions or removals will apply variable changes first, followed by pack updates.",
				NestedObject: schema.NestedBlockObject{
					Blocks: map[string]schema.Block{
						"variable": schema.ListNestedBlock{
							Validators: []validator.List{listvalidator.SizeAtLeast(1)},
							NestedObject: schema.NestedBlockObject{
								Attributes: map[string]schema.Attribute{
									"name": schema.StringAttribute{
										Required:    true,
										Description: "The name of the variable should be unique among variables.",
									},
									"display_name": schema.StringAttribute{
										Required:    true,
										Description: "The display name of the variable should be unique among variables.",
									},
									"format": schema.StringAttribute{
										Optional:    true,
										Computed:    true,
										Default:     stringdefault.StaticString("string"),
										Validators:  []validator.String{stringvalidator.OneOf("string", "number", "boolean", "ipv4", "ipv4cidr", "ipv6", "version", "base64")},
										Description: "The format of the variable. Default is `string`, `format` field can only be set during cluster profile creation. Allowed formats include `string`, `number`, `boolean`, `ipv4`, `ipv4cidr`, `ipv6`, `version`, `base64`.",
									},
									"description": schema.StringAttribute{
										Optional:    true,
										Description: "The description of the variable.",
									},
									"default_value": schema.StringAttribute{
										Optional:    true,
										Description: "The default value of the variable. If the format is `multiline`, then the default value should be a multi-line string. If the input type is `dropdown`, then the default value should be a option label.",
									},
									"regex": schema.StringAttribute{
										Optional:    true,
										Description: "Regular expression pattern which the variable value must match.",
									},
									"required": schema.BoolAttribute{
										Optional:    true,
										Description: "The `required` to specify if the variable is optional or mandatory. If it is mandatory then default value must be provided.",
									},
									"immutable": schema.BoolAttribute{
										Optional:    true,
										Description: "If `immutable` is set to `true`, then variable value can't be editable. By default the `immutable` flag will be set to `false`.",
									},
									"is_sensitive": schema.BoolAttribute{
										Optional:    true,
										Description: "If `is_sensitive` is set to `true`, then default value will be masked. By default the `is_sensitive` flag will be set to false.",
									},
									"hidden": schema.BoolAttribute{
										Optional:    true,
										Description: "If `hidden` is set to `true`, then variable will be hidden for overriding the value. By default the `hidden` flag will be set to `false`.",
									},
									"input_type": schema.StringAttribute{
										Optional:    true,
										Computed:    true,
										Default:     stringdefault.StaticString("text"),
										Validators:  []validator.String{stringvalidator.OneOf("text", "dropdown", "multiline")},
										Description: "The input type of the variable. Defaults to `text` for backward compatibility. Allowed input types include `text`, `dropdown`, `multiline`.",
									},
								},
								Blocks: map[string]schema.Block{
									"options": schema.ListNestedBlock{
										Description: "The options of the variable. Only applicable for dropdown input type.",
										NestedObject: schema.NestedBlockObject{
											Attributes: map[string]schema.Attribute{
												"default": schema.BoolAttribute{
													Computed:      true,
													PlanModifiers: []planmodifier.Bool{keepOptionDefaultOfSameOption{}},
													Description:   "The default value of the option.",
												},
												"description": schema.StringAttribute{
													Optional:    true,
													Description: "The description of the option.",
												},
												"label": schema.StringAttribute{
													Required:    true,
													Description: "The label of the option.",
												},
												"value": schema.StringAttribute{
													Required:    true,
													Description: "The value of the option.",
												},
											},
										},
									},
								},
							},
						},
					},
				},
			},
			"pack":     clusterProfilePackBlock(true),
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

// clusterProfilePackBlock is the pack block of the cluster profile, and of the profiles of an
// addon deployment. The plan modifiers that keep a computed uid from the state work for a list,
// not for the elements of a set.
func clusterProfilePackBlock(keepUIDs bool) schema.ListNestedBlock {
	var uidModifiers []planmodifier.String
	var manifestUIDModifiers []planmodifier.String
	if keepUIDs {
		uidModifiers = []planmodifier.String{keepPackUIDOfSamePack{}}
		manifestUIDModifiers = []planmodifier.String{keepManifestUIDOfSameName{}}
	}
	return schema.ListNestedBlock{
		Description: "For packs of type `spectro`, `helm`, and `manifest`, at least one pack must be specified.",
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"uid": schema.StringAttribute{
					Optional:      true,
					Computed:      true,
					PlanModifiers: uidModifiers,
					Description:   "The unique identifier of the pack. The value can be looked up using the [`spectrocloud_pack`](https://registry.terraform.io/providers/spectrocloud/spectrocloud/latest/docs/data-sources/pack) data source. This value is required if the pack type is `spectro` and for `helm` if the chart is from a public helm registry. If not provided, all of `name`, `tag`, and `registry_uid` must be specified to resolve the pack UID internally.",
				},
				"type": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Default:     stringdefault.StaticString("spectro"),
					Description: "The type of the pack. Allowed values are `spectro`, `manifest`, `helm`, or `oci`. The default value is spectro. If using an OCI registry for pack, set the type to `oci`.",
				},
				"name": schema.StringAttribute{
					Required:    true,
					Description: "The name of the pack. The name must be unique within the cluster profile. ",
				},
				"registry_uid": schema.StringAttribute{
					Optional: true,
					Description: "The registry UID of the pack. The registry UID is the unique identifier of the registry. " +
						"This attribute is required if there is more than one registry that contains a pack with the same name. " +
						"If `uid` is not provided, this field is required along with `name` and `tag` to resolve the pack UID internally. " +
						"Either `registry_uid` or `registry_name` can be specified, but not both.",
				},
				"registry_name": schema.StringAttribute{
					Optional: true,
					Description: "The registry name of the pack. The registry name is the human-readable name of the registry. " +
						"This attribute can be used instead of `registry_uid` for better readability. " +
						"If `uid` is not provided, this field can be used along with `name` and `tag` to resolve the pack UID internally. " +
						"Either `registry_uid` or `registry_name` can be specified, but not both.",
				},
				"tag": schema.StringAttribute{
					Optional: true,
					Description: "The tag of the pack. The tag is the version of the pack. This attribute is required if the pack type is `spectro` or `helm`. " +
						"If `uid` is not provided, this field is required along with `name` and `registry_uid` (or `registry_name`) to resolve the pack UID internally.",
				},
				"values": schema.StringAttribute{
					Optional:    true,
					Description: "The values of the pack. The values are the configuration values of the pack. The values are specified in YAML format. ",
				},
			},
			Blocks: map[string]schema.Block{
				"manifest": schema.ListNestedBlock{
					NestedObject: schema.NestedBlockObject{
						Attributes: map[string]schema.Attribute{
							"uid": schema.StringAttribute{
								Computed:      true,
								PlanModifiers: manifestUIDModifiers,
							},
							"name": schema.StringAttribute{
								Required:    true,
								Description: "The name of the manifest. The name must be unique within the pack. ",
							},
							"content": schema.StringAttribute{
								Required:    true,
								Description: "The content of the manifest. The content is the YAML content of the manifest. ",
							},
						},
					},
				},
			},
		},
	}
}

// keepPackUIDOfSamePack keeps the uid of a pack, which the configuration does not set, across
// updates while the pack is still the one at the same position in the state: the Framework marks
// every computed attribute of a nested block unknown as soon as anything in the resource changes.
type keepPackUIDOfSamePack struct{}

func (keepPackUIDOfSamePack) Description(context.Context) string {
	return "Keeps the uid of a pack that has the same name, tag, registry and type as in the state."
}

func (m keepPackUIDOfSamePack) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (keepPackUIDOfSamePack) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() || req.StateValue.IsNull() || req.StateValue.IsUnknown() || !req.PlanValue.IsUnknown() || req.State.Raw.IsNull() {
		return
	}
	pack := req.Path.ParentPath()
	if unchangedStrings(ctx, req.Plan, req.State, pack, "name", "tag", "registry_uid", "registry_name", "type") {
		resp.PlanValue = req.StateValue
	}
}

// keepOptionDefaultOfSameOption keeps the computed `default` of a variable option across updates
// while the option, and the variable that holds it, are still the ones at the same position in
// the state.
type keepOptionDefaultOfSameOption struct{}

func (keepOptionDefaultOfSameOption) Description(context.Context) string {
	return "Keeps the default flag of an option that has the same value, in a variable that has the same name, as in the state."
}

func (m keepOptionDefaultOfSameOption) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (keepOptionDefaultOfSameOption) PlanModifyBool(ctx context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() || !req.PlanValue.IsUnknown() || req.State.Raw.IsNull() {
		return
	}
	option := req.Path.ParentPath()
	variable := option.ParentPath().ParentPath()
	if unchangedStrings(ctx, req.Plan, req.State, option, "value") && unchangedStrings(ctx, req.Plan, req.State, variable, "name") {
		resp.PlanValue = req.StateValue
	}
}

// sameStrings reports whether the named string attributes of the element at parent have the same
// known value in the plan and in the state.
func unchangedStrings(ctx context.Context, plan tfsdk.Plan, state tfsdk.State, parent path.Path, names ...string) bool {
	for _, name := range names {
		var planValue, stateValue types.String
		if plan.GetAttribute(ctx, parent.AtName(name), &planValue).HasError() ||
			state.GetAttribute(ctx, parent.AtName(name), &stateValue).HasError() {
			return false
		}
		if planValue.IsUnknown() || stateValue.IsUnknown() || !planValue.Equal(stateValue) {
			return false
		}
	}
	return true
}

func (r *clusterProfileResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// ModifyPlan applies the `immutable-clusterprofiles` feature flag at plan time. With the flag on,
// a new version replaces the resource (and needs skip_destroy, so the old version stays in
// Palette), and a change to a version that is not new is rejected, as a published version is
// immutable.
func (r *clusterProfileResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() || !isFeaturePreviewEnabled(immutableClusterProfilesFlag) {
		return
	}
	var plan, state clusterProfileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := plan.Name.ValueString()

	if !plan.Version.Equal(state.Version) {
		// A version bump: replace the resource, and require skip_destroy, so the replacement's
		// Delete does not remove the previous version from Palette.
		resp.RequiresReplace = append(resp.RequiresReplace, path.Root("version"))
		if !plan.SkipDestroy.ValueBool() {
			resp.Diagnostics.AddError(fmt.Sprintf(
				"immutable-clusterprofiles: version changes on %q require skip_destroy = true and "+
					"lifecycle { create_before_destroy = true } on the resource, so that the previous "+
					"version is preserved in Palette while Terraform replaces the resource. Add both to "+
					"your resource block:\n\n"+
					"  resource \"spectrocloud_cluster_profile\" %q {\n"+
					"    # ...\n"+
					"    skip_destroy = true\n\n"+
					"    lifecycle {\n"+
					"      create_before_destroy = true\n"+
					"    }\n"+
					"  }\n\n"+
					"This follows the standard Terraform immutable-versioned-resource "+
					"pattern used by aws_lambda_layer_version and similar resources. See the "+
					"\"Immutable versioning\" section of the spectrocloud_cluster_profile docs for a "+
					"full example.",
				name, name), "")
		}
		return
	}

	// The version did not change, so none of the content may.
	var changed []string
	if !plan.Name.Equal(state.Name) {
		changed = append(changed, "name")
	}
	if !sameTags(ctx, plan.Tags, state.Tags) {
		changed = append(changed, "tags")
	}
	if plan.Description.ValueString() != state.Description.ValueString() {
		changed = append(changed, "description")
	}
	planPacks, d1 := decodeClusterProfilePacks(ctx, plan.Pack)
	statePacks, d2 := decodeClusterProfilePacks(ctx, state.Pack)
	planVars, d3 := decodeClusterProfileVariables(ctx, plan.ProfileVariables)
	stateVars, d4 := decodeClusterProfileVariables(ctx, state.ProfileVariables)
	for _, d := range []diag.Diagnostics{d1, d2, d3, d4} {
		resp.Diagnostics.Append(d...)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if !reflect.DeepEqual(canonicalClusterProfilePacks(ctx, planPacks), canonicalClusterProfilePacks(ctx, statePacks)) {
		changed = append(changed, "pack")
	}
	if !reflect.DeepEqual(canonicalClusterProfileVariables(ctx, planVars), canonicalClusterProfileVariables(ctx, stateVars)) {
		changed = append(changed, "profile_variables")
	}
	if len(changed) > 0 {
		version := plan.Version.ValueString()
		resp.Diagnostics.AddError(fmt.Sprintf(
			"immutable-clusterprofiles: cluster profile versions are immutable. "+
				"Detected changes to field(s) %v on %q (version %q) without a corresponding "+
				"version bump. To push these changes, increment the version field "+
				"(e.g., %q -> %q) so the provider creates a new immutable version via the "+
				"clone endpoint while the previous version is preserved in Palette. If you "+
				"intentionally want to mutate the existing version in place, remove the "+
				"\"immutable-clusterprofiles\" feature_preview flag from your provider block "+
				"(note: this reverts to the legacy destructive PUT behavior and is not "+
				"recommended).",
			changed, name, version, version, bumpPatchHint(version)), "")
	}
}

func sameTags(ctx context.Context, a, b types.Set) bool {
	tags := func(s types.Set) []string {
		out, _ := stringsFromSet(ctx, s)
		sort.Strings(out)
		if out == nil {
			out = []string{}
		}
		return out
	}
	return reflect.DeepEqual(tags(a), tags(b))
}

// bumpPatchHint returns a best-effort "next patch version" suggestion for the
// error message, purely cosmetic. If the version string isn't in a recognizable
// semver shape, it returns "<next-version>" as a placeholder.
func bumpPatchHint(current string) string {
	// Cheap heuristic: if the last segment is an integer, bump it by 1.
	// Otherwise fall back to a placeholder.
	parts := strings.Split(current, ".")
	if len(parts) == 0 {
		return "<next-version>"
	}
	last := parts[len(parts)-1]
	n := 0
	if _, err := fmt.Sscanf(last, "%d", &n); err != nil || n < 0 {
		return "<next-version>"
	}
	parts[len(parts)-1] = fmt.Sprintf("%d", n+1)
	return strings.Join(parts, ".")
}

// findAnyExistingProfileVersionUID returns the UID of any existing version of
// the given profile name in the current scope, or an empty string if none exists.
// Palette models every profile version as a separate object with its own UID, so finding
// a clone source is a name lookup across the listing endpoint.
func findAnyExistingProfileVersionUID(c *client.V1Client, name string) (string, error) {
	profiles, err := c.GetClusterProfiles()
	if err != nil {
		return "", err
	}
	for _, p := range profiles {
		if p.Metadata != nil && p.Metadata.Name == name {
			return p.Metadata.UID, nil
		}
	}
	return "", nil
}

func (r *clusterProfileResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config clusterProfileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, clusterProfileOperationTimeout)
	resp.Diagnostics.Append(diags...)
	c := r.client(plan.Context.ValueString())

	configPacks, d := decodeClusterProfilePacks(ctx, config.Pack)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	version := plan.Version.ValueString()
	immutable := isFeaturePreviewEnabled(immutableClusterProfilesFlag)

	// immutable-clusterprofiles: this is the Create half of the replacement lifecycle of an
	// immutable-versioned resource. When the version of an existing resource is bumped,
	// ModifyPlan plans a replacement, and (with `create_before_destroy`) the new resource is
	// created first, against an existing Palette lineage: Palette models a new version as a
	// clone of any existing version, which is then given the content of the configuration.
	if immutable {
		// A profile that already has this name and version is adopted. That covers re-applies,
		// two state files that declare the same profile, and a version created in the UI.
		existingUID, lookupErr := c.GetClusterProfileUID(name, version)
		if lookupErr == nil && existingUID != "" {
			log.Printf("immutable-clusterprofiles: profile %s version %s already exists (UID %s), adopting", name, version, existingUID)
			plan.ID = types.StringValue(existingUID)
			r.finishWrite(ctx, c, &plan, resp)
			return
		}

		sourceUID, err := findAnyExistingProfileVersionUID(c, name)
		if err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
		if sourceUID != "" {
			log.Printf("immutable-clusterprofiles: cloning profile %s to create version %s from existing lineage source UID %s", name, version, sourceUID)
			newUID, err := c.CloneClusterProfile(sourceUID, &models.V1ClusterProfileCloneEntity{
				Metadata: &models.V1ClusterProfileCloneMetaInputEntity{Name: &name, Version: version},
			})
			if err != nil {
				addAPIError(&resp.Diagnostics, err)
				return
			}
			plan.ID = types.StringValue(newUID)
			resp.Diagnostics.Append(r.fillClonedProfile(ctx, c, plan, configPacks)...)
			if resp.Diagnostics.HasError() {
				// The profile exists now, so Terraform must track it, to not create it again.
				r.keepCreated(ctx, c, &plan, resp)
				return
			}
			r.finishWrite(ctx, c, &plan, resp)
			return
		}
		// No prior version of this lineage exists: create the first version below.
		log.Printf("immutable-clusterprofiles: no prior version of %s exists, falling through to fresh Create", name)
	}

	entity, diags := toClusterProfileCreate(ctx, c, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	uid, err := c.CreateClusterProfile(entity)
	adopted := false
	if err != nil {
		if !immutable {
			addAPIError(&resp.Diagnostics, err)
			return
		}
		// If the profile already exists in Palette (another root module created it, or it
		// was created in the UI), adopt it instead of failing.
		existingUID, lookupErr := c.GetClusterProfileUID(name, version)
		if lookupErr != nil || existingUID == "" {
			addAPIError(&resp.Diagnostics, err) // the original create error
			return
		}
		log.Printf("immutable-clusterprofiles: profile %s version %s already exists (UID %s), adopting", name, version, existingUID)
		uid = existingUID
		adopted = true
	}

	// Publish only the profiles created here: an adopted profile is already published.
	if !adopted {
		if err := c.PublishClusterProfile(uid); err != nil {
			// The profile exists now, so Terraform must track it, to not create it again.
			addAPIError(&resp.Diagnostics, err)
			plan.ID = types.StringValue(uid)
			r.keepCreated(ctx, c, &plan, resp)
			return
		}
	}
	plan.ID = types.StringValue(uid)
	r.finishWrite(ctx, c, &plan, resp)
}

// fillClonedProfile gives a profile that Palette cloned from another version the content of the
// plan.
func (r *clusterProfileResource) fillClonedProfile(ctx context.Context, c *client.V1Client, plan clusterProfileModel, configPacks []clusterProfilePackModel) diag.Diagnostics {
	var diags diag.Diagnostics
	uid := plan.ID.ValueString()

	// Register any NEW variables from the configuration before updating the packs. Palette
	// validates the variables that a pack references against the variables stored on the
	// profile during UpdateClusterProfile; a clone only has the variables of its source
	// version. This only ever adds variables, never removes.
	if err := addNewProfileVariablesFromConfig(ctx, c, plan, uid); err != nil {
		addAPIError(&diags, err)
		return diags
	}

	// The clone has the content of the source version, not the content of the configuration,
	// so overwrite it with the same Update + Patch + Publish chain as an in-place update.
	cp, err := c.GetClusterProfile(uid)
	if err != nil {
		addAPIError(&diags, err)
		return diags
	}
	if cp == nil || cp.Spec == nil || cp.Spec.Published == nil {
		diags.AddError(fmt.Sprintf("cluster profile %s has no published version", uid), "")
		return diags
	}
	update, d := toClusterProfileUpdate(ctx, c, plan, cp, configPacks)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	metadata, d := toClusterProfilePatch(ctx, plan)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	if err := c.UpdateClusterProfile(update); err != nil {
		addAPIError(&diags, err)
		return diags
	}
	if err := c.PatchClusterProfile(update, metadata); err != nil {
		addAPIError(&diags, err)
		return diags
	}

	// Publish BEFORE pruning the variables: UpdateClusterProfile only writes the draft pack
	// content, and Palette validates the removal of a variable against the published content,
	// which still has the content of the source version until it is published.
	if err := c.PublishClusterProfile(uid); err != nil {
		addAPIError(&diags, err)
		return diags
	}

	// The published content now matches the configuration, so the variables can be pruned to
	// exactly the ones that the configuration declares.
	if err := pruneProfileVariablesToConfig(ctx, c, plan, uid); err != nil {
		addAPIError(&diags, err)
	}
	return diags
}

// finishWrite fills in what Palette assigns (the uids of the packs and manifests, and the default
// flag of the variable options), and saves the state. The rest of the state is the plan: the
// Framework requires the state after an apply to be what was planned.
func (r *clusterProfileResource) finishWrite(ctx context.Context, c *client.V1Client, plan *clusterProfileModel, resp *resource.CreateResponse) {
	resp.Diagnostics.Append(resolveClusterProfileComputed(ctx, c, plan)...)
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals(ctx))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// keepCreated saves the state of a profile that was created, when a later step of the creation
// failed: Terraform then marks the resource tainted, instead of creating the profile again.
func (r *clusterProfileResource) keepCreated(ctx context.Context, c *client.V1Client, plan *clusterProfileModel, resp *resource.CreateResponse) {
	resp.Diagnostics.Append(resolveClusterProfileComputed(ctx, c, plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *clusterProfileResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state clusterProfileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client(state.Context.ValueString())

	cp, err := c.GetClusterProfile(state.ID.ValueString())
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	if cp == nil {
		// Deleted - Terraform will recreate it
		resp.State.RemoveResource(ctx)
		return
	}
	if cp.Metadata == nil || cp.Spec == nil || cp.Spec.Published == nil {
		resp.Diagnostics.AddError(fmt.Sprintf("cluster profile %s has no published version", state.ID.ValueString()), "")
		return
	}

	explicit := loadExplicitEmpty(ctx, req.Private)
	resp.Diagnostics.Append(flattenClusterProfile(ctx, c, &state, cp, explicit)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *clusterProfileResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, config clusterProfileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, clusterProfileOperationTimeout)
	resp.Diagnostics.Append(diags...)
	c := r.client(plan.Context.ValueString())
	plan.ID = state.ID
	id := plan.ID.ValueString()

	// Note on interaction with `immutable-clusterprofiles`: with the flag on, ModifyPlan turns a
	// version change into a replacement (created by Create) and rejects any other change to the
	// content, so only the legacy in-place update below is reached without it.

	if !plan.ProfileVariables.Equal(state.ProfileVariables) {
		vars, d := toClusterProfileVariables(ctx, plan)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		if err := c.UpdateProfileVariables(&models.V1Variables{Variables: vars}, id); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
	}

	packsChanged, d := clusterProfilePacksChanged(ctx, plan.Pack, state.Pack)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !plan.Name.Equal(state.Name) || !sameTags(ctx, plan.Tags, state.Tags) || packsChanged ||
		plan.Description.ValueString() != state.Description.ValueString() || !plan.Version.Equal(state.Version) {
		log.Printf("Updating packs")
		cp, err := c.GetClusterProfile(id)
		if err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
		if cp == nil || cp.Spec == nil || cp.Spec.Published == nil {
			resp.Diagnostics.AddError(fmt.Sprintf("cluster profile %s has no published version", id), "")
			return
		}
		configPacks, d := decodeClusterProfilePacks(ctx, config.Pack)
		resp.Diagnostics.Append(d...)
		update, d := toClusterProfileUpdate(ctx, c, plan, cp, configPacks)
		resp.Diagnostics.Append(d...)
		metadata, d := toClusterProfilePatch(ctx, plan)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		if err := c.UpdateClusterProfile(update); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
		if err := c.PatchClusterProfile(update, metadata); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
		if err := c.PublishClusterProfile(update.Metadata.UID); err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
	}

	resp.Diagnostics.Append(resolveClusterProfileComputed(ctx, c, &plan)...)
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals(ctx))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *clusterProfileResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state clusterProfileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, clusterProfileOperationTimeout)
	resp.Diagnostics.Append(diags...)

	// skip_destroy: when set, removing the resource from Terraform state does NOT call the
	// Palette delete API. With `skip_destroy = true`, the replacement of a version bump (see
	// ModifyPlan) and `lifecycle { create_before_destroy = true }` preserve the old versions in
	// Palette while the state advances to the new version.
	if state.SkipDestroy.ValueBool() {
		log.Printf("skip_destroy: removing cluster profile %s from Terraform state without deleting from Palette", state.ID.ValueString())
		return
	}

	if err := r.client(state.Context.ValueString()).DeleteClusterProfile(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState resolves a cluster profile from the import ID, `UID_or_NAME:CONTEXT` or
// `UID_or_NAME:CONTEXT:VERSION`.
func (r *clusterProfileResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	idOrName, resourceContext, requestedVersion, err := ParseClusterProfileImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	c := r.client(resourceContext)

	// 1) Try as UID first (works for UID:CONTEXT and UID:CONTEXT:VERSION)
	profile, err := c.GetClusterProfile(idOrName)
	if err == nil && profile != nil {
		scope := ""
		if profile.Metadata != nil && profile.Metadata.Annotations != nil {
			scope = profile.Metadata.Annotations["scope"]
		}
		if scope != resourceContext {
			resp.Diagnostics.AddError(fmt.Sprintf("cluster profile with id %q not found in context %q (profile is in context %q)", idOrName, resourceContext, scope), "")
			return
		}
		profileVersion := ""
		if profile.Spec != nil && profile.Spec.Published != nil {
			profileVersion = profile.Spec.Published.ProfileVersion
		}
		if requestedVersion != "" && profileVersion != requestedVersion {
			resp.Diagnostics.AddError(fmt.Sprintf("cluster profile version mismatch: requested %q, profile has version %q", requestedVersion, profileVersion), "")
			return
		}
	} else {
		// 2) Treat as NAME: resolve by name (and optional version) from the list
		profile, err = resolveClusterProfileByNameAndVersion(c, idOrName, resourceContext, requestedVersion)
		if err != nil {
			resp.Diagnostics.AddError(err.Error(), "")
			return
		}
	}
	resp.Diagnostics.Append(setClusterProfileImportState(ctx, resp, profile, resourceContext)...)
}

// setClusterProfileImportState saves what the import ID tells; Terraform reads the profile after
// this, to fill in the rest of the state.
func setClusterProfileImportState(ctx context.Context, resp *resource.ImportStateResponse, profile *models.V1ClusterProfile, resourceContext string) diag.Diagnostics {
	var diags diag.Diagnostics
	diags.Append(resp.State.SetAttribute(ctx, path.Root("id"), profile.Metadata.UID)...)
	diags.Append(resp.State.SetAttribute(ctx, path.Root("name"), profile.Metadata.Name)...)
	diags.Append(resp.State.SetAttribute(ctx, path.Root("context"), resourceContext)...)
	if profile.Spec != nil && profile.Spec.Published != nil && profile.Spec.Published.ProfileVersion != "" {
		diags.Append(resp.State.SetAttribute(ctx, path.Root("version"), profile.Spec.Published.ProfileVersion)...)
	}
	return diags
}

// refreshedOptionals lists the optional attributes that Read refreshes from Palette, to remember
// in private state which of them the configuration set to an empty value.
func (m clusterProfileModel) refreshedOptionals(ctx context.Context) map[string]attr.Value {
	values := map[string]attr.Value{}
	packs, _ := decodeClusterProfilePacks(ctx, m.Pack)
	for _, p := range packs {
		prefix := "pack." + p.Name.ValueString() + "."
		values[prefix+"registry_uid"] = p.RegistryUID
		values[prefix+"registry_name"] = p.RegistryName
		values[prefix+"tag"] = p.Tag
		values[prefix+"values"] = p.Values
	}
	vars, _ := decodeClusterProfileVariables(ctx, m.ProfileVariables)
	for _, v := range vars {
		prefix := "profile_variables.variable." + v.Name.ValueString() + "."
		values[prefix+"description"] = v.Description
		values[prefix+"default_value"] = v.DefaultValue
		values[prefix+"regex"] = v.Regex
		values[prefix+"required"] = v.Required
		values[prefix+"immutable"] = v.Immutable
		values[prefix+"is_sensitive"] = v.IsSensitive
		values[prefix+"hidden"] = v.Hidden
		options, _ := decodeClusterProfileOptions(ctx, v.Options)
		for _, o := range options {
			values[prefix+"option."+o.Value.ValueString()+".description"] = o.Description
		}
	}
	return values
}
