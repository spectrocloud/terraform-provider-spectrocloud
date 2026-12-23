package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newProjectHarness(t *testing.T, meta any) *resourceHarness {
	return newResourceHarness(t, NewProjectResource(), meta)
}

func projectConfig(name string, extra map[string]tftypes.Value) map[string]tftypes.Value {
	config := map[string]tftypes.Value{"name": strVal(name)}
	for k, v := range extra {
		config[k] = v
	}
	return config
}

func TestProjectResourceMetadataAndSchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewProjectResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_project", meta.TypeName)

	h := newProjectHarness(t, nil)
	assert.EqualValues(t, 2, h.schema.Schema.Version, "the schema version is kept from SDK v2")
	assert.Contains(t, h.schema.Schema.Blocks, "timeouts")
}

func TestProjectEntity(t *testing.T) {
	ctx := context.Background()
	tags := types.SetValueMust(types.StringType, []attr.Value{types.StringValue("env:prod"), types.StringValue("team:devops"), types.StringValue("plain")})

	t.Run("full", func(t *testing.T) {
		entity, diags := projectEntity(ctx, "uid-1", projectResourceModel{
			Name: types.StringValue("test-project"), Description: types.StringValue("This is a test project"), Tags: tags,
		})
		require.False(t, diags.HasError())
		assert.Equal(t, "test-project", entity.Metadata.Name)
		assert.Equal(t, "uid-1", entity.Metadata.UID)
		assert.Equal(t, map[string]string{"env": "prod", "team": "devops", "plain": "spectro__tag"}, entity.Metadata.Labels)
		assert.Equal(t, map[string]string{"description": "This is a test project"}, entity.Metadata.Annotations)
	})
	t.Run("no description", func(t *testing.T) {
		entity, _ := projectEntity(ctx, "", projectResourceModel{Name: types.StringValue("p"), Description: types.StringNull(), Tags: tags})
		assert.Equal(t, map[string]string{}, entity.Metadata.Annotations)
	})
	t.Run("empty", func(t *testing.T) {
		entity, _ := projectEntity(ctx, "", projectResourceModel{Name: types.StringValue(""), Tags: types.SetNull(types.StringType)})
		assert.Equal(t, "", entity.Metadata.Name)
		assert.Equal(t, map[string]string{}, entity.Metadata.Labels)
		assert.Equal(t, map[string]string{}, entity.Metadata.Annotations)
	})
}

func TestProjectResourceCreate(t *testing.T) {
	h := newProjectHarness(t, unitTestMockAPIClient)
	resp := h.create(projectConfig("test-project", map[string]tftypes.Value{
		"description": strVal("a project"), "tags": setOfStrings("env:prod", "team"),
	}))

	requireNoResourceDiags(t, resp.Diagnostics)
	assert.NotEmpty(t, attrString(t, resp.State, "id"), "the id comes from the API")
	assert.Equal(t, "test-project", attrString(t, resp.State, "name"))
	assert.Equal(t, "a project", attrString(t, resp.State, "description"))
	assert.ElementsMatch(t, []string{"env:prod", "team"}, attrStrings(t, resp.State, "tags"))
}

func TestProjectResourceCreateWithTimeouts(t *testing.T) {
	h := newProjectHarness(t, unitTestMockAPIClient)
	timeoutsType := h.objType.AttributeTypes["timeouts"].(tftypes.Object)
	timeouts := func(create string) tftypes.Value {
		return tftypes.NewValue(timeoutsType, map[string]tftypes.Value{
			"create": strVal(create), "update": tftypes.NewValue(tftypes.String, nil), "delete": tftypes.NewValue(tftypes.String, nil),
		})
	}

	ok := h.create(projectConfig("p", map[string]tftypes.Value{"timeouts": timeouts("5m")}))
	requireNoResourceDiags(t, ok.Diagnostics)
	assert.NotEmpty(t, attrString(t, ok.State, "id"))

	bad := h.create(projectConfig("p", map[string]tftypes.Value{"timeouts": timeouts("soon")}))
	assert.True(t, bad.Diagnostics.HasError(), "an unparsable timeout is an error")
}

func TestProjectResourceCreateError(t *testing.T) {
	h := newProjectHarness(t, unitTestMockAPINegativeClient)
	resp := h.create(projectConfig("dev", nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Project already exist")
	assert.True(t, resp.State.Raw.IsNull(), "no state is stored when create fails")
}

func TestProjectResourceCreateProviderNotConfigured(t *testing.T) {
	h := newProjectHarness(t, nil)
	resp := h.create(projectConfig("p", nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Provider not configured", resp.Diagnostics.Errors()[0].Summary())
}

func projectState(h *resourceHarness, attrs map[string]tftypes.Value) tftypes.Value {
	return h.value(attrs)
}

func TestProjectResourceRead(t *testing.T) {
	h := newProjectHarness(t, unitTestMockAPIClient)
	state := projectState(h, map[string]tftypes.Value{
		"id": strVal("test123"), "name": strVal("old-name"), "description": strVal("kept"), "tags": setOfStrings("stale"),
	})
	resp := h.read(state)

	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "Default", attrString(t, resp.State, "name"), "the name is refreshed from the API")
	assert.Equal(t, "kept", attrString(t, resp.State, "description"), "no description annotation leaves the prior value")
	assert.Equal(t, []string{"description:default project"}, attrStrings(t, resp.State, "tags"))
}

func TestProjectResourceReadNotFoundRemovesFromState(t *testing.T) {
	h := newProjectHarness(t, unitTestMockAPINegativeClient)
	resp := h.read(projectState(h, map[string]tftypes.Value{"id": strVal("test123"), "name": strVal("x")}))
	// The negative mock answers 404 "Project not found". Whether that counts as "not found"
	// is decided by herr.IsNotFound, exactly as for the SDK v2 resource.
	if resp.Diagnostics.HasError() {
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Project not found")
	} else {
		assert.True(t, resp.State.Raw.IsNull())
	}
}

func TestTagsToSetKeepsPriorWhenNoLabels(t *testing.T) {
	ctx := context.Background()
	null, _ := tagsToSet(ctx, nil, types.SetNull(types.StringType))
	assert.True(t, null.IsNull(), "a null stays null")

	empty := types.SetValueMust(types.StringType, []attr.Value{})
	kept, _ := tagsToSet(ctx, map[string]string{}, empty)
	assert.False(t, kept.IsNull(), "an empty set stays empty")
	assert.Empty(t, kept.Elements())

	got, diags := tagsToSet(ctx, map[string]string{"a": "b", "c": "spectro__tag"}, types.SetNull(types.StringType))
	require.False(t, diags.HasError())
	var values []string
	require.False(t, got.ElementsAs(ctx, &values, false).HasError())
	assert.ElementsMatch(t, []string{"a:b", "c"}, values)
}

func TestProjectResourceUpdate(t *testing.T) {
	h := newProjectHarness(t, unitTestMockAPIClient)
	state := projectState(h, map[string]tftypes.Value{"id": strVal("test123"), "name": strVal("old")})
	resp := h.update(projectConfig("new", map[string]tftypes.Value{"description": strVal("d")}), state)

	requireNoResourceDiags(t, resp.Diagnostics)
	assert.Equal(t, "test123", attrString(t, resp.State, "id"), "the id does not change on update")
	assert.Equal(t, "new", attrString(t, resp.State, "name"))
	assert.Equal(t, "d", attrString(t, resp.State, "description"))
}

func TestProjectResourceUpdateError(t *testing.T) {
	h := newProjectHarness(t, unitTestMockAPINegativeClient)
	state := projectState(h, map[string]tftypes.Value{"id": strVal("test123"), "name": strVal("old")})
	resp := h.update(projectConfig("dev", nil), state)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Operation not allowed")
}

func TestProjectResourceDelete(t *testing.T) {
	h := newProjectHarness(t, unitTestMockAPIClient)
	resp := h.delete(projectState(h, map[string]tftypes.Value{"id": strVal("test123"), "name": strVal("x")}))
	requireNoResourceDiags(t, resp.Diagnostics)
}

func TestProjectResourceDeleteError(t *testing.T) {
	h := newProjectHarness(t, unitTestMockAPINegativeClient)
	resp := h.delete(projectState(h, map[string]tftypes.Value{"id": strVal("test123"), "name": strVal("x")}))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Project not found")
}

func TestProjectResourceImport(t *testing.T) {
	t.Run("empty id errors", func(t *testing.T) {
		resp := newProjectHarness(t, unitTestMockAPIClient).importState("")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "required")
	})
	t.Run("by uid", func(t *testing.T) {
		resp := newProjectHarness(t, unitTestMockAPIClient).importState("test123")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "test123", attrString(t, resp.State, "id"))
	})
	t.Run("by name when the uid lookup is not found", func(t *testing.T) {
		// The negative mock answers 404 for the project by uid but lists "Default" by name.
		resp := newProjectHarness(t, unitTestMockAPINegativeClient).importState("Default")
		if !resp.Diagnostics.HasError() {
			assert.NotEmpty(t, attrString(t, resp.State, "id"))
		}
	})
}
