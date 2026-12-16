package awsmarketplace

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/publicnet"
)

const scanReportFixture = `
-------------------------

## Item 1

In the IAM policy, the following WRITE action(s) support resource-level permissions. You must narrow the scope of the following action(s) by specifying resources and/or adding condition keys:

For each following action: ec2:DeleteVolume, ec2:TerminateInstances, please see this IAM documentation for available resources and condition keys: https://docs.aws.amazon.com/service-authorization/latest/reference/list_amazonec2.html

Target Template: https://acme-pkg.s3.us-east-1.amazonaws.com/pkg/abc/template.json. 
Logical IDs: Admin. 


-------------------------

## Item 2

In the IAM managed policy, the following WRITE action(s) support resource-level permissions.

Target Template: https://acme-pkg.s3.us-east-1.amazonaws.com/pkg/abc/template.json. 
Logical IDs: WorkloadPermissionBoundary, RunnerPhoneHomeRole. 
`

func TestParseScanReport(t *testing.T) {
	got := ParseScanReport(scanReportFixture)
	require.Len(t, got, 2)
	assert.Equal(t, []string{"Admin"}, got[0].LogicalIDs)
	assert.Contains(t, got[0].Message, "ec2:DeleteVolume, ec2:TerminateInstances")
	assert.Contains(t, got[0].Message, "You must narrow the scope")
	assert.NotContains(t, got[0].Message, "Target Template")
	assert.NotContains(t, got[0].Message, "----")
	assert.Equal(t, []string{"WorkloadPermissionBoundary", "RunnerPhoneHomeRole"}, got[1].LogicalIDs)
	assert.Equal(t, "In the IAM managed policy, the following WRITE action(s) support resource-level permissions.", got[1].Message)

	assert.Empty(t, ParseScanReport("no items here"))
}

func TestScanReportURL(t *testing.T) {
	assert.Equal(t, "https://d1.cloudfront.net/prod-acme/abc", ScanReportURL(ScanErrorCode, " https://d1.cloudfront.net/prod-acme/abc "))
	assert.Empty(t, ScanReportURL("VALIDATION_ERROR", "https://d1.cloudfront.net/prod-acme/abc"))
	assert.Empty(t, ScanReportURL(ScanErrorCode, "http://d1.cloudfront.net/prod-acme/abc"))
	assert.Empty(t, ScanReportURL(ScanErrorCode, "https://169.254.169.254/latest/meta-data"))
	assert.Empty(t, ScanReportURL(ScanErrorCode, "https://cloudfront.net.example.com/x"))
	assert.Empty(t, ScanReportURL(ScanErrorCode, "template has an invalid parameter"))
	assert.Empty(t, ScanReportURL(ScanErrorCode, "https://.cloudfront.net/x"))
	assert.Empty(t, ScanReportURL(ScanErrorCode, "https://d1.cloudfront.net:8443/x"))
	assert.Empty(t, ScanReportURL(ScanErrorCode, "https://user:pass@d1.cloudfront.net/x"))
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func scanReportTestClient(f roundTripFunc) *http.Client {
	return &http.Client{
		Transport: f,
		CheckRedirect: func(req *http.Request, _ []*http.Request) error {
			return publicnet.CheckRedirectTarget(req)
		},
	}
}

func TestFetchScanReport(t *testing.T) {
	tests := map[string]struct {
		handler roundTripFunc
		want    string
		wantErr string
	}{
		"reads report": {
			handler: func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("report")), Request: r}, nil
			},
			want: "report",
		},
		"errors when larger than the cap": {
			handler: func(r *http.Request) (*http.Response, error) {
				body := strings.Repeat("a", maxScanReportBytes+1)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			},
			wantErr: "larger than",
		},
		"refuses redirect off cloudfront": {
			handler: func(r *http.Request) (*http.Response, error) {
				h := http.Header{}
				h.Set("Location", "http://169.254.169.254/latest/meta-data")
				return &http.Response{StatusCode: http.StatusFound, Header: h, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
			},
			wantErr: "refusing scan report redirect",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := FetchScanReport(context.Background(), scanReportTestClient(tc.handler), "https://d1.cloudfront.net/prod-acme/abc")
			if tc.wantErr != "" {
				assert.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestFetchScanReportRefusesOtherHosts(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(scanReportFixture))
	}))
	defer srv.Close()
	_, err := FetchScanReport(context.Background(), srv.Client(), srv.URL)
	assert.ErrorContains(t, err, "refusing")
}
