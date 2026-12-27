package spectrocloud

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/spectrocloud/palette-sdk-go/client"
)

var resourceAddonDeploymentCreatePendingStates = []string{
	"Node:NotReady",
	"Pack:Error",
	"PackPending",
	"Pack:NotReady",
	"Profile:NotAttached",
}

// waitForAddonDeploymentReady waits until the packs of the profile are installed on the cluster. It does
// not wait for a cluster that cannot be read, and for a cluster that has the label skip_packs.
func waitForAddonDeploymentReady(ctx context.Context, c *client.V1Client, clusterUID, profileUID string, timeout time.Duration) error {
	cluster, err := c.GetCluster(clusterUID)
	if err != nil {
		log.Printf("[DEBUG] not waiting for the addon deployment, the cluster cannot be read: %v", err)
		return nil
	}
	if cluster == nil {
		return nil
	}

	if _, found := cluster.Metadata.Labels["skip_packs"]; found {
		return nil
	}

	stateConf := &retry.StateChangeConf{
		Pending:    resourceAddonDeploymentCreatePendingStates,
		Target:     []string{"True"},
		Refresh:    resourceAddonDeploymentStateRefreshFunc(c, clusterUID, profileUID),
		Timeout:    timeout,
		MinTimeout: 10 * time.Second,
		Delay:      resolveWaitDelay(30 * time.Second),
	}

	// Wait, catching any errors
	_, err = stateConf.WaitForStateContext(ctx)
	return err
}

func resourceAddonDeploymentStateRefreshFunc(c *client.V1Client, clusterUID, profileUID string) retry.StateRefreshFunc {
	return func() (interface{}, string, error) {
		cluster, err := c.GetCluster(clusterUID)
		if err != nil {
			return nil, "", err
		} else if cluster == nil {
			return nil, "Deleted", nil
		}

		// wait for nodes to be ready
		for _, node_condition := range cluster.Status.Conditions {
			if *node_condition.Status != "True" {
				log.Printf("Node state (%s): %s", cluster.Metadata.UID, *node_condition.Status)
				return cluster, "Node:NotReady", nil
			}
		}

		// wait for profile to attach
		found := false
		for _, pack_status := range cluster.Status.Packs {
			if pack_status.ProfileUID == profileUID {
				found = true
			}
		}

		if !found {
			return cluster, "Profile:NotAttached", nil
		}

		for _, pack_status := range cluster.Status.Packs {
			if pack_status.ProfileUID == profileUID { // check only packs within this profile
				log.Printf("Pack state (%s): %s, %s", cluster.Metadata.UID, pack_status.Name, *pack_status.Condition.Status)
				if *pack_status.Condition.Type == "Error" {
					return cluster, "Pack:Error", errors.New(pack_status.Condition.Message)
				}
				if *pack_status.Condition.Status != "True" || *pack_status.Condition.Type != "Ready" {
					return cluster, "Pack:NotReady", nil
				}
			}
		}

		return cluster, "True", nil
	}
}
