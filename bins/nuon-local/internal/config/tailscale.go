package config

import (
	"encoding/json"
	"net"
	"os/exec"
	"strings"
)

// TailscaleTunnels holds public Funnel URLs detected from `tailscale funnel status --json`.
type TailscaleTunnels struct {
	PublicAPIURL string
	RunnerAPIURL string
	RegistryURL  string
}

// tunnelsFromBase returns the URLs served by the proxy service when a tunnel at
// base forwards to it.
func tunnelsFromBase(base string) TailscaleTunnels {
	base = strings.TrimRight(base, "/")
	return TailscaleTunnels{
		PublicAPIURL: base + "/api",
		RunnerAPIURL: base + "/runner",
		RegistryURL:  base,
	}
}

type funnelStatus struct {
	Web map[string]struct {
		Handlers map[string]struct {
			Proxy string `json:"Proxy"`
		} `json:"Handlers"`
	} `json:"Web"`
	AllowFunnel map[string]bool `json:"AllowFunnel"`
}

// DetectTailscaleTunnels queries the local tailscale CLI for active Funnel
// routes pointing at the proxy (8100), or at ctl-api (8081), the runner API
// (8083) and the registry (8094). Returns false
// when tailscale is not installed or Funnel is not enabled.
func DetectTailscaleTunnels() (TailscaleTunnels, bool) {
	out, err := exec.Command("tailscale", "funnel", "status", "--json").Output()
	if err != nil {
		return TailscaleTunnels{}, false
	}
	return parseFunnelStatusForHost(out, tailscaleHost())
}

// tailscaleHost returns this machine's current tailnet hostname. Funnel status
// also lists hostnames the machine used before it was renamed.
func tailscaleHost() string {
	out, err := exec.Command("tailscale", "status", "--json").Output()
	if err != nil {
		return ""
	}
	var st struct {
		Self struct {
			DNSName string `json:"DNSName"`
		} `json:"Self"`
	}
	if err := json.Unmarshal(out, &st); err != nil {
		return ""
	}
	return strings.TrimSuffix(st.Self.DNSName, ".")
}

func parseTailscaleFunnelStatus(raw []byte) (TailscaleTunnels, bool) {
	return parseFunnelStatusForHost(raw, "")
}

func parseFunnelStatusForHost(raw []byte, host string) (TailscaleTunnels, bool) {
	var st funnelStatus
	if err := json.Unmarshal(raw, &st); err != nil {
		return TailscaleTunnels{}, false
	}

	var t TailscaleTunnels
	for hostPort, allowed := range st.AllowFunnel {
		if !allowed {
			continue
		}
		if h, _, err := net.SplitHostPort(hostPort); host != "" && err == nil && h != host {
			continue
		}
		web, ok := st.Web[hostPort]
		if !ok {
			continue
		}
		base := "https://" + stripDefaultHTTPSPort(hostPort)
		for path, h := range web.Handlers {
			p := strings.TrimRight(path, "/")
			switch {
			case strings.Contains(h.Proxy, ":8100") && p == "":
				return tunnelsFromBase(base), true
			case strings.Contains(h.Proxy, ":8094") && p == "/v2":
				t.RegistryURL = base
			case strings.Contains(h.Proxy, ":8083"):
				t.RunnerAPIURL = base + p
			case strings.Contains(h.Proxy, ":8081"):
				t.PublicAPIURL = base + p
			}
		}
	}

	return t, t.RunnerAPIURL != "" || t.PublicAPIURL != ""
}

func stripDefaultHTTPSPort(hostPort string) string {
	host, port, err := net.SplitHostPort(hostPort)
	if err != nil {
		return hostPort
	}
	if port == "443" {
		return host
	}
	return hostPort
}
