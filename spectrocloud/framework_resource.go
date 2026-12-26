package spectrocloud

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/client"
)

// frameworkResource holds what every Plugin Framework resource needs: the
// provider's ProviderMeta, received through Configure. Embed it and call
// configure from the resource's Configure method. It is the resource counterpart
// of frameworkDataSource.
type frameworkResource struct {
	meta *ProviderMeta
}

// configure stores the ProviderMeta that the Framework provider's Configure
// published. Terraform may call it before the provider is configured, in which
// case ProviderData is nil and there is nothing to store yet.
func (r *frameworkResource) configure(req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	meta, ok := req.ProviderData.(*ProviderMeta)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *ProviderMeta, got %T. This is a bug in the provider.", req.ProviderData))
		return
	}
	r.meta = meta
}

// client returns the Palette client for a resource context, "" for the project
// scope and "tenant" for the tenant scope, like getV1ClientWithResourceContext.
func (r *frameworkResource) client(resourceContext string) *client.V1Client {
	return getV1ClientWithResourceContext(r.meta, resourceContext)
}

// providerConfigured reports whether the resource can use the client, adding an
// error when the provider has not been configured.
func (r *frameworkResource) providerConfigured(diags *diag.Diagnostics) bool {
	if r.meta == nil {
		diags.AddError("Provider not configured",
			"The provider has not been configured, so the Palette API cannot be called. This is a bug in the provider.")
		return false
	}
	return true
}

// resourceIDAttribute is the `id` attribute every resource of this provider has.
// The SDK v2 provider added it to every schema, as optional and computed, so a
// migrated resource must declare it the same way. The value is set once, when the
// resource is created, and does not change on update.
func resourceIDAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Optional:      true,
		Computed:      true,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

// tagsFromSet converts the `tags` attribute, a set of "key:value" or "key" strings,
// to the labels of the API. It is the Framework counterpart of toTags.
func tagsFromSet(ctx context.Context, tags types.Set) (map[string]string, diag.Diagnostics) {
	labels := make(map[string]string)
	if tags.IsNull() || tags.IsUnknown() {
		return labels, nil
	}
	var values []string
	diags := tags.ElementsAs(ctx, &values, false)
	for _, tag := range values {
		if strings.Contains(tag, ":") {
			parts := strings.Split(tag, ":")
			labels[parts[0]] = parts[1]
		} else {
			labels[tag] = "spectro__tag"
		}
	}
	return labels, diags
}

// tagsToSet converts the labels of the API to the `tags` attribute. When the API
// returns no labels the prior value is kept, so a null stays null and an empty set
// stays empty, which is what the SDK v2 provider's state did.
func tagsToSet(ctx context.Context, labels map[string]string, prior types.Set) (types.Set, diag.Diagnostics) {
	flat := flattenTags(labels)
	if len(flat) == 0 {
		return prior, nil
	}
	tags := make([]string, len(flat))
	for i, t := range flat {
		tags[i] = t.(string)
	}
	return stringSet(ctx, tags)
}
