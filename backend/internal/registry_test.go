package internal

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPushRef(t *testing.T) {
	cfg := Config{RegistryURL: "oci.example.com", PushRegistry: "localhost:5000"}
	cases := map[string]string{
		"oci.example.com/app:0.1.0":       "localhost:5000/app:0.1.0",
		"oci.example.com/team/app:latest": "localhost:5000/team/app:latest",
		"docker.io/someone/app:1.0":       "docker.io/someone/app:1.0", // other registries untouched
		"oci.example.com.evil.io/app:1":   "oci.example.com.evil.io/app:1",
	}
	for in, want := range cases {
		if got := cfg.PushRef(in); got != want {
			t.Errorf("PushRef(%q) = %q, want %q", in, got, want)
		}
	}

	// Without a push registry nothing changes.
	plain := Config{RegistryURL: "oci.example.com"}
	if got := plain.PushRef("oci.example.com/app:1"); got != "oci.example.com/app:1" {
		t.Errorf("PushRef without PushRegistry changed the ref: %q", got)
	}
}

func TestRegistryAPIBase(t *testing.T) {
	if got := (Config{RegistryURL: "oci.example.com"}).RegistryAPIBase(); got != "https://oci.example.com" {
		t.Errorf("default base = %q", got)
	}
	if got := (Config{RegistryURL: "oci.example.com", RegistryAPI: "http://oci_registry:5000/"}).RegistryAPIBase(); got != "http://oci_registry:5000" {
		t.Errorf("override base = %q", got)
	}
}

func TestDeleteRegistryTagUsesAPIBaseAndDigest(t *testing.T) {
	const digest = "sha256:abc123"
	var deleted string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodHead && r.URL.Path == "/v2/app/manifests/0.1.0":
			if !strings.Contains(r.Header.Get("Accept"), "application/vnd.oci.image.index.v1+json") {
				t.Errorf("Accept header missing OCI index type: %q", r.Header.Get("Accept"))
			}
			w.Header().Set("Docker-Content-Digest", digest)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete:
			deleted = r.URL.Path
			w.WriteHeader(http.StatusAccepted)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := Config{RegistryURL: "oci.example.com", PushRegistry: "localhost:5000", RegistryAPI: srv.URL}
	for _, repo := range []string{"oci.example.com/app", "localhost:5000/app"} {
		deleted = ""
		if err := deleteRegistryTag(cfg, repo, "0.1.0"); err != nil {
			t.Fatalf("deleteRegistryTag(%q): %v", repo, err)
		}
		if deleted != "/v2/app/manifests/"+digest {
			t.Errorf("deleted %q, want manifest by digest", deleted)
		}
	}
}
