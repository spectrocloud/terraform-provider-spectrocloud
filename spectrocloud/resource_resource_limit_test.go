package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newResourceLimitHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewResourceLimitResource(), meta)
}

// resourceLimitConfig sets a few limits; the defaults fill in the rest, which is what Terraform's
// plan holds. The values mirror the payload served by tests/mockApiServer/routes/mockResourceLimit.go.
func resourceLimitConfig(h *resourceHarness, override map[string]int64) map[string]tftypes.Value {
	attrs := map[string]tftypes.Value{}
	for _, a := range resourceLimitAttributes {
		attrs[a.name] = intVal(a.defaultVal)
	}
	for name, v := range override {
		attrs[name] = intVal(v)
	}
	return attrs
}

func resourceLimitState(h *resourceHarness, id string, override map[string]int64) tftypes.Value {
	attrs := resourceLimitConfig(h, override)
	attrs["id"] = strVal(id)
	return h.value(attrs)
}

func TestResourceLimitSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewResourceLimitResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_resource_limit", meta.TypeName)

	h := newResourceLimitHarness(t, nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
	// id and every limit
	assert.Len(t, h.schema.Schema.Attributes, len(KindToFieldMapping)+1)
	for _, mapping := range KindToFieldMapping {
		a, ok := h.schema.Schema.Attributes[mapping.Field]
		require.True(t, ok, mapping.Field)
		assert.True(t, a.IsOptional() && a.IsComputed(), mapping.Field)
	}
}

// Every attribute has an API kind, so none is silently left out of the request.
func TestResourceLimitAttributesMatchKinds(t *testing.T) {
	assert.Len(t, resourceLimitAttributes, len(KindToFieldMapping))
	fields := map[string]bool{}
	for _, mapping := range KindToFieldMapping {
		fields[mapping.Field] = true
	}
	for _, a := range resourceLimitAttributes {
		assert.True(t, fields[a.name], a.name)
	}
}

func TestToResourceLimits(t *testing.T) {
	h := newResourceLimitHarness(t, nil)
	cfg := resourceLimitConfig(h, map[string]int64{"alert": 50, "api_keys": 10, "application_deployment": 80})
	plan := h.tfState(h.value(cfg))

	limits, diags := resourceLimitsFromModel(context.Background(), plan)
	require.False(t, diags.HasError())
	got := toResourceLimits(limits)

	require.Len(t, got.Resources, len(KindToFieldMapping))
	assert.Equal(t, int64(50), got.Resources[0].Limit)
	assert.Equal(t, int64(10), got.Resources[1].Limit)
	assert.Equal(t, int64(80), got.Resources[2].Limit)
}

func TestToResourceDefaultLimits(t *testing.T) {
	got := toResourceDefaultLimits()
	require.Len(t, got.Resources, len(KindToFieldMapping))
	for i, mapping := range KindToFieldMapping {
		assert.Equal(t, mapping.Kind, got.Resources[i].Kind)
		assert.Equal(t, mapping.Default, got.Resources[i].Limit)
	}
}

func TestResourceLimitsFromAPI(t *testing.T) {
	got := resourceLimitsFromAPI(&models.V1TenantResourceLimits{
		Resources: []*models.V1TenantResourceLimit{
			{Kind: models.V1ResourceLimitTypeAlert, Limit: 75},
			{Kind: models.V1ResourceLimitTypeAPIKey, Limit: 15},
			{Kind: models.V1ResourceLimitTypeAppdeployment, Limit: 90},
			{Kind: "unknownKind", Limit: 1},
		},
	})
	assert.Equal(t, map[string]int64{"alert": 75, "api_keys": 15, "application_deployment": 90}, got,
		"kinds that are not in the payload are left out, and unknown kinds are ignored")
}

func TestResourceLimitCreate(t *testing.T) {
	h := newResourceLimitHarness(t, unitTestMockAPIClient)
	resp := h.create(resourceLimitConfig(h, map[string]int64{"alert": 100, "api_keys": 20, "cluster": 10000}))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, resourceLimitID, attrString(t, resp.State, "id"))
	assert.Equal(t, int64(20), attrInt(t, resp.State, "api_keys"))
	assert.Equal(t, int64(10000), attrInt(t, resp.State, "cluster"))
}

func TestResourceLimitRead(t *testing.T) {
	h := newResourceLimitHarness(t, unitTestMockAPIClient)

	t.Run("refreshes the reported limits only", func(t *testing.T) {
		resp := h.read(resourceLimitState(h, resourceLimitID, map[string]int64{"alert": 1, "api_keys": 2, "workspace": 7}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, int64(100), attrInt(t, resp.State, "alert"))
		assert.Equal(t, int64(20), attrInt(t, resp.State, "api_keys"))
		assert.Equal(t, int64(10000), attrInt(t, resp.State, "cluster"))
		assert.Equal(t, int64(7), attrInt(t, resp.State, "workspace"), "a kind that Palette does not report keeps its value")
	})

	// A different ID means the state belongs to another provider (cross-plane singleton).
	t.Run("non-canonical ID removes the resource", func(t *testing.T) {
		resp := h.read(resourceLimitState(h, "some-random-id", nil))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
}

func TestResourceLimitUpdate(t *testing.T) {
	h := newResourceLimitHarness(t, unitTestMockAPIClient)
	resp := h.update(resourceLimitConfig(h, map[string]int64{"alert": 5}), resourceLimitState(h, resourceLimitID, nil))
	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, resourceLimitID, attrString(t, resp.State, "id"))
	assert.Equal(t, int64(5), attrInt(t, resp.State, "alert"))
}

func TestResourceLimitDelete(t *testing.T) {
	h := newResourceLimitHarness(t, unitTestMockAPIClient)
	requireNoResourceDiags(t, h.delete(resourceLimitState(h, resourceLimitID, nil)).Diagnostics)
}

// Read's negative path is not tested: GetResourceLimits dereferences resp.Payload before checking
// err, so a failing read would panic in the SDK, not the provider.
func TestResourceLimitErrors(t *testing.T) {
	h := newResourceLimitHarness(t, unitTestMockAPINegativeClient)

	t.Run("Create", func(t *testing.T) {
		resp := h.create(resourceLimitConfig(h, nil))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Invalid resource limits")
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("Update keeps the prior state", func(t *testing.T) {
		prior := resourceLimitState(h, resourceLimitID, nil)
		resp := h.update(resourceLimitConfig(h, map[string]int64{"alert": 5}), prior)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Invalid resource limits")
		assert.True(t, resp.State.Raw.Equal(prior))
	})

	t.Run("Delete", func(t *testing.T) {
		resp := h.delete(resourceLimitState(h, resourceLimitID, nil))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Invalid resource limits")
	})
}

func TestResourceLimitImport(t *testing.T) {
	h := newResourceLimitHarness(t, unitTestMockAPIClient)

	t.Run("uid matches tenant", func(t *testing.T) {
		resp := h.importState("test-tenant-uid")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, resourceLimitID, attrString(t, resp.State, "id"))
	})

	t.Run("uid mismatch errors", func(t *testing.T) {
		resp := h.importState("some-other-tenant-uid")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "does not match")
	})
}
