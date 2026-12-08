package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const keyID = "nuon-local-1"

type authCode struct {
	Email       string
	ClientID    string
	RedirectURI string
	Nonce       string
	ExpiresAt   time.Time
}

type server struct {
	issuer string
	key    *rsa.PrivateKey

	mu     sync.Mutex
	codes  map[string]authCode
	tokens map[string]string // access_token -> email
}

func newServer(issuer string) (*server, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("generate rsa key: %w", err)
	}
	return &server{
		issuer: strings.TrimRight(issuer, "/"),
		key:    key,
		codes:  make(map[string]authCode),
		tokens: make(map[string]string),
	}, nil
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/default/.well-known/openid-configuration", s.handleDiscovery)
	mux.HandleFunc("/default/jwks", s.handleJWKS)
	mux.HandleFunc("/default/authorize", s.handleAuthorize)
	mux.HandleFunc("/default/token", s.handleToken)
	mux.HandleFunc("/default/userinfo", s.handleUserInfo)
	return mux
}

func (s *server) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"issuer":                                s.issuer,
		"authorization_endpoint":                s.issuer + "/authorize",
		"token_endpoint":                        s.issuer + "/token",
		"userinfo_endpoint":                     s.issuer + "/userinfo",
		"jwks_uri":                              s.issuer + "/jwks",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"scopes_supported":                      []string{"openid", "email", "profile"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
		"claims_supported":                      []string{"sub", "email", "email_verified", "name"},
	})
}

func (s *server) handleJWKS(w http.ResponseWriter, r *http.Request) {
	pub := s.key.PublicKey
	n := base64.RawURLEncoding.EncodeToString(pub.N.Bytes())
	e := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes())
	writeJSON(w, map[string]any{
		"keys": []map[string]any{
			{
				"kty": "RSA",
				"use": "sig",
				"alg": "RS256",
				"kid": keyID,
				"n":   n,
				"e":   e,
			},
		},
	})
}

type loginPageData struct {
	ClientID    string
	RedirectURI string
	State       string
	Nonce       string
	Error       string
	Email       string
}

func (s *server) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		q := r.URL.Query()
		s.renderLogin(w, loginPageData{
			ClientID:    q.Get("client_id"),
			RedirectURI: q.Get("redirect_uri"),
			State:       q.Get("state"),
			Nonce:       q.Get("nonce"),
		})
	case http.MethodPost:
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		email := strings.TrimSpace(r.FormValue("email"))
		clientID := r.FormValue("client_id")
		redirectURI := r.FormValue("redirect_uri")
		state := r.FormValue("state")
		nonce := r.FormValue("nonce")

		if email == "" || !strings.Contains(email, "@") {
			s.renderLogin(w, loginPageData{
				ClientID:    clientID,
				RedirectURI: redirectURI,
				State:       state,
				Nonce:       nonce,
				Email:       email,
				Error:       "Enter a valid email address.",
			})
			return
		}

		dest, err := url.Parse(redirectURI)
		if err != nil || dest.Scheme == "" || dest.Host == "" {
			http.Error(w, "invalid redirect_uri", http.StatusBadRequest)
			return
		}

		code := randomToken(24)
		s.mu.Lock()
		s.codes[code] = authCode{
			Email:       email,
			ClientID:    clientID,
			RedirectURI: redirectURI,
			Nonce:       nonce,
			ExpiresAt:   time.Now().Add(5 * time.Minute),
		}
		s.mu.Unlock()

		q := dest.Query()
		q.Set("code", code)
		if state != "" {
			q.Set("state", state)
		}
		dest.RawQuery = q.Encode()
		http.Redirect(w, r, dest.String(), http.StatusFound)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *server) handleToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	code := r.FormValue("code")
	s.mu.Lock()
	ac, ok := s.codes[code]
	delete(s.codes, code)
	s.mu.Unlock()

	if !ok || time.Now().After(ac.ExpiresAt) {
		w.WriteHeader(http.StatusBadRequest)
		writeJSON(w, map[string]string{"error": "invalid_grant"})
		return
	}

	now := time.Now()
	claims := map[string]any{
		"iss":            s.issuer,
		"sub":            ac.Email,
		"aud":            ac.ClientID,
		"iat":            now.Unix(),
		"exp":            now.Add(time.Hour).Unix(),
		"email":          ac.Email,
		"email_verified": true,
		"name":           displayName(ac.Email),
	}
	if ac.Nonce != "" {
		claims["nonce"] = ac.Nonce
	}

	idToken, err := s.signJWT(claims)
	if err != nil {
		http.Error(w, "sign token failed", http.StatusInternalServerError)
		return
	}

	accessToken := randomToken(24)
	s.mu.Lock()
	s.tokens[accessToken] = ac.Email
	s.mu.Unlock()

	writeJSON(w, map[string]any{
		"access_token": accessToken,
		"token_type":   "Bearer",
		"expires_in":   3600,
		"id_token":     idToken,
	})
}

func (s *server) handleUserInfo(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	tok := strings.TrimPrefix(auth, "Bearer ")
	if tok == "" || tok == auth {
		w.WriteHeader(http.StatusUnauthorized)
		writeJSON(w, map[string]string{"error": "invalid_token"})
		return
	}
	s.mu.Lock()
	email, ok := s.tokens[tok]
	s.mu.Unlock()
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		writeJSON(w, map[string]string{"error": "invalid_token"})
		return
	}
	writeJSON(w, map[string]any{
		"sub":            email,
		"email":          email,
		"email_verified": true,
		"name":           displayName(email),
	})
}

func (s *server) signJWT(claims map[string]any) (string, error) {
	headerBytes, err := json.Marshal(map[string]string{
		"alg": "RS256",
		"typ": "JWT",
		"kid": keyID,
	})
	if err != nil {
		return "", err
	}
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString(headerBytes) + "." +
		base64.RawURLEncoding.EncodeToString(payloadBytes)

	h := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, h[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func (s *server) renderLogin(w http.ResponseWriter, data loginPageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = loginTmpl.Execute(w, data)
}

func displayName(email string) string {
	if i := strings.IndexByte(email, '@'); i > 0 {
		return email[:i]
	}
	return email
}

func randomToken(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func envOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}

func main() {
	addr := flag.String("addr", envOr("OIDC_ADDR", ":5556"), "listen address")
	issuer := flag.String("issuer", envOr("OIDC_ISSUER", "http://oidc.localtest.me:5556/default"), "OIDC issuer URL")
	flag.Parse()

	srv, err := newServer(*issuer)
	if err != nil {
		log.Fatalf("init oidc server: %v", err)
	}
	log.Printf("nuon-local oidc listening on %s (issuer: %s)", *addr, *issuer)
	if err := http.ListenAndServe(*addr, srv.routes()); err != nil {
		log.Fatalf("listen: %v", err)
	}
}

var loginTmpl = template.Must(template.New("login").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>Sign in | Nuon Local</title>
<style>
  :root {
    --ink: #020708;
    --surface: #0A0A0A;
    --card: #121417;
    --text: #F5F7F8;
    --muted: rgba(245, 247, 248, 0.62);
    --hairline: rgba(255, 255, 255, 0.12);
    --focus: rgba(76, 201, 240, 0.45);
    --danger: #F87171;
  }
  * { box-sizing: border-box; margin: 0; padding: 0; }
  html, body { height: 100%; }
  body {
    font-family: system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
    letter-spacing: -0.2px;
    background: var(--ink);
    color: var(--text);
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 24px;
    background-image: radial-gradient(rgba(255,255,255,0.06) 1px, transparent 1px);
    background-size: 22px 22px;
    -webkit-font-smoothing: antialiased;
  }
  .card {
    width: 100%;
    max-width: 380px;
    background: var(--surface);
    border: 1px solid var(--hairline);
    border-radius: 14px;
    padding: 36px 32px;
    box-shadow: 0 24px 60px rgba(0, 0, 0, 0.55);
  }
  .brand {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 28px;
  }
  .badge {
    font-size: 11px;
    font-weight: 500;
    letter-spacing: 0.2px;
    color: var(--muted);
    border: 1px solid var(--hairline);
    border-radius: 999px;
    padding: 3px 9px;
  }
  h1 {
    font-size: 20px;
    font-weight: 600;
    letter-spacing: -0.4px;
    margin-bottom: 6px;
  }
  .subtitle {
    font-size: 13px;
    color: var(--muted);
    margin-bottom: 24px;
    line-height: 1.45;
  }
  label {
    display: block;
    font-size: 12px;
    font-weight: 500;
    color: var(--muted);
    margin-bottom: 6px;
  }
  input[type="email"] {
    width: 100%;
    height: 40px;
    padding: 0 12px;
    border-radius: 6px;
    border: 1px solid var(--hairline);
    background: var(--card);
    color: var(--text);
    font-size: 14px;
    outline: none;
    transition: border-color 0.15s ease, box-shadow 0.15s ease;
  }
  input[type="email"]:focus {
    border-color: rgba(76, 201, 240, 0.75);
    box-shadow: 0 0 0 3px var(--focus);
  }
  .error {
    margin-top: 8px;
    font-size: 12px;
    color: var(--danger);
  }
  button {
    margin-top: 16px;
    width: 100%;
    height: 40px;
    border: 0;
    border-radius: 6px;
    background: #F5F7F8;
    color: #020708;
    font-size: 14px;
    font-weight: 600;
    cursor: pointer;
    transition: opacity 0.15s ease;
  }
  button:hover { opacity: 0.9; }
</style>
</head>
<body>
  <main class="card">
    <div class="brand">
      <svg width="96" height="40" viewBox="0 0 77 32" fill="none" xmlns="http://www.w3.org/2000/svg" aria-label="Nuon">
        <path fill="#F5F7F8" d="M16.9922 0L10.8687 3.53672V9.26271L5.91167 6.3983H5.90884L0 9.81073V28.5876L5.90602 32H5.90884L12.2498 28.3362V22.8616L16.9922 25.5989L23.1157 22.0621V3.53672L16.9922 0ZM1.384 10.6102L5.90602 8H5.90884L10.8658 10.8616V20.4633L1.384 14.9887V10.6102ZM10.8658 27.5367L5.90602 30.3983L1.384 27.7881V16.5876L10.8658 22.0621V27.5367ZM21.7317 21.2599L16.9922 23.9972L12.2527 21.2627V11.661L21.7345 17.1356V21.2599H21.7317ZM21.7317 15.5367L12.2498 10.0621V4.33616L16.9922 1.59887L21.7317 4.33616V15.5367Z"/>
        <path fill="#F5F7F8" d="M40.8237 19.172V25.6127H38.0444V19.8274C38.0444 18.1324 37.2535 17.4093 35.8978 17.4093C34.4742 17.4093 33.4574 18.2454 33.4574 20.5053V25.6127H30.7007V15.172H33.4348V16.7539H33.48C34.1805 15.5562 35.3554 14.833 36.892 14.833C39.1516 14.833 40.8237 16.0985 40.8237 19.172Z"/>
        <path fill="#F5F7F8" d="M42.623 21.5674V15.1719H45.4701V21.0702C45.4701 22.6973 46.2384 23.3979 47.436 23.3979C48.8143 23.3979 49.7408 22.4939 49.7408 20.1888V15.1719H52.5201V25.6126H49.786V24.008H49.7408C49.1081 25.138 48.1139 25.9515 46.487 25.9515C44.3629 25.9515 42.623 24.6634 42.623 21.5674Z"/>
        <path fill="#F5F7F8" d="M65.49 20.3923C65.49 23.6692 63.0271 25.9517 59.7055 25.9517C56.3839 25.9517 53.9209 23.6692 53.9209 20.3923C53.9209 17.1155 56.3839 14.833 59.7055 14.833C63.0271 14.833 65.49 17.1155 65.49 20.3923ZM56.768 20.3923C56.768 22.1776 58.0108 23.3302 59.7055 23.3302C61.4002 23.3302 62.6203 22.1776 62.6203 20.3923C62.6203 18.607 61.4002 17.4545 59.7055 17.4545C58.0108 17.4545 56.768 18.607 56.768 20.3923Z"/>
        <path fill="#F5F7F8" d="M76.9999 19.172V25.6127H74.2206V19.8274C74.2206 18.1324 73.4298 17.4093 72.074 17.4093C70.6505 17.4093 69.6337 18.2454 69.6337 20.5053V25.6127H66.877V15.172H69.6111V16.7539H69.6563C70.3567 15.5562 71.5317 14.833 73.0682 14.833C75.3278 14.833 76.9999 16.0985 76.9999 19.172Z"/>
      </svg>
      <span class="badge">Local Dev</span>
    </div>
    <h1>Sign in to Nuon</h1>
    <p class="subtitle">Enter any email address to sign in to your local control plane.</p>
    <form method="POST" action="/default/authorize">
      <input type="hidden" name="client_id" value="{{.ClientID}}">
      <input type="hidden" name="redirect_uri" value="{{.RedirectURI}}">
      <input type="hidden" name="state" value="{{.State}}">
      <input type="hidden" name="nonce" value="{{.Nonce}}">
      <label for="email">Email</label>
      <input id="email" name="email" type="email" value="{{.Email}}" placeholder="dev@example.com" autocomplete="email" required autofocus>
      {{if .Error}}<p class="error">{{.Error}}</p>{{end}}
      <button type="submit">Continue</button>
    </form>
  </main>
</body>
</html>
`))
