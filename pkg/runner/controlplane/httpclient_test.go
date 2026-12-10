package controlplane

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/sdks/nuon-runner-go/models"
)

func TestHTTPClientSendsJobTokenAndOrg(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer job-token", r.Header.Get("Authorization"))
		require.Equal(t, "org_1", r.Header.Get("X-Nuon-Org-ID"))
		require.Equal(t, "/v1/control-plane-jobs/job_1", r.URL.Path)
		_, _ = w.Write([]byte(`{"id":"job_1"}`))
	}))
	defer srv.Close()

	client, err := NewHTTPClient(srv.URL+"/", "job-token", "org_1", "job_1")
	require.NoError(t, err)
	job, err := client.GetJob(context.Background(), "job_1")
	require.NoError(t, err)
	require.Equal(t, "job_1", job.ID)
}

func TestHTTPClientRefusesOtherJobs(t *testing.T) {
	client, err := NewHTTPClient("http://127.0.0.1:1", "job-token", "org_1", "job_1")
	require.NoError(t, err)
	_, err = client.GetJob(context.Background(), "job_2")
	require.ErrorContains(t, err, "client serves job job_1")
}

func TestHTTPClientRetriesOnlyRepeatableRequests(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	client, err := NewHTTPClient(srv.URL, "job-token", "org_1", "job_1")
	require.NoError(t, err)
	client.backoff = time.Millisecond

	_, err = client.CreateJobExecutionResult(context.Background(), "job_1", "exec_1", &models.ServiceCreateRunnerJobExecutionResultRequest{})
	require.ErrorContains(t, err, "status 502")
	require.EqualValues(t, 1, calls.Load())

	calls.Store(0)
	_, err = client.GetJob(context.Background(), "job_1")
	require.ErrorContains(t, err, "status 502")
	require.EqualValues(t, httpClientAttempts, calls.Load())
}
