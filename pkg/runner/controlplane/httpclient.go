package controlplane

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/nuonco/nuon/sdks/nuon-runner-go/models"
)

const (
	httpClientAttempts = 3
	httpClientBackoff  = 2 * time.Second
	maxErrorBodyBytes  = 2048
)

// HTTPClient implements Client against the runner API's control-plane job
// routes, authenticated with the job's own token. It serves exactly one job.
type HTTPClient struct {
	baseURL string
	token   string
	orgID   string
	jobID   string
	http    *http.Client
}

var _ Client = (*HTTPClient)(nil)

func NewHTTPClient(baseURL, token, orgID, jobID string) (*HTTPClient, error) {
	if baseURL == "" || token == "" || orgID == "" || jobID == "" {
		return nil, errors.New("runner API URL, job token, org ID and job ID are required")
	}
	return &HTTPClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		orgID:   orgID,
		jobID:   jobID,
		http:    &http.Client{Timeout: 2 * time.Minute},
	}, nil
}

func (c *HTTPClient) GetJob(ctx context.Context, jobID string) (*models.AppRunnerJob, error) {
	var job models.AppRunnerJob
	if err := c.do(ctx, http.MethodGet, RouteJob, jobID, "", nil, &job, true); err != nil {
		return nil, err
	}
	return &job, nil
}

func (c *HTTPClient) GetJobPlanJSON(ctx context.Context, jobID string) (string, error) {
	var resp PlanJSONResponse
	if err := c.do(ctx, http.MethodGet, RoutePlan, jobID, "", nil, &resp, true); err != nil {
		return "", err
	}
	return resp.PlanJSON, nil
}

func (c *HTTPClient) GetJobCompositePlan(ctx context.Context, jobID string) (*models.PlantypesCompositePlan, error) {
	var plan models.PlantypesCompositePlan
	if err := c.do(ctx, http.MethodGet, RouteCompositePlan, jobID, "", nil, &plan, true); err != nil {
		return nil, err
	}
	return &plan, nil
}

func (c *HTTPClient) UpdateJobExecution(ctx context.Context, jobID, executionID string, req *models.ServiceUpdateRunnerJobExecutionRequest) (*models.AppRunnerJobExecution, error) {
	var execution models.AppRunnerJobExecution
	if err := c.do(ctx, http.MethodPatch, RouteExecution, jobID, executionID, req, &execution, true); err != nil {
		return nil, err
	}
	return &execution, nil
}

func (c *HTTPClient) CreateJobExecutionResult(ctx context.Context, jobID, executionID string, req *models.ServiceCreateRunnerJobExecutionResultRequest) (*models.AppRunnerJobExecutionResult, error) {
	var result models.AppRunnerJobExecutionResult
	if err := c.do(ctx, http.MethodPost, RouteExecutionResult, jobID, executionID, req, &result, false); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *HTTPClient) CreateJobExecutionOutputs(ctx context.Context, jobID, executionID string, req *models.ServiceCreateRunnerJobExecutionOutputsRequest) (*models.AppRunnerJobExecutionOutputs, error) {
	var outputs models.AppRunnerJobExecutionOutputs
	if err := c.do(ctx, http.MethodPost, RouteExecutionOutputs, jobID, executionID, req, &outputs, false); err != nil {
		return nil, err
	}
	return &outputs, nil
}

func (c *HTTPClient) CreateJobRegistryCredentials(ctx context.Context, jobID string) (*models.ServiceCreateRunnerJobRegistryCredentialsResponse, error) {
	var cred models.ServiceCreateRunnerJobRegistryCredentialsResponse
	if err := c.do(ctx, http.MethodPost, RouteRegistryCredentials, jobID, "", nil, &cred, true); err != nil {
		return nil, err
	}
	return &cred, nil
}

func (c *HTTPClient) WriteControlPlaneLogs(ctx context.Context, _ string, records []OTELLogRecord) error {
	return c.do(ctx, http.MethodPost, RouteLogs, c.jobID, "", WriteLogsRequest{Records: records}, nil, true)
}

func (c *HTTPClient) WriteControlPlaneTraces(ctx context.Context, _ string, records []OTELTraceRecord) error {
	return c.do(ctx, http.MethodPost, RouteTraces, c.jobID, "", WriteTracesRequest{Records: records}, nil, true)
}

// do retries only requests that are safe to repeat; a retried result or
// outputs POST could record the execution twice.
func (c *HTTPClient) do(ctx context.Context, method, route, jobID, executionID string, body, out any, retry bool) error {
	if jobID != c.jobID {
		return fmt.Errorf("client serves job %s, not %s", c.jobID, jobID)
	}
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return fmt.Errorf("unable to encode %s request: %w", route, err)
		}
	}

	attempts := 1
	if retry {
		attempts = httpClientAttempts
	}
	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		if attempt > 1 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(httpClientBackoff * time.Duration(attempt-1)):
			}
		}
		retryable, err := c.once(ctx, method, RoutePath(route, jobID, executionID), payload, out)
		if err == nil {
			return nil
		}
		lastErr = err
		if !retryable || ctx.Err() != nil {
			break
		}
	}
	return lastErr
}

func (c *HTTPClient) once(ctx context.Context, method, path string, payload []byte, out any) (bool, error) {
	var reqBody io.Reader
	if payload != nil {
		reqBody = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reqBody)
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("X-Nuon-Org-ID", c.orgID)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return true, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		return retryable, fmt.Errorf("%s %s: status %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		return false, nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return false, fmt.Errorf("%s %s: unable to decode response: %w", method, path, err)
	}
	return false, nil
}
