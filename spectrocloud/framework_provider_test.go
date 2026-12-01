package spectrocloud

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-mux/tf5muxserver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestMuxServer(t *testing.T) tfprotov5.ProviderServer {
	t.Helper()
	servers := []func() tfprotov5.ProviderServer{
		providerserver.NewProtocol5(NewFrameworkProvider("test", false)),
		New("test")().GRPCProvider,
	}
	mux, err := tf5muxserver.NewMuxServer(context.Background(), servers...)
	require.NoError(t, err)
	return mux.ProviderServer()
}

// The mux refuses to start if the two servers disagree about the provider
// schema, so this is the guard that the Framework provider block stays
// identical to the SDK v2 one.
func TestFrameworkProviderSchemaMatchesSDKv2(t *testing.T) {
	ctx := context.Background()

	resp, err := newTestMuxServer(t).GetProviderSchema(ctx, &tfprotov5.GetProviderSchemaRequest{})
	require.NoError(t, err)
	require.Empty(t, resp.Diagnostics)

	sdkResp, err := New("test")().GRPCProvider().GetProviderSchema(ctx, &tfprotov5.GetProviderSchemaRequest{})
	require.NoError(t, err)
	fwResp, err := providerserver.NewProtocol5(NewFrameworkProvider("test", false))().GetProviderSchema(ctx, &tfprotov5.GetProviderSchemaRequest{})
	require.NoError(t, err)

	attrs := func(s *tfprotov5.Schema) map[string]*tfprotov5.SchemaAttribute {
		m := map[string]*tfprotov5.SchemaAttribute{}
		for _, a := range s.Block.Attributes {
			m[a.Name] = a
		}
		return m
	}
	sdkAttrs, fwAttrs := attrs(sdkResp.Provider), attrs(fwResp.Provider)
	require.Len(t, fwAttrs, len(sdkAttrs))
	for name, want := range sdkAttrs {
		got, ok := fwAttrs[name]
		require.Truef(t, ok, "attribute %q missing from the Framework provider", name)
		assert.Truef(t, want.Type.Equal(got.Type), "attribute %q type differs", name)
		assert.Equalf(t, want.Optional, got.Optional, "attribute %q optional differs", name)
		assert.Equalf(t, want.Required, got.Required, "attribute %q required differs", name)
		assert.Equalf(t, want.Sensitive, got.Sensitive, "attribute %q sensitive differs", name)
		assert.Equalf(t, want.Description, got.Description, "attribute %q description differs", name)
	}
}

func TestFrameworkProviderResolvesSettingsLikeSDKv2(t *testing.T) {
	ctx := context.Background()
	empty := frameworkProviderModel{
		Host: types.StringNull(), APIKey: types.StringNull(), Trace: types.BoolNull(),
		RetryAttempts: types.Int64Null(), RequestTimeout: types.Int64Null(), ResponseIdleTimeout: types.Int64Null(),
		ProjectName: types.StringNull(), IgnoreInsecureTLSError: types.BoolNull(),
		FeatureFlag: types.MapNull(types.BoolType), FeaturePreview: types.MapNull(types.BoolType),
	}

	t.Run("defaults", func(t *testing.T) {
		for _, env := range []string{"HOST", "APIKEY", "TRACE", "RETRY_ATTEMPTS", "REQUEST_TIMEOUT", "RESPONSE_IDLE_TIMEOUT"} {
			t.Setenv("SPECTROCLOUD_"+env, "")
		}
		s, diags := resolveFrameworkSettings(ctx, empty)
		require.False(t, diags.HasError())
		assert.Equal(t, "api.spectrocloud.com", s.Host)
		assert.Equal(t, "Default", s.ProjectName)
		assert.Equal(t, 10, s.RetryAttempts)
		assert.False(t, s.Trace)
		assert.Zero(t, s.RequestTimeout)
		assert.Empty(t, s.APIKey)
	})

	t.Run("environment", func(t *testing.T) {
		t.Setenv("SPECTROCLOUD_HOST", "env.example.com")
		t.Setenv("SPECTROCLOUD_APIKEY", "env-key")
		t.Setenv("SPECTROCLOUD_TRACE", "true")
		t.Setenv("SPECTROCLOUD_RETRY_ATTEMPTS", "3")
		t.Setenv("SPECTROCLOUD_REQUEST_TIMEOUT", "-1")
		t.Setenv("SPECTROCLOUD_RESPONSE_IDLE_TIMEOUT", "30")
		s, diags := resolveFrameworkSettings(ctx, empty)
		require.False(t, diags.HasError())
		assert.Equal(t, "env.example.com", s.Host)
		assert.Equal(t, "env-key", s.APIKey)
		assert.True(t, s.Trace)
		assert.Equal(t, 3, s.RetryAttempts)
		assert.Equal(t, -1*time.Second, s.RequestTimeout)
		assert.Equal(t, 30*time.Second, s.ResponseIdleTimeout)
	})

	t.Run("configuration wins over environment", func(t *testing.T) {
		t.Setenv("SPECTROCLOUD_HOST", "env.example.com")
		cfg := empty
		cfg.Host = types.StringValue("cfg.example.com")
		cfg.ProjectName = types.StringValue("Dev")
		cfg.RetryAttempts = types.Int64Value(0)
		s, diags := resolveFrameworkSettings(ctx, cfg)
		require.False(t, diags.HasError())
		assert.Equal(t, "cfg.example.com", s.Host)
		assert.Equal(t, "Dev", s.ProjectName)
		assert.Equal(t, 0, s.RetryAttempts)
	})

	t.Run("invalid environment value", func(t *testing.T) {
		t.Setenv("SPECTROCLOUD_RETRY_ATTEMPTS", "many")
		_, diags := resolveFrameworkSettings(ctx, empty)
		assert.True(t, diags.HasError())
	})
}

func TestNewProviderMetaMissingAPIKey(t *testing.T) {
	_, err := newProviderMeta(providerSettings{Host: "127.0.0.1:1", ProjectName: "Default"}, "test")
	assert.ErrorIs(t, err, errMissingAPIKey)
}
