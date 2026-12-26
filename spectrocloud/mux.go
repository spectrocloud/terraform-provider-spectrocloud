package spectrocloud

import (
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
)

// ProviderServers returns the servers that make up the provider: the Plugin
// Framework provider and the SDK v2 provider. They are combined with
// terraform-plugin-mux, and each resource and data source is served by exactly
// one of them. main and the schema snapshot tool use this list so they always
// serve the same provider.
//
// reportClientErrors is passed to the Framework provider; keep it false while
// the SDK v2 provider is also served, because that provider already reports
// client configuration errors.
func ProviderServers(version string, reportClientErrors bool) []func() tfprotov5.ProviderServer {
	return []func() tfprotov5.ProviderServer{
		withBlockLimits(providerserver.NewProtocol5(NewFrameworkProvider(version, reportClientErrors)), frameworkBlockLimits),
		New(version)().GRPCProvider,
	}
}
