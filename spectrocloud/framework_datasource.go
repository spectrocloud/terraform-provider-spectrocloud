package spectrocloud

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/client"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

// frameworkDataSource holds what every Plugin Framework data source needs: the
// provider's ProviderMeta, received through Configure. Embed it and call
// configure from the data source's Configure method.
type frameworkDataSource struct {
	meta *ProviderMeta
}

// configure stores the ProviderMeta that the Framework provider's Configure
// published. Terraform may call it before the provider is configured, in which
// case ProviderData is nil and there is nothing to store yet.
func (d *frameworkDataSource) configure(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	meta, ok := req.ProviderData.(*ProviderMeta)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *ProviderMeta, got %T. This is a bug in the provider.", req.ProviderData))
		return
	}
	d.meta = meta
}

// client returns the Palette client for a resource context, "" for the project
// scope and "tenant" for the tenant scope, like getV1ClientWithResourceContext.
func (d *frameworkDataSource) client(resourceContext string) *client.V1Client {
	return getV1ClientWithResourceContext(d.meta, resourceContext)
}

// providerConfigured reports whether Read can use the client, adding an error
// when the provider has not been configured.
func (d *frameworkDataSource) providerConfigured(diags *diag.Diagnostics) bool {
	if d.meta == nil {
		diags.AddError("Provider not configured",
			"The provider has not been configured, so the Palette API cannot be called. This is a bug in the provider.")
		return false
	}
	return true
}

// addAPIError reports an error from the Palette client. The summary is the
// error text, as diag.FromErr does for the SDK v2 provider, so messages match.
func addAPIError(diags *diag.Diagnostics, err error) {
	diags.AddError(err.Error(), "")
}

// readFailed handles an error from a Palette lookup the way handleReadError did
// for SDK v2 data sources: "not found" is not an error but an empty result, and
// any other error is reported.
func readFailed(ctx context.Context, resp *datasource.ReadResponse, err error) {
	if herr.IsNotFound(err) {
		noResult(ctx, resp)
		return
	}
	addAPIError(&resp.Diagnostics, err)
}

// noResult returns an empty result without an error: an object whose attributes
// are all null. The SDK v2 data sources did this whenever they did not set an id,
// for example when nothing was looked up or nothing was found; it is kept so that
// migrating changes no behaviour. (A null object instead of an object of nulls is
// rejected by Terraform: "Provider produced null object".)
func noResult(ctx context.Context, resp *datasource.ReadResponse) {
	objType, ok := resp.State.Schema.Type().TerraformType(ctx).(tftypes.Object)
	if !ok {
		resp.Diagnostics.AddError("Unexpected schema type", "The data source schema is not an object. This is a bug in the provider.")
		return
	}
	values := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	resp.State.Raw = tftypes.NewValue(objType, values)
}

// stringSet and stringList build a known (never null) set or list of strings; a
// nil slice gives an empty collection, as the SDK v2 provider produced.
func stringSet(ctx context.Context, values []string) (types.Set, diag.Diagnostics) {
	return types.SetValueFrom(ctx, types.StringType, nonNil(values))
}

func stringList(ctx context.Context, values []string) (types.List, diag.Diagnostics) {
	return types.ListValueFrom(ctx, types.StringType, nonNil(values))
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// nullIfEmpty returns null for an unset or empty string and the string otherwise.
// The SDK v2 provider stored "" as null for optional attributes, so a data source
// that echoes such an attribute must do the same.
func nullIfEmpty(s types.String) types.String {
	if s.ValueString() == "" {
		return types.StringNull()
	}
	return s
}
