package spa

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/pkg/origin"
	"github.com/nuonco/nuon/services/dashboard-ui/server/internal"
	authmw "github.com/nuonco/nuon/services/dashboard-ui/server/internal/middlewares/auth"
)

func init() {
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
}

var byocFaviconRewrites = map[string]string{
	"favicon.svg":           "favicon-byoc.svg",
	"favicon.ico":           "favicon-byoc.ico",
	"apple-touch-icon.png":  "apple-touch-icon-byoc.png",
	"icon-192.png":          "icon-192-byoc.png",
	"icon-512.png":          "icon-512-byoc.png",
	"icon-maskable-512.png": "icon-maskable-512-byoc.png",
}

var localFaviconRewrites = map[string]string{
	"favicon.svg": "favicon-local.svg",
}

const (
	shellDefault = "default"
	shellLite    = "lite"

	shellCookieName   = "nuon-shell"
	shellCookieMaxAge = 365 * 24 * 60 * 60
)

var shellLinkRE = regexp.MustCompile(`(?i)[\t ]*<link[^>]*data-shell="([a-z]+)"[^>]*>\n?`)

func selectShellLinks(html []byte, shell string) []byte {
	return shellLinkRE.ReplaceAllFunc(html, func(tag []byte) []byte {
		if m := shellLinkRE.FindSubmatch(tag); len(m) > 1 && string(m[1]) == shell {
			return tag
		}
		return nil
	})
}

type clientConfig struct {
	APIUrl                 string `json:"apiUrl"`
	RunnerAPIUrl           string `json:"runnerApiUrl,omitempty"`
	TemporalUIUrl          string `json:"temporalUiUrl,omitempty"`
	GrafanaUIUrl           string `json:"grafanaUiUrl,omitempty"`
	AuthServiceUrl         string `json:"authServiceUrl,omitempty"`
	AppUrl                 string `json:"appUrl"`
	GithubAppName          string `json:"githubAppName"`
	PylonAppID             string `json:"pylonAppId,omitempty"`
	DatadogEnv             string `json:"datadogEnv,omitempty"`
	DatadogAPIKey          string `json:"datadogApiKey,omitempty"`
	DatadogApplicationKey  string `json:"datadogApplicationKey,omitempty"`
	DatadogTraceDebug      bool   `json:"datadogTraceDebug,omitempty"`
	DatadogAPIUrl          string `json:"datadogApiUrl,omitempty"`
	Version                string `json:"version,omitempty"`
	GitRef                 string `json:"gitRef,omitempty"`
	IsBYOC                 bool   `json:"isByoc"`
	BYOCName               string `json:"byocName,omitempty"`
	BYOCColor              string `json:"byocColor,omitempty"`
	BYOCTextColor          string `json:"byocTextColor,omitempty"`
	OnboardingFirstRun     bool   `json:"onboardingFirstRun,omitempty"`
	DashboardLite          bool   `json:"dashboardLite,omitempty"`
	StatusBarAutoEnabled   bool   `json:"statusBarAutoEnabled,omitempty"`
	InstallsTabAutoEnabled bool   `json:"installsTabAutoEnabled,omitempty"`
	AdminDashboardUrl      string `json:"adminDashboardUrl,omitempty"`
	PostHogKey             string `json:"posthogKey,omitempty"`
	PostHogHost            string `json:"posthogHost,omitempty"`
	PostHogReplayEnabled   bool   `json:"posthogReplayEnabled,omitempty"`
	APIVersion             string `json:"apiVersion,omitempty"`
}

func buildClientConfig(cfg *internal.Config, apiVersion string) clientConfig {
	cc := clientConfig{
		APIUrl:                 cfg.APIUrl,
		RunnerAPIUrl:           cfg.RunnerAPIUrl,
		TemporalUIUrl:          cfg.TemporalUIUrl,
		GrafanaUIUrl:           cfg.GrafanaUIUrl,
		AuthServiceUrl:         cfg.AuthServiceUrl,
		AppUrl:                 cfg.AppUrl,
		GithubAppName:          cfg.GithubAppName,
		PylonAppID:             cfg.PylonAppID,
		DatadogEnv:             cfg.DatadogEnv,
		DatadogAPIKey:          cfg.DatadogAPIKey,
		DatadogApplicationKey:  cfg.DatadogApplicationKey,
		DatadogTraceDebug:      cfg.DatadogTraceDebug,
		DatadogAPIUrl:          cfg.DatadogAPIUrl,
		Version:                cfg.Version,
		GitRef:                 cfg.GitRef,
		IsBYOC:                 cfg.IsBYOC,
		OnboardingFirstRun:     cfg.OnboardingFirstRun,
		DashboardLite:          cfg.DashboardLite,
		StatusBarAutoEnabled:   cfg.StatusBarAutoEnabled,
		InstallsTabAutoEnabled: cfg.InstallsTabAutoEnabled,
		AdminDashboardUrl:      cfg.AdminDashboardUrl,
		APIVersion:             apiVersion,
	}

	if cfg.PostHogKey != "" {
		cc.PostHogKey = cfg.PostHogKey
		cc.PostHogHost = cfg.PostHogHost
		cc.PostHogReplayEnabled = cfg.PostHogReplayEnabled
	}

	if cfg.IsBYOC {
		if name := strings.TrimSpace(cfg.BYOCName); name != "" {
			background, _ := resolveBYOCBackground(cfg.BYOCColor)
			cc.BYOCName = name
			cc.BYOCColor = background
			cc.BYOCTextColor = contrastingForeground(background)
		}
	}

	return cc
}

func buildHeadReplacement(cc clientConfig, lite bool) []byte {
	cc.DashboardLite = lite
	ccJSON, _ := json.Marshal(cc)
	return []byte(fmt.Sprintf(
		`<script id="nuon-config">window.__NUON_CONFIG__=%s;</script></head>`, ccJSON,
	))
}

const (
	apiVersionTTL     = 60 * time.Second
	apiVersionTimeout = 2 * time.Second
)

// resolveAPIVersion returns the ctl-api version reported by versionURL, or an
// empty string when the version cannot be determined.
func resolveAPIVersion(ctx context.Context, client *http.Client, versionURL string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, versionURL, nil)
	if err != nil {
		return ""
	}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}

	var body struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return ""
	}
	return strings.TrimSpace(body.Version)
}

type Handler struct {
	cfg *internal.Config
	l   *zap.Logger

	apiVersionMu     sync.Mutex
	apiVersion       string
	apiVersionExpiry time.Time
	apiVersionClient *http.Client
}

func NewHandler(cfg *internal.Config, l *zap.Logger) *Handler {
	return &Handler{
		cfg:              cfg,
		l:                l,
		apiVersionClient: &http.Client{Timeout: apiVersionTimeout},
	}
}

// cachedAPIVersion returns the ctl-api version, refreshing it at most once per
// apiVersionTTL. A failed lookup yields an empty version until the next refresh.
func (h *Handler) cachedAPIVersion() string {
	h.apiVersionMu.Lock()
	defer h.apiVersionMu.Unlock()

	if time.Now().Before(h.apiVersionExpiry) {
		return h.apiVersion
	}

	ctx, cancel := context.WithTimeout(context.Background(), apiVersionTimeout)
	defer cancel()
	h.apiVersion = resolveAPIVersion(ctx, h.apiVersionClient, h.cfg.ServerAPIURL()+"/version")
	h.apiVersionExpiry = time.Now().Add(apiVersionTTL)
	return h.apiVersion
}

func (h *Handler) publicFS() fs.FS {
	publicDir := h.cfg.PublicDir
	if publicDir == "" {
		publicDir = "./public"
	}
	f := os.DirFS(publicDir)
	if _, err := fs.Stat(f, "."); err != nil {
		return nil
	}
	return f
}

// This MUST be called after all API routes are registered so that API routes
// take precedence.
func (h *Handler) RegisterRoutes(e *gin.Engine) error {
	distDir := h.cfg.DistDir
	if distDir == "" {
		distDir = "./dist"
	}

	distFS := os.DirFS(distDir)

	hasDistDir := true
	if _, err := fs.Stat(distFS, "."); err != nil {
		h.l.Warn("dist directory missing — static file serving from dist disabled",
			zap.String("dist_dir", distDir), zap.Error(err))
		hasDistDir = false
	}

	h.l.Info("prepared client config", zap.String("apiUrl", h.cfg.APIUrl), zap.String("appUrl", h.cfg.AppUrl))

	defaultShell := shellDefault
	if h.cfg.DashboardLite {
		defaultShell = shellLite
	}
	h.l.Info("serving dashboard shell", zap.String("shell", defaultShell))

	resolveShell := func(c *gin.Context) string {
		switch v, _ := c.Cookie(shellCookieName); v {
		case shellLite:
			return shellLite
		case shellDefault:
			return shellDefault
		}
		return defaultShell
	}

	serveIndex := func(c *gin.Context) {
		raw, err := fs.ReadFile(distFS, "index.html")
		if err != nil {
			c.Status(http.StatusNotFound)
			return
		}
		shell := resolveShell(c)
		html := selectShellLinks(raw, shell)
		cc := buildClientConfig(h.cfg, h.cachedAPIVersion())
		head := buildHeadReplacement(cc, shell == shellLite)
		html = bytes.Replace(html, []byte("</head>"), head, 1)
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Data(http.StatusOK, "text/html; charset=utf-8", html)
	}

	isLocal := h.cfg.IsLocalDev()
	assetCacheControl := "public, max-age=31536000, immutable"
	if isLocal {
		assetCacheControl = "no-cache, no-store, must-revalidate"
	}

	isLocalEnv := origin.IsHTTPLoopback(h.cfg.AppUrl)

	e.GET("/lite", func(c *gin.Context) {
		shell := shellLite
		if c.Query("off") != "" {
			shell = shellDefault
		}
		c.SetCookie(shellCookieName, shell, shellCookieMaxAge, "/", "", !isLocalEnv, true)
		c.Redirect(http.StatusFound, "/")
	})

	var distFileServer http.Handler
	if hasDistDir {
		distFileServer = http.FileServer(http.FS(distFS))
		e.GET("/assets/*filepath", func(c *gin.Context) {
			fp := c.Param("filepath")
			ct := ""
			if strings.HasSuffix(fp, ".js") {
				ct = "application/javascript"
			} else if strings.HasSuffix(fp, ".css") {
				ct = "text/css"
			}

			if !isLocal && ct != "" && strings.Contains(c.GetHeader("Accept-Encoding"), "gzip") {
				gzPath := "assets" + fp + ".gz"
				if _, err := fs.Stat(distFS, gzPath); err == nil {
					c.Header("Content-Type", ct)
					c.Header("Content-Encoding", "gzip")
					c.Header("Cache-Control", assetCacheControl)
					c.Header("Vary", "Accept-Encoding")
					gz, _ := fs.ReadFile(distFS, gzPath)
					c.Data(http.StatusOK, ct, gz)
					return
				}
			}

			w := c.Writer
			if ct != "" {
				w = &mimeOverrideWriter{ResponseWriter: w, contentType: ct}
			}
			w.Header().Set("Cache-Control", assetCacheControl)
			distFileServer.ServeHTTP(w, c.Request)
		})
	}

	publicFS := h.publicFS()
	authHandler := authmw.New(h.cfg, h.l).Handler()
	byocFavicon := generateBYOCFavicon(h.cfg, h.l)

	e.NoRoute(func(c *gin.Context) {
		if c.Request.Method != http.MethodGet {
			c.Status(http.StatusNotFound)
			return
		}
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
			return
		}

		filePath := strings.TrimPrefix(c.Request.URL.Path, "/")
		if path.Base(filePath) == ".port" {
			c.Status(http.StatusNotFound)
			return
		}

		if byocFavicon != nil && !isLocalEnv && filePath == "favicon.svg" {
			c.Header("Cache-Control", "public, max-age=3600")
			c.Data(http.StatusOK, "image/svg+xml", byocFavicon)
			return
		}

		if publicFS != nil {
			rewrites := map[string]string(nil)
			if isLocalEnv {
				rewrites = localFaviconRewrites
			} else if h.cfg.IsBYOC {
				rewrites = byocFaviconRewrites
			}
			if variant, ok := rewrites[filePath]; ok {
				if _, err := fs.Stat(publicFS, variant); err == nil {
					filePath = variant
					c.Request.URL.Path = "/" + variant
				}
			}
		}

		if publicFS != nil {
			if _, err := fs.Stat(publicFS, filePath); err == nil {
				http.FileServer(http.FS(publicFS)).ServeHTTP(c.Writer, c.Request)
				return
			}
		}

		if hasDistDir && filePath != "" && filePath != "index.html" {
			if _, err := fs.Stat(distFS, filePath); err == nil {
				distFileServer.ServeHTTP(c.Writer, c.Request)
				return
			}
		}

		authHandler(c)
		if c.IsAborted() {
			return
		}

		serveIndex(c)
	})

	return nil
}

// mimeOverrideWriter forces a Content-Type on the response, preventing
// http.FileServer from sniffing and setting an incorrect MIME type.
type mimeOverrideWriter struct {
	gin.ResponseWriter
	contentType string
	wroteHeader bool
}

func (w *mimeOverrideWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.Header().Set("Content-Type", w.contentType)
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *mimeOverrideWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}
