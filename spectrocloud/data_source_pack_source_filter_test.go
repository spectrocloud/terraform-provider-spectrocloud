package spectrocloud

import (
	"testing"

	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPackSourceAllowed(t *testing.T) {
	tests := []struct {
		name    string
		source  string
		filter  []string
		allowed bool
	}{
		{"no filter", "partner", nil, true},
		{"matching source", "community", []string{"community"}, true},
		{"case insensitive", "Partner", []string{"partner"}, true},
		{"one of several", "spectrocloud", []string{"community", "spectrocloud"}, true},
		{"different source", "partner", []string{"community"}, false},
		{"no source annotation", "", []string{"community"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.allowed, packSourceAllowed(tt.source, tt.filter))
		})
	}
}

// openobserve on the ticket's registry: 1.0.2 is community, 1.1.2 is partner.
func openobservePackTagEntity() *models.V1PackTagEntity {
	return &models.V1PackTagEntity{
		Name: "openobserve",
		Tags: []*models.V1PackTags{
			{Version: "1.0.2", PackUID: "uid-community"},
			{Version: "1.1.2", PackUID: "uid-partner"},
			{Version: "0.9.0", PackUID: "uid-no-values"},
		},
		PackValues: []*models.V1PackUIDValues{
			{PackUID: "uid-community", Annotations: map[string]string{"source": "community"}},
			{PackUID: "uid-partner", Annotations: map[string]string{"source": "partner"}},
		},
	}
}

func tagVersions(tags []*models.V1PackTags) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		out = append(out, t.Version)
	}
	return out
}

func TestFilterPackTagsBySource(t *testing.T) {
	entity := openobservePackTagEntity()

	assert.Equal(t, []string{"1.0.2", "1.1.2", "0.9.0"}, tagVersions(filterPackTagsBySource(entity, nil)),
		"no pack_source keeps every tag")
	assert.Equal(t, []string{"1.0.2", "0.9.0"}, tagVersions(filterPackTagsBySource(entity, []string{"community"})),
		"community drops the partner version; a version with no source annotation is kept")
	assert.Equal(t, []string{"1.1.2", "0.9.0"}, tagVersions(filterPackTagsBySource(entity, []string{"partner"})))
	assert.Nil(t, filterPackTagsBySource(nil, []string{"community"}))
}

// The ticket's case: version 1.1.2 pinned with a community filter must not match.
func TestFilterPackTagsBySource_PinnedPartnerVersionExcluded(t *testing.T) {
	for _, tag := range filterPackTagsBySource(openobservePackTagEntity(), []string{"community"}) {
		assert.NotEqual(t, "1.1.2", tag.Version)
	}
}

// Without a pinned version, the latest version is picked among the allowed sources only.
func TestFilterPackTagsBySource_LatestRespectsSource(t *testing.T) {
	latest, err := GetLatestPackTag(filterPackTagsBySource(openobservePackTagEntity(), []string{"community"}))
	require.NoError(t, err)
	assert.Equal(t, "1.0.2", latest.Version)

	latest, err = GetLatestPackTag(filterPackTagsBySource(openobservePackTagEntity(), nil))
	require.NoError(t, err)
	assert.Equal(t, "1.1.2", latest.Version)
}
