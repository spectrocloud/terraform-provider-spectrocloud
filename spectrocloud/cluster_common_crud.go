package spectrocloud

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
)

var resourceClusterReadyPendingStates = []string{
	"NotReady",
}

var resourceClusterDeletePendingStates = []string{
	"Pending",
	"Provisioning",
	"Running",
	"Deleting",
	"Importing",
}
var resourceClusterCreatePendingStates = []string{
	"Unknown",
	"Pending",
	"Running",
	"Provisioning",
	"Importing",
}

var virtualClusterLifecycleStates = []string{
	"Resuming",
	"Pausing",
	"Paused",
}

func waitForClusterReady(ctx context.Context, d *schema.ResourceData, uid string, diags diag.Diagnostics, c *client.V1Client) (diag.Diagnostics, bool) {
	d.SetId(uid)

	if err := waitUntilClusterReady(ctx, c, uid, d.Timeout(schema.TimeoutCreate)-1*time.Minute); err != nil {
		return diag.FromErr(err), true
	}
	return nil, false
}

// waitUntilClusterReady waits until Palette has a status for the cluster.
func waitUntilClusterReady(ctx context.Context, c *client.V1Client, uid string, timeout time.Duration) error {
	stateConf := &retry.StateChangeConf{
		Pending:    resourceClusterReadyPendingStates,
		Target:     []string{"Ready"},
		Refresh:    resourceClusterReadyRefreshFunc(c, uid),
		Timeout:    timeout,
		MinTimeout: 10 * time.Second,
		Delay:      resolveWaitDelay(30 * time.Second),
	}

	// Wait, catching any errors
	_, err := stateConf.WaitForStateContext(ctx)
	return err
}

func waitForVirtualClusterLifecyclePause(ctx context.Context, d *schema.ResourceData, uid string, diags diag.Diagnostics, c *client.V1Client) (diag.Diagnostics, bool) {
	clusterContext := d.Get("context").(string)

	d.SetId(uid)
	stateConf := &retry.StateChangeConf{
		Pending:    virtualClusterLifecycleStates,
		Target:     []string{"Paused"},
		Refresh:    resourceVirtualClusterLifecycleStateRefreshFunc(c, clusterContext, d.Id()),
		Timeout:    d.Timeout(schema.TimeoutCreate) - 1*time.Minute,
		MinTimeout: 10 * time.Second,
		Delay:      resolveWaitDelay(30 * time.Second),
	}

	// Wait, catching any errors
	_, err := stateConf.WaitForStateContext(ctx)
	if err != nil {
		return diag.FromErr(err), true
	}
	return nil, false
}
func waitForVirtualClusterLifecycleResume(ctx context.Context, d *schema.ResourceData, uid string, diags diag.Diagnostics, c *client.V1Client) (diag.Diagnostics, bool) {
	clusterContext := d.Get("context").(string)

	d.SetId(uid)
	stateConf := &retry.StateChangeConf{
		Pending:    virtualClusterLifecycleStates,
		Target:     []string{"Running"},
		Refresh:    resourceVirtualClusterLifecycleStateRefreshFunc(c, clusterContext, d.Id()),
		Timeout:    d.Timeout(schema.TimeoutCreate) - 1*time.Minute,
		MinTimeout: 10 * time.Second,
		Delay:      resolveWaitDelay(30 * time.Second),
	}

	// Wait, catching any errors
	_, err := stateConf.WaitForStateContext(ctx)
	if err != nil {
		return diag.FromErr(err), true
	}
	return nil, false
}

func resourceClusterReadyRefreshFunc(c *client.V1Client, id string) retry.StateRefreshFunc {
	return func() (interface{}, string, error) {
		cluster, err := c.GetClusterWithoutStatus(id)
		if err != nil {
			return nil, "", err
		} else if cluster == nil || cluster.Status == nil {
			return nil, "NotReady", nil
		}
		return cluster, "Ready", nil
	}
}

func waitForClusterCreation(ctx context.Context, d *schema.ResourceData, uid string, diags diag.Diagnostics, c *client.V1Client, initial bool) (diag.Diagnostics, bool) {
	d.SetId(uid)

	if initial { // only skip_completion when initially creating a cluster, do not skip when attach addon profile
		if d.Get("skip_completion") != nil && d.Get("skip_completion").(bool) {
			return diags, true
		}

		if _, found := toTags(d)["skip_completion"]; found {
			return diags, true
		}
	}

	warning, err := waitUntilClusterRunning(ctx, c, uid, d.Timeout(schema.TimeoutCreate)-1*time.Minute)
	if err != nil {
		return diag.FromErr(err), true
	}
	if warning != nil {
		return append(diags, diag.Diagnostic{
			Severity: diag.Warning,
			Summary:  warning.Summary,
			Detail:   warning.Detail,
		}), false
	}
	return nil, false
}

// clusterWaitWarning is a problem of the wait for a cluster that is not an error: the wait ends
// without the cluster being Running-Healthy, and the resource is kept.
type clusterWaitWarning struct {
	Summary, Detail string
}

// waitUntilClusterRunning waits until the cluster is ready, and then Running-Healthy. A timeout, and
// a pack in error, end the wait with a warning, any other problem is an error.
func waitUntilClusterRunning(ctx context.Context, c *client.V1Client, uid string, timeout time.Duration) (*clusterWaitWarning, error) {
	if err := waitUntilClusterReady(ctx, c, uid, timeout); err != nil {
		return nil, err
	}

	stateConf := &retry.StateChangeConf{
		Pending:    resourceClusterCreatePendingStates,
		Target:     []string{"Running-Healthy"},
		Refresh:    resourceClusterStateRefreshFunc(c, uid, true),
		Timeout:    timeout,
		MinTimeout: 10 * time.Second,
		Delay:      resolveWaitDelay(30 * time.Second),
	}

	// Wait, catching any errors
	_, err := stateConf.WaitForStateContext(ctx)
	if err == nil {
		return nil, nil
	}

	// A pack in Error is terminal: the cluster will not reach Running-Healthy
	// without operator action, so surface it now instead of polling until the
	// create timeout expires (PLT-2341). Kept at the same Warning severity /
	// non-error return as the timeout branch below - this is not a breaking
	// change, it just arrives sooner and names the failing pack.
	var packErr *resourceClusterPackError
	if errors.As(err, &packErr) {
		log.Printf("waitForClusterCreation (Running-Healthy phase): pack %q failed while cluster in state %q, returning warning instead of waiting for timeout", packErr.packName, packErr.clusterState)

		return &clusterWaitWarning{
			Summary: "Cluster creation: addon pack failed",
			Detail: fmt.Sprintf(
				"Pack %q failed while the cluster was in state '%s': %s. The cluster will not become 'Running-Healthy' until this pack is fixed. "+
					"Correct the pack in your configuration and re-apply - the state lock is released now, so the fix can be applied immediately. "+
					"If the profile has other addon packs, their install outcome is not yet known at this point; re-check after applying this fix.",
				packErr.packName, packErr.clusterState, packErr.message),
		}, nil
	}

	// Always handle timeout errors gracefully (default behavior)
	var timeoutErr *retry.TimeoutError
	if errors.As(err, &timeoutErr) {
		log.Printf("waitForClusterCreation (Running-Healthy phase): timeout occurred, returning warning instead of error")

		// Get current cluster state for warning message
		cluster, stateErr := c.GetCluster(uid)
		currentState := timeoutErr.LastState
		if currentState == "" {
			currentState = "Unknown"
		}
		if stateErr == nil && cluster != nil && cluster.Status != nil {
			currentState = cluster.Status.State
			if cluster.Status.State == "Running" {
				if clusterSummary, _ := c.GetClusterOverview(uid); clusterSummary != nil && clusterSummary.Status.Health != nil {
					if clusterSummary.Status.Health.State != "" && clusterSummary.Status.Health.State != "Healthy" {
						currentState += "-" + clusterSummary.Status.Health.State
					}
				}
			}
		}

		// Always return warning instead of error for timeout
		return &clusterWaitWarning{
			Summary: "Cluster creation timeout",
			Detail: fmt.Sprintf(
				"Cluster creation timed out after waiting for %v. Current cluster state is '%s'. "+
					"The cluster may still be provisioning in the background and could eventually reach the 'Running-Healthy' state.",
				timeout, currentState),
		}, nil
	}
	// For non-timeout errors, still return the error
	return nil, err
}

//	var resourceClusterUpdatePendingStates = []string{
//		"backing-up",
//		"modifying",
//		"resetting-master-credentials",
//		"upgrading",
//	}
func waitForClusterDeletion(ctx context.Context, c *client.V1Client, scope, id string, timeout time.Duration) error {
	stateConf := &retry.StateChangeConf{
		Pending:    resourceClusterDeletePendingStates,
		Target:     nil, // wait for deleted
		Refresh:    resourceClusterStateRefreshFunc(c, id, false),
		Timeout:    timeout,
		MinTimeout: 10 * time.Second,
		Delay:      resolveWaitDelay(30 * time.Second),
	}

	_, err := stateConf.WaitForStateContext(ctx)

	return err
}

// resourceClusterPackError is returned by resourceClusterStateRefreshFunc when
// failOnPackError is true and a pack has reached a terminal Error condition
// in any cluster state, including Provisioning (PLT-2341): the cluster will not reach Running-Healthy without operator
// action, so polling until the create timeout wastes the full timeout window
// and leaves the corrective apply locked out behind it. Only the first pack
// found in Error is reported - other packs in the same profile may still be
// installing and their outcome isn't known yet.
type resourceClusterPackError struct {
	packName     string
	message      string
	clusterState string // cluster Status.State when the failed pack was seen
}

func (e *resourceClusterPackError) Error() string {
	return fmt.Sprintf("pack %q failed: %s", e.packName, e.message)
}

func resourceClusterStateRefreshFunc(c *client.V1Client, id string, failOnPackError bool) retry.StateRefreshFunc {
	return func() (interface{}, string, error) {
		cluster, err := c.GetCluster(id)
		if err != nil {
			return nil, "", err
		} else if cluster == nil {
			return nil, "Deleted", nil
		}

		state := cluster.Status.State
		// PLT-2341: check packs in every create-phase state (Provisioning,
		// Pending, Running, ...), not only once the cluster reaches Running -
		// a pack can fail while the cluster is still provisioning, and waiting
		// for Running first just burns more of the create timeout.
		if failOnPackError {
			for _, ps := range cluster.Status.Packs {
				if ps != nil && ps.Condition != nil && ps.Condition.Type != nil && *ps.Condition.Type == "Error" {
					return cluster, "Pack:Error", &resourceClusterPackError{packName: ps.Name, message: ps.Condition.Message, clusterState: state}
				}
			}
		}
		if cluster.Status.State == "Running" {
			clusterSummary, _ := c.GetClusterOverview(id)
			if clusterSummary.Status.Health != nil && clusterSummary.Status.Health.State != "" {
				if clusterSummary.Status.Health.State == "Healthy" {
					state += "-" + clusterSummary.Status.Health.State
				}
			}
		}

		log.Printf("Cluster state (%s): %s", id, state)

		return cluster, state, nil
	}
}

func resourceVirtualClusterLifecycleStateRefreshFunc(c *client.V1Client, scope, id string) retry.StateRefreshFunc {
	return func() (interface{}, string, error) {
		cluster, err := c.GetCluster(id)
		if err != nil {
			return nil, "", err
		} else if cluster == nil {
			return nil, "Deleted", nil
		}

		state := cluster.Status.Virtual.LifecycleStatus.Status
		log.Printf("Cluster state (%s): %s", id, state)

		return cluster, state, nil
	}
}

func resourceClusterRead(d *schema.ResourceData, c *client.V1Client, diags diag.Diagnostics) (*models.V1SpectroCluster, error) {
	uid := d.Id()

	//clusterContext := "project"
	//if v, ok := d.GetOk("context"); ok {
	//	clusterContext = v.(string)
	//}
	cluster, err := c.GetCluster(uid)
	if err != nil {
		return nil, err
	}
	return cluster, nil
}

func resourceClusterDelete(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	resourceContext := d.Get("context").(string)
	c := getV1ClientWithResourceContext(m, resourceContext)
	var diags diag.Diagnostics
	var err error
	clusterContext := d.Get("context").(string)
	if forceDelete, ok := d.GetOk("force_delete"); ok && forceDelete == true {
		forceDeleteDelay := d.Get("force_delete_delay").(int)
		forceDeleteDelaDuration := time.Duration(forceDeleteDelay) * time.Minute
		if forceDeleteDelaDuration <= d.Timeout(schema.TimeoutDelete) {
			err = c.DeleteCluster(d.Id())
			if err != nil {
				return diag.FromErr(err)
			}
			err = waitForClusterDeletion(ctx, c, clusterContext, d.Id(), forceDeleteDelaDuration) // It will wait for 20 minutes by default and try force_delete
			if err != nil {
				err = c.ForceDeleteCluster(d.Id(), true)
				if err != nil {
					return diag.FromErr(err)
				}
			}
		} else {
			diags = append(diags, diag.Diagnostic{
				Severity: diag.Error,
				Summary:  "Force delete validation failed",
				Detail:   "`force_delete_delay` is should not be greater than default delete timeout.",
			})
			return diags
		}
	} else {
		err = c.DeleteCluster(d.Id())
		if err != nil {
			return diag.FromErr(err)
		}
	}
	if err := waitForClusterDeletion(ctx, c, clusterContext, d.Id(), d.Timeout(schema.TimeoutDelete)); err != nil {
		return diag.FromErr(err)
	}
	return diags
}
