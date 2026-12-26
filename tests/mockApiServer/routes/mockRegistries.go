package routes

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

func getPackRegistryPayload() *models.V1PackRegistry {
	return &models.V1PackRegistry{
		APIVersion: "",
		Kind:       "",
		Metadata: &models.V1ObjectMeta{
			Annotations:           nil,
			CreationTimestamp:     models.V1Time{},
			DeletionTimestamp:     models.V1Time{},
			Labels:                nil,
			LastModifiedTimestamp: models.V1Time{},
			Name:                  "test-registry-name",
			UID:                   "test-registry-uid",
		},
		Spec: &models.V1PackRegistrySpec{
			Auth:     &models.V1RegistryAuth{Type: "basic"},
			Endpoint: strPtr("https://pack.example.com"),
			Name:     "test-registry-name",
			Scope:    "project",
		},
		Status: nil,
	}
}

func getHelmRegistryPayload() *models.V1HelmRegistry {
	return &models.V1HelmRegistry{
		APIVersion: "",
		Kind:       "",
		Metadata: &models.V1ObjectMeta{
			Annotations:           nil,
			CreationTimestamp:     models.V1Time{},
			DeletionTimestamp:     models.V1Time{},
			Labels:                nil,
			LastModifiedTimestamp: models.V1Time{},
			Name:                  "Public",
			UID:                   "test-registry-uid",
		},
		Spec: &models.V1HelmRegistrySpec{
			Auth: &models.V1RegistryAuth{
				Password: "test=pwd",
				TLS:      nil,
				Token:    "as",
				Type:     "token",
				Username: "sf",
			},
			Endpoint:    strPtr("test.com"),
			IsPrivate:   false,
			Name:        "Public",
			RegistryUID: generateRandomStringUID(),
			Scope:       "project",
		},
		Status: &models.V1HelmRegistryStatus{
			HelmSyncStatus: &models.V1RegistrySyncStatus{
				LastRunTime:    models.V1Time{},
				LastSyncedTime: models.V1Time{},
				Message:        "",
				Status:         "Active",
			},
		},
	}
}

// helmRegistryFixtureFor dispatches GET /v1/registries/helm/{uid} by UID,
// mirroring ecrRegistryFixtureFor/basicRegistryFixtureFor below. PLT-2356
// added the "helm-uid-tls" case so resourceRegistryHelmRead's TLS mapping
// (registry.Spec.Auth.TLS != nil branch) can be exercised directly; PLT-2400
// added "test-helm-basic-uid" so the "basic" credential branch (as opposed to
// the default "token" payload) can be exercised for the password-drift fix;
// PLT-2401 added "test-helm-private-uid" (IsPrivate: true) so Read's
// is_private/is_synchronization mirroring can be exercised with a non-default
// value, since the static default payload below is already IsPrivate: false.
// The default branch preserves the original static payload so every
// pre-existing helm registry test keeps passing unmodified.
func helmRegistryFixtureFor(uid string) (*models.V1HelmRegistry, int) {
	switch uid {
	case HelmRegistryMissingUID:
		return nil, http.StatusNotFound
	case "test-helm-private-uid":
		r := getHelmRegistryPayload()
		r.Spec.IsPrivate = true
		return r, http.StatusOK
	case "helm-uid-tls":
		r := getHelmRegistryPayload()
		r.Metadata.UID = uid
		r.Spec.Auth.TLS = &models.V1TLSConfiguration{
			Ca:                 "test-ca-pem",
			Certificate:        "test-cert-pem",
			Enabled:            true,
			InsecureSkipVerify: true,
			Key:                "test-key-pem",
		}
		return r, http.StatusOK
	case "test-helm-basic-uid":
		r := getHelmRegistryPayload()
		r.Spec.Auth = &models.V1RegistryAuth{
			Password: "api-returned-password",
			TLS:      nil,
			Type:     "basic",
			Username: "sf",
		}
		return r, http.StatusOK
	default:
		return getHelmRegistryPayload(), http.StatusOK
	}
}

func helmRegistryGetHandler(w http.ResponseWriter, r *http.Request) {
	uid := mux.Vars(r)["uid"]
	payload, status := helmRegistryFixtureFor(uid)
	if status == http.StatusNotFound {
		writePackRegistryNotFound(w)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// ecrRegistryFixtureFor dispatches GET /v1/registries/oci/{uid}/ecr by UID so
// resourceRegistryEcrRead's credential-type switch and the TLS nil/non-nil
// branch can each be exercised directly. The default branch preserves the
// original static STS payload so every pre-existing test keeps passing
// unmodified.
func ecrRegistryFixtureFor(uid string) (*models.V1EcrRegistry, int) {
	base := func() *models.V1EcrRegistry {
		return &models.V1EcrRegistry{
			Metadata: &models.V1ObjectMeta{
				Name: "testSecretRegistry",
				UID:  "testSecretRegistry-id",
			},
			Spec: &models.V1EcrRegistrySpec{
				BaseContentPath: "test-path",
				DefaultRegion:   "test-region",
				Endpoint:        strPtr("test.point"),
				IsPrivate:       boolPtr(false),
				ProviderType:    strPtr("test-type"),
				RegistryUID:     "test-reg-uid",
				Scope:           "project",
			},
			Status: &models.V1OciRegistryStatus{
				SyncStatus: &models.V1RegistrySyncStatus{
					IsSyncSupported: false,
				},
			},
		}
	}

	switch uid {
	case EcrRegistryMissingUID, OciRegistryName:
		// OciRegistryName is looked up by name: it is not an ECR UID.
		return nil, http.StatusNotFound
	case "ecr-uid-secret-plain":
		r := base()
		r.Spec.Credentials = &models.V1AwsCloudAccount{
			CredentialType: models.V1AwsCloudAccountCredentialTypeSecret.Pointer(),
			AccessKey:      "plain-access-key",
			SecretKey:      "plain-secret-key",
		}
		// TLS intentionally left nil to cover the `registry.Spec.TLS != nil` false branch.
		return r, http.StatusOK
	case "ecr-uid-secret-masked":
		r := base()
		r.Spec.Credentials = &models.V1AwsCloudAccount{
			CredentialType: models.V1AwsCloudAccountCredentialTypeSecret.Pointer(),
			AccessKey:      "masked-access-key",
			SecretKey:      "abc***def",
		}
		return r, http.StatusOK
	case "ecr-uid-unknown-cred":
		r := base()
		unknown := models.V1AwsCloudAccountCredentialType("weird-type")
		r.Spec.Credentials = &models.V1AwsCloudAccount{
			CredentialType: &unknown,
		}
		return r, http.StatusOK
	case "ecr-uid-sts-default-tls":
		// PLT-2509: Hubble always returns a TLS block with
		// insecure_skip_verify=false and no certificate, even when the HCL
		// config omits tls_config entirely. Read must not materialize this
		// into state, or every subsequent plan shows a phantom removal.
		r := base()
		r.Spec.Credentials = &models.V1AwsCloudAccount{
			CredentialType: models.V1AwsCloudAccountCredentialTypeSts.Pointer(),
			Sts: &models.V1AwsStsCredentials{
				Arn:        "test-arn",
				ExternalID: "test-external-id",
			},
		}
		r.Spec.TLS = &models.V1TLSConfiguration{
			InsecureSkipVerify: false,
		}
		return r, http.StatusOK
	default:
		r := base()
		r.Spec.Credentials = &models.V1AwsCloudAccount{
			AccessKey:      "test-key",
			CredentialType: models.V1AwsCloudAccountCredentialTypeSts.Pointer(),
			Partition:      strPtr("test-part"),
			PolicyARNs:     []string{"test-arns"},
			SecretKey:      "test-secret-key",
			Sts: &models.V1AwsStsCredentials{
				Arn:        "test-arn",
				ExternalID: "test-external-id",
			},
		}
		r.Spec.TLS = &models.V1TLSConfiguration{
			Ca:                 "test-ca",
			Certificate:        "test-cert",
			Enabled:            false,
			InsecureSkipVerify: false,
			Key:                "test-key",
		}
		return r, http.StatusOK
	}
}

func ecrRegistryGetHandler(w http.ResponseWriter, r *http.Request) {
	uid := mux.Vars(r)["uid"]
	payload, status := ecrRegistryFixtureFor(uid)
	if status == http.StatusNotFound {
		writePackRegistryNotFound(w)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// basicRegistryFixtureFor dispatches GET /v1/registries/oci/{uid}/basic by
// UID, mirroring ecrRegistryFixtureFor. The default branch keeps the
// original static zarf/basic-auth payload (now with a populated Status so
// the Read function's unconditional `registry.Status.SyncStatus` access no
// longer nil-derefs).
func basicRegistryFixtureFor(uid string) (*models.V1BasicOciRegistry, int) {
	base := func() *models.V1BasicOciRegistry {
		return &models.V1BasicOciRegistry{
			Metadata: &models.V1ObjectMeta{
				Name: "test-zarf-registry",
				UID:  "test-zarf-oci-reg-basic-uid",
			},
			Spec: &models.V1BasicOciRegistrySpec{
				Endpoint:        strPtr("https://registry.example.com"),
				BasePath:        "",
				BaseContentPath: "/",
				ProviderType:    strPtr("zarf"),
				IsSyncSupported: true,
				Auth: &models.V1RegistryAuth{
					Username: "test-username",
					Password: "test-password",
					Type:     "basic",
					TLS: &models.V1TLSConfiguration{
						Certificate:        "",
						Enabled:            false,
						InsecureSkipVerify: false,
					},
				},
				Scope: "tenant",
			},
			Status: &models.V1OciRegistryStatus{
				SyncStatus: &models.V1RegistrySyncStatus{
					IsSyncSupported: true,
				},
			},
		}
	}

	switch uid {
	case BasicRegistryMissingUID, OciRegistryName:
		return nil, http.StatusNotFound
	case "basic-uid-noauth":
		r := base()
		r.Spec.Auth = &models.V1RegistryAuth{
			Type: "noAuth",
			TLS:  &models.V1TLSConfiguration{},
		}
		return r, http.StatusOK
	case "basic-uid-image":
		// PLT-2484: image-type registries aren't a pack source, so the API
		// reports IsSyncSupported=false here (as opposed to the zarf default
		// fixture's true), letting Read's provider_type passthrough be
		// exercised against a realistic image-registry payload.
		r := base()
		r.Spec.ProviderType = strPtr("image")
		r.Spec.IsSyncSupported = false
		r.Status.SyncStatus.IsSyncSupported = false
		return r, http.StatusOK
	default:
		return base(), http.StatusOK
	}
}

func basicRegistryGetHandler(w http.ResponseWriter, r *http.Request) {
	uid := mux.Vars(r)["uid"]
	payload, status := basicRegistryFixtureFor(uid)
	if status == http.StatusNotFound {
		writePackRegistryNotFound(w)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// ociRegistrySyncStatusFixtureFor dispatches the OCI ecr/basic sync-status
// endpoints by UID, giving tests direct control over
// resourceOciRegistrySyncRefreshFunc's status-mapping switch and the
// Message-vs-Status-only formatting branches in
// resourceRegistryEcrCreate/Update. The default branch preserves the
// original static "Success" fixture.
func ociRegistrySyncStatusFixtureFor(uid string) *models.V1RegistrySyncStatus {
	switch uid {
	case "oci-sync-completed-no-message":
		return &models.V1RegistrySyncStatus{IsSyncSupported: true, Status: "Completed"}
	case "oci-sync-not-supported":
		return &models.V1RegistrySyncStatus{IsSyncSupported: false}
	case "oci-sync-empty-status":
		return &models.V1RegistrySyncStatus{IsSyncSupported: true}
	case "oci-sync-failed-with-message":
		return &models.V1RegistrySyncStatus{IsSyncSupported: true, Status: "Failed", Message: "boom"}
	case "oci-sync-failed-no-message":
		return &models.V1RegistrySyncStatus{IsSyncSupported: true, Status: "Error"}
	case "oci-sync-inprogress":
		return &models.V1RegistrySyncStatus{IsSyncSupported: true, Status: "Running"}
	case "oci-sync-unknown":
		return &models.V1RegistrySyncStatus{IsSyncSupported: true, Status: "Weird"}
	default:
		return &models.V1RegistrySyncStatus{
			IsSyncSupported: true,
			Status:          "Success",
			Message:         "Registry synchronized successfully",
		}
	}
}

const (
	// HelmRegistryMissingUID, EcrRegistryMissingUID and BasicRegistryMissingUID are registries that no longer exist.
	HelmRegistryMissingUID = "helm-uid-missing"
	// OciRegistryName is the name of the registry the OCI summary lists. It is not the UID of any registry.
	OciRegistryName         = "test-registry-oci"
	EcrRegistryMissingUID   = "ecr-uid-missing"
	BasicRegistryMissingUID = "basic-uid-missing"

	// OciEcrOnlyRegistryUID is an ECR-type OCI registry (like Palette Registry): the basic
	// sync-status endpoint 404s for it and only the ECR one answers.
	OciEcrOnlyRegistryUID = "oci-ecr-only-registry"
	// OciUnknownRegistryUID 404s on both the basic and ECR sync-status endpoints.
	OciUnknownRegistryUID = "oci-unknown-registry"
)

func ociBasicRegistrySyncStatusHandler(w http.ResponseWriter, r *http.Request) {
	uid := mux.Vars(r)["uid"]
	if uid == OciEcrOnlyRegistryUID || uid == OciUnknownRegistryUID {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(ociRegistrySyncStatusFixtureFor(uid))
}

// ociEcrRegistrySyncStatusErrorUID preserves TestWaitForOciRegistrySync_APIError's
// expectation that this specific UID 404s on the ECR sync-status endpoint —
// there was no route at all for this path before this handler was added.
const ociEcrRegistrySyncStatusErrorUID = "test-oci-registry-uid"

func ociEcrRegistrySyncStatusHandler(w http.ResponseWriter, r *http.Request) {
	uid := mux.Vars(r)["uid"]
	if uid == ociEcrRegistrySyncStatusErrorUID || uid == OciUnknownRegistryUID {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(ociRegistrySyncStatusFixtureFor(uid))
}

// Pack registry fixtures (PLT-2441), dispatched by UID so the spectrocloud_registry_pack resource's credential types,
// TLS handling, not-found handling and sync wait can each be exercised.
const (
	PackRegistryUID          = "test-pack-registry-uid"
	PackRegistryTLSUID       = "test-pack-registry-tls-uid"
	PackRegistryMissingUID   = "test-pack-registry-missing-uid"
	PackRegistrySyncFailUID  = "test-pack-registry-sync-failed-uid"
	PackRegistryUnreachable  = "https://unreachable.pack.example.com"
	packRegistryNotFoundBody = `{"code":"ResourceNotFound","message":"pack registry not found"}`
)

func packRegistryFixtureFor(uid string) (*models.V1PackRegistry, int) {
	endpoint := "https://pack.example.com:5000"
	r := &models.V1PackRegistry{
		Metadata: &models.V1ObjectMeta{Name: "test-pack-registry", UID: uid},
		Spec: &models.V1PackRegistrySpec{
			Name:     "test-pack-registry",
			Endpoint: &endpoint,
			// Palette does not return the password in clear text.
			Auth: &models.V1RegistryAuth{Type: "basic", Username: "pack-user"},
		},
	}
	switch uid {
	case PackRegistryUID, PackRegistrySyncFailUID, "test-registry-uid":
	case PackRegistryTLSUID:
		r.Spec.Auth.TLS = &models.V1TLSConfiguration{Enabled: true, Ca: "test-ca-pem", InsecureSkipVerify: true}
	default:
		// Like the real API, an unknown UID (including PackRegistryMissingUID or a registry name) is not found.
		return nil, http.StatusNotFound
	}
	return r, http.StatusOK
}

func writePackRegistryNotFound(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(packRegistryNotFoundBody))
}

func packRegistryGetHandler(w http.ResponseWriter, r *http.Request) {
	payload, status := packRegistryFixtureFor(mux.Vars(r)["uid"])
	if status == http.StatusNotFound {
		writePackRegistryNotFound(w)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func packRegistryDeleteHandler(w http.ResponseWriter, r *http.Request) {
	if mux.Vars(r)["uid"] == PackRegistryMissingUID {
		writePackRegistryNotFound(w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// packRegistryValidateHandler rejects the PackRegistryUnreachable endpoint, the way Palette rejects a registry it
// cannot reach, and accepts everything else.
func packRegistryValidateHandler(w http.ResponseWriter, r *http.Request) {
	var spec models.V1PackRegistrySpec
	_ = json.NewDecoder(r.Body).Decode(&spec)
	if spec.Endpoint != nil && *spec.Endpoint == PackRegistryUnreachable {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":"InvalidRegistry","message":"unable to reach the pack registry"}`))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func packRegistrySyncStatusHandler(w http.ResponseWriter, r *http.Request) {
	status := &models.V1RegistrySyncStatus{IsSyncSupported: true, Status: "Success"}
	if mux.Vars(r)["uid"] == PackRegistrySyncFailUID {
		status = &models.V1RegistrySyncStatus{IsSyncSupported: true, Status: "Failed", Message: "index.yaml not found"}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(status)
}

func RegistriesRoutes() []Route {
	return []Route{
		{
			Method: "PUT",
			Path:   "/v1/registries/oci/{uid}/ecr",
			Response: ResponseData{
				StatusCode: 204,
				Payload:    nil,
			},
		},
		{
			Method: "DELETE",
			Path:   "/v1/registries/oci/{uid}/ecr",
			Response: ResponseData{
				StatusCode: 204,
				Payload:    nil,
			},
		},
		{
			Method:  "GET",
			Path:    "/v1/registries/oci/{uid}/ecr",
			Handler: ecrRegistryGetHandler,
		},
		{
			Method: "POST",
			Path:   "/v1/registries/oci/ecr",
			Response: ResponseData{
				StatusCode: 201,
				Payload:    map[string]string{"UID": "test-sts-oci-reg-ecr-uid"},
			},
		},
		{
			Method: "POST",
			Path:   "/v1/registries/oci/ecr/validate",
			Response: ResponseData{
				// The generated V1EcrRegistriesValidate client only accepts
				// 204 (see v1_ecr_registries_validate_responses.go); 200 was
				// silently untested until validateRegistryCred got direct
				// coverage.
				StatusCode: 204,
				Payload:    nil,
			},
		},
		{
			Method: "POST",
			Path:   "/v1/registries/oci/basic/validate",
			Response: ResponseData{
				StatusCode: 204,
				Payload:    nil,
			},
		},
		{
			Method: "POST",
			Path:   "/v1/registries/oci/basic",
			Response: ResponseData{
				StatusCode: 201,
				Payload:    map[string]string{"UID": "test-zarf-oci-reg-basic-uid"},
			},
		},
		{
			Method:  "GET",
			Path:    "/v1/registries/oci/{uid}/basic",
			Handler: basicRegistryGetHandler,
		},
		{
			Method: "PUT",
			Path:   "/v1/registries/oci/{uid}/basic",
			Response: ResponseData{
				StatusCode: 204,
				Payload:    nil,
			},
		},
		{
			Method: "DELETE",
			Path:   "/v1/registries/oci/{uid}/basic",
			Response: ResponseData{
				StatusCode: 204,
				Payload:    nil,
			},
		},
		{
			Method: "GET",
			Path:   "/v1/registries/oci/summary",
			Response: ResponseData{
				StatusCode: http.StatusOK,
				Payload: &models.V1OciRegistries{
					Items: []*models.V1OciRegistry{
						{
							Metadata: &models.V1ObjectMeta{
								Name: "test-registry-oci",
								UID:  "test-registry-oci-uid",
							},
							Spec:   &models.V1OciRegistrySpec{RegistryType: "basic"},
							Status: nil,
						},
					},
				},
			},
		},
		{
			Method: "POST",
			Path:   "/v1/registries/helm",
			Response: ResponseData{
				StatusCode: 201,
				Payload:    map[string]string{"UID": generateRandomStringUID()},
			},
		},
		{
			Method: "DELETE",
			Path:   "/v1/registries/helm/{uid}",
			Response: ResponseData{
				StatusCode: 204,
				Payload:    nil,
			},
		},
		{
			Method: "PUT",
			Path:   "/v1/registries/helm/{uid}",
			Response: ResponseData{
				StatusCode: 204,
				Payload:    nil,
			},
		},
		{
			Method: "POST",
			Path:   "/v1/registries/pack",
			Response: ResponseData{
				StatusCode: http.StatusCreated,
				Payload:    map[string]string{"uid": PackRegistryUID},
			},
		},
		{
			Method:  "POST",
			Path:    "/v1/registries/pack/validate",
			Handler: packRegistryValidateHandler,
		},
		{
			Method:  "GET",
			Path:    "/v1/registries/pack/{uid}/sync/status",
			Handler: packRegistrySyncStatusHandler,
		},
		{
			Method:  "GET",
			Path:    "/v1/registries/pack/{uid}",
			Handler: packRegistryGetHandler,
		},
		{
			Method: "PUT",
			Path:   "/v1/registries/pack/{uid}",
			Response: ResponseData{
				StatusCode: http.StatusNoContent,
				Payload:    nil,
			},
		},
		{
			Method:  "DELETE",
			Path:    "/v1/registries/pack/{uid}",
			Handler: packRegistryDeleteHandler,
		},
		{
			Method: "GET",
			Path:   "/v1/registries/pack",
			Response: ResponseData{
				StatusCode: http.StatusOK,
				Payload: &models.V1PackRegistries{
					Items: []*models.V1PackRegistry{getPackRegistryPayload()},
				},
			},
		},
		{
			Method: "GET",
			Path:   "/v1/registries/helm",
			Response: ResponseData{
				StatusCode: http.StatusOK,
				Payload: &models.V1HelmRegistries{
					Items: []*models.V1HelmRegistry{getHelmRegistryPayload()},
				},
			},
		},
		{
			Method:  "GET",
			Path:    "/v1/registries/helm/{uid}",
			Handler: helmRegistryGetHandler,
		},
		{
			Method: "GET",
			Path:   "/v1/registries/helm/{uid}/sync/status",
			Response: ResponseData{
				StatusCode: http.StatusOK,
				Payload: &models.V1RegistrySyncStatus{
					IsSyncSupported: true,
					Status:          "Success",
					Message:         "Registry synchronized successfully",
				},
			},
		},
		{
			Method:  "GET",
			Path:    "/v1/registries/oci/{uid}/basic/sync/status",
			Handler: ociBasicRegistrySyncStatusHandler,
		},
		{
			// Previously unmocked entirely (any UID 404s) — see
			// TestWaitForOciRegistrySync_APIError. Now UID-dispatched so
			// other tests can also drive the ecr sync-status success/failure
			// scenarios; ociEcrRegistrySyncStatusErrorUID keeps that
			// original 404 behavior for the one UID it relies on.
			Method:  "GET",
			Path:    "/v1/registries/oci/{uid}/ecr/sync/status",
			Handler: ociEcrRegistrySyncStatusHandler,
		},
		{
			Method: "GET",
			Path:   "/v1/registries/metadata",
			Response: ResponseData{
				StatusCode: 200,
				Payload: &models.V1RegistriesMetadata{
					Items: []*models.V1RegistryMetadata{
						{
							IsDefault: false,
							IsPrivate: false,
							Kind:      "",
							Name:      "test-registry-name",
							Scope:     "project",
							UID:       "test-registry-uid",
						},
					},
				},
			},
		},
	}
}

func RegistriesNegativeRoutes() []Route {
	return []Route{
		{
			Method:  "GET",
			Path:    "/v1/registries/helm/{uid}",
			Handler: helmRegistryNegativeGetHandler,
		},
	}
}

// HelmRegistryErrorUID is the Helm registry the negative mock server fails to read with a server error.
const HelmRegistryErrorUID = "helm-uid-error"

// helmRegistryNegativeGetHandler returns the default Helm registry, except for HelmRegistryErrorUID which fails.
func helmRegistryNegativeGetHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if mux.Vars(r)["uid"] == HelmRegistryErrorUID {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"code":"InternalError","message":"internal error"}`))
		return
	}
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(getHelmRegistryPayload())
}
