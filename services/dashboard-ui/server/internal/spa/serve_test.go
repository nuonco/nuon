package spa

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/dashboard-ui/server/internal"
)

const shellHTML = `<head>
    <link rel="icon" href="/favicon.svg" type="image/svg+xml" />
    <link rel="stylesheet" href="/assets/styles.css" data-shell="default" />
    <link rel="stylesheet" href="/assets/app.css" data-shell="default" />
    <link rel="stylesheet" href="/assets/lite.css" data-shell="lite" />
  </head>`

func TestSelectShellLinksDefault(t *testing.T) {
	got := string(selectShellLinks([]byte(shellHTML), shellDefault))

	for _, want := range []string{"/assets/styles.css", "/assets/app.css", "/favicon.svg"} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q to be kept, got:\n%s", want, got)
		}
	}
	if strings.Contains(got, "/assets/lite.css") {
		t.Errorf("expected lite stylesheet to be stripped, got:\n%s", got)
	}
}

func TestSelectShellLinksLite(t *testing.T) {
	got := string(selectShellLinks([]byte(shellHTML), shellLite))

	for _, want := range []string{"/assets/lite.css", "/favicon.svg"} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q to be kept, got:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"/assets/styles.css", "/assets/app.css"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("expected %q to be stripped, got:\n%s", unwanted, got)
		}
	}
}

func TestSelectShellLinksHashedFilenames(t *testing.T) {
	hashed := `<link rel="stylesheet" href="/assets/lite-a1b2c3d4.css" data-shell="lite" />
<link rel="stylesheet" href="/assets/styles-e5f6a7b8.css" data-shell="default" />`

	got := string(selectShellLinks([]byte(hashed), shellLite))

	if !strings.Contains(got, "/assets/lite-a1b2c3d4.css") {
		t.Errorf("expected hashed lite stylesheet to be kept, got:\n%s", got)
	}
	if strings.Contains(got, "/assets/styles-e5f6a7b8.css") {
		t.Errorf("expected hashed default stylesheet to be stripped, got:\n%s", got)
	}
}

func TestPortFileIsNotServed(t *testing.T) {
	gin.SetMode(gin.TestMode)

	dist := t.TempDir()
	if err := os.WriteFile(filepath.Join(dist, ".port"), []byte("4010"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "ping.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<head></head>"), 0o644); err != nil {
		t.Fatal(err)
	}

	h := NewHandler(&internal.Config{
		DistDir:           dist,
		AppUrl:            "https://example.com",
		ServiceDeployment: "dashboard-prod",
	}, zap.NewNop())

	e := gin.New()
	if err := h.RegisterRoutes(e); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/.port", "/nested/.port"} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: got status %d, want 404", path, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "4010") {
			t.Errorf("%s: response included the port file", path)
		}
	}

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ping.txt", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Errorf("static file: got %d %q, want 200 ok", rec.Code, rec.Body.String())
	}
}

func TestBuildClientConfigIncludesDashboardDefaults(t *testing.T) {
	got := buildClientConfig(&internal.Config{
		StatusBarAutoEnabled:   true,
		InstallsTabAutoEnabled: true,
	}, "")

	if !got.StatusBarAutoEnabled {
		t.Error("expected status bar auto-enabled setting in client config")
	}
	if !got.InstallsTabAutoEnabled {
		t.Error("expected installs tab auto-enabled setting in client config")
	}
}

func TestBuildClientConfigPostHog(t *testing.T) {
	withKey := buildClientConfig(&internal.Config{
		PostHogKey:  "phc_test",
		PostHogHost: "https://us.i.posthog.com",
	}, "")
	if withKey.PostHogKey != "phc_test" || withKey.PostHogHost != "https://us.i.posthog.com" {
		t.Errorf("expected posthog key and host in client config when configured, got %+v", withKey)
	}

	byocWithKey := buildClientConfig(&internal.Config{
		IsBYOC:     true,
		PostHogKey: "phc_test",
	}, "")
	if byocWithKey.PostHogKey != "phc_test" {
		t.Errorf("expected posthog enabled on BYOC when key is configured, got %+v", byocWithKey)
	}

	for _, cfg := range []*internal.Config{
		{},
		{IsBYOC: true},
	} {
		got := buildClientConfig(cfg, "")
		if got.PostHogKey != "" || got.PostHogHost != "" {
			t.Errorf("expected posthog omitted from client config when no key is configured, got %+v", got)
		}
	}
}

func TestBuildClientConfigAPIVersion(t *testing.T) {
	t.Run("includes_api_version_when_provided", func(t *testing.T) {
		got := buildClientConfig(&internal.Config{}, "0.19.1109")
		if got.APIVersion != "0.19.1109" {
			t.Errorf("expected api version in client config, got %+v", got)
		}
	})

	t.Run("omits_api_version_when_empty", func(t *testing.T) {
		got := buildClientConfig(&internal.Config{}, "")
		if got.APIVersion != "" {
			t.Errorf("expected api version omitted from client config, got %+v", got)
		}
	})
}

func TestResolveAPIVersion(t *testing.T) {
	t.Run("returns_version_from_ctl_api_response", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				t.Errorf("expected GET, got %s", r.Method)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"version":"0.19.1109","git_ref":"abc123"}`))
		}))
		defer srv.Close()

		got := resolveAPIVersion(context.Background(), srv.Client(), srv.URL+"/version")
		if got != "0.19.1109" {
			t.Errorf("expected 0.19.1109, got %q", got)
		}
	})

	t.Run("returns_empty_on_non_200", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"version":"0.19.1109"}`))
		}))
		defer srv.Close()

		if got := resolveAPIVersion(context.Background(), srv.Client(), srv.URL+"/version"); got != "" {
			t.Errorf("expected empty version on non-200, got %q", got)
		}
	})

	t.Run("returns_empty_on_invalid_json", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`not json`))
		}))
		defer srv.Close()

		if got := resolveAPIVersion(context.Background(), srv.Client(), srv.URL+"/version"); got != "" {
			t.Errorf("expected empty version on invalid json, got %q", got)
		}
	})

	t.Run("returns_empty_on_request_error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		srv.Close()

		if got := resolveAPIVersion(context.Background(), srv.Client(), srv.URL+"/version"); got != "" {
			t.Errorf("expected empty version on request error, got %q", got)
		}
	})

	t.Run("returns_empty_when_version_field_empty", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"version":""}`))
		}))
		defer srv.Close()

		if got := resolveAPIVersion(context.Background(), srv.Client(), srv.URL+"/version"); got != "" {
			t.Errorf("expected empty version when version field is empty, got %q", got)
		}
	})

	t.Run("returns_empty_when_version_field_missing", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{}`))
		}))
		defer srv.Close()

		if got := resolveAPIVersion(context.Background(), srv.Client(), srv.URL+"/version"); got != "" {
			t.Errorf("expected empty version when version field is missing, got %q", got)
		}
	})
}

func TestBuildHeadReplacementAPIVersion(t *testing.T) {
	t.Run("includes_api_version_when_set", func(t *testing.T) {
		got := string(buildHeadReplacement(clientConfig{APIVersion: "0.19.1107"}, false))
		if !strings.Contains(got, `"apiVersion":"0.19.1107"`) {
			t.Errorf("expected apiVersion in head replacement config, got %s", got)
		}
	})

	t.Run("omits_api_version_when_empty", func(t *testing.T) {
		got := string(buildHeadReplacement(clientConfig{}, false))
		if strings.Contains(got, `"apiVersion"`) {
			t.Errorf("expected apiVersion omitted from head replacement config, got %s", got)
		}
	})
}
