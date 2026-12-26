package spectrocloud

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

// Shared pieces of the registry resources (spectrocloud_registry_helm, _pack and _oci).

// registrySyncWaiter waits for a registry to finish synchronizing.
type registrySyncWaiter struct {
	label   string // "Helm", "Pack" or "OCI", used in messages
	refresh retry.StateRefreshFunc
	status  func() (*models.V1RegistrySyncStatus, error)
	// failureIsError reports whether a sync that Palette marks as failed fails the
	// operation (Helm, Pack) or only warns (OCI).
	failureIsError bool
}

// wait returns the diagnostics of the wait and whether the operation must fail. A timeout
// is only a warning: the sync may still finish in the background.
func (w registrySyncWaiter) wait(ctx context.Context, timeout time.Duration) (diag.Diagnostics, bool) {
	var diags diag.Diagnostics
	stateConf := &retry.StateChangeConf{
		Pending: []string{
			"InProgress",
			"Pending",
			"Unknown",
			"", // an empty status is pending
		},
		Target:     []string{"Success", "Completed"},
		Refresh:    w.refresh,
		Timeout:    timeout - 1*time.Minute,
		MinTimeout: 10 * time.Second,
		Delay:      resolveWaitDelay(30 * time.Second),
	}

	_, err := stateConf.WaitForStateContext(ctx)
	if err == nil {
		return nil, false
	}

	var timeoutErr *retry.TimeoutError
	if errors.As(err, &timeoutErr) {
		log.Printf("[DEBUG] %s registry sync: timeout occurred, returning a warning instead of an error", w.label)
		currentStatus := timeoutErr.LastState
		statusMessage := ""
		if syncStatus, statusErr := w.status(); statusErr == nil && syncStatus != nil {
			if syncStatus.Status != "" {
				currentStatus = syncStatus.Status
			}
			if syncStatus.Message != "" {
				statusMessage = fmt.Sprintf(" Message: %s", syncStatus.Message)
			}
		}
		if currentStatus == "" {
			currentStatus = "Unknown"
		}
		diags.AddWarning(w.label+" registry sync timeout", fmt.Sprintf(
			"%s registry synchronization timed out after waiting for %v. Current sync status is '%s'.%s "+
				"The registry sync may still be in progress and could eventually complete successfully. "+
				"You may need to increase the timeout or wait for the sync to complete manually.",
			w.label, timeout-1*time.Minute, currentStatus, statusMessage))
		return diags, false
	}

	// A sync that explicitly failed is reported with Palette's reason.
	if syncStatus, statusErr := w.status(); statusErr == nil && syncStatus != nil {
		status := syncStatus.Status
		if status == "Failed" || status == "Error" || status == "failed" || status == "error" {
			detail := fmt.Sprintf("%s registry synchronization failed with status '%s'.", w.label, status)
			if syncStatus.Message != "" {
				detail += fmt.Sprintf("\n\nError details: %s", syncStatus.Message)
			}
			detail += "\n\nPlease check the registry configuration (endpoint, credentials) and try again."
			if w.failureIsError {
				diags.AddError(w.label+" registry sync failed", detail)
				return diags, true
			}
			diags.AddWarning(w.label+" registry sync failed", detail)
			return diags, false
		}
	}

	// Any other error (API errors, network issues, etc.) is returned as is.
	log.Printf("[DEBUG] %s registry sync: unexpected error: %v", w.label, err)
	diags.AddError(err.Error(), "")
	return diags, true
}

// firstElement returns the first element of a list block, if there is one.
func firstElement[T any](ctx context.Context, list types.List) (T, bool, diag.Diagnostics) {
	var zero T
	if list.IsNull() || list.IsUnknown() || len(list.Elements()) == 0 {
		return zero, false, nil
	}
	var elems []T
	diags := list.ElementsAs(ctx, &elems, false)
	if diags.HasError() || len(elems) == 0 {
		return zero, false, diags
	}
	return elems[0], true, diags
}

// listOf builds a list of objects that is never null: no elements is an empty list, the
// value of a list block that is not configured.
func listOf[T any](ctx context.Context, attrTypes map[string]attr.Type, elems []T) (types.List, diag.Diagnostics) {
	if elems == nil {
		elems = []T{}
	}
	return types.ListValueFrom(ctx, types.ObjectType{AttrTypes: attrTypes}, elems)
}

// exactlyOne is the size validator of a list block that holds one element (MinItems and
// MaxItems 1 in SDK v2).
func exactlyOne() []validator.List { return []validator.List{listvalidator.SizeBetween(1, 1)} }

// atMostOne is the size validator of an optional list block with MaxItems 1.
func atMostOne() []validator.List { return []validator.List{listvalidator.SizeAtMost(1)} }

// registryTLSModel is the tls_config block of the Helm and Pack registries.
type registryTLSModel struct {
	Enabled            types.Bool   `tfsdk:"enabled"`
	CA                 types.String `tfsdk:"ca"`
	Certificate        types.String `tfsdk:"certificate"`
	Key                types.String `tfsdk:"key"`
	InsecureSkipVerify types.Bool   `tfsdk:"insecure_skip_verify"`
}

var registryTLSAttrTypes = map[string]attr.Type{
	"enabled":              types.BoolType,
	"ca":                   types.StringType,
	"certificate":          types.StringType,
	"key":                  types.StringType,
	"insecure_skip_verify": types.BoolType,
}

type registryTLSDescriptions struct {
	Block, Enabled, CA, Certificate, Key, InsecureSkipVerify string
}

func registryTLSBlock(d registryTLSDescriptions) schema.ListNestedBlock {
	return schema.ListNestedBlock{
		Description: d.Block,
		Validators:  atMostOne(),
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"enabled": schema.BoolAttribute{
					Optional: true, Computed: true, Default: booldefault.StaticBool(true),
					Description: d.Enabled,
				},
				"ca": schema.StringAttribute{
					Optional: true, Description: d.CA,
				},
				"certificate": schema.StringAttribute{
					Optional: true, Description: d.Certificate,
				},
				"key": schema.StringAttribute{
					Optional: true, Sensitive: true, Description: d.Key,
				},
				"insecure_skip_verify": schema.BoolAttribute{
					Optional: true, Computed: true, Default: booldefault.StaticBool(false),
					Description: d.InsecureSkipVerify,
				},
			},
		},
	}
}

// registryTLSToAPI is the TLS configuration of the API; nil when the block is not configured,
// so existing configurations send none.
func registryTLSToAPI(ctx context.Context, list types.List) (*models.V1TLSConfiguration, diag.Diagnostics) {
	tls, ok, diags := firstElement[registryTLSModel](ctx, list)
	if !ok {
		return nil, diags
	}
	return &models.V1TLSConfiguration{
		Enabled:            tls.Enabled.ValueBool(),
		Ca:                 tls.CA.ValueString(),
		Certificate:        tls.Certificate.ValueString(),
		Key:                tls.Key.ValueString(),
		InsecureSkipVerify: tls.InsecureSkipVerify.ValueBool(),
	}, diags
}

// registryTLSFromAPI flattens the TLS payload. The block is only emitted when it is configured
// or the API returned something meaningful, so a registry stored without TLS does not produce
// a diff.
func registryTLSFromAPI(ctx context.Context, explicit explicitEmpty, prior types.List, api *models.V1TLSConfiguration) (types.List, diag.Diagnostics) {
	if api == nil {
		return listOf[registryTLSModel](ctx, registryTLSAttrTypes, nil)
	}
	priorTLS, hasPrior, diags := firstElement[registryTLSModel](ctx, prior)
	meaningful := api.Ca != "" || api.Certificate != "" || api.Key != "" || api.InsecureSkipVerify
	if !hasPrior && !meaningful {
		l, d := listOf[registryTLSModel](ctx, registryTLSAttrTypes, nil)
		return l, append(diags, d...)
	}
	l, d := listOf(ctx, registryTLSAttrTypes, []registryTLSModel{{
		Enabled:            types.BoolValue(api.Enabled),
		CA:                 explicit.refreshString("credentials.tls_config.ca", priorTLS.CA, api.Ca),
		Certificate:        explicit.refreshString("credentials.tls_config.certificate", priorTLS.Certificate, api.Certificate),
		Key:                explicit.refreshString("credentials.tls_config.key", priorTLS.Key, api.Key),
		InsecureSkipVerify: types.BoolValue(api.InsecureSkipVerify),
	}})
	return l, append(diags, d...)
}

// registryTLSExplicit lists the tls_config attributes Read refreshes, for saveExplicitEmpty.
func registryTLSExplicit(ctx context.Context, list types.List) map[string]attr.Value {
	tls, ok, _ := firstElement[registryTLSModel](ctx, list)
	if !ok {
		return nil
	}
	return map[string]attr.Value{
		"credentials.tls_config.ca":          tls.CA,
		"credentials.tls_config.certificate": tls.Certificate,
		"credentials.tls_config.key":         tls.Key,
	}
}

func mergeAttrValues(maps ...map[string]attr.Value) map[string]attr.Value {
	out := map[string]attr.Value{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

// keepStateUnlessConfigured resolves an optional, computed string without a default: a new resource gets
// defaultValue, an existing one keeps the value it has in state, even when that is null. SDK v2 left such an
// attribute null in state for some registry types, and a Framework default would turn that into a diff after the
// provider is upgraded.
type keepStateUnlessConfigured struct{ defaultValue string }

func (m keepStateUnlessConfigured) Description(context.Context) string {
	return "Keeps the value in state when the attribute is not configured."
}

func (m keepStateUnlessConfigured) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m keepStateUnlessConfigured) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	if req.State.Raw.IsNull() {
		resp.PlanValue = types.StringValue(m.defaultValue)
		return
	}
	resp.PlanValue = req.StateValue
}

// mirrorBool resolves a computed boolean that is the inverse of another attribute: when that one is configured,
// this one is its negation, so a plan shows the value it will have instead of "known after apply".
type mirrorBool struct{ other string }

func (m mirrorBool) Description(context.Context) string {
	return fmt.Sprintf("Is the inverse of `%s` when that is configured.", m.other)
}

func (m mirrorBool) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m mirrorBool) PlanModifyBool(ctx context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if !req.ConfigValue.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var other types.Bool
	if diags := req.Config.GetAttribute(ctx, path.Root(m.other), &other); diags.HasError() || other.IsNull() || other.IsUnknown() {
		return
	}
	resp.PlanValue = types.BoolValue(!other.ValueBool())
}

// keepSyncMessageUnlessWaiting keeps the sync status message of an existing registry in the plan, as it only
// changes when the apply waits for a sync. A new resource has no message yet and stays unknown.
type keepSyncMessageUnlessWaiting struct{}

func (keepSyncMessageUnlessWaiting) Description(context.Context) string {
	return "Keeps the last sync status message unless the apply waits for a sync."
}

func (m keepSyncMessageUnlessWaiting) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (keepSyncMessageUnlessWaiting) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() || req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return
	}
	var wait types.Bool
	if diags := req.Plan.GetAttribute(ctx, path.Root("wait_for_sync"), &wait); diags.HasError() || wait.IsNull() || wait.IsUnknown() || wait.ValueBool() {
		return
	}
	resp.PlanValue = req.StateValue
}
