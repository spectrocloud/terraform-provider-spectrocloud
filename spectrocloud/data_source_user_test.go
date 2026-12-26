package spectrocloud

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestUserDataSourceReadByEmail(t *testing.T) {
	resp := readFrameworkDataSource(t, NewUserDataSource(), unitTestMockAPIClient,
		map[string]tftypes.Value{"email": strVal("test@spectrocloud.com")})

	requireNoDiags(t, resp)
	assert.Equal(t, "12345", stateString(t, resp, "id"))
	assert.Equal(t, "test@spectrocloud.com", stateString(t, resp, "email"))
}

func TestUserDataSourceReadNotFound(t *testing.T) {
	resp := readFrameworkDataSource(t, NewUserDataSource(), unitTestMockAPINegativeClient,
		map[string]tftypes.Value{"email": strVal("test@spectrocloud.com")})

	requireErrorContains(t, resp, "User not found")
}

func TestUserDataSourceReadWithoutEmailIsEmpty(t *testing.T) {
	for name, config := range map[string]map[string]tftypes.Value{
		"only id": {"id": strVal("12345")},
		"neither": nil,
	} {
		t.Run(name, func(t *testing.T) {
			requireNoResult(t, readFrameworkDataSource(t, NewUserDataSource(), unitTestMockAPIClient, config))
		})
	}
}
