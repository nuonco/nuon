package config

import "testing"

func TestParseTailscaleFunnelStatus(t *testing.T) {
	raw := []byte(`{
		"Web": {
			"dev.example.ts.net:443": {
				"Handlers": {
					"/api": {"Proxy": "http://localhost:8081"},
					"/runner": {"Proxy": "http://localhost:8083"}
				}
			}
		},
		"AllowFunnel": {
			"dev.example.ts.net:443": true
		}
	}`)

	got, ok := parseTailscaleFunnelStatus(raw)
	if !ok {
		t.Fatalf("expected funnel tunnels to be detected")
	}
	if got.PublicAPIURL != "https://dev.example.ts.net/api" {
		t.Errorf("PublicAPIURL = %q, want https://dev.example.ts.net/api", got.PublicAPIURL)
	}
	if got.RunnerAPIURL != "https://dev.example.ts.net/runner" {
		t.Errorf("RunnerAPIURL = %q, want https://dev.example.ts.net/runner", got.RunnerAPIURL)
	}
}

func TestParseTailscaleFunnelStatusDisabled(t *testing.T) {
	raw := []byte(`{"Web": {}, "AllowFunnel": {}}`)
	if _, ok := parseTailscaleFunnelStatus(raw); ok {
		t.Fatalf("expected ok=false when no funnel is active")
	}
}
