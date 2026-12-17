package installs

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/bins/cli/internal/config"
	"github.com/nuonco/nuon/sdks/nuon-go"
)

func TestGetLabelsAWSIAMRoleARN(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{
			"id": "ins-acme",
			"name": "acme-prod",
			"aws_account": {
				"region": "us-west-2",
				"iam_role_arn": "arn:aws:iam::123456789012:role/nuon-provision"
			}
		}`)
	}))
	defer server.Close()

	api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org-acme"))
	require.NoError(t, err)
	svc := New(api, &config.Config{OrgID: "org-acme"})

	file, err := os.CreateTemp(t.TempDir(), "stdout")
	require.NoError(t, err)
	prev := os.Stdout
	os.Stdout = file
	runErr := svc.Get(context.Background(), "ins-acme", false)
	os.Stdout = prev
	_, seekErr := file.Seek(0, io.SeekStart)
	require.NoError(t, seekErr)
	out, readErr := io.ReadAll(file)
	require.NoError(t, readErr)
	file.Close()

	require.NoError(t, runErr)
	require.Equal(t, "/v1/installs/ins-acme", gotPath)
	require.Contains(t, string(out), "aws iam role arn")
	require.Contains(t, string(out), "arn:aws:iam::123456789012:role/nuon")
	require.NotContains(t, string(out), "\n  role              ")
}
