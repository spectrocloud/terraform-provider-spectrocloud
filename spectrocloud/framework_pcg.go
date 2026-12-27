package spectrocloud

import (
	"fmt"

	"github.com/spectrocloud/palette-sdk-go/client"
)

// resolvePCGUID resolves the PCG part of an import ID: a private cloud gateway UID or name.
func resolvePCGUID(c *client.V1Client, idOrName string) (string, error) {
	pcg, err := c.GetPCGByID(idOrName)
	if err == nil && pcg != nil && pcg.Metadata != nil && pcg.Metadata.UID != "" {
		return pcg.Metadata.UID, nil
	}
	pcg, err = c.GetPCGByName(idOrName)
	if err != nil {
		return "", fmt.Errorf("unable to retrieve private cloud gateway '%s': %w", idOrName, err)
	}
	if pcg == nil || pcg.Metadata == nil || pcg.Metadata.UID == "" {
		return "", fmt.Errorf("private cloud gateway not found: %s", idOrName)
	}
	return pcg.Metadata.UID, nil
}
