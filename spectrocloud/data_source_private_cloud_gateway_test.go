package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestPCGDataSourceRead(t *testing.T) {
	resp := readFrameworkDataSource(t, NewPCGDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"name": strVal("test-pcg-name")})

	requireNoDiags(t, resp)
	assert.Equal(t, "test-pcg-name", stateString(t, resp, "name"))
	assert.NotEmpty(t, stateString(t, resp, "id"))
}

func TestPCGDataSourceReadWithoutNameIsEmpty(t *testing.T) {
	for name, config := range map[string]map[string]tftypes.Value{
		"only id": {"id": strVal("pcg-uid")},
		"neither": nil,
	} {
		t.Run(name, func(t *testing.T) {
			requireNoResult(t, readFrameworkDataSource(t, NewPCGDataSource(), unitTestMockAPIClient, config))
		})
	}
}
