package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newApplicationProfileHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewApplicationProfileResource(), meta)
}

// profilePackType is the type of the elements of the pack block.
func profilePackType(h *resourceHarness) tftypes.Object {
	return h.objType.AttributeTypes["pack"].(tftypes.List).ElementType.(tftypes.Object)
}

func profileManifests(h *resourceHarness, manifests ...map[string]tftypes.Value) tftypes.Value {
	return objectCollection(profilePackType(h).AttributeTypes["manifest"], manifests...)
}

// profilePack is a pack with the defaults of the schema applied: the harness plans only the
// top level attributes.
func profilePack(h *resourceHarness, name string, attrs map[string]tftypes.Value) map[string]tftypes.Value {
	pack := map[string]tftypes.Value{
		"name":          strVal(name),
		"type":          strVal("manifest"),
		"install_order": intVal(0),
		"manifest":      profileManifests(h),
		"uid":           tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
	}
	for k, v := range attrs {
		pack[k] = v
	}
	return pack
}

func profilePacks(h *resourceHarness, packs ...map[string]tftypes.Value) tftypes.Value {
	return objectCollection(h.objType.AttributeTypes["pack"], packs...)
}

// applicationProfileConfig mirrors the profile and tier served by tests/mockApiServer/routes/mockAppProfiles.go.
func applicationProfileConfig(h *resourceHarness) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"name":        strVal("test-app-profile"),
		"version":     strVal("1.0.0"),
		"context":     strVal("project"),
		"cloud":       strVal("all"),
		"description": strVal("a profile"),
		"tags":        setOfStrings("env:test"),
		"pack": profilePacks(h, profilePack(h, "test-tier-0", map[string]tftypes.Value{
			"registry_uid": strVal("test-reg-uid"),
			"tag":          strVal("1.0.0"),
			"manifest": profileManifests(h, map[string]tftypes.Value{
				"name": strVal("test-manifest"), "content": strVal("test-manifest-content\n"), "uid": unknownString(),
			}),
		})),
	}
}

func applicationProfileState(h *resourceHarness, cfg map[string]tftypes.Value) tftypes.Value {
	attrs := map[string]tftypes.Value{}
	for k, v := range cfg {
		attrs[k] = v
	}
	attrs["id"] = strVal("test-app-profile-id")
	return h.value(attrs)
}

// settledProfileConfig is the configuration with the uids filled in, as a state has them.
func settledProfileConfig(h *resourceHarness) map[string]tftypes.Value {
	cfg := applicationProfileConfig(h)
	cfg["pack"] = profilePacks(h, profilePack(h, "test-tier-0", map[string]tftypes.Value{
		"uid":          strVal("test-0-uid"),
		"registry_uid": strVal("test-reg-uid"),
		"tag":          strVal("1.0.0"),
		"manifest": profileManifests(h, map[string]tftypes.Value{
			"name": strVal("test-manifest"), "content": strVal("test-manifest-content\n"), "uid": strVal("test-manifest-uid"),
		}),
	}))
	return cfg
}

func decodeProfile(t *testing.T, h *resourceHarness, raw tftypes.Value) (applicationProfileModel, []applicationProfilePackModel) {
	t.Helper()
	var m applicationProfileModel
	requireNoResourceDiags(t, h.tfState(raw).Get(context.Background(), &m))
	packs, diags := decodeApplicationProfilePacks(context.Background(), m.Pack)
	requireNoResourceDiags(t, diags)
	return m, packs
}

func TestApplicationProfileSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewApplicationProfileResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_application_profile", meta.TypeName)

	h := newApplicationProfileHarness(t, nil)
	assert.Equal(t, int64(0), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "pack")
	for value, ok := range map[string]bool{"": true, "project": true, "tenant": true, "system": true, "cluster": false} {
		assert.Equal(t, ok, stringAttributeValid(t, h, "context", value), value)
	}
}

func TestApplicationProfileCreate(t *testing.T) {
	h := newApplicationProfileHarness(t, unitTestMockAPIClient)

	t.Run("resolves the uids Palette assigns", func(t *testing.T) {
		resp := h.create(applicationProfileConfig(h))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-app-profile-test", attrString(t, resp.State, "id"))
		_, packs := decodeProfile(t, h, resp.State.Raw)
		require.Len(t, packs, 1)
		assert.Equal(t, "test-0-uid", packs[0].UID.ValueString())
		manifests, _ := decodeApplicationProfileManifests(context.Background(), packs[0].Manifest)
		require.Len(t, manifests, 1)
		assert.Equal(t, "test-manifest-uid", manifests[0].UID.ValueString())
		// The configured content is kept, trailing newline included.
		assert.Equal(t, "test-manifest-content\n", manifests[0].Content.ValueString())
	})
	t.Run("a pack unknown to Palette gets no uid", func(t *testing.T) {
		cfg := applicationProfileConfig(h)
		cfg["pack"] = profilePacks(h, profilePack(h, "other", nil))
		resp := h.create(cfg)
		requireNoResourceDiags(t, resp.Diagnostics)
		_, packs := decodeProfile(t, h, resp.State.Raw)
		assert.True(t, packs[0].UID.IsNull())
	})
	t.Run("both registry_uid and registry_name", func(t *testing.T) {
		cfg := applicationProfileConfig(h)
		cfg["pack"] = profilePacks(h, profilePack(h, "p", map[string]tftypes.Value{
			"registry_uid": strVal("a"), "registry_name": strVal("b"),
		}))
		resp := h.create(cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "only one of 'registry_uid' or 'registry_name'")
	})
	t.Run("api error", func(t *testing.T) {
		hn := newApplicationProfileHarness(t, unitTestMockAPINegativeClient)
		assert.True(t, hn.create(applicationProfileConfig(hn)).Diagnostics.HasError())
	})
}

func TestApplicationProfileRead(t *testing.T) {
	h := newApplicationProfileHarness(t, unitTestMockAPIClient)
	state := applicationProfileState(h, settledProfileConfig(h))

	resp := h.read(state)
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-app-profile", attrString(t, resp.State, "name"))
	// Not refreshed from Palette.
	assert.Equal(t, "a profile", attrString(t, resp.State, "description"))
	assert.Equal(t, "1.0.0", attrString(t, resp.State, "version"))

	_, packs := decodeProfile(t, h, resp.State.Raw)
	require.Len(t, packs, 1)
	p := packs[0]
	assert.Equal(t, "test-tier-0", p.Name.ValueString())
	assert.Equal(t, "test-0-uid", p.UID.ValueString())
	assert.Equal(t, "manifest", p.Type.ValueString())
	assert.Equal(t, "1.0.0", p.Tag.ValueString())
	assert.Equal(t, "test-source", p.SourceAppTier.ValueString())
	assert.Equal(t, "test-reg-uid", p.RegistryUID.ValueString())
	assert.True(t, p.RegistryName.IsNull())
	assert.True(t, p.Properties.IsNull())
	manifests, _ := decodeApplicationProfileManifests(context.Background(), p.Manifest)
	require.Len(t, manifests, 1)
	assert.Equal(t, "test-manifest-uid", manifests[0].UID.ValueString())
	// The API content only differs in the trailing newline, so the configured one is kept.
	assert.Equal(t, "test-manifest-content\n", manifests[0].Content.ValueString())

	t.Run("a registry that was not configured is not reported", func(t *testing.T) {
		cfg := settledProfileConfig(h)
		cfg["pack"] = profilePacks(h, profilePack(h, "test-tier-0", map[string]tftypes.Value{"uid": strVal("test-0-uid")}))
		resp := h.read(applicationProfileState(h, cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		_, packs := decodeProfile(t, h, resp.State.Raw)
		assert.True(t, packs[0].RegistryUID.IsNull())
		assert.True(t, packs[0].RegistryName.IsNull())
		assert.Equal(t, "test-0-uid", packs[0].UID.ValueString())
	})
	t.Run("a registry configured by name", func(t *testing.T) {
		cfg := settledProfileConfig(h)
		cfg["pack"] = profilePacks(h, profilePack(h, "test-tier-0", map[string]tftypes.Value{
			"uid": strVal("test-0-uid"), "registry_name": strVal("my-registry"),
		}))
		resp := h.read(applicationProfileState(h, cfg))
		requireNoResourceDiags(t, resp.Diagnostics)
		_, packs := decodeProfile(t, h, resp.State.Raw)
		// Either the name resolved, or the uid is the fallback.
		assert.True(t, !packs[0].RegistryName.IsNull() || packs[0].RegistryUID.ValueString() == "test-reg-uid")
	})
	t.Run("after an import", func(t *testing.T) {
		imp := h.importState("test-app-profile-id:project:1.0.0")
		requireNoResourceDiags(t, imp.Diagnostics)
		resp := h.read(imp.State.Raw)
		requireNoResourceDiags(t, resp.Diagnostics)
		_, packs := decodeProfile(t, h, resp.State.Raw)
		require.Len(t, packs, 1)
		assert.Equal(t, "test-0-uid", packs[0].UID.ValueString())
	})
	t.Run("api error", func(t *testing.T) {
		hn := newApplicationProfileHarness(t, unitTestMockAPINegativeClient)
		assert.True(t, hn.read(applicationProfileState(hn, settledProfileConfig(hn))).Diagnostics.HasError())
	})
}

func TestApplicationProfileUpdate(t *testing.T) {
	h := newApplicationProfileHarness(t, unitTestMockAPIClient)
	state := applicationProfileState(h, settledProfileConfig(h))

	t.Run("add and drop a pack", func(t *testing.T) {
		cfg := settledProfileConfig(h)
		cfg["pack"] = profilePacks(h, profilePack(h, "new-pack", map[string]tftypes.Value{"properties": tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{"a": strVal("b")})}))
		resp := h.update(cfg, state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-app-profile-id", attrString(t, resp.State, "id"))
		_, packs := decodeProfile(t, h, resp.State.Raw)
		require.Len(t, packs, 1)
		assert.Equal(t, "new-pack", packs[0].Name.ValueString())
		// The pack is not known to the mock, so it gets no uid.
		assert.True(t, packs[0].UID.IsNull())
	})
	t.Run("update a pack", func(t *testing.T) {
		cfg := settledProfileConfig(h)
		cfg["name"] = strVal("renamed")
		resp := h.update(cfg, state)
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "renamed", attrString(t, resp.State, "name"))
	})
	t.Run("a change that is not sent to Palette", func(t *testing.T) {
		// The description, version, cloud and context are only saved: the negative mock
		// would fail any API call.
		hn := newApplicationProfileHarness(t, unitTestMockAPINegativeClient)
		cfg := settledProfileConfig(hn)
		cfg["description"] = strVal("another description")
		resp := hn.update(cfg, applicationProfileState(hn, settledProfileConfig(hn)))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "another description", attrString(t, resp.State, "description"))
	})
	t.Run("whitespace in the manifest is not a change", func(t *testing.T) {
		hn := newApplicationProfileHarness(t, unitTestMockAPINegativeClient)
		cfg := settledProfileConfig(hn)
		cfg["pack"] = profilePacks(hn, profilePack(hn, "test-tier-0", map[string]tftypes.Value{
			"uid": strVal("test-0-uid"), "registry_uid": strVal("test-reg-uid"), "tag": strVal("1.0.0"),
			"manifest": profileManifests(hn, map[string]tftypes.Value{
				"name": strVal("test-manifest"), "content": strVal("test-manifest-content"), "uid": strVal("test-manifest-uid"),
			}),
		}))
		resp := hn.update(cfg, applicationProfileState(hn, settledProfileConfig(hn)))
		requireNoResourceDiags(t, resp.Diagnostics)
	})
	t.Run("api error", func(t *testing.T) {
		hn := newApplicationProfileHarness(t, unitTestMockAPINegativeClient)
		cfg := settledProfileConfig(hn)
		cfg["tags"] = setOfStrings("env:other")
		assert.True(t, hn.update(cfg, applicationProfileState(hn, settledProfileConfig(hn))).Diagnostics.HasError())
	})
}

func TestApplicationProfileDelete(t *testing.T) {
	h := newApplicationProfileHarness(t, unitTestMockAPIClient)
	requireNoResourceDiags(t, h.delete(applicationProfileState(h, settledProfileConfig(h))).Diagnostics)

	hn := newApplicationProfileHarness(t, unitTestMockAPINegativeClient)
	assert.True(t, hn.delete(applicationProfileState(hn, settledProfileConfig(hn))).Diagnostics.HasError())
}

func TestApplicationProfileImport(t *testing.T) {
	h := newApplicationProfileHarness(t, unitTestMockAPIClient)

	t.Run("uid with context and version", func(t *testing.T) {
		resp := h.importState("test-app-profile-id:tenant:1.0.0")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test-app-profile-id", attrString(t, resp.State, "id"))
		assert.Equal(t, "test-app-profile", attrString(t, resp.State, "name"))
		assert.Equal(t, "tenant", attrString(t, resp.State, "context"))
		assert.Equal(t, "1.0.0", attrString(t, resp.State, "version"))
		assert.Equal(t, "all", attrString(t, resp.State, "cloud"))
	})
	t.Run("defaults to the project context", func(t *testing.T) {
		resp := h.importState("test-app-profile-id")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "project", attrString(t, resp.State, "context"))
	})
	t.Run("version mismatch", func(t *testing.T) {
		resp := h.importState("test-app-profile-id:project:9.9.9")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "version mismatch")
	})
	t.Run("invalid ids", func(t *testing.T) {
		for id, msg := range map[string]string{
			"":              "import ID is required",
			"a:b:c:d":       "invalid import ID format",
			"name:invalid":  "invalid context",
			"name:cluster:": "invalid context",
		} {
			resp := h.importState(id)
			require.True(t, resp.Diagnostics.HasError(), id)
			assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), msg, id)
		}
	})
	t.Run("not found", func(t *testing.T) {
		hn := newApplicationProfileHarness(t, unitTestMockAPINegativeClient)
		assert.True(t, hn.importState("missing:project").Diagnostics.HasError())
	})
}

func TestFlattenApplicationProfilePack(t *testing.T) {
	ctx := context.Background()
	container := models.V1AppTierTypeContainer
	tier := func(spec *models.V1AppTierSpec) *models.V1AppTier {
		return &models.V1AppTier{Metadata: &models.V1ObjectMeta{Name: "db", UID: "tier-uid"}, Spec: spec}
	}
	props, _ := types.MapValueFrom(ctx, types.StringType, map[string]string{"password": "secret", "size": "10"})
	prior := map[string]applicationProfilePackModel{"db": {
		Name:       types.StringValue("db"),
		UID:        types.StringValue("configured-uid"),
		Properties: props,
		Values:     types.StringValue("a: b\n"),
		Tag:        types.StringValue(""),
	}}

	t.Run("masked properties and values that only differ in whitespace keep the prior", func(t *testing.T) {
		p, diags := flattenApplicationProfilePack(ctx, nil, "profile", tier(&models.V1AppTierSpec{
			Type:         &container,
			Values:       "a: b",
			InstallOrder: 3,
			Properties:   []*models.V1AppTierProperty{{Name: "password", Value: "********"}, {Name: "size", Value: "20"}},
		}), prior, explicitEmpty{"pack.db.tag": true})
		requireNoResourceDiags(t, diags)
		assert.Equal(t, "configured-uid", p.UID.ValueString())
		assert.Equal(t, "a: b\n", p.Values.ValueString())
		assert.Equal(t, int64(3), p.InstallOrder.ValueInt64())
		got := map[string]string{}
		_ = p.Properties.ElementsAs(ctx, &got, false)
		assert.Equal(t, map[string]string{"password": "secret", "size": "20"}, got)
		// An explicit empty tag stays empty, an unset source stays null.
		assert.Equal(t, "", p.Tag.ValueString())
		assert.False(t, p.Tag.IsNull())
		assert.True(t, p.SourceAppTier.IsNull())
	})
	t.Run("container values changed in Palette are reported", func(t *testing.T) {
		p, _ := flattenApplicationProfilePack(ctx, nil, "profile", tier(&models.V1AppTierSpec{Type: &container, Values: "c: d"}), prior, explicitEmpty{})
		assert.Equal(t, "c: d", p.Values.ValueString())
		assert.True(t, p.Tag.IsNull())
		assert.True(t, p.Properties.IsNull())
		assert.Empty(t, p.Manifest.Elements())
		assert.False(t, p.Manifest.IsNull())
	})
	t.Run("an unknown pack takes the uid of the tier", func(t *testing.T) {
		p, _ := flattenApplicationProfilePack(ctx, nil, "profile", tier(&models.V1AppTierSpec{Type: &container}), map[string]applicationProfilePackModel{}, explicitEmpty{})
		assert.Equal(t, "tier-uid", p.UID.ValueString())
		assert.True(t, p.Values.IsNull())
	})
	t.Run("a tier without a type", func(t *testing.T) {
		p, _ := flattenApplicationProfilePack(ctx, nil, "profile", tier(&models.V1AppTierSpec{}), map[string]applicationProfilePackModel{}, explicitEmpty{})
		assert.Equal(t, "spectro", p.Type.ValueString())
	})
}

func TestApplicationProfilePacksChanged(t *testing.T) {
	ctx := context.Background()
	h := newApplicationProfileHarness(t, nil)
	listOfPacks := func(cfg map[string]tftypes.Value) types.List {
		var m applicationProfileModel
		requireNoResourceDiags(t, h.tfState(h.value(cfg)).Get(ctx, &m))
		return m.Pack
	}
	base := listOfPacks(settledProfileConfig(h))

	same := settledProfileConfig(h)
	same["pack"] = profilePacks(h, profilePack(h, "test-tier-0", map[string]tftypes.Value{
		"uid": strVal("another-uid"), "registry_uid": strVal("test-reg-uid"), "tag": strVal("1.0.0"),
		"manifest": profileManifests(h, map[string]tftypes.Value{
			"name": strVal("test-manifest"), "content": strVal("  test-manifest-content"), "uid": unknownString(),
		}),
	}))
	changed, diags := applicationProfilePacksChanged(ctx, listOfPacks(same), base)
	requireNoResourceDiags(t, diags)
	assert.False(t, changed, "the uids and surrounding whitespace are not changes")

	different := settledProfileConfig(h)
	different["pack"] = profilePacks(h, profilePack(h, "test-tier-0", map[string]tftypes.Value{
		"uid": strVal("test-0-uid"), "registry_uid": strVal("test-reg-uid"), "tag": strVal("2.0.0"),
	}))
	changed, _ = applicationProfilePacksChanged(ctx, listOfPacks(different), base)
	assert.True(t, changed)
}

func TestToApplicationProfileRequests(t *testing.T) {
	ctx := context.Background()
	h := newApplicationProfileHarness(t, nil)
	cfg := applicationProfileConfig(h)
	cfg["pack"] = profilePacks(h, profilePack(h, "db", map[string]tftypes.Value{
		"type":            strVal("operator-instance"),
		"source_app_tier": strVal("source-uid"),
		"tag":             strVal("5.7"),
		"install_order":   intVal(-3),
		"values":          strVal("a: b\n"),
		"properties": tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{
			"b": strVal("2"), "a": strVal("1"),
		}),
		"manifest": profileManifests(h, map[string]tftypes.Value{"name": strVal("m"), "content": strVal("\ncontent\n\n"), "uid": unknownString()}),
	}))
	var plan applicationProfileModel
	requireNoResourceDiags(t, h.tfState(h.value(cfg)).Get(ctx, &plan))

	entity, diags := toApplicationProfileCreate(ctx, plan)
	requireNoResourceDiags(t, diags)
	assert.Equal(t, "test-app-profile", entity.Metadata.Name)
	assert.Equal(t, "a profile", entity.Metadata.Annotations["description"])
	assert.Equal(t, map[string]string{"env": "test"}, entity.Metadata.Labels)
	assert.Equal(t, "1.0.0", entity.Spec.Version)
	require.Len(t, entity.Spec.Template.AppTiers, 1)
	tier := entity.Spec.Template.AppTiers[0]
	assert.Equal(t, "db", *tier.Name)
	assert.Equal(t, "operator-instance", string(*tier.Type))
	assert.Equal(t, "source-uid", tier.SourceAppTierUID)
	assert.Equal(t, "5.7", tier.Version)
	assert.Equal(t, int32(-3), tier.InstallOrder)
	assert.Equal(t, "a: b", tier.Values)
	require.Len(t, tier.Properties, 2)
	assert.Equal(t, "a", tier.Properties[0].Name)
	assert.Equal(t, "b", tier.Properties[1].Name)
	require.Len(t, tier.Manifests, 1)
	assert.Equal(t, "content", tier.Manifests[0].Content)

	packs, _ := decodeApplicationProfilePacks(ctx, plan.Pack)
	update, diags := toApplicationProfilePackUpdate(ctx, packs[0])
	requireNoResourceDiags(t, diags)
	assert.Equal(t, "db", update.Name)
	assert.Equal(t, "5.7", update.Version)
	assert.Equal(t, int32(-3), update.InstallOrder)
	assert.Equal(t, "a: b", update.Values)
	require.Len(t, update.Manifests, 1)
	assert.Equal(t, "content", update.Manifests[0].Content)

	patch, _ := toApplicationProfilePatch(ctx, plan)
	assert.Equal(t, "a profile", patch.Metadata.Annotations["description"])
	assert.Equal(t, map[string]string{"env": "test"}, patch.Metadata.Labels)

	// Packs without properties send none.
	assert.Empty(t, toPropertiesTier(ctx, types.MapNull(types.StringType)))
}

func TestApplicationProfilePacksRefreshable(t *testing.T) {
	str := types.StringValue
	null := types.StringNull()
	for name, tc := range map[string]struct {
		pack applicationProfilePackModel
		want bool
	}{
		"manifest pack":                {applicationProfilePackModel{Name: str("p"), Type: str("manifest"), UID: null, Tag: null, RegistryUID: null, RegistryName: null}, true},
		"uid":                          {applicationProfilePackModel{Name: str("p"), Type: str("container"), UID: str("u"), Tag: null, RegistryUID: null, RegistryName: null}, true},
		"tag and registry uid":         {applicationProfilePackModel{Name: str("p"), Type: str("helm"), UID: null, Tag: str("1"), RegistryUID: str("r"), RegistryName: null}, true},
		"tag and registry name":        {applicationProfilePackModel{Name: str("p"), Type: str("helm"), UID: null, Tag: str("1"), RegistryUID: null, RegistryName: str("r")}, true},
		"container without uid or tag": {applicationProfilePackModel{Name: str("p"), Type: str("container"), UID: null, Tag: null, RegistryUID: null, RegistryName: null}, false},
		"tag without registry":         {applicationProfilePackModel{Name: str("p"), Type: str("helm"), UID: types.StringUnknown(), Tag: str("1"), RegistryUID: null, RegistryName: null}, false},
		"both registry uid and name":   {applicationProfilePackModel{Name: str("p"), Type: str("manifest"), UID: str("u"), Tag: null, RegistryUID: str("a"), RegistryName: str("b")}, false},
		"registry without tag":         {applicationProfilePackModel{Name: str("p"), Type: str("helm"), UID: null, Tag: null, RegistryUID: str("r"), RegistryName: null}, false},
	} {
		assert.Equal(t, tc.want, applicationProfilePacksRefreshable([]applicationProfilePackModel{tc.pack}), name)
	}
	assert.True(t, applicationProfilePacksRefreshable(nil))
}

func TestApplicationProfilePacksThatCannotBeRefreshed(t *testing.T) {
	h := newApplicationProfileHarness(t, unitTestMockAPIClient)
	cfg := applicationProfileConfig(h)
	cfg["pack"] = profilePacks(h, profilePack(h, "test-tier-0", map[string]tftypes.Value{
		"type": strVal("container"), "values": strVal("a: b"),
	}))

	// Create has no uid to resolve.
	created := h.create(cfg)
	requireNoResourceDiags(t, created.Diagnostics)
	_, packs := decodeProfile(t, h, created.State.Raw)
	assert.True(t, packs[0].UID.IsNull())

	// Read refreshes the name and the tags but leaves the packs as they are, which is what
	// SDK v2 did for them.
	state := applicationProfileState(h, func() map[string]tftypes.Value {
		c := applicationProfileConfig(h)
		c["pack"] = cfg["pack"]
		c["name"] = strVal("outdated name")
		c["pack"] = profilePacks(h, profilePack(h, "test-tier-0", map[string]tftypes.Value{
			"type": strVal("container"), "values": strVal("a: b"), "uid": tftypes.NewValue(tftypes.String, nil),
		}))
		return c
	}())
	resp := h.read(state)
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test-app-profile", attrString(t, resp.State, "name"))
	_, readPacks := decodeProfile(t, h, resp.State.Raw)
	require.Len(t, readPacks, 1)
	assert.Equal(t, "container", readPacks[0].Type.ValueString())
	assert.Equal(t, "a: b", readPacks[0].Values.ValueString())
	assert.True(t, readPacks[0].UID.IsNull())
	assert.True(t, readPacks[0].Tag.IsNull())
}

func TestNullEmptyApplicationProfilePackValues(t *testing.T) {
	ctx := context.Background()
	empty, _ := types.MapValueFrom(ctx, types.StringType, map[string]string{})
	pack := applicationProfilePackModel{
		Name: types.StringValue("p"), RegistryUID: types.StringValue(""), RegistryName: types.StringValue(""),
		Tag: types.StringValue(""), SourceAppTier: types.StringValue("src"), Values: types.StringValue(""),
		Properties: empty, UID: types.StringValue(""), Type: types.StringValue("container"),
		Manifest: types.ListNull(types.ObjectType{AttrTypes: applicationProfileManifestAttrTypes}),
	}

	list, diags := nullEmptyApplicationProfilePackValues(ctx, []applicationProfilePackModel{pack}, explicitEmpty{})
	requireNoResourceDiags(t, diags)
	packs, _ := decodeApplicationProfilePacks(ctx, list)
	assert.True(t, packs[0].RegistryUID.IsNull())
	assert.True(t, packs[0].RegistryName.IsNull())
	assert.True(t, packs[0].Tag.IsNull())
	assert.True(t, packs[0].Values.IsNull())
	assert.True(t, packs[0].Properties.IsNull())
	assert.Equal(t, "src", packs[0].SourceAppTier.ValueString())

	// What the configuration set to an empty value on purpose stays.
	list, _ = nullEmptyApplicationProfilePackValues(ctx, []applicationProfilePackModel{pack}, explicitEmpty{"pack.p.tag": true, "pack.p.properties": true})
	packs, _ = decodeApplicationProfilePacks(ctx, list)
	assert.Equal(t, "", packs[0].Tag.ValueString())
	assert.False(t, packs[0].Tag.IsNull())
	assert.False(t, packs[0].Properties.IsNull())
}

func TestKeepManifestUIDOfSameName(t *testing.T) {
	h := newApplicationProfileHarness(t, nil)
	uidPath := path.Root("pack").AtListIndex(0).AtName("manifest").AtListIndex(0).AtName("uid")
	state := h.tfState(applicationProfileState(h, settledProfileConfig(h)))

	modify := func(planCfg map[string]tftypes.Value) types.String {
		plan := tfsdk.Plan{Schema: h.schema.Schema, Raw: h.value(planCfg)}
		req := planmodifier.StringRequest{
			Path: uidPath, Plan: plan, State: state,
			StateValue: types.StringValue("test-manifest-uid"), PlanValue: types.StringUnknown(),
		}
		resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}
		keepManifestUIDOfSameName{}.PlanModifyString(context.Background(), req, resp)
		return resp.PlanValue
	}

	unchanged := settledProfileConfig(h)
	unchanged["pack"] = profilePacks(h, profilePack(h, "test-tier-0", map[string]tftypes.Value{
		"manifest": profileManifests(h, map[string]tftypes.Value{"name": strVal("test-manifest"), "content": strVal("new content"), "uid": unknownString()}),
	}))
	assert.Equal(t, "test-manifest-uid", modify(unchanged).ValueString())

	renamed := settledProfileConfig(h)
	renamed["pack"] = profilePacks(h, profilePack(h, "test-tier-0", map[string]tftypes.Value{
		"manifest": profileManifests(h, map[string]tftypes.Value{"name": strVal("other"), "content": strVal("c"), "uid": unknownString()}),
	}))
	assert.True(t, modify(renamed).IsUnknown())

	otherPack := settledProfileConfig(h)
	otherPack["pack"] = profilePacks(h, profilePack(h, "other-pack", map[string]tftypes.Value{
		"manifest": profileManifests(h, map[string]tftypes.Value{"name": strVal("test-manifest"), "content": strVal("c"), "uid": unknownString()}),
	}))
	assert.True(t, modify(otherPack).IsUnknown())

	assert.NotEmpty(t, keepManifestUIDOfSameName{}.Description(context.Background()))
	assert.NotEmpty(t, keepManifestUIDOfSameName{}.MarkdownDescription(context.Background()))
}
