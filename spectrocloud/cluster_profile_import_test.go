package spectrocloud

import (
	"testing"

	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
)

//// Sweeps the last chunk of 0% import + pure helper funcs in
// resource_cluster_profile_import.go and related.

// ---------------------------------------------------------------------------
// resourceClusterProfileImport
// ---------------------------------------------------------------------------

// (ParseClusterProfileImportID is already covered by resource_import_parser_helpers_test.go.)

// ---------------------------------------------------------------------------
// resolveClusterProfileByNameAndVersion + getProfileVersion
// ---------------------------------------------------------------------------

func TestGetProfileVersion(t *testing.T) {
	// Nil profile → default "0.0.0".
	assert.Equal(t, "0.0.0", getProfileVersion(nil))

	// Profile with no Spec → default.
	assert.Equal(t, "0.0.0", getProfileVersion(&models.V1ClusterProfile{}))

	// Profile with Spec + Published + Version → returns version.
	p := &models.V1ClusterProfile{
		Spec: &models.V1ClusterProfileSpec{
			Published: &models.V1ClusterProfileTemplate{ProfileVersion: "2.5.1"},
		},
	}
	assert.Equal(t, "2.5.1", getProfileVersion(p))
}

func TestResolveClusterProfileByNameAndVersion_NotFound(t *testing.T) {
	c := castV1Client(t, unitTestMockAPIClient)
	// A name unlikely to exist in the mock's fixture list → the "not
	// found" error branch fires.
	_, err := resolveClusterProfileByNameAndVersion(c, "no-such-profile-name-xyz", "project", "")
	assert.Error(t, err)
}

// ---------------------------------------------------------------------------
// setClusterProfileImportState
// ---------------------------------------------------------------------------
