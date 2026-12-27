package spectrocloud

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Masterminds/semver/v3"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
)

// ParseClusterProfileImportID parses import ID in format:
//   - UID:CONTEXT or NAME:CONTEXT (2 parts)
//   - UID:CONTEXT:VERSION or NAME:CONTEXT:VERSION (3 parts, VERSION optional)
//
// Returns idOrName, context, version (version is "" if not provided).
func ParseClusterProfileImportID(importID string) (idOrName, resourceContext, version string, err error) {
	parts := strings.Split(importID, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return "", "", "", fmt.Errorf("invalid cluster profile import ID format: expected UID_or_NAME:CONTEXT or UID_or_NAME:CONTEXT:VERSION, got %q", importID)
	}
	idOrName = strings.TrimSpace(parts[0])
	resourceContext = strings.TrimSpace(parts[1])
	if idOrName == "" || resourceContext == "" {
		return "", "", "", fmt.Errorf("invalid cluster profile import ID: id/name and context cannot be empty")
	}
	validContexts := map[string]bool{"project": true, "tenant": true, "system": true}
	if !validContexts[resourceContext] {
		return "", "", "", fmt.Errorf("invalid cluster profile import ID: context must be project, tenant, or system, got %q", resourceContext)
	}
	if len(parts) == 3 {
		version = strings.TrimSpace(parts[2])
	}
	return idOrName, resourceContext, version, nil
}

// resolveClusterProfileByNameAndVersion finds a profile by name in the given context.
// If requestedVersion is non-empty, returns that version or an error; otherwise returns latest version.
func resolveClusterProfileByNameAndVersion(c *client.V1Client, name, resourceContext, requestedVersion string) (*models.V1ClusterProfile, error) {
	profiles, err := c.GetClusterProfiles()
	if err != nil {
		return nil, fmt.Errorf("failed to list cluster profiles: %w", err)
	}
	if profiles == nil {
		return nil, fmt.Errorf("cluster profile with name %q not found in context %q", name, resourceContext)
	}

	var matches []*models.V1ClusterProfile
	for _, p := range profiles {
		if p == nil || p.Metadata == nil || p.Metadata.Name != name {
			continue
		}
		fullProfile, err := c.GetClusterProfile(p.Metadata.UID)
		if err != nil {
			continue
		}
		if fullProfile == nil || fullProfile.Metadata == nil || fullProfile.Metadata.Annotations == nil {
			continue
		}
		if fullProfile.Metadata.Annotations["scope"] != resourceContext {
			continue
		}
		matches = append(matches, fullProfile)
	}

	if len(matches) == 0 {
		return nil, fmt.Errorf("cluster profile with name %q not found in context %q", name, resourceContext)
	}

	if requestedVersion != "" {
		for _, p := range matches {
			v := getProfileVersion(p)
			if v == requestedVersion {
				return p, nil
			}
		}
		return nil, fmt.Errorf("cluster profile with name %q and version %q not found in context %q", name, requestedVersion, resourceContext)
	}

	// Latest: sort by version (semver) and take highest
	sort.Slice(matches, func(i, j int) bool {
		vi := getProfileVersion(matches[i])
		vj := getProfileVersion(matches[j])
		si, ei := semver.NewVersion(vi)
		sj, ej := semver.NewVersion(vj)
		if ei != nil && ej != nil {
			return vi < vj
		}
		if ei != nil {
			return true
		}
		if ej != nil {
			return false
		}
		return si.LessThan(sj)
	})
	return matches[len(matches)-1], nil
}

func getProfileVersion(p *models.V1ClusterProfile) string {
	if p != nil && p.Spec != nil && p.Spec.Published != nil {
		return p.Spec.Published.ProfileVersion
	}
	return "0.0.0"
}
