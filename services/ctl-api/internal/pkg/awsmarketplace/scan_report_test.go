package awsmarketplace

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
}

func TestFetchScanReportRefusesOtherHosts(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(scanReportFixture))
	}))
	defer srv.Close()
	_, err := FetchScanReport(context.Background(), srv.Client(), srv.URL)
	assert.ErrorContains(t, err, "refusing")
}
