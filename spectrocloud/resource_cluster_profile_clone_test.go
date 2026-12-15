package spectrocloud

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/spectrocloud/palette-sdk-go/client"
)

// The immutable-clusterprofiles Create path had no test coverage, and four
// separate defects have been found in it by hand. The unit tests beside the code
// check decisions in isolation -- which version to clone from, which UID a
// manifest resolves to. What they cannot see is what the provider actually PUTS
// ON THE WIRE, or in what order, and both have been wrong: getManifestUID
// collapsed two packs' manifests onto one UID (visible only in the update
// payload), and variable removal had to be reordered against the profile update
// (visible only in the sequence).
//
// So these tests drive Create against a fake Palette and assert on the recorded
// requests.

type recordedReq struct {
	Method string
	Path   string
	Body   []byte
}

type paletteFake struct {
	mu   sync.Mutex
	reqs []recordedReq
}

func (p *paletteFake) add(r recordedReq) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reqs = append(p.reqs, r)
}

func (p *paletteFake) trace() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, 0, len(p.reqs))
	for _, r := range p.reqs {
		out = append(out, r.Method+" "+r.Path)
	}
	return out
}

func (p *paletteFake) firstBody(method, pathContains string) []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, r := range p.reqs {
		if r.Method == method && strings.Contains(r.Path, pathContains) {
			return r.Body
		}
	}
	return nil
}

// startPaletteFake answers the clone path's calls with the minimum each needs,
// and records every request. Unknown paths return an empty object rather than
// 404 so a new call in the path shows up as a trace entry instead of an
// unrelated failure.
func startPaletteFake(t *testing.T, existing map[string]string) (*client.V1Client, *paletteFake) {
	t.Helper()
	fake := &paletteFake{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fake.add(recordedReq{Method: r.Method, Path: r.URL.Path, Body: body})
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/dashboard/clusterprofiles/metadata"):
			// An EXISTING version of the lineage. Without one the provider takes
			// the ordinary create path and the clone is never exercised, which
			// is what this test is for.
			_, _ = w.Write([]byte(`{"items":[{"metadata":{"uid":"source-uid","name":"demo"},"spec":{"version":"1.0.0"}}]}`))
		case strings.HasSuffix(r.URL.Path, "/clone"):
			// 201, not 200: the generated client only reads the payload on the
			// status the spec declares, so a 200 here yields a nil UID and the
			// path stops before the update this test is about.
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"uid":"cloned-uid"}`))
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/clusterprofiles/"):
			// The stored profile the clone produced: two packs that each own a
			// manifest called "namespace". This is the shape that used to
			// collapse.
			_, _ = w.Write([]byte(`{
			  "metadata":{"uid":"cloned-uid","name":"demo"},
			  "spec":{"version":"1.0.1","published":{"cloudType":"all","type":"add-on","profileVersion":"1.0.1",
			    "packs":[
			      {"name":"alpha","manifests":[{"name":"namespace","uid":"uid-alpha-ns"}]},
			      {"name":"beta","manifests":[{"name":"namespace","uid":"uid-beta-ns"}]}
			    ]}}}`))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return client.New(client.WithPaletteURI(u.Host), client.WithSchemes([]string{u.Scheme})), fake
}

// enableImmutableProfiles flips the feature preview for one test and restores it,
// so ordering between tests cannot change behaviour.
func enableImmutableProfiles(t *testing.T) {
	t.Helper()
	prior, had := ProviderFeaturePreview["immutable-clusterprofiles"]
	ProviderFeaturePreview["immutable-clusterprofiles"] = true
	t.Cleanup(func() {
		if had {
			ProviderFeaturePreview["immutable-clusterprofiles"] = prior
			return
		}
		delete(ProviderFeaturePreview, "immutable-clusterprofiles")
	})
}

// manifestUIDsByPack reads pack -> manifest -> uid out of an update payload,
// which is the only place the collapse was visible.
func manifestUIDsByPack(body []byte) map[string]map[string]string {
	var doc struct {
		Spec struct {
			Template struct {
				Packs []struct {
					Name      string `json:"name"`
					Manifests []struct {
						Name string `json:"name"`
						UID  string `json:"uid"`
					} `json:"manifests"`
				} `json:"packs"`
			} `json:"template"`
		} `json:"spec"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return nil
	}
	out := map[string]map[string]string{}
	for _, p := range doc.Spec.Template.Packs {
		m := map[string]string{}
		for _, mf := range p.Manifests {
			m[mf.Name] = mf.UID
		}
		out[p.Name] = m
	}
	return out
}

// Two packs each shipping a manifest called "namespace" must reach Palette with
// distinct UIDs. Sharing one means the second write overwrites the first, so one
// pack's manifest silently never applies, and every later apply fails the
// immutability check because stored content no longer matches config.
//
// Asserted on the payload rather than on getManifestUID, so a reintroduction
// anywhere between config and wire is caught, not just in that one function.
func TestCloneCreateSendsDistinctManifestUIDs(t *testing.T) {
	enableImmutableProfiles(t)
	c, fake := startPaletteFake(t, nil)

	d := resourceClusterProfile().TestResourceData()
	if err := d.Set("name", "demo"); err != nil {
		t.Fatal(err)
	}
	if err := d.Set("version", "1.0.1"); err != nil {
		t.Fatal(err)
	}
	if err := d.Set("type", "add-on"); err != nil {
		t.Fatal(err)
	}
	if err := d.Set("cloud", "all"); err != nil {
		t.Fatal(err)
	}
	if err := d.Set("skip_destroy", true); err != nil {
		t.Fatal(err)
	}
	if err := d.Set("pack", []interface{}{
		map[string]interface{}{
			"name": "alpha", "tag": "1.0.0", "type": "oci", "uid": "pack-alpha", "values": "a: 1",
			"manifest": []interface{}{
				map[string]interface{}{"name": "namespace", "content": "alpha-ns"},
			},
		},
		map[string]interface{}{
			"name": "beta", "tag": "1.0.0", "type": "oci", "uid": "pack-beta", "values": "b: 2",
			"manifest": []interface{}{
				map[string]interface{}{"name": "namespace", "content": "beta-ns"},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Resource CRUDs take the provider meta, not a bare client.
	_ = resourceClusterProfileCreate(context.Background(), d, &ProviderMeta{Project: c, Tenant: c})

	// Fails rather than skips. A change that stops the clone path reaching the
	// update would otherwise hide behind a skip, and the whole point of this
	// test is that the update carries the right UIDs.
	body := fake.firstBody(http.MethodPut, "/clusterprofiles/")
	if body == nil {
		t.Fatalf("the clone path never sent a profile update; trace was %v", fake.trace())
	}
	got := manifestUIDsByPack(body)
	alpha := got["alpha"]["namespace"]
	beta := got["beta"]["namespace"]
	if alpha == "" || beta == "" {
		t.Fatalf("expected both packs to carry a namespace manifest UID, got %v", got)
	}
	if alpha == beta {
		t.Fatalf("both packs' namespace manifests were sent with UID %q; one will overwrite the other", alpha)
	}
}
