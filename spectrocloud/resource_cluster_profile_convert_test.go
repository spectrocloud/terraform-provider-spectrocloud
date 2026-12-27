package spectrocloud

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/spectrocloud/terraform-provider-spectrocloud/tests/mockApiServer/routes"
	spectypes "github.com/spectrocloud/terraform-provider-spectrocloud/types"
)

// Day-2 pack tag change: an update must send the UID of the tag being applied, not the UID Read stored in state for
// the previous tag. pack.uid is Optional+Computed, so a configuration without uid gets the old UID back from state.

const testPackRegistryUID = "test-oci-registry-for-day2" // the OCI basic sync-status mock reports sync supported

func day2Pack(t *testing.T, name, tag, stateUID string) clusterProfilePackModel {
	t.Helper()
	manifests, diags := listOf(context.Background(), clusterProfileManifestAttrTypes, []clusterProfileManifestModel{})
	requireNoResourceDiags(t, diags)
	return clusterProfilePackModel{
		UID:          types.StringValue(stateUID),
		Type:         types.StringValue(string(models.V1PackTypeOci)),
		Name:         types.StringValue(name),
		RegistryUID:  types.StringValue(testPackRegistryUID),
		RegistryName: types.StringNull(),
		Tag:          types.StringValue(tag),
		Values:       types.StringNull(),
		Manifest:     manifests,
	}
}

func day2PackRef(name, tag, packUID, registryUID string) *models.V1PackRef {
	return &models.V1PackRef{Name: spectypes.Ptr(name), Tag: tag, PackUID: packUID, RegistryUID: registryUID}
}

func day2Client(t *testing.T) *client.V1Client {
	t.Helper()
	return castV1Client(t, unitTestMockAPIClient)
}

func TestPackUpdateUIDResolution(t *testing.T) {
	c := day2Client(t)
	no, yes := false, true
	existing := []*models.V1PackRef{
		day2PackRef(routes.TwoVersionPackName, routes.TwoVersionPackOld, routes.TwoVersionPackOldID, testPackRegistryUID),
	}

	tests := []struct {
		name          string
		pack          clusterProfilePackModel
		refs          []*models.V1PackRef
		uidConfigured *bool
		wantUID       string
	}{
		{
			name:          "tag change without uid in config resolves the new tag's UID",
			pack:          day2Pack(t, routes.TwoVersionPackName, routes.TwoVersionPackNew, routes.TwoVersionPackOldID),
			refs:          existing,
			uidConfigured: &no,
			wantUID:       routes.TwoVersionPackNewID,
		},
		{
			name: "unchanged pack reuses the profile's UID without a lookup",
			pack: day2Pack(t, routes.TwoVersionPackName, routes.TwoVersionPackOld, routes.TwoVersionPackOldID),
			// A UID the lookup would never return proves no resolution happened.
			refs:          []*models.V1PackRef{day2PackRef(routes.TwoVersionPackName, routes.TwoVersionPackOld, "profile-current-uid", testPackRegistryUID)},
			uidConfigured: &no,
			wantUID:       "profile-current-uid",
		},
		{
			name:          "uid set in config is always kept, even when the tag changes",
			pack:          day2Pack(t, routes.TwoVersionPackName, routes.TwoVersionPackNew, "user-set-uid"),
			refs:          existing,
			uidConfigured: &yes,
			wantUID:       "user-set-uid",
		},
		{
			name: "new pack carrying another pack's UID from state resolves its own",
			pack: day2Pack(t, routes.TwoVersionPackName, routes.TwoVersionPackNew, "uid-of-a-different-pack"),
			refs: []*models.V1PackRef{
				day2PackRef("some-other-pack", "1.0", "uid-of-a-different-pack", testPackRegistryUID),
			},
			uidConfigured: &no,
			wantUID:       routes.TwoVersionPackNewID,
		},
		{
			name: "registry change resolves against the new registry",
			pack: day2Pack(t, routes.TwoVersionPackName, routes.TwoVersionPackOld, "uid-from-old-registry"),
			refs: []*models.V1PackRef{
				day2PackRef(routes.TwoVersionPackName, routes.TwoVersionPackOld, "uid-from-old-registry", "old-registry-uid"),
			},
			uidConfigured: &no,
			wantUID:       routes.TwoVersionPackOldID,
		},
		{
			name:    "without the configuration, a tag change still re-resolves",
			pack:    day2Pack(t, routes.TwoVersionPackName, routes.TwoVersionPackNew, routes.TwoVersionPackOldID),
			refs:    existing,
			wantUID: routes.TwoVersionPackNewID,
		},
		{
			name:    "without the configuration, an unchanged tag keeps the UID",
			pack:    day2Pack(t, routes.TwoVersionPackName, routes.TwoVersionPackOld, routes.TwoVersionPackOldID),
			refs:    existing,
			wantUID: routes.TwoVersionPackOldID,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := toClusterProfilePackUpdate(context.Background(), c, tt.pack, tt.refs, tt.uidConfigured)
			require.NoError(t, err)
			assert.Equal(t, tt.wantUID, got.UID)
			assert.Equal(t, tt.pack.Tag.ValueString(), got.Tag)
		})
	}
}

func TestPackUpdateManifestPackUnchanged(t *testing.T) {
	no := false
	pack := day2Pack(t, "my-manifest", "1.0.0", "")
	pack.Type = types.StringValue(string(models.V1PackTypeManifest))
	pack.RegistryUID = types.StringNull()
	got, err := toClusterProfilePackUpdate(context.Background(), day2Client(t), pack, nil, &no)
	require.NoError(t, err)
	assert.Equal(t, "spectro-manifest-pack", got.UID)
}

// The plan has no uid while a pack changes (the Framework marks it unknown): a manifest pack keeps the
// uid it has in the profile, which is what SDK v2 sent from its state.
func TestPackUpdateManifestPackKeepsProfileUID(t *testing.T) {
	pack := day2Pack(t, "my-manifest", "1.1.0", "")
	pack.UID = types.StringUnknown()
	pack.Type = types.StringValue(string(models.V1PackTypeManifest))
	pack.RegistryUID = types.StringNull()
	refs := []*models.V1PackRef{day2PackRef("my-manifest", "1.0.0", "uid-in-profile", "")}
	got, err := toClusterProfilePackUpdate(context.Background(), day2Client(t), pack, refs, nil)
	require.NoError(t, err)
	assert.Equal(t, "uid-in-profile", got.UID)
}

func day2Plan(t *testing.T, packs ...clusterProfilePackModel) clusterProfileModel {
	t.Helper()
	list, diags := encodeClusterProfilePacks(context.Background(), packs)
	requireNoResourceDiags(t, diags)
	return clusterProfileModel{
		ID:      types.StringValue("cluster-profile-1"),
		Name:    types.StringValue("p"),
		Type:    types.StringValue("add-on"),
		Version: types.StringValue("1.0.0"),
		Pack:    list,
	}
}

func day2Profile(refs ...*models.V1PackRef) *models.V1ClusterProfile {
	return &models.V1ClusterProfile{
		Spec: &models.V1ClusterProfileSpec{Published: &models.V1ClusterProfileTemplate{Packs: refs}},
	}
}

func packUIDsByName(entity *models.V1ClusterProfileUpdateEntity) map[string]string {
	out := map[string]string{}
	for _, p := range entity.Spec.Template.Packs {
		out[*p.Name] = p.UID
	}
	return out
}

// The ticket's scenario: the configuration leaves uid out, state holds the 0.8.1 UID, the tag
// changes to 0.16.2. The update must carry the 0.16.2 UID.
func TestClusterProfileUpdateTagChangeSendsNewUID(t *testing.T) {
	plan := day2Pack(t, routes.TwoVersionPackName, routes.TwoVersionPackNew, routes.TwoVersionPackOldID)
	config := plan
	config.UID = types.StringNull()

	entity, diags := toClusterProfileUpdate(context.Background(), day2Client(t), day2Plan(t, plan), day2Profile(
		day2PackRef(routes.TwoVersionPackName, routes.TwoVersionPackOld, routes.TwoVersionPackOldID, testPackRegistryUID),
	), []clusterProfilePackModel{config})
	requireNoResourceDiags(t, diags)
	require.Len(t, entity.Spec.Template.Packs, 1)
	assert.Equal(t, routes.TwoVersionPackNew, entity.Spec.Template.Packs[0].Tag)
	assert.Equal(t, routes.TwoVersionPackNewID, entity.Spec.Template.Packs[0].UID)
}

// Adding a pack in front shifts the UIDs state holds by position. Each pack must still get its own UID.
func TestClusterProfileUpdateInsertedPackKeepsUIDsWithTheirPacks(t *testing.T) {
	plan := []clusterProfilePackModel{
		day2Pack(t, routes.TwoVersionPackName, routes.TwoVersionPackNew, "uid-a"),
		day2Pack(t, "pack-a", "1.0", "uid-b"),
		day2Pack(t, "pack-b", "1.0", ""),
	}
	config := make([]clusterProfilePackModel, len(plan))
	for i, p := range plan {
		p.UID = types.StringNull()
		config[i] = p
	}

	entity, diags := toClusterProfileUpdate(context.Background(), day2Client(t), day2Plan(t, plan...), day2Profile(
		day2PackRef("pack-a", "1.0", "uid-a", testPackRegistryUID),
		day2PackRef("pack-b", "1.0", "uid-b", testPackRegistryUID),
	), config)
	requireNoResourceDiags(t, diags)
	assert.Equal(t, map[string]string{
		routes.TwoVersionPackName: routes.TwoVersionPackNewID,
		"pack-a":                  "uid-a",
		"pack-b":                  "uid-b",
	}, packUIDsByName(entity))
}

func TestClusterProfilePacksRefreshable(t *testing.T) {
	pack := func(attrs clusterProfilePackModel) clusterProfilePackModel {
		base := day2Pack(t, "p", "1.0", "")
		if !attrs.UID.IsNull() {
			base.UID = attrs.UID
		}
		return base
	}
	assert.True(t, clusterProfilePacksRefreshable(nil))
	assert.True(t, clusterProfilePacksRefreshable([]clusterProfilePackModel{pack(clusterProfilePackModel{UID: types.StringValue("u")})}))
	assert.True(t, clusterProfilePacksRefreshable([]clusterProfilePackModel{day2Pack(t, "p", "1.0", "")}), "a tag and a registry resolve the uid")

	noRegistry := day2Pack(t, "p", "1.0", "")
	noRegistry.RegistryUID = types.StringNull()
	assert.False(t, clusterProfilePacksRefreshable([]clusterProfilePackModel{noRegistry}))

	both := day2Pack(t, "p", "1.0", "u")
	both.RegistryName = types.StringValue("n")
	assert.False(t, clusterProfilePacksRefreshable([]clusterProfilePackModel{both}))

	manifest := day2Pack(t, "p", "", "")
	manifest.Type = types.StringValue("manifest")
	manifest.RegistryUID = types.StringNull()
	assert.True(t, clusterProfilePacksRefreshable([]clusterProfilePackModel{manifest}))
}

func TestClusterProfilePacksChanged(t *testing.T) {
	ctx := context.Background()
	list := func(packs ...clusterProfilePackModel) types.List {
		l, diags := encodeClusterProfilePacks(ctx, packs)
		requireNoResourceDiags(t, diags)
		return l
	}
	state := day2Pack(t, "p", "1.0", "u")
	state.Values = types.StringValue("v")

	changed := func(plan clusterProfilePackModel) bool {
		got, diags := clusterProfilePacksChanged(ctx, list(plan), list(state))
		requireNoResourceDiags(t, diags)
		return got
	}
	same := state
	assert.False(t, changed(same))
	same.Values = types.StringValue(" v\n")
	assert.False(t, changed(same), "whitespace around the values")
	same.UID = types.StringUnknown()
	assert.False(t, changed(same), "an unknown uid")
	same.UID = types.StringValue("other")
	assert.True(t, changed(same), "a uid that is set")
	tag := state
	tag.Tag = types.StringValue("2.0")
	assert.True(t, changed(tag))
	got, _ := clusterProfilePacksChanged(ctx, list(state, state), list(state))
	assert.True(t, got, "another number of packs")
}

func TestToClusterProfileVariables(t *testing.T) {
	ctx := context.Background()
	options, diags := listOf(ctx, clusterProfileOptionAttrTypes, []clusterProfileOptionModel{
		{Default: types.BoolValue(true), Description: types.StringValue("d"), Label: types.StringValue("L"), Value: types.StringValue("v")},
		{Default: types.BoolUnknown(), Description: types.StringNull(), Label: types.StringValue("L2"), Value: types.StringValue("v2")},
	})
	requireNoResourceDiags(t, diags)
	vars, diags := encodeClusterProfileVariables(ctx, []clusterProfileVariableModel{{
		Name: types.StringValue("size"), DisplayName: types.StringValue("Size"), Format: types.StringValue("number"),
		Description: types.StringNull(), DefaultValue: types.StringValue("v"), Regex: types.StringNull(),
		Required: types.BoolValue(true), Immutable: types.BoolNull(), IsSensitive: types.BoolValue(true), Hidden: types.BoolNull(),
		InputType: types.StringValue("dropdown"), Options: options,
	}})
	requireNoResourceDiags(t, diags)

	got, diags := toClusterProfileVariables(ctx, clusterProfileModel{ProfileVariables: vars})
	requireNoResourceDiags(t, diags)
	require.Len(t, got, 1)
	assert.Equal(t, "size", *got[0].Name)
	assert.Equal(t, models.V1VariableFormat("number"), *got[0].Format)
	assert.Equal(t, models.V1VariableInputType("dropdown"), *got[0].InputType)
	assert.True(t, got[0].Required)
	assert.True(t, got[0].IsSensitive)
	assert.False(t, got[0].Hidden)
	require.Len(t, got[0].Options, 2)
	assert.True(t, got[0].Options[0].Default)
	assert.False(t, got[0].Options[1].Default, "an option that is not known yet is not the default")

	none, diags := toClusterProfileVariables(ctx, clusterProfileModel{ProfileVariables: types.ListNull(types.ObjectType{AttrTypes: clusterProfileVariablesAttrTypes})})
	requireNoResourceDiags(t, diags)
	assert.Empty(t, none)
}

func TestFlattenClusterProfileVariables(t *testing.T) {
	ctx := context.Background()
	noOptions, _ := listOf(ctx, clusterProfileOptionAttrTypes, []clusterProfileOptionModel{})
	name := func(s string) *string { return &s }
	format := models.V1VariableFormat("string")
	input := models.V1VariableInputType("dropdown")
	api := []*models.V1Variable{
		{Name: name("b"), DisplayName: "B", Format: &format, InputType: &input, DefaultValue: "********", IsSensitive: true,
			Options: []*models.V1VariableOption{{Value: name("x"), Label: "X", Default: true}}},
		{Name: name("a"), DisplayName: "A", DefaultValue: "api", Description: "desc", Required: true},
		{Name: name("c"), DisplayName: "C"},
	}

	t.Run("the order of the state, and only its variables", func(t *testing.T) {
		prior, diags := encodeClusterProfileVariables(ctx, []clusterProfileVariableModel{
			{Name: types.StringValue("a"), DefaultValue: types.StringValue("api"), Options: noOptions},
			{Name: types.StringValue("b"), DefaultValue: types.StringValue("secret"), Options: noOptions},
		})
		requireNoResourceDiags(t, diags)
		got, diags := flattenClusterProfileVariables(ctx, &clusterProfileModel{ProfileVariables: prior}, api, explicitEmpty{})
		requireNoResourceDiags(t, diags)
		vars, diags := decodeClusterProfileVariables(ctx, got)
		requireNoResourceDiags(t, diags)
		require.Len(t, vars, 2)
		assert.Equal(t, "a", vars[0].Name.ValueString())
		assert.Equal(t, "b", vars[1].Name.ValueString())
		assert.Equal(t, "secret", vars[1].DefaultValue.ValueString(), "the masked value of a sensitive variable keeps the prior one")
		assert.Equal(t, "dropdown", vars[1].InputType.ValueString())
		options, _ := decodeClusterProfileOptions(ctx, vars[1].Options)
		require.Len(t, options, 1)
		assert.True(t, options[0].Default.ValueBool())
		assert.True(t, options[0].Description.IsNull())
		assert.Equal(t, "text", vars[0].InputType.ValueString(), "a variable without input type is text")
		assert.True(t, vars[0].Required.ValueBool())
		assert.True(t, vars[0].Immutable.IsNull(), "false is null, as the configuration did not set it")
		assert.True(t, vars[0].Regex.IsNull())
	})
	t.Run("all the variables when the state has none", func(t *testing.T) {
		prior, _ := encodeClusterProfileVariables(ctx, nil)
		got, diags := flattenClusterProfileVariables(ctx, &clusterProfileModel{ProfileVariables: prior}, api, explicitEmpty{})
		requireNoResourceDiags(t, diags)
		vars, _ := decodeClusterProfileVariables(ctx, got)
		assert.Len(t, vars, 3)
	})
	t.Run("an explicit empty value stays", func(t *testing.T) {
		prior, _ := encodeClusterProfileVariables(ctx, []clusterProfileVariableModel{
			{Name: types.StringValue("c"), Description: types.StringValue(""), Hidden: types.BoolValue(false), Options: noOptions},
		})
		explicit := explicitEmpty{
			"profile_variables.variable.c.description": true,
			"profile_variables.variable.c.hidden":      true,
		}
		got, _ := flattenClusterProfileVariables(ctx, &clusterProfileModel{ProfileVariables: prior}, api, explicit)
		vars, _ := decodeClusterProfileVariables(ctx, got)
		require.Len(t, vars, 1)
		assert.Equal(t, "", vars[0].Description.ValueString())
		assert.False(t, vars[0].Description.IsNull())
		assert.False(t, vars[0].Hidden.IsNull())
	})
	t.Run("no variables", func(t *testing.T) {
		got, diags := flattenClusterProfileVariables(ctx, &clusterProfileModel{ProfileVariables: types.ListNull(types.ObjectType{AttrTypes: clusterProfileVariablesAttrTypes})}, nil, explicitEmpty{})
		requireNoResourceDiags(t, diags)
		assert.False(t, got.IsNull())
		assert.Empty(t, got.Elements())
	})
}

func TestClusterProfileVariablesToConfig(t *testing.T) {
	ctx := context.Background()
	c := day2Client(t)
	vars, diags := encodeClusterProfileVariables(ctx, []clusterProfileVariableModel{{
		Name: types.StringValue("v"), DisplayName: types.StringValue("V"), Format: types.StringValue("string"),
		InputType: types.StringValue("text"), Options: types.ListNull(types.ObjectType{AttrTypes: clusterProfileOptionAttrTypes}),
	}})
	requireNoResourceDiags(t, diags)
	plan := clusterProfileModel{ProfileVariables: vars}
	require.NoError(t, addNewProfileVariablesFromConfig(ctx, c, plan, "cluster-profile-1"))
	require.NoError(t, pruneProfileVariablesToConfig(ctx, c, plan, "cluster-profile-1"))
	// Nothing to reconcile without variables.
	require.NoError(t, addNewProfileVariablesFromConfig(ctx, c, clusterProfileModel{}, "cluster-profile-1"))
	require.NoError(t, pruneProfileVariablesToConfig(ctx, c, clusterProfileModel{}, "cluster-profile-1"))

	_, err := findAnyExistingProfileVersionUID(c, "test-cluster-profile-1")
	require.NoError(t, err)
	uid, err := findAnyExistingProfileVersionUID(c, "test-cluster-profile-1")
	require.NoError(t, err)
	assert.Equal(t, "cluster-profile-import-1", uid)
	uid, err = findAnyExistingProfileVersionUID(c, "no-such-profile")
	require.NoError(t, err)
	assert.Empty(t, uid)
}

func TestClusterProfileImportState(t *testing.T) {
	h := newClusterProfileHarness(t, unitTestMockAPIClient)

	t.Run("uid", func(t *testing.T) {
		resp := h.importState("cluster-profile-import-1:project")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "cluster-profile-import-1", attrString(t, resp.State, "id"))
		assert.Equal(t, "test-cluster-profile-1", attrString(t, resp.State, "name"))
		assert.Equal(t, "project", attrString(t, resp.State, "context"))
		assert.Equal(t, "1.0.0", attrString(t, resp.State, "version"))
	})
	t.Run("name and version", func(t *testing.T) {
		resp := h.importState("test-cluster-profile-1:project:1.0.0")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "cluster-profile-import-1", attrString(t, resp.State, "id"))
	})
	t.Run("the latest version of a name", func(t *testing.T) {
		resp := h.importState("test-cluster-profile-1:project")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "cluster-profile-import-1", attrString(t, resp.State, "id"))
	})
	t.Run("version mismatch", func(t *testing.T) {
		resp := h.importState("cluster-profile-import-1:project:9.9.9")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "version mismatch")
	})
	t.Run("another context", func(t *testing.T) {
		resp := h.importState("cluster-profile-import-1:tenant")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "is in context")
	})
	t.Run("version of a name that does not exist", func(t *testing.T) {
		resp := h.importState("test-cluster-profile-1:project:9.9.9")
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("invalid id", func(t *testing.T) {
		for _, id := range []string{"no-colon", "a:b:c:d", ":project", "a:cluster"} {
			resp := h.importState(id)
			assert.True(t, resp.Diagnostics.HasError(), id)
		}
	})
}

func TestClusterProfileImportResource(t *testing.T) {
	h := newResourceHarness(t, NewClusterProfileImportResource(), unitTestMockAPIClient)

	// The file has to be below the working directory.
	file := filepath.Join(".", "resource_cluster_profile_import_feature.go")
	_, err := os.Stat(file)
	require.NoError(t, err)
	cfg := map[string]tftypes.Value{"import_file": strVal(file), "context": strVal("project")}

	var meta = h.schema.Schema.Attributes["id"]
	assert.True(t, meta.IsComputed())

	created := h.create(cfg)
	requireNoResourceDiags(t, created.Diagnostics)
	assert.Equal(t, "cluster-profile-import-1", attrString(t, created.State, "id"))

	state := h.value(map[string]tftypes.Value{"id": strVal("cluster-profile-import-1"), "import_file": strVal(file), "context": strVal("project")})
	requireNoResourceDiags(t, h.read(state).Diagnostics)

	updated := h.update(cfg, state)
	requireNoResourceDiags(t, updated.Diagnostics)
	assert.Equal(t, "cluster-profile-import-1", attrString(t, updated.State, "id"))

	requireNoResourceDiags(t, h.delete(state).Diagnostics)

	t.Run("invalid file", func(t *testing.T) {
		for _, f := range []string{"../escape", "/does/not/exist", "./does-not-exist.yaml"} {
			bad := map[string]tftypes.Value{"import_file": strVal(f), "context": strVal("project")}
			assert.True(t, h.create(bad).Diagnostics.HasError(), f)
			assert.True(t, h.update(bad, state).Diagnostics.HasError(), f)
		}
	})
	t.Run("api errors", func(t *testing.T) {
		n := newResourceHarness(t, NewClusterProfileImportResource(), unitTestMockAPINegativeClient)
		assert.True(t, n.read(state).Diagnostics.HasError())
		assert.True(t, n.update(cfg, state).Diagnostics.HasError())
		assert.True(t, n.create(cfg).Diagnostics.HasError())
	})
}
