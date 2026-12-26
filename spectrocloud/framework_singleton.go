package spectrocloud

import (
	"context"
	"fmt"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

// Tenant settings (developer setting, password policy, resource limits, ...) exist exactly
// once per tenant. Their resources use a fixed ID and cannot be deleted in Palette: Delete
// resets them to the defaults.

// importTenantSingleton imports a tenant singleton. The import ID is the tenant UID or the
// organization name, and must be the tenant of the provider credentials. State only gets the
// canonical ID, and the Read that follows fills in the rest.
func (r *frameworkResource) importTenantSingleton(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse, canonicalID string) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client(tenantString)

	// Resolve org name → tenant UID if a name was provided instead of a UID
	resolvedTenantUID, err := resolveUidorNameToContextID(r.meta, c, req.ID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	actualTenantID, err := c.GetTenantUID()
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	if resolvedTenantUID != actualTenantID {
		resp.Diagnostics.AddError(fmt.Sprintf("invalid import: tenant %q does not match your authorized tenant UID %q", req.ID, actualTenantID), "")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), canonicalID)...)
}

// resourceReadFailed removes the resource when Palette reports it as not found, and reports any
// other error.
func resourceReadFailed(ctx context.Context, resp *resource.ReadResponse, err error) {
	if herr.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	log.Printf("[DEBUG] Received error: %#v", err)
	addAPIError(&resp.Diagnostics, err)
}
