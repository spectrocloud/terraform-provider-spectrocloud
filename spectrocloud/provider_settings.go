package spectrocloud

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/spectrocloud/palette-sdk-go/client"
)

// errMissingAPIKey is returned when the provider is configured without an API key.
var errMissingAPIKey = errors.New("unable to authenticate user for authenticated Spectro Cloud client")

// providerSettings is the resolved provider configuration (config values with
// environment-variable and built-in defaults already applied). It is the single
// input to newProviderMeta, so the SDK v2 provider and the Plugin Framework
// provider, which are served side by side through the mux, build their client
// the same way.
type providerSettings struct {
	Host                string
	APIKey              string
	ProjectName         string
	Insecure            bool
	Trace               bool
	RetryAttempts       int
	RequestTimeout      time.Duration
	ResponseIdleTimeout time.Duration
	FeaturePreview      map[string]bool
}

// fingerprint identifies a configuration. The API key is hashed so the raw
// secret is not used as a map key.
func (s providerSettings) fingerprint(version string) string {
	keyHash := sha256.Sum256([]byte(s.APIKey))
	return fmt.Sprintf("%s|%s|%s|%s|%t|%t|%d|%d|%d",
		version, s.Host, hex.EncodeToString(keyHash[:]), s.ProjectName,
		s.Insecure, s.Trace, s.RetryAttempts, s.RequestTimeout, s.ResponseIdleTimeout)
}

var (
	providerMetaCacheMu sync.Mutex
	providerMetaCache   = map[string]*ProviderMeta{}
)

// newProviderMeta builds the provider's ProviderMeta from resolved settings.
//
// Terraform configures every server behind the mux, so this runs once for the
// SDK v2 provider and once for the Framework provider with the same settings.
// A ProviderMeta is never mutated after it is built (see PLT-2438), so
// identical settings share one instance and the project lookup request is made
// once, not twice. Failures are not cached.
func newProviderMeta(s providerSettings, version string) (*ProviderMeta, error) {
	providerMetaCacheMu.Lock()
	defer providerMetaCacheMu.Unlock()

	key := s.fingerprint(version)
	if pm, ok := providerMetaCache[key]; ok {
		applyFeaturePreview(s.FeaturePreview)
		return pm, nil
	}

	pm, err := buildProviderMeta(s, version)
	if err != nil {
		return nil, err
	}
	providerMetaCache[key] = pm
	applyFeaturePreview(s.FeaturePreview)
	return pm, nil
}

func buildProviderMeta(s providerSettings, version string) (*ProviderMeta, error) {
	if s.Insecure {
		// #nosec G402
		http.DefaultTransport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}

	if s.APIKey == "" {
		return nil, errMissingAPIKey
	}

	clientOpts := []func(*client.V1Client){
		client.WithPaletteURI(s.Host),
		client.WithAPIKey(s.APIKey),
		client.WithInsecureSkipVerify(s.Insecure),
		client.WithRetries(s.RetryAttempts),
		client.WithClientHeader(resolveClientHeader(version)),
		client.WithRequestTimeout(s.RequestTimeout),
		client.WithResponseIdleTimeout(s.ResponseIdleTimeout),
	}
	if s.Trace {
		clientOpts = append(clientOpts, client.WithTransportDebug())
	}

	// Build the tenant-scoped client first and resolve the project UID off
	// it; the project-scoped client (if any) is a second, independent
	// client built from the same options, never derived by mutating the
	// tenant one. Both are fully scoped here, once, before any resource
	// CRUD runs - see ProviderMeta and getV1ClientWithResourceContext.
	tenantClient := client.New(clientOpts...)

	uid, err := tenantClient.GetProjectUID(s.ProjectName)
	if err != nil {
		return nil, err
	}

	projectClient := tenantClient
	if uid != "" {
		projectClient = client.New(clientOpts...)
		client.WithScopeProject(uid)(projectClient)
	}

	return &ProviderMeta{
		Project:    projectClient,
		Tenant:     tenantClient,
		ProjectUID: uid,
	}, nil
}

// applyFeaturePreview merges the configured feature_preview flags into
// ProviderFeaturePreview. Keys are only ever added or overwritten.
func applyFeaturePreview(flags map[string]bool) {
	for key, val := range flags {
		ProviderFeaturePreview[key] = val
	}
}
