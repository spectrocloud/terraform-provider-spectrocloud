package spectrocloud

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/terraform-plugin-mux/tf5muxserver"
	"github.com/stretchr/testify/require"

	"github.com/spectrocloud/terraform-provider-spectrocloud/spectrocloud/schemasnapshot"
)

// TestProviderSchemaMatchesSnapshot fails when the schema Terraform sees differs
// from tools/schemadiff/schema_snapshot.txt. Migrating a resource or data source
// to the Plugin Framework must not change it. After an intended schema change,
// run `make schema-snapshot` and commit the result.
func TestProviderSchemaMatchesSnapshot(t *testing.T) {
	ctx := context.Background()
	mux, err := tf5muxserver.NewMuxServer(ctx, ProviderServers("test", false)...)
	require.NoError(t, err)
	got, err := schemasnapshot.FromServer(ctx, mux.ProviderServer())
	require.NoError(t, err)

	want, err := os.ReadFile(filepath.Join("..", "tools", "schemadiff", "schema_snapshot.txt"))
	require.NoError(t, err)

	diff := schemasnapshot.Diff(string(want), got)
	require.Empty(t, diff, "provider schema differs from the snapshot; if intended run `make schema-snapshot`")
}
