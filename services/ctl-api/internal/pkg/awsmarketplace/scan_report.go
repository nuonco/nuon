package awsmarketplace

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/nuonco/nuon/pkg/publicnet"
)

const (
	ScanErrorCode       = "SCAN_ERROR"
	maxScanReportBytes  = 1 << 20
	scanReportHostShape = ".cloudfront.net"
)

var scanReportItemSplit = regexp.MustCompile(`(?m)^## Item \d+\s*$`)

type ScanFinding struct {
	Message    string
	LogicalIDs []string
}

// ScanReportURL returns the report URL AWS puts in a SCAN_ERROR message, or ""
// when the message is not a report link AWS would serve.
func ScanReportURL(code, message string) string {
	if code != ScanErrorCode {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(message))
	if err != nil || !validScanReportURL(u) {
		return ""
	}
	return u.String()
}

func validScanReportURL(u *url.URL) bool {
	host := u.Hostname()
	return u.Scheme == "https" &&
		u.User == nil &&
		u.Port() == "" &&
		len(host) > len(scanReportHostShape) &&
		strings.HasSuffix(host, scanReportHostShape)
}

func checkScanReportRedirect(target *url.URL) error {
	if !validScanReportURL(target) {
		return fmt.Errorf("refusing scan report redirect to %q", target.Redacted())
	}
	return nil
}

func FetchScanReport(ctx context.Context, client *http.Client, reportURL string) (string, error) {
	if ScanReportURL(ScanErrorCode, reportURL) == "" {
		return "", fmt.Errorf("refusing to fetch scan report from %q", reportURL)
	}
	if client == nil {
		client = publicnet.NewHTTPClient()
		client.Timeout = 15 * time.Second
	}
	ctx = publicnet.WithRedirectCheck(ctx, checkScanReportRedirect)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reportURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("unable to fetch scan report: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("scan report returned %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxScanReportBytes+1))
	if err != nil {
		return "", fmt.Errorf("unable to read scan report: %w", err)
	}
	if len(body) > maxScanReportBytes {
		return "", fmt.Errorf("scan report is larger than %d bytes", maxScanReportBytes)
	}
	return string(body), nil
}

func ParseScanReport(report string) []ScanFinding {
	var out []ScanFinding
	for _, section := range scanReportItemSplit.Split(report, -1)[1:] {
		var finding ScanFinding
		var lines []string
		for _, line := range strings.Split(section, "\n") {
			trimmed := strings.TrimSpace(line)
			switch {
			case strings.HasPrefix(trimmed, "Logical IDs:"):
				for _, id := range strings.Split(strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(trimmed, "Logical IDs:")), "."), ",") {
					if id = strings.TrimSpace(id); id != "" {
						finding.LogicalIDs = append(finding.LogicalIDs, id)
					}
				}
			case strings.HasPrefix(trimmed, "Target Template:"), strings.Trim(trimmed, "-") == "" && trimmed != "":
			default:
				lines = append(lines, trimmed)
			}
		}
		finding.Message = strings.TrimSpace(collapseBlankLines(lines))
		if finding.Message != "" {
			out = append(out, finding)
		}
	}
	return out
}

func collapseBlankLines(lines []string) string {
	var b strings.Builder
	blank := false
	for _, l := range lines {
		if l == "" {
			blank = true
			continue
		}
		if b.Len() > 0 {
			if blank {
				b.WriteString("\n\n")
			} else {
				b.WriteString("\n")
			}
		}
		blank = false
		b.WriteString(l)
	}
	return b.String()
}
