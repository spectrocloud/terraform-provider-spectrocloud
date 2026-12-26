package spectrocloud

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var registryTLSTf = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
	"enabled": tftypes.Bool, "ca": tftypes.String, "certificate": tftypes.String,
	"key": tftypes.String, "insecure_skip_verify": tftypes.Bool,
}}

// tfObj builds an object value; the attributes that are not given are null.
func tfObj(t tftypes.Object, vals map[string]tftypes.Value) tftypes.Value {
	all := map[string]tftypes.Value{}
	for k, at := range t.AttributeTypes {
		all[k] = tftypes.NewValue(at, nil)
	}
	for k, v := range vals {
		all[k] = v
	}
	return tftypes.NewValue(t, all)
}

func tfList(elem tftypes.Type, vals ...tftypes.Value) tftypes.Value {
	return tftypes.NewValue(tftypes.List{ElementType: elem}, vals)
}

// credentialsOf decodes the first element of the credentials block of a state.
func credentialsOf[T any](t *testing.T, state tfsdk.State) T {
	t.Helper()
	var list types.List
	require.False(t, state.GetAttribute(context.Background(), path.Root("credentials"), &list).HasError())
	elem, ok, diags := firstElement[T](context.Background(), list)
	require.False(t, diags.HasError())
	require.True(t, ok, "the state has a credentials block")
	return elem
}

func testRegistryWaiter(refresh retry.StateRefreshFunc, status *models.V1RegistrySyncStatus, statusErr error, failureIsError bool) registrySyncWaiter {
	return registrySyncWaiter{
		label:          "Test",
		refresh:        refresh,
		status:         func() (*models.V1RegistrySyncStatus, error) { return status, statusErr },
		failureIsError: failureIsError,
	}
}

func TestRegistrySyncWaiter(t *testing.T) {
	ctx := context.Background()
	success := func() (interface{}, string, error) { return "done", "Success", nil }
	pending := func() (interface{}, string, error) { return "wait", "InProgress", nil }
	failed := func() (interface{}, string, error) { return "failed", "Failed", errors.New("registry sync failed") }
	apiError := func() (interface{}, string, error) { return nil, "", errors.New("connection refused") }
	// The wait times out one minute before the timeout it is given.
	short := time.Minute + 20*time.Millisecond

	t.Run("success", func(t *testing.T) {
		diags, isError := testRegistryWaiter(success, nil, nil, true).wait(ctx, short)
		assert.False(t, isError)
		assert.Empty(t, diags)
	})

	t.Run("a timeout is only a warning", func(t *testing.T) {
		status := &models.V1RegistrySyncStatus{Status: "Syncing", Message: "halfway"}
		diags, isError := testRegistryWaiter(pending, status, nil, true).wait(ctx, short)
		assert.False(t, isError)
		require.Len(t, diags, 1)
		assert.False(t, diags.HasError())
		assert.Equal(t, "Test registry sync timeout", diags[0].Summary())
		assert.Contains(t, diags[0].Detail(), "Current sync status is 'Syncing'")
		assert.Contains(t, diags[0].Detail(), "Message: halfway")
	})

	t.Run("a timeout without a status says unknown", func(t *testing.T) {
		unknown := func() (interface{}, string, error) { return "wait", "", nil }
		diags, isError := testRegistryWaiter(unknown, nil, errors.New("no status"), true).wait(ctx, short)
		assert.False(t, isError)
		require.Len(t, diags, 1)
		assert.Contains(t, diags[0].Detail(), "Current sync status is 'Unknown'")
	})

	t.Run("a failed sync fails Helm and Pack", func(t *testing.T) {
		status := &models.V1RegistrySyncStatus{Status: "Failed", Message: "index.yaml not found"}
		diags, isError := testRegistryWaiter(failed, status, nil, true).wait(ctx, short)
		assert.True(t, isError)
		require.True(t, diags.HasError())
		assert.Equal(t, "Test registry sync failed", diags[0].Summary())
		assert.Contains(t, diags[0].Detail(), "index.yaml not found")
	})

	t.Run("a failed sync only warns for OCI", func(t *testing.T) {
		status := &models.V1RegistrySyncStatus{Status: "Error"}
		diags, isError := testRegistryWaiter(failed, status, nil, false).wait(ctx, short)
		assert.False(t, isError)
		require.Len(t, diags, 1)
		assert.False(t, diags.HasError())
		assert.Equal(t, "Test registry sync failed", diags[0].Summary())
	})

	t.Run("an API error is returned as it is", func(t *testing.T) {
		diags, isError := testRegistryWaiter(apiError, nil, errors.New("still down"), true).wait(ctx, short)
		assert.True(t, isError)
		require.True(t, diags.HasError())
		assert.Equal(t, "connection refused", diags[0].Summary())
	})
}

func TestRegistryTLSToAPI(t *testing.T) {
	ctx := context.Background()
	tls, diags := registryTLSToAPI(ctx, types.ListNull(types.ObjectType{AttrTypes: registryTLSAttrTypes}))
	require.False(t, diags.HasError())
	assert.Nil(t, tls, "no tls_config block means no TLS configuration is sent")

	list, _ := listOf(ctx, registryTLSAttrTypes, []registryTLSModel{{
		Enabled: types.BoolValue(true), CA: types.StringValue("ca-pem"), Certificate: types.StringValue("cert-pem"),
		Key: types.StringValue("key-pem"), InsecureSkipVerify: types.BoolValue(true),
	}})
	tls, diags = registryTLSToAPI(ctx, list)
	require.False(t, diags.HasError())
	assert.Equal(t, &models.V1TLSConfiguration{Enabled: true, Ca: "ca-pem", Certificate: "cert-pem", Key: "key-pem", InsecureSkipVerify: true}, tls)
}

func TestRegistryTLSFromAPI(t *testing.T) {
	ctx := context.Background()
	empty, _ := listOf[registryTLSModel](ctx, registryTLSAttrTypes, nil)
	configured, _ := listOf(ctx, registryTLSAttrTypes, []registryTLSModel{{
		Enabled: types.BoolValue(true), CA: types.StringNull(), Certificate: types.StringNull(), Key: types.StringNull(), InsecureSkipVerify: types.BoolValue(false),
	}})

	// No TLS from the API: an empty list, never null.
	list, diags := registryTLSFromAPI(ctx, explicitEmpty{}, configured, nil)
	require.False(t, diags.HasError())
	assert.False(t, list.IsNull())
	assert.Empty(t, list.Elements())

	// Default TLS from the API and none configured: the block is omitted.
	list, _ = registryTLSFromAPI(ctx, explicitEmpty{}, empty, &models.V1TLSConfiguration{Enabled: true})
	assert.Empty(t, list.Elements())

	// A configured block is kept, with the empty values null.
	list, _ = registryTLSFromAPI(ctx, explicitEmpty{}, configured, &models.V1TLSConfiguration{Enabled: true})
	tls, ok, _ := firstElement[registryTLSModel](ctx, list)
	require.True(t, ok)
	assert.True(t, tls.CA.IsNull())
	assert.True(t, tls.Enabled.ValueBool())

	// Meaningful TLS from the API is materialized.
	list, _ = registryTLSFromAPI(ctx, explicitEmpty{}, empty, &models.V1TLSConfiguration{Enabled: true, Ca: "ca-pem", InsecureSkipVerify: true})
	tls, ok, _ = firstElement[registryTLSModel](ctx, list)
	require.True(t, ok)
	assert.Equal(t, "ca-pem", tls.CA.ValueString())
	assert.True(t, tls.InsecureSkipVerify.ValueBool())

	// An attribute that is explicitly empty in the configuration stays empty.
	explicitCA, _ := listOf(ctx, registryTLSAttrTypes, []registryTLSModel{{
		Enabled: types.BoolValue(true), CA: types.StringValue(""), Certificate: types.StringNull(), Key: types.StringNull(), InsecureSkipVerify: types.BoolValue(false),
	}})
	list, _ = registryTLSFromAPI(ctx, explicitEmpty{"credentials.tls_config.ca": true}, explicitCA, &models.V1TLSConfiguration{Enabled: true})
	tls, _, _ = firstElement[registryTLSModel](ctx, list)
	assert.Equal(t, types.StringValue(""), tls.CA)
	assert.True(t, registryTLSExplicit(ctx, explicitCA)["credentials.tls_config.ca"].(types.String).ValueString() == "")
	assert.Nil(t, registryTLSExplicit(ctx, empty))
}

func TestFirstElementAndListOf(t *testing.T) {
	ctx := context.Background()
	_, ok, _ := firstElement[registryTLSModel](ctx, types.ListNull(types.ObjectType{AttrTypes: registryTLSAttrTypes}))
	assert.False(t, ok)
	_, ok, _ = firstElement[registryTLSModel](ctx, types.ListUnknown(types.ObjectType{AttrTypes: registryTLSAttrTypes}))
	assert.False(t, ok)

	list, diags := listOf[registryTLSModel](ctx, registryTLSAttrTypes, nil)
	require.False(t, diags.HasError())
	assert.False(t, list.IsNull())
	assert.Empty(t, list.Elements())

	merged := mergeAttrValues(map[string]attr.Value{"a": types.StringValue("1")}, map[string]attr.Value{"b": types.StringValue("2")}, nil)
	assert.Len(t, merged, 2)
}

func assertBoolAttr(t *testing.T, state tfsdk.State, name string, want bool) {
	t.Helper()
	var v types.Bool
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &v).HasError())
	require.False(t, v.IsNull() || v.IsUnknown(), "%s is not set", name)
	assert.Equal(t, want, v.ValueBool(), name)
}

func TestRegistryPlanModifiers(t *testing.T) {
	ctx := context.Background()
	h := newOciHarness(t, nil)
	nullState := tfsdk.State{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.objType, nil)}
	existing := tfsdk.State{Schema: h.schema.Schema, Raw: ociState(h, ociBasicConfig(nil), "uid")}
	plan := func(config map[string]tftypes.Value) tfsdk.Plan {
		return tfsdk.Plan{Schema: h.schema.Schema, Raw: h.plan(config)}
	}

	t.Run("keepStateUnlessConfigured", func(t *testing.T) {
		m := keepStateUnlessConfigured{defaultValue: "d"}
		run := func(state tfsdk.State, config types.String) types.String {
			req := planmodifier.StringRequest{ConfigValue: config, State: state, Plan: plan(ociBasicConfig(nil)), StateValue: types.StringNull()}
			resp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
			m.PlanModifyString(ctx, req, resp)
			return resp.PlanValue
		}
		assert.Equal(t, types.StringValue("d"), run(nullState, types.StringNull()), "a new resource gets the default")
		assert.Equal(t, types.StringNull(), run(existing, types.StringNull()), "an existing one keeps its null")
		assert.Equal(t, types.StringUnknown(), run(existing, types.StringValue("x")), "a configured value is left alone")
		assert.NotEmpty(t, m.Description(ctx))
		assert.NotEmpty(t, m.MarkdownDescription(ctx))
	})

	t.Run("keepSyncMessageUnlessWaiting", func(t *testing.T) {
		m := keepSyncMessageUnlessWaiting{}
		run := func(state tfsdk.State, wait bool) types.String {
			req := planmodifier.StringRequest{
				ConfigValue: types.StringNull(), State: state, StateValue: types.StringValue("old"),
				Plan: plan(ociBasicConfig(map[string]tftypes.Value{"wait_for_sync": boolVal(wait)})),
			}
			resp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
			m.PlanModifyString(ctx, req, resp)
			return resp.PlanValue
		}
		assert.Equal(t, types.StringValue("old"), run(existing, false))
		assert.Equal(t, types.StringUnknown(), run(existing, true), "a sync wait changes the message")
		assert.Equal(t, types.StringUnknown(), run(nullState, false), "a new resource has no message yet")
		assert.NotEmpty(t, m.Description(ctx))
		assert.NotEmpty(t, m.MarkdownDescription(ctx))
	})

	t.Run("mirrorBool", func(t *testing.T) {
		hh := newResourceHarness(t, NewRegistryHelmResource(), nil)
		m := mirrorBool{other: "is_synchronization"}
		run := func(config map[string]tftypes.Value, configured types.Bool) types.Bool {
			req := planmodifier.BoolRequest{
				ConfigValue: configured,
				Config:      tfsdk.Config{Schema: hh.schema.Schema, Raw: hh.value(config)},
				Plan:        tfsdk.Plan{Schema: hh.schema.Schema, Raw: hh.plan(config)},
			}
			resp := &planmodifier.BoolResponse{PlanValue: types.BoolUnknown()}
			m.PlanModifyBool(ctx, req, resp)
			return resp.PlanValue
		}
		assert.Equal(t, types.BoolValue(false), run(helmConfig(nil), types.BoolNull()), "is_private is the inverse of is_synchronization")
		assert.Equal(t, types.BoolValue(true), run(helmConfig(map[string]tftypes.Value{"is_synchronization": boolVal(false)}), types.BoolNull()))
		assert.Equal(t, types.BoolUnknown(), run(helmConfig(map[string]tftypes.Value{"is_synchronization": tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue)}), types.BoolNull()), "unknown config stays unknown")
		assert.Equal(t, types.BoolUnknown(), run(helmConfig(nil), types.BoolValue(true)), "a configured value is left alone")
		assert.NotEmpty(t, m.Description(ctx))
		assert.NotEmpty(t, m.MarkdownDescription(ctx))
	})
}
