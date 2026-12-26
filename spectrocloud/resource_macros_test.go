package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newMacrosHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewMacrosResource(), meta)
}

func macrosConfig(macroContext string, macros map[string]string) map[string]tftypes.Value {
	return map[string]tftypes.Value{"macros": mapOfStringsVal(macros), "context": strVal(macroContext)}
}

func macrosState(h *resourceHarness, macroContext string, macros map[string]string) tftypes.Value {
	attrs := macrosConfig(macroContext, macros)
	attrs["id"] = strVal("macros-id")
	return h.value(attrs)
}

var baseMacros = map[string]string{"macro1": "value1", "macro2": "value2"}

func TestMacrosSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewMacrosResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_macros", meta.TypeName)

	h := newMacrosHarness(t, nil)
	assert.Equal(t, int64(1), h.schema.Schema.Version)
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
	assert.True(t, h.schema.Schema.Attributes["context"].IsComputed())
	assert.True(t, h.schema.Schema.Attributes["macros"].IsRequired())
}

func TestToMacros(t *testing.T) {
	assert.Empty(t, toMacros(nil).Macros)
	got := toMacros(map[string]string{"a": "1"})
	assert.Equal(t, []*models.V1Macro{{Name: "a", Value: "1"}}, got.Macros)
}

func TestMergeExistingMacros(t *testing.T) {
	existing := []*models.V1Macro{{Name: "existing1", Value: "e1"}, {Name: "existing2", Value: "e2"}}
	got := mergeExistingMacros(map[string]string{"new": "n"}, existing)
	assert.ElementsMatch(t, []*models.V1Macro{
		{Name: "new", Value: "n"}, {Name: "existing1", Value: "e1"}, {Name: "existing2", Value: "e2"},
	}, got.Macros)

	// Without macros of its own only the existing ones are sent.
	assert.Equal(t, &models.V1Macros{Macros: existing}, mergeExistingMacros(nil, existing))
}

func TestMacrosCreate(t *testing.T) {
	for _, macroContext := range []string{"project", "tenant"} {
		t.Run(macroContext, func(t *testing.T) {
			h := newMacrosHarness(t, unitTestMockAPIClient)
			resp := h.create(macrosConfig(macroContext, baseMacros))
			requireNoResourceDiags(t, resp.Diagnostics)
			assert.False(t, resp.State.Raw.IsNull())
		})
	}
}

func TestMacrosCreateErrors(t *testing.T) {
	h := newMacrosHarness(t, unitTestMockAPINegativeClient)
	for _, macroContext := range []string{"project", "tenant"} {
		resp := h.create(macrosConfig(macroContext, baseMacros))
		require.True(t, resp.Diagnostics.HasError(), macroContext)
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Macro already exists")
		assert.True(t, resp.State.Raw.IsNull(), "nothing is saved when the create fails")
	}
}

func TestMacrosRead(t *testing.T) {
	h := newMacrosHarness(t, unitTestMockAPIClient)

	t.Run("project", func(t *testing.T) {
		resp := h.read(macrosState(h, "project", baseMacros))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "project-macros-"+getProviderProjectUID(unitTestMockAPIClient), attrString(t, resp.State, "id"))
	})

	t.Run("tenant", func(t *testing.T) {
		resp := h.read(macrosState(h, "tenant", baseMacros))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Contains(t, attrString(t, resp.State, "id"), "tenant-macros-")
	})

	t.Run("only the macros in state are tracked", func(t *testing.T) {
		resp := h.read(macrosState(h, "tenant", map[string]string{"macro1": "stale"}))
		requireNoResourceDiags(t, resp.Diagnostics)
		var got map[string]string
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("macros"), &got).HasError())
		assert.Equal(t, map[string]string{"macro1": "value1"}, got, "the value is refreshed and macro2 is not added")
	})

	t.Run("none of the macros exist any more", func(t *testing.T) {
		resp := h.read(macrosState(h, "tenant", map[string]string{"gone": "x"}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
}

func TestMacrosReadErrors(t *testing.T) {
	h := newMacrosHarness(t, unitTestMockAPINegativeClient)
	for _, macroContext := range []string{"project", "tenant"} {
		resp := h.read(macrosState(h, macroContext, baseMacros))
		require.True(t, resp.Diagnostics.HasError(), macroContext)
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Macro not found")
	}
}

func TestMacrosUpdate(t *testing.T) {
	h := newMacrosHarness(t, unitTestMockAPIClient)
	for _, macroContext := range []string{"project", "tenant"} {
		t.Run(macroContext, func(t *testing.T) {
			state := macrosState(h, macroContext, baseMacros)
			config := macrosConfig(macroContext, map[string]string{"macro1": "value12", "macro2": "value23"})
			config["id"] = strVal("macros-id")
			resp := h.update(config, state)
			requireNoResourceDiags(t, resp.Diagnostics)
			assert.Equal(t, "macros-id", attrString(t, resp.State, "id"))
		})
	}

	t.Run("unchanged macros make no API call", func(t *testing.T) {
		hn := newMacrosHarness(t, unitTestMockAPINegativeClient)
		state := macrosState(hn, "tenant", baseMacros)
		config := macrosConfig("tenant", baseMacros)
		config["id"] = strVal("macros-id")
		requireNoResourceDiags(t, hn.update(config, state).Diagnostics)
	})
}

func TestMacrosUpdateErrors(t *testing.T) {
	h := newMacrosHarness(t, unitTestMockAPINegativeClient)
	changed := map[string]string{"macro1": "changed"}

	// A 422 means that a macro name already exists in the system.
	state := macrosState(h, "project", baseMacros)
	config := macrosConfig("project", changed)
	config["id"] = strVal("macros-id")
	resp := h.update(config, state)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "Kindly verify if any of the specified macro names already exist")
	var kept map[string]string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("macros"), &kept).HasError())
	assert.Equal(t, baseMacros, kept, "a failed update keeps the prior state")

	// Any other error is returned as it is.
	state = macrosState(h, "tenant", baseMacros)
	config = macrosConfig("tenant", changed)
	config["id"] = strVal("macros-id")
	resp = h.update(config, state)
	require.True(t, resp.Diagnostics.HasError())
	assert.NotContains(t, resp.Diagnostics[0].Summary(), "Kindly verify")
}

func TestMacrosDelete(t *testing.T) {
	h := newMacrosHarness(t, unitTestMockAPIClient)
	for _, macroContext := range []string{"project", "tenant"} {
		requireNoResourceDiags(t, h.delete(macrosState(h, macroContext, baseMacros)).Diagnostics)
	}

	hn := newMacrosHarness(t, unitTestMockAPINegativeClient)
	for _, macroContext := range []string{"project", "tenant"} {
		resp := hn.delete(macrosState(hn, macroContext, baseMacros))
		require.True(t, resp.Diagnostics.HasError(), macroContext)
		assert.Contains(t, resp.Diagnostics[0].Summary(), "Macro not found")
	}
}

func TestMacrosImport(t *testing.T) {
	h := newMacrosHarness(t, unitTestMockAPIClient)

	t.Run("invalid ID", func(t *testing.T) {
		resp := h.importState("no-colon")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "import ID must be in the format")
	})

	t.Run("invalid context", func(t *testing.T) {
		require.True(t, h.importState("uid:bogus").Diagnostics.HasError())
	})

	t.Run("project by UID", func(t *testing.T) {
		resp := h.importState(getProviderProjectUID(unitTestMockAPIClient) + ":project")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "project", attrString(t, resp.State, "context"))
		assert.Equal(t, "project-macros-"+getProviderProjectUID(unitTestMockAPIClient), attrString(t, resp.State, "id"))
		var got map[string]string
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("macros"), &got).HasError())
		assert.Equal(t, baseMacros, got)
	})

	t.Run("another project than the provider's", func(t *testing.T) {
		resp := h.importState("other-project-uid:project")
		require.True(t, resp.Diagnostics.HasError())
	})

	t.Run("tenant with the wrong ID", func(t *testing.T) {
		resp := h.importState("not-the-tenant:tenant")
		require.True(t, resp.Diagnostics.HasError())
	})
}

func TestMacrosImportAPIError(t *testing.T) {
	h := newMacrosHarness(t, unitTestMockAPINegativeClient)
	require.True(t, h.importState(getProviderProjectUID(unitTestMockAPINegativeClient)+":project").Diagnostics.HasError())
}

func TestGetMacrosId(t *testing.T) {
	tests := []struct {
		name        string
		uid         string
		setupClient func() *client.V1Client
		expectError bool
		expectedID  string
		description string
		verify      func(t *testing.T, id string, err error)
	}{
		{
			name: "Project UID provided - returns project-macros-{uid}",
			uid:  "test-project-uid-123",
			setupClient: func() *client.V1Client {
				return getV1ClientWithResourceContext(unitTestMockAPIClient, "project")
			},
			expectError: false,
			expectedID:  "project-macros-test-project-uid-123",
			description: "Should return project-macros-{uid} format when UID is provided",
			verify: func(t *testing.T, id string, err error) {
				assert.NoError(t, err, "Should not have error")
				assert.Equal(t, "project-macros-test-project-uid-123", id, "Should return correct project macro ID format")
			},
		},
		{
			name: "Empty UID - calls GetTenantUID and returns tenant-macros-{tenantID}",
			uid:  "",
			setupClient: func() *client.V1Client {
				return getV1ClientWithResourceContext(unitTestMockAPIClient, "tenant")
			},
			expectError: false,
			description: "Should call GetTenantUID and return tenant-macros-{tenantID} format when UID is empty",
			verify: func(t *testing.T, id string, err error) {
				assert.NoError(t, err, "Should not have error")
				assert.Contains(t, id, "tenant-macros-", "Should return tenant macro ID format")
				// The actual tenant ID will be from the mock API response
			},
		},
		{
			name: "Empty string UID (not nil) - calls GetTenantUID",
			uid:  "",
			setupClient: func() *client.V1Client {
				return getV1ClientWithResourceContext(unitTestMockAPIClient, "tenant")
			},
			expectError: false,
			description: "Should treat empty string as tenant context and call GetTenantUID",
			verify: func(t *testing.T, id string, err error) {
				assert.NoError(t, err, "Should not have error")
				assert.Contains(t, id, "tenant-macros-", "Should return tenant macro ID format")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := tt.setupClient()

			id, err := GetMacrosId(c, tt.uid)

			if tt.verify != nil {
				tt.verify(t, id, err)
			} else {
				if tt.expectError {
					assert.Error(t, err, tt.description)
				} else {
					assert.NoError(t, err, tt.description)
					if tt.expectedID != "" {
						assert.Equal(t, tt.expectedID, id, tt.description)
					}
				}
			}
		})
	}
}
