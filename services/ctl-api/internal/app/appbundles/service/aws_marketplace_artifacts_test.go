package service

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func (s *AppBundlesServiceTestSuite) TestResolveOrgArtifactOnGCP() {
	digest := "sha256:" + strings.Repeat("e", 64)
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"gcp-token","token_type":"Bearer","expires_in":3600}`))
	})
	mux.HandleFunc("/v2/", func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ := r.BasicAuth()
		if user != "oauth2accesstoken" || pass != "gcp-token" {
			w.Header().Set("WWW-Authenticate", `Basic realm="registry"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/acme/app/manifests/bldacme") {
			w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
			w.Header().Set("Docker-Content-Digest", digest)
			w.Header().Set("Content-Length", "2")
		}
	})
	srv := httptest.NewServer(mux)
	s.T().Cleanup(srv.Close)

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	s.Require().NoError(err)
	creds, err := json.Marshal(map[string]string{
		"type": "service_account", "client_email": "acme@example.com", "token_uri": srv.URL + "/token",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})),
	})
	s.Require().NoError(err)
	file := filepath.Join(s.T().TempDir(), "gcp.json")
	s.Require().NoError(os.WriteFile(file, creds, 0o600))
	s.T().Setenv("GOOGLE_APPLICATION_CREDENTIALS", file)

	svc := s.service.AppBundlesService
	prev := svc.cfg
	cfg := *prev
	cfg.CloudProvider = string(app.CloudPlatformGCP)
	svc.cfg = &cfg
	s.T().Cleanup(func() { svc.cfg = prev })

	a := s.service.Seeder.CreateApp(s.ctx, s.T())
	repo := &app.AppRepository{OrgID: s.testOrg.ID, AppID: a.ID, RepositoryURI: strings.TrimPrefix(srv.URL, "http://") + "/acme/app"}
	s.Require().NoError(s.service.DB.WithContext(s.ctx).Create(repo).Error)

	got, err := svc.resolveOrgArtifact(s.ctx, repo, "bldacme")
	s.Require().NoError(err)
	s.Equal(digest, got)
}
