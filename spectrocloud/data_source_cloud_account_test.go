package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The spectrocloud_cloudaccount_* data sources share their lookup, so they are tested
// together against the mock API, which has one account per cloud type.
var cloudAccountDataSources = []struct {
	name     string
	slug     string // the mock's accounts are "test-<slug>-account-1" with id "test-<slug>-account-id-1"
	new      func() datasource.DataSource
	extra    map[string]tftypes.Value // required attributes besides id or name
	notFound string
}{
	{"aws", "aws", NewCloudAccountAwsDataSource, nil, "Unable to find aws cloud account"},
	{"azure", "azure", NewCloudAccountAzureDataSource, nil, "Unable to find azure cloud account"},
	{"gcp", "gcp", NewCloudAccountGcpDataSource, nil, "Unable to find gcp cloud account"},
	{"vsphere", "vsphere", NewCloudAccountVsphereDataSource, nil, "Unable to find vsphere cloud account"},
	{"apache_cloudstack", "apache-cloudstack", NewCloudAccountApacheCloudStackDataSource, nil, "Unable to find Apache CloudStack cloud account"},
	{"maas", "maas", NewCloudAccountMaasDataSource, nil, "Unable to find maas cloud account"},
	{"custom", "custom", NewCloudAccountCustomDataSource, map[string]tftypes.Value{"cloud": strVal("nutanix")}, "Unable to find cloud account"},
}

func cloudAccountConfig(extra map[string]tftypes.Value, kv ...string) map[string]tftypes.Value {
	config := map[string]tftypes.Value{}
	for k, v := range extra {
		config[k] = v
	}
	for i := 0; i < len(kv); i += 2 {
		config[kv[i]] = strVal(kv[i+1])
	}
	return config
}

func TestCloudAccountDataSourcesReadByName(t *testing.T) {
	for _, tc := range cloudAccountDataSources {
		t.Run(tc.name, func(t *testing.T) {
			resp := readFrameworkDataSource(t, tc.new(), unitTestMockAPIClient,
				cloudAccountConfig(tc.extra, "name", "test-"+tc.slug+"-account-1", "context", "project"))

			requireNoDiags(t, resp)
			assert.Equal(t, "test-"+tc.slug+"-account-id-1", stateString(t, resp, "id"))
			assert.Equal(t, "test-"+tc.slug+"-account-1", stateString(t, resp, "name"))
			assert.Equal(t, "project", stateString(t, resp, "context"))
		})
	}
}

func TestCloudAccountDataSourcesReadByID(t *testing.T) {
	for _, tc := range cloudAccountDataSources {
		t.Run(tc.name, func(t *testing.T) {
			resp := readFrameworkDataSource(t, tc.new(), unitTestMockAPIClient,
				cloudAccountConfig(tc.extra, "id", "test-"+tc.slug+"-account-id-1"))

			requireNoDiags(t, resp)
			assert.Equal(t, "test-"+tc.slug+"-account-1", stateString(t, resp, "name"))
			assert.Empty(t, stateString(t, resp, "context"), "context stays null when not set")
		})
	}
}

func TestCloudAccountDataSourcesReadNotFound(t *testing.T) {
	for _, tc := range cloudAccountDataSources {
		t.Run(tc.name, func(t *testing.T) {
			resp := readFrameworkDataSource(t, tc.new(), unitTestMockAPINegativeClient,
				cloudAccountConfig(tc.extra, "name", "test-"+tc.slug+"-account-1"))
			requireErrorSummary(t, resp, tc.notFound)
		})
	}
}

func TestCloudAccountDataSourcesNotConfigured(t *testing.T) {
	for _, tc := range cloudAccountDataSources {
		t.Run(tc.name, func(t *testing.T) {
			resp := readFrameworkDataSource(t, tc.new(), nil, cloudAccountConfig(tc.extra, "name", "x"))
			requireErrorSummary(t, resp, "Provider not configured")
		})
	}
}

func TestCloudAccountDataSourceExtraAttributes(t *testing.T) {
	resp := readFrameworkDataSource(t, NewCloudAccountMaasDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-maas-account-1")})
	requireNoDiags(t, resp)
	assert.NotEmpty(t, stateString(t, resp, "maas_api_endpoint"))
	assert.NotEmpty(t, stateString(t, resp, "maas_api_key"))

	resp = readFrameworkDataSource(t, NewCloudAccountAzureDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-azure-account-1")})
	requireNoDiags(t, resp)
	assert.NotEmpty(t, stateString(t, resp, "azure_tenant_id"))
	assert.NotEmpty(t, stateString(t, resp, "azure_client_id"))
	assert.Empty(t, stateString(t, resp, "tenant_name"), "tenant_name is never set")
}

func accountNamed(uid, name, scope string) *models.V1AwsAccount {
	return &models.V1AwsAccount{Metadata: &models.V1ObjectMeta{UID: uid, Name: name, Annotations: map[string]string{"scope": scope}}}
}

func TestCloudAccountLookup(t *testing.T) {
	lookup := cloudAccountLookup[*models.V1AwsAccount]{
		meta:            func(a *models.V1AwsAccount) *models.V1ObjectMeta { return a.Metadata },
		multipleSummary: "multiple", multipleDetail: "many named %s",
		notFoundSummary: "missing", notFoundDetail: "none",
	}
	accounts := []*models.V1AwsAccount{
		accountNamed("u1", "dup", "project"),
		accountNamed("u2", "dup", "tenant"),
		accountNamed("u3", "solo", "project"),
	}

	find := func(id, name, context string) (*models.V1AwsAccount, diag.Diagnostics) {
		var diags diag.Diagnostics
		a, ok := lookup.find(accounts, id, name, context, &diags)
		require.Equal(t, ok, !diags.HasError())
		return a, diags
	}

	a, diags := find("u2", "", "")
	require.False(t, diags.HasError())
	assert.Equal(t, "u2", a.Metadata.UID)

	a, _ = find("", "solo", "")
	assert.Equal(t, "u3", a.Metadata.UID)

	a, _ = find("", "dup", "tenant")
	assert.Equal(t, "u2", a.Metadata.UID, "context picks one of several accounts with the same name")

	_, diags = find("", "dup", "")
	require.True(t, diags.HasError())
	assert.Equal(t, "multiple", diags.Errors()[0].Summary())
	assert.Equal(t, "many named dup", diags.Errors()[0].Detail())

	_, diags = find("", "dup", "nowhere")
	require.True(t, diags.HasError(), "no account has that context")
	assert.Equal(t, "missing", diags.Errors()[0].Summary())

	_, diags = find("nope", "", "")
	assert.Equal(t, "missing", diags.Errors()[0].Summary())
}
