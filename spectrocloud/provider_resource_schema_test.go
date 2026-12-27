package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/assert"
)

func prepareClusterAwsTestData(id string) *schema.ResourceData {
	d := resourceClusterAws().TestResourceData()
	d.SetId(id)
	return d
}

func prepareClusterMaasTestData(id string) *schema.ResourceData {
	d := resourceClusterMaas().TestResourceData()
	d.SetId(id)
	return d
}

func prepareClusterEksTestData(id string) *schema.ResourceData {
	d := resourceClusterEks().TestResourceData()
	d.SetId(id)
	return d
}

func prepareClusterAzureTestData(id string) *schema.ResourceData {
	d := resourceClusterAzure().TestResourceData()
	d.SetId(id)
	return d
}

func prepareClusterAksTestData(id string) *schema.ResourceData {
	d := resourceClusterAks().TestResourceData()
	d.SetId(id)
	return d
}

func prepareClusterGcpTestData(id string) *schema.ResourceData {
	d := resourceClusterGcp().TestResourceData()
	d.SetId(id)
	return d
}

func prepareClusterEdgeNativeTestData(id string) *schema.ResourceData {
	d := resourceClusterEdgeNative().TestResourceData()
	d.SetId(id)
	return d
}

func prepareClusterEdgeVsphereTestData(id string) *schema.ResourceData {
	d := resourceClusterEdgeVsphere().TestResourceData()
	d.SetId(id)
	return d
}

func prepareClusterVirtualTestData(id string) *schema.ResourceData {
	d := resourceClusterVirtual().TestResourceData()
	d.SetId(id)
	return d
}

func prepareKubevirtVirtualMachineTestData(id string) *schema.ResourceData {
	d := resourceKubevirtVirtualMachine().TestResourceData()
	d.SetId(id)
	return d
}

func prepareKubevirtDataVolumeTestData(id string) *schema.ResourceData {
	d := resourceKubevirtDataVolume().TestResourceData()
	d.SetId(id)
	return d
}

func TestResourceClusterAws(t *testing.T) {
	testData := prepareClusterAwsTestData("test-id")
	assert.Equal(t, "test-id", testData.Id())
}

func TestResourceClusterMaas(t *testing.T) {
	testData := prepareClusterMaasTestData("test-id")
	assert.Equal(t, "test-id", testData.Id())
}

func TestResourceClusterEks(t *testing.T) {
	testData := prepareClusterEksTestData("test-id")
	assert.Equal(t, "test-id", testData.Id())
}

func TestResourceClusterAzure(t *testing.T) {
	testData := prepareClusterAzureTestData("test-id")
	assert.Equal(t, "test-id", testData.Id())
}

func TestResourceClusterAks(t *testing.T) {
	testData := prepareClusterAksTestData("test-id")
	assert.Equal(t, "test-id", testData.Id())
}

func TestResourceClusterGcp(t *testing.T) {
	testData := prepareClusterGcpTestData("test-id")
	assert.Equal(t, "test-id", testData.Id())
}

func TestResourceClusterEdgeNative(t *testing.T) {
	testData := prepareClusterEdgeNativeTestData("test-id")
	assert.Equal(t, "test-id", testData.Id())
}

func TestResourceClusterEdgeVsphere(t *testing.T) {
	testData := prepareClusterEdgeVsphereTestData("test-id")
	assert.Equal(t, "test-id", testData.Id())
}

func TestResourceClusterVirtual(t *testing.T) {
	testData := prepareClusterVirtualTestData("test-id")
	assert.Equal(t, "test-id", testData.Id())
}

func TestResourceKubevirtVirtualMachine(t *testing.T) {
	testData := prepareKubevirtVirtualMachineTestData("test-id")
	assert.Equal(t, "test-id", testData.Id())
}

func TestResourceKubevirtDataVolume(t *testing.T) {
	testData := prepareKubevirtDataVolumeTestData("test-id")
	assert.Equal(t, "test-id", testData.Id())
}
