package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Covers the Read/Update/Delete paths of resource_sso.go through the SAML / OIDC
// endpoints in routes/mockSSO.go.

// ---------------------------------------------------------------------------
// sso
// ---------------------------------------------------------------------------

func prepareSSOResourceData(t *testing.T, ssoType string) *schema.ResourceData {
	t.Helper()
	d := resourceSSO().TestResourceData()
	require.NoError(t, d.Set("sso_auth_type", ssoType))
	require.NoError(t, d.Set("domains", schema.NewSet(schema.HashString, []interface{}{"example.com"})))
	return d
}

func TestResourceSSORead(t *testing.T) {
	d := prepareSSOResourceData(t, "none")
	d.SetId("test-tenant-uid")

	diags := resourceSSORead(context.Background(), d, unitTestMockAPIClient)
	assert.False(t, diags.HasError(), "diags: %+v", diags)
	// Domains should round-trip from the mock's fixture.
	domains := d.Get("domains").(*schema.Set)
	assert.Contains(t, domains.List(), "example.com")
}

func TestResourceSSOUpdate_None(t *testing.T) {
	// sso_auth_type=none triggers disableSSO which hits SAML + OIDC +
	// domains + providers updates. All are mocked.
	d := prepareSSOResourceData(t, "none")
	d.SetId("test-tenant-uid")

	diags := resourceSSOUpdate(context.Background(), d, unitTestMockAPIClient)
	assert.False(t, diags.HasError(), "diags: %+v", diags)
}

func TestResourceSSODelete(t *testing.T) {
	// Delete calls disableSSO — same endpoint set as Update-none.
	d := prepareSSOResourceData(t, "none")
	d.SetId("test-tenant-uid")

	diags := resourceSSODelete(context.Background(), d, unitTestMockAPIClient)
	assert.False(t, diags.HasError(), "diags: %+v", diags)
}
