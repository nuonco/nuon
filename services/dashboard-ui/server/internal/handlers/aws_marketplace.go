package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/dashboard-ui/server/internal"
)

// The listing read calls the AWS Marketplace Catalog API, so it polls slower
// than the other streams.
const sseAWSMarketplaceListingPollInterval = 15 * time.Second

type AWSMarketplaceHandler struct {
	cfg        *internal.Config
	l          *zap.Logger
	httpClient *http.Client
}

func NewAWSMarketplaceHandler(cfg *internal.Config, l *zap.Logger) *AWSMarketplaceHandler {
	return &AWSMarketplaceHandler{cfg: cfg, l: l, httpClient: &http.Client{Timeout: 60 * time.Second}}
}

func (h *AWSMarketplaceHandler) RegisterRoutes(e *gin.Engine) error {
	e.GET("/api/orgs/:orgId/apps/:appId/aws-marketplace/listing/sse", h.StreamListing)
	e.GET("/api/orgs/:orgId/apps/:appId/aws-marketplace/change-sets/sse", h.StreamChangeSets)
	return nil
}

type awsMarketplaceListingStatus struct {
	Status string `json:"status"`
}

func (h *AWSMarketplaceHandler) StreamListing(c *gin.Context) {
	orgID, appID := c.Param("orgId"), c.Param("appId")
	token, ok := sseToken(c)
	if !ok {
		return
	}

	runSSEStream(c, sseStreamConfig{
		ClientErrMsg:         "failed to fetch aws marketplace listing",
		PollInterval:         sseAWSMarketplaceListingPollInterval,
		FinishedPollInterval: sseFinishedPollInterval,
		Log:                  h.l,
		Fetch: func(ctx context.Context) (sseFetchResult, error) {
			data, _, err := h.get(ctx, token, orgID, fmt.Sprintf("/v1/apps/%s/aws-marketplace/listing", url.PathEscape(appID)))
			if err != nil {
				return sseFetchResult{}, err
			}
			var s awsMarketplaceListingStatus
			_ = json.Unmarshal(data, &s)
			return sseFetchResult{
				Events:   []sseEvent{{Name: "aws-marketplace-listing", Data: data, HashData: withoutCheckedAt(data)}},
				Finished: s.Status != "in_progress",
			}, nil
		},
	})
}

func withoutCheckedAt(data []byte) []byte {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil
	}
	delete(fields, "checked_at")
	out, err := json.Marshal(fields)
	if err != nil {
		return nil
	}
	return out
}

func (h *AWSMarketplaceHandler) StreamChangeSets(c *gin.Context) {
	orgID, appID := c.Param("orgId"), c.Param("appId")
	limit, offset := timelineQuery(c)
	token, ok := sseToken(c)
	if !ok {
		return
	}

	q := url.Values{}
	q.Set("limit", strconv.Itoa(limit))
	q.Set("offset", strconv.Itoa(offset))
	path := fmt.Sprintf("/v1/apps/%s/aws-marketplace/change-sets?%s", url.PathEscape(appID), q.Encode())

	runSSEStream(c, sseStreamConfig{
		ClientErrMsg: "failed to fetch aws marketplace change sets",
		PollInterval: sseAWSMarketplaceListingPollInterval,
		Log:          h.l,
		Fetch: timelineFetcher("aws-marketplace-change-sets", func(ctx context.Context) (any, bool, error) {
			data, header, err := h.get(ctx, token, orgID, path)
			if err != nil {
				return nil, false, err
			}
			return json.RawMessage(data), header.Get("X-Nuon-Page-Next") == "true", nil
		}),
	})
}

func (h *AWSMarketplaceHandler) get(ctx context.Context, token, orgID, path string) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.cfg.ServerAPIURL()+path, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Nuon-Org-ID", orgID)

	resp, err := h.httpClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, nil, &awsMarketplaceAPIError{code: resp.StatusCode}
	}
	body, err := io.ReadAll(resp.Body)
	return body, resp.Header, err
}

type awsMarketplaceAPIError struct{ code int }

func (e *awsMarketplaceAPIError) Error() string { return fmt.Sprintf("api returned %d", e.code) }
func (e *awsMarketplaceAPIError) Code() int     { return e.code }
