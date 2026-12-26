package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	sshKeyTestName  = "test-ssh-key"
	sshKeyTestValue = "ssh-rsa AAAAB3NzaC1yc2ETEST test-ssh-key"
	sshKeyTestUID   = "test-ssh-key-uid"
)

func sshKeyConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	config := map[string]tftypes.Value{
		"name": strVal(sshKeyTestName), "ssh_key": strVal(sshKeyTestValue), "context": strVal("project"),
	}
	for k, v := range extra {
		config[k] = v
	}
	return config
}

func sshKeyState(h *resourceHarness, extra map[string]tftypes.Value) tftypes.Value {
	attrs := sshKeyConfig(map[string]tftypes.Value{"id": strVal(sshKeyTestUID)})
	for k, v := range extra {
		attrs[k] = v
	}
	return h.value(attrs)
}

func TestSSHKeySchema(t *testing.T) {
	var meta resource.MetadataResponse
	NewSSHKeyResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "spectrocloud"}, &meta)
	assert.Equal(t, "spectrocloud_ssh_key", meta.TypeName)

	h := newResourceHarness(t, NewSSHKeyResource(), nil)
	assert.Equal(t, int64(2), h.schema.Schema.Version)
	assert.True(t, h.schema.Schema.Attributes["ssh_key"].IsSensitive())
	assert.True(t, h.schema.Schema.Attributes["context"].IsComputed())
}

func TestToSSHKey(t *testing.T) {
	got := toSSHKey(sshKeyModel{Name: types.StringValue(sshKeyTestName), SSHKey: types.StringValue(sshKeyTestValue)})
	assert.Equal(t, sshKeyTestName, got.Metadata.Name)
	assert.Equal(t, sshKeyTestValue, got.Spec.PublicKey)
}

func TestSSHKeyCRUD(t *testing.T) {
	h := newResourceHarness(t, NewSSHKeyResource(), unitTestMockAPIClient)
	for _, keyContext := range []string{"project", "tenant"} {
		resp := h.create(sshKeyConfig(map[string]tftypes.Value{"context": strVal(keyContext)}))
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, sshKeyTestUID, attrString(t, resp.State, "id"))
	}

	// Read refreshes the name and the key from Palette.
	read := h.read(sshKeyState(h, map[string]tftypes.Value{"name": strVal("old"), "ssh_key": strVal("old-key")}))
	requireNoResourceDiags(t, read.Diagnostics)
	assert.Equal(t, sshKeyTestName, attrString(t, read.State, "name"))
	assert.Equal(t, sshKeyTestValue, attrString(t, read.State, "ssh_key"))

	update := h.update(sshKeyConfig(map[string]tftypes.Value{"id": strVal(sshKeyTestUID), "name": strVal("renamed")}), sshKeyState(h, nil))
	requireNoResourceDiags(t, update.Diagnostics)
	assert.Equal(t, "renamed", attrString(t, update.State, "name"))
	assert.Equal(t, sshKeyTestUID, attrString(t, update.State, "id"))

	requireNoResourceDiags(t, h.delete(sshKeyState(h, nil)).Diagnostics)
}

func TestSSHKeyErrors(t *testing.T) {
	h := newResourceHarness(t, NewSSHKeyResource(), unitTestMockAPINegativeClient)

	resp := h.create(sshKeyConfig(nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "already exists")

	// A key that is gone is removed from state.
	read := h.read(sshKeyState(h, nil))
	requireNoResourceDiags(t, read.Diagnostics)
	assert.True(t, read.State.Raw.IsNull())

	update := h.update(sshKeyConfig(map[string]tftypes.Value{"id": strVal(sshKeyTestUID), "name": strVal("renamed")}), sshKeyState(h, nil))
	require.True(t, update.Diagnostics.HasError())
	assert.Contains(t, update.Diagnostics[0].Summary(), "Invalid SSH key update")
	assert.Equal(t, sshKeyTestName, attrString(t, update.State, "name"), "a failed update keeps the prior state")

	del := h.delete(sshKeyState(h, nil))
	require.True(t, del.Diagnostics.HasError())
	assert.Contains(t, del.Diagnostics[0].Summary(), "not found")
}

func TestSSHKeyImport(t *testing.T) {
	h := newResourceHarness(t, NewSSHKeyResource(), unitTestMockAPIClient)

	t.Run("by UID, defaulting to the project context", func(t *testing.T) {
		resp := h.importState("some-ssh-uid")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, sshKeyTestUID, attrString(t, resp.State, "id"))
		assert.Equal(t, sshKeyTestName, attrString(t, resp.State, "name"))
		assert.Equal(t, "project", attrString(t, resp.State, "context"))
	})

	t.Run("with a context", func(t *testing.T) {
		resp := h.importState("some-ssh-uid:tenant")
		requireNoResourceDiags(t, resp.Diagnostics)
		assert.Equal(t, "tenant", attrString(t, resp.State, "context"))
	})

	t.Run("empty ID", func(t *testing.T) {
		resp := h.importState("")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "required")
	})

	t.Run("invalid context", func(t *testing.T) {
		resp := h.importState("some-name:staging")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics[0].Summary(), "invalid context")
	})

	t.Run("too many parts", func(t *testing.T) {
		require.True(t, h.importState("a:project:b").Diagnostics.HasError())
	})
}

func TestSSHKeyImportErrors(t *testing.T) {
	h := newResourceHarness(t, NewSSHKeyResource(), unitTestMockAPINegativeClient)
	// The UID is not found and neither is the name.
	resp := h.importState("missing-key")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Summary(), "by name")
}
