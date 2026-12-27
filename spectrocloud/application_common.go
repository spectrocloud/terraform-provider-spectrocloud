package spectrocloud

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/spectrocloud/palette-sdk-go/client"
)

var applicationPendingStates = []string{
	"Tier:Error",
	"PackPending",
	"Tier:NotReady",
	"Application:NotReady",
	"Application:Peding",
}

// waitForApplication waits until the application is deployed. It does not wait when the
// application cannot be read or carries the `skip_apps` label, as SDK v2 did.
func waitForApplication(ctx context.Context, c *client.V1Client, id string, timeout time.Duration) error {
	application, err := c.GetApplication(id)
	if err != nil {
		// SDK v2 did not wait when the application cannot be read.
		log.Printf("[DEBUG] Not waiting for application %s: %v", id, err)
		return nil
	}
	if application == nil || application.Metadata == nil {
		return nil
	}
	if _, found := application.Metadata.Labels["skip_apps"]; found {
		return nil
	}

	stateConf := &retry.StateChangeConf{
		Pending:    applicationPendingStates,
		Target:     []string{"True"},
		Refresh:    applicationStateRefreshFunc(c, id, 5, 60),
		Timeout:    timeout - 1*time.Minute,
		MinTimeout: 10 * time.Second,
		Delay:      resolveWaitDelay(30 * time.Second),
	}
	_, err = stateConf.WaitForStateContext(ctx)
	return err
}

func applicationStateRefreshFunc(c *client.V1Client, id string, retryAttempts int, duration int) retry.StateRefreshFunc {
	return func() (interface{}, string, error) {
		application, err := c.GetApplication(id)
		if err != nil {
			return nil, "", err
		} else if application == nil {
			return nil, "Deleted", nil
		}
		if application.Status == nil {
			return application, "Application:NotReady", nil
		}

		for _, tierStatus := range application.Status.AppTiers {
			if tierStatus == nil || tierStatus.Condition == nil || tierStatus.Condition.Type == nil || tierStatus.Condition.Status == nil {
				return application, "Tier:NotReady", nil
			}
			log.Printf("Cluster (%s): tier:%s, condition status:%s", id, tierStatus.Name, *tierStatus.Condition.Status)
			if *tierStatus.Condition.Type == "Error" {
				// invoke recursive call retryAttempts number of times
				if retryAttempts > 0 {
					time.Sleep(time.Duration(duration) * time.Second)
					return applicationStateRefreshFunc(c, id, retryAttempts-1, duration)()
				}
				return application, "Tier:Error", errors.New(tierStatus.Condition.Message)
			}
			if *tierStatus.Condition.Status != "True" || *tierStatus.Condition.Type != "Ready" {
				return application, "Tier:NotReady", nil
			}
		}

		if application.Status.State != "Deployed" {
			return application, "Application:NotReady", nil
		}

		return application, "True", nil
	}
}
