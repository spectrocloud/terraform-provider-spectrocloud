package spectrocloud

import (
	"context"
	"testing"

	attr2 "github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const packFiltersString = "spec.cloudTypes=edge-nativeANDspec.layer=cniANDspec.displayName=CalicoANDspec.version>3.26.9ANDspec.registryUid=${data.spectrocloud_registry.public_registry.id}"

func TestPackDataSourceReadManifestIsEmpty(t *testing.T) {
	requireNoResult(t, readFrameworkDataSource(t, NewPackDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"type": strVal("manifest")}))
}

func TestPackDataSourceReadOciWithRegistryIsEmpty(t *testing.T) {
	requireNoResult(t, readFrameworkDataSource(t, NewPackDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"type": strVal("oci"), "registry_uid": strVal("test-reg-uid")}))
}

func TestPackDataSourceReadHelm(t *testing.T) {
	resp := readFrameworkDataSource(t, NewPackDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
		"type": strVal("helm"), "name": strVal("k8"), "registry_uid": strVal("test-reg-uid"), "filters": strVal(packFiltersString),
	})

	requireNoDiags(t, resp)
	assert.NotEmpty(t, stateString(t, resp, "id"))
	assert.NotEmpty(t, stateString(t, resp, "name"))
	assert.Equal(t, packFiltersString, stateString(t, resp, "filters"), "filters are echoed")
	assert.NotNil(t, stateStrings(t, resp, "cloud"), "cloud must be a known set")
}

func TestPackDataSourceReadByID(t *testing.T) {
	resp := readFrameworkDataSource(t, NewPackDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{"id": strVal("test-pack-1")})
	requireNoDiags(t, resp)
	assert.NotEmpty(t, stateString(t, resp, "values"))
}

func TestPackDataSourceReadMultiplePacks(t *testing.T) {
	resp := readFrameworkDataSource(t, NewPackDataSource(), unitTestMockAPINegativeClient, map[string]tftypes.Value{
		"type": strVal("helm"), "name": strVal("k8"), "registry_uid": strVal("test-reg-uid"), "filters": strVal(packFiltersString),
	})
	requireErrorContains(t, resp, "Multiple packs returned")
}

func advanceFiltersBlock(attrs map[string]tftypes.Value) tftypes.Value {
	set := tftypes.Set{ElementType: tftypes.String}
	objType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"pack_type": set, "addon_type": set, "pack_layer": set, "environment": set, "is_fips": tftypes.Bool, "pack_source": set,
	}}
	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range attrs {
		values[name] = v
	}
	return tftypes.NewValue(tftypes.List{ElementType: objType}, []tftypes.Value{tftypes.NewValue(objType, values)})
}

func stringSetValue(values ...string) tftypes.Value {
	elems := make([]tftypes.Value, len(values))
	for i, v := range values {
		elems[i] = strVal(v)
	}
	return tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, elems)
}

// The mock has no pack search results, so a read with advance_filters ends in an
// error, but it must get as far as searching and report a pack error, not crash.
func TestPackDataSourceReadAdvanceFilters(t *testing.T) {
	resp := readFrameworkDataSource(t, NewPackDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
		"name": strVal("k8"),
		"advance_filters": advanceFiltersBlock(map[string]tftypes.Value{
			"pack_layer": stringSetValue("k8s"), "pack_type": stringSetValue("spectro"),
		}),
	})
	if resp.Diagnostics.HasError() {
		require.NotEmpty(t, resp.Diagnostics.Errors()[0].Summary())
	}
}

func TestPackFiltersSpec(t *testing.T) {
	t.Run("addon layer with no addon types uses all of them", func(t *testing.T) {
		spec := (&packFilters{packLayers: []string{"addon"}}).spec("p", "reg-1")
		assert.Equal(t, AllowedAddonType, spec.AddOnType)
		assert.Equal(t, []string{"reg-1"}, spec.RegistryUID)
		assert.Equal(t, []models.V1PackLayer{"addon"}, spec.Layer)
		assert.Equal(t, "p", *spec.Name.Eq)
	})
	t.Run("addon types as given", func(t *testing.T) {
		spec := (&packFilters{packLayers: []string{"addon"}, addonTypes: []string{"logging", "monitoring"}}).spec("p", "")
		assert.Equal(t, []string{"logging", "monitoring"}, spec.AddOnType)
		assert.Empty(t, spec.RegistryUID)
	})
	t.Run("other layers leave addon types empty", func(t *testing.T) {
		spec := (&packFilters{packLayers: []string{"k8s"}}).spec("p", "")
		assert.Empty(t, spec.AddOnType)
	})
	t.Run("types, environments, sources and fips", func(t *testing.T) {
		spec := (&packFilters{packTypes: []string{"spectro", "helm"}, environments: []string{"aws"}, packSources: []string{"community"}, isFips: true}).spec("p", "")
		require.Len(t, spec.Type, 2)
		assert.Equal(t, models.V1PackType("spectro"), *spec.Type[0])
		assert.Equal(t, []string{"aws"}, spec.Environment)
		assert.Equal(t, []string{"community"}, spec.Source)
		assert.True(t, spec.IsFips)
	})
}

func TestGetLatestVersion(t *testing.T) {
	t.Run("valid versions", func(t *testing.T) {
		versions := []*models.V1RegistryPackMetadata{
			{LatestVersion: "1.0.0"},
			{LatestVersion: "1.2.0"},
			{LatestVersion: "1.1.0"},
		}
		latest, err := getLatestVersion(versions)

		assert.NoError(t, err, "Expected no error")
		assert.Equal(t, "1.2.0", latest, "The latest version should be returned")
	})

	t.Run("empty versions list", func(t *testing.T) {
		versions := []*models.V1RegistryPackMetadata{}
		latest, err := getLatestVersion(versions)

		assert.Error(t, err, "Expected an error for empty versions list")
		assert.Equal(t, "", latest, "No version should be returned")
		assert.Equal(t, "no versions provided", err.Error(), "Expected specific error message")
	})

	t.Run("invalid version string", func(t *testing.T) {
		versions := []*models.V1RegistryPackMetadata{
			{LatestVersion: "1.0.0"},
			{LatestVersion: "invalid-version"},
			{LatestVersion: "1.1.0"},
		}
		latest, err := getLatestVersion(versions)

		assert.Error(t, err, "Expected an error for invalid version string")
		assert.Equal(t, "", latest, "No version should be returned for invalid input")
		assert.Contains(t, err.Error(), "invalid version", "Error message should indicate invalid version")
	})

	t.Run("single version", func(t *testing.T) {
		versions := []*models.V1RegistryPackMetadata{
			{LatestVersion: "2.0.0"},
		}
		latest, err := getLatestVersion(versions)

		assert.NoError(t, err, "Expected no error")
		assert.Equal(t, "2.0.0", latest, "The single version should be returned")
	})

	t.Run("pre-release versions", func(t *testing.T) {
		versions := []*models.V1RegistryPackMetadata{
			{LatestVersion: "1.0.0-alpha"},
			{LatestVersion: "1.0.0-beta"},
			{LatestVersion: "1.0.0"},
		}
		latest, err := getLatestVersion(versions)

		assert.NoError(t, err, "Expected no error")
		assert.Equal(t, "1.0.0", latest, "The stable version should be returned as the latest")
	})
}

func TestGetLatestPackTag(t *testing.T) {
	t.Run("highest wins", func(t *testing.T) {
		got, err := GetLatestPackTag([]*models.V1PackTags{
			nil,
			{Version: "1.0.0"},
			{Version: "2.5.1"},
			{Version: "1.9.9"},
		})
		assert.NoError(t, err)
		assert.NotNil(t, got)
		if got != nil {
			assert.Equal(t, "2.5.1", got.Version)
		}
	})

	t.Run("invalid semver rejected", func(t *testing.T) {
		_, err := GetLatestPackTag([]*models.V1PackTags{{Version: "not-a-version"}})
		assert.Error(t, err)
	})

	t.Run("empty and all-nil input rejected", func(t *testing.T) {
		_, err := GetLatestPackTag(nil)
		assert.Error(t, err)
		_, err = GetLatestPackTag([]*models.V1PackTags{nil, {Version: ""}})
		assert.Error(t, err)
	})
}

// TestSetLatestPackVersionToFilters exercises the function body via the
// negative mock — SearchPacks won't return exactly one hit, so the
// function returns "". Both the empty-registryUID and populated branches
// are hit.
func TestSetLatestPackVersionToFilters(t *testing.T) {
	c := getV1ClientWithResourceContext(unitTestMockAPINegativeClient, "project")
	assert.Equal(t, "", setLatestPackVersionToFilters("mypack", "", c))
	assert.Equal(t, "", setLatestPackVersionToFilters("mypack", "reg-uid-1", c))
}

// PLT-2544: Partner packs. Palette filters by source "partner" and reports the pack tier as the "source" annotation.
func TestPackDataSourcePackSourceAcceptsPartner(t *testing.T) {
	for _, source := range []string{"spectrocloud", "community", "partner"} {
		t.Run(source, func(t *testing.T) {
			resp := readFrameworkDataSource(t, NewPackDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
				"name": strVal("k8"),
				"advance_filters": advanceFiltersBlock(map[string]tftypes.Value{
					"pack_source": stringSetValue(source),
				}),
			})
			// The mock has no search results, so the read ends in a pack error; it must
			// not be a validation error for the source value.
			if resp.Diagnostics.HasError() {
				assert.NotContains(t, resp.Diagnostics.Errors()[0].Summary(), "Invalid Attribute Value")
			}
		})
	}
}

func TestPackDataSourceRejectsUnknownPackSource(t *testing.T) {
	var schemaResp datasource.SchemaResponse
	NewPackDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	block := schemaResp.Schema.Blocks["advance_filters"].(schema.ListNestedBlock)
	attr := block.NestedObject.Attributes["pack_source"].(schema.SetAttribute)

	validate := func(value string) bool {
		req := validator.SetRequest{ConfigValue: types.SetValueMust(types.StringType, []attr2.Value{types.StringValue(value)})}
		var resp validator.SetResponse
		for _, v := range attr.Validators {
			v.ValidateSet(context.Background(), req, &resp)
		}
		return !resp.Diagnostics.HasError()
	}
	for _, ok := range []string{"spectrocloud", "community", "partner"} {
		assert.True(t, validate(ok), ok)
	}
	assert.False(t, validate("verified"), "values outside the allowed list are still rejected")
}

func TestPackDataSourceReadSetsSource(t *testing.T) {
	resp := readFrameworkDataSource(t, NewPackDataSource(), unitTestMockAPIClient, map[string]tftypes.Value{
		"name": strVal("k8"), "version": strVal("1.0"), "registry_uid": strVal("test-reg-uid"),
	})
	requireNoDiags(t, resp)
	assert.Equal(t, "partner", stateString(t, resp, "source"), "source comes from the pack's source annotation")
}

func TestPackSource(t *testing.T) {
	assert.Equal(t, "partner", packSource(&models.V1PackSummarySpec{Annotations: map[string]string{"source": "partner", "contributor": "OpenObserve"}}))
	assert.Equal(t, "community", packSource(&models.V1PackSummarySpec{Annotations: map[string]string{"source": "community"}}))
	assert.Equal(t, "", packSource(&models.V1PackSummarySpec{}), "no annotations")
	assert.Equal(t, "", packSource(nil))
}
