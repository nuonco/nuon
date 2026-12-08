package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestOIDCFlow(t *testing.T) {
	srv, err := newServer("http://oidc.localtest.me:5556/default")
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	h := srv.routes()

	// Discovery
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/default/.well-known/openid-configuration", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("discovery status = %d", rec.Code)
	}

	// Authorize POST -> redirect with code
	form := url.Values{
		"email":        {"dev@example.com"},
		"client_id":    {"nuon-local"},
		"redirect_uri": {"http://localhost:8084/auth"},
		"state":        {"s123"},
	}
	req := httptest.NewRequest(http.MethodPost, "/default/authorize", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("authorize POST status = %d", rec.Code)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse redirect: %v", err)
	}
	code := loc.Query().Get("code")
	if code == "" || loc.Query().Get("state") != "s123" {
		t.Fatalf("unexpected redirect: %s", loc)
	}

	// Token exchange
	tokForm := url.Values{"code": {code}, "grant_type": {"authorization_code"}}
	req = httptest.NewRequest(http.MethodPost, "/default/token", strings.NewReader(tokForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("token status = %d: %s", rec.Code, rec.Body.String())
	}
	var tokResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &tokResp); err != nil {
		t.Fatalf("decode token: %v", err)
	}
	if tokResp["id_token"] == "" || tokResp["access_token"] == "" {
		t.Fatalf("missing tokens: %+v", tokResp)
	}

	// Userinfo
	req = httptest.NewRequest(http.MethodGet, "/default/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+tokResp["access_token"].(string))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("userinfo status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"email":"dev@example.com"`) {
		t.Fatalf("unexpected userinfo: %s", rec.Body.String())
	}
}
