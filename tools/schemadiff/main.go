// Command schemadiff guards the provider schema during the SDK v2 to Plugin
// Framework migration.
//
// It renders the schema of the real (muxed) provider and compares it with the
// committed snapshot. Moving a resource or data source to the Framework must
// leave the snapshot untouched. A real schema change, such as a new attribute,
// shows up as a snapshot diff that reviewers can see.
//
//	go run ./tools/schemadiff          # check; exit 1 and list differences
//	go run ./tools/schemadiff -write   # regenerate the snapshot
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-mux/tf5muxserver"

	"github.com/spectrocloud/terraform-provider-spectrocloud/spectrocloud"
	"github.com/spectrocloud/terraform-provider-spectrocloud/spectrocloud/schemasnapshot"
)

func main() {
	path := flag.String("snapshot", "tools/schemadiff/schema_snapshot.txt", "path of the committed snapshot")
	write := flag.Bool("write", false, "write the snapshot instead of checking it")
	flag.Parse()

	if err := run(*path, *write); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(path string, write bool) error {
	ctx := context.Background()
	mux, err := tf5muxserver.NewMuxServer(ctx, spectrocloud.ProviderServers("schemadiff", false)...)
	if err != nil {
		return fmt.Errorf("create mux server: %w", err)
	}
	got, err := schemasnapshot.FromServer(ctx, mux.ProviderServer())
	if err != nil {
		return err
	}

	if write {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil { // #nosec G306 -- not sensitive
			return err
		}
		fmt.Printf("wrote %s\n", path)
		return nil
	}

	want, err := os.ReadFile(path) // #nosec G304 -- path is a flag for a dev tool
	if err != nil {
		return fmt.Errorf("read snapshot (run with -write to create it): %w", err)
	}
	diff := schemasnapshot.Diff(string(want), got)
	if len(diff) == 0 {
		fmt.Println("provider schema matches the snapshot")
		return nil
	}
	return fmt.Errorf("provider schema differs from %s:\n  %s\n\n"+
		"A resource or data source that is only being migrated to the Plugin Framework must not change the schema.\n"+
		"If the change is intended, run `make schema-snapshot` and commit the result.",
		path, strings.Join(diff, "\n  "))
}
