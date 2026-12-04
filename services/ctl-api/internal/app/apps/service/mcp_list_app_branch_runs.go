package service

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	apiPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

type mcpListAppBranchRunsInput struct {
	App    string `json:"app" jsonschema:"app name or ID"`
	Branch string `json:"branch" jsonschema:"app branch name or ID"`
	Limit  int    `json:"limit,omitempty" jsonschema:"maximum runs to return (default 20, max 100)"`
	Offset int    `json:"offset,omitempty" jsonschema:"skip this many runs; use next_offset from a previous response when has_more is true"`
}

type mcpAppBranchRunHistoryItem struct {
	ID               string                   `json:"id"`
	Status           string                   `json:"status"`
	Succeeded        bool                     `json:"succeeded"`
	AwaitingApproval bool                     `json:"awaiting_approval"`
	RunType          string                   `json:"run_type"`
	Metadata         app.AppBranchRunMetadata `json:"metadata"`
	Preview          bool                     `json:"preview"`
	PlanOnly         bool                     `json:"plan_only"`
	PRNumber         *int                     `json:"pr_number,omitempty"`
	HeadSHA          string                   `json:"head_sha,omitempty"`
	WorkflowID       string                   `json:"workflow_id,omitempty"`
	CreatedAt        string                   `json:"created_at"`
}

type mcpListAppBranchRunsResult struct {
	App        mcpAppRef                    `json:"app"`
	Branch     mcpAppBranchOverview         `json:"branch"`
	Runs       []mcpAppBranchRunHistoryItem `json:"runs"`
	HasMore    bool                         `json:"has_more"`
	Limit      int                          `json:"limit"`
	Offset     int                          `json:"offset"`
	NextOffset int                          `json:"next_offset,omitempty"`
}

func (s *service) mcpListAppBranchRuns(ctx context.Context, _ *mcp.CallToolRequest, in mcpListAppBranchRunsInput) (*mcp.CallToolResult, any, error) {
	orgID, err := require.Org(ctx)
	if err != nil {
		return nil, nil, err
	}
	if in.App == "" {
		return nil, nil, fmt.Errorf("app is required")
	}
	if in.Branch == "" {
		return nil, nil, fmt.Errorf("branch is required")
	}

	limit, offset, err := apiPkg.MCPListPage(in.Limit, in.Offset)
	if err != nil {
		return nil, nil, err
	}

	a, err := s.checkedMCPApp(ctx, permissions.AppBranchRead)
	if err != nil {
		return nil, nil, err
	}
	branch, err := s.findAppBranch(ctx, orgID, a.ID, in.Branch)
	if err != nil {
		return nil, nil, err
	}

	var runs []app.AppBranchRun
	res := s.db.WithContext(ctx).
		Preload("VCSConnectionCommit").
		Preload("Preview").
		Where(app.AppBranchRun{AppBranchID: branch.ID}).
		Scopes(scopes.ExcludeIgnoredPreviewRuns).
		Order("created_at DESC").
		Limit(limit + 1).
		Offset(offset).
		Find(&runs)
	if res.Error != nil {
		return nil, nil, fmt.Errorf("unable to list app branch runs: %w", res.Error)
	}

	runs, hasMore := apiPkg.MCPClipList(runs, limit)

	result := mcpListAppBranchRunsResult{
		App:        mcpAppRef{ID: a.ID, Name: a.Name},
		Branch:     mcpAppBranchOverview{ID: branch.ID, Name: branch.Name, ManagedBy: string(branch.ManagedBy)},
		Runs:       make([]mcpAppBranchRunHistoryItem, 0, len(runs)),
		HasMore:    hasMore,
		Limit:      limit,
		Offset:     offset,
		NextOffset: apiPkg.MCPNextOffset(offset, limit, hasMore),
	}
	for i := range runs {
		run := &runs[i]
		if err := s.markRunAwaitingApproval(ctx, run); err != nil {
			return nil, nil, err
		}
		metadata := run.RunMetadata()
		headSHA := metadata.HeadSHA
		if run.VCSConnectionCommit != nil && run.VCSConnectionCommit.SHA != "" {
			headSHA = run.VCSConnectionCommit.SHA
		}
		workflowID := ""
		if run.WorkflowID != nil {
			workflowID = *run.WorkflowID
		}
		result.Runs = append(result.Runs, mcpAppBranchRunHistoryItem{
			ID:               run.ID,
			Status:           run.Status,
			Succeeded:        run.Status == "success",
			AwaitingApproval: run.AwaitingApproval,
			RunType:          string(run.RunType),
			Metadata:         metadata,
			Preview:          run.IsPreview(),
			PlanOnly:         run.PlanOnly,
			PRNumber:         metadata.PRNumber,
			HeadSHA:          headSHA,
			WorkflowID:       workflowID,
			CreatedAt:        apiPkg.MCPTime(run.CreatedAt),
		})
	}

	return apiPkg.MCPJSONResult(result)
}
