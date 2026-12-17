package internal

import "testing"

func TestMarketplacePublicBaseURL(t *testing.T) {
	t.Parallel()

	t.Run("falls back to public api url", func(t *testing.T) {
		t.Parallel()
		cfg := &Config{PublicAPIURL: "https://api.example.com/"}
		if got := cfg.MarketplacePublicBaseURL(); got != "https://api.example.com" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("prefers marketplace public url", func(t *testing.T) {
		t.Parallel()
		cfg := &Config{
			PublicAPIURL:         "https://api.example.com",
			MarketplacePublicURL: "https://marketplace.example.com/",
		}
		if got := cfg.MarketplacePublicBaseURL(); got != "https://marketplace.example.com" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("is independent of the oidc issuer", func(t *testing.T) {
		t.Parallel()
		cfg := &Config{PublicAPIURL: "https://api.example.com", OIDCIssuerURL: "https://oidc.example.com/"}
		if got := cfg.MarketplacePublicBaseURL(); got != "https://api.example.com" {
			t.Fatalf("got %q", got)
		}
		if got := cfg.OIDCIssuerBaseURL(); got != "https://oidc.example.com" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("nil config", func(t *testing.T) {
		t.Parallel()
		var cfg *Config
		if cfg.MarketplacePublicBaseURL() != "" || cfg.OIDCIssuerBaseURL() != "" {
			t.Fatal("expected empty URLs")
		}
	})
}

func TestValidatePublicOrigin(t *testing.T) {
	t.Parallel()
	for raw, valid := range map[string]bool{
		"":                                 true,
		"https://oidc.example.com":         true,
		"https://oidc.example.com/":        true,
		"https://oidc.example.com:8443":    true,
		"oidc.example.com":                 false,
		"http://oidc.example.com":          false,
		"https://":                         false,
		"https://api.example.com/oidc":     false,
		"https://oidc.example.com?x=1":     false,
		"https://oidc.example.com#x":       false,
		"https://user:pw@oidc.example.com": false,
	} {
		if err := validatePublicOrigin("oidc_issuer_url", raw); (err == nil) != valid {
			t.Errorf("%q: valid=%v, err=%v", raw, valid, err)
		}
	}
}
