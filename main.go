package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5/tf5server"
	"github.com/hashicorp/terraform-plugin-mux/tf5muxserver"

	"github.com/spectrocloud/terraform-provider-spectrocloud/spectrocloud"
)

// Run "go generate" to format example terraform files and generate the docs for the registry/website

// If you do not have terraform installed, you can remove the formatting command, but its suggested to
// ensure the documentation is formatted properly.
//go:generate terraform fmt -recursive ./examples/

// Run the docs generation tool, check its repository for more information on how it works and how docs
// can be customized.
//go:generate go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs

var (
	// these will be set by the goreleaser configuration
	// to appropriate values for the compiled binary
	version string = "dev"

	// goreleaser can also pass the specific commit if you want
	// commit  string = ""
)

const providerAddr = "registry.terraform.io/spectrocloud/spectrocloud"

func main() {
	var debugMode bool

	flag.BoolVar(&debugMode, "debug", false, "set to true to run the provider with support for debuggers like delve")
	flag.Parse()

	// The provider is served by two servers behind one mux: the SDK v2 provider
	// and the Plugin Framework provider. Each resource and data source is served
	// by exactly one of them; they move to the Framework a few at a time. The
	// SDK v2 provider is still served, so it reports client configuration errors
	// and the Framework provider stays quiet about them.
	ctx := context.Background()
	servers := []func() tfprotov5.ProviderServer{
		providerserver.NewProtocol5(spectrocloud.NewFrameworkProvider(version, false)),
		spectrocloud.New(version)().GRPCProvider,
	}

	muxServer, err := tf5muxserver.NewMuxServer(ctx, servers...)
	if err != nil {
		log.Fatal(err)
	}

	var serveOpts []tf5server.ServeOpt
	if debugMode {
		serveOpts = append(serveOpts, tf5server.WithManagedDebug())
	}

	if err := tf5server.Serve(providerAddr, muxServer.ProviderServer, serveOpts...); err != nil {
		log.Fatal(err)
	}
}
