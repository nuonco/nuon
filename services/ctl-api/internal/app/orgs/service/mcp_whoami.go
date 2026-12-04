package service

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	apiPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx/keys"
)

type mcpWhoamiInput struct{}

func (s *service) mcpWhoami(ctx context.Context, _ *mcp.CallToolRequest, _ mcpWhoamiInput) (*mcp.CallToolResult, any, error) {
	acct, err := cctx.AccountFromContext(ctx)
	if err != nil {
		return nil, nil, err
	}

	membershipAccount := *acct
	if err := s.acctClient.LoadMemberships(ctx, &membershipAccount); err != nil {
		return nil, nil, err
	}
	out := map[string]any{
		"account":     map[string]string{"id": acct.ID, "email": acct.Email},
		"org_count":   len(accountOrgs(membershipAccount)),
		"current_org": nil,
	}

	if orgID := keys.OrgIDFromContext(ctx); orgID != "" {
		org, err := s.getOrg(ctx, orgID)
		if err != nil {
			return nil, nil, err
		}
		out["current_org"] = map[string]string{"id": org.ID, "name": org.Name}
	} else {
		out["hint"] = "No org on this request. Org-scoped tools need the X-Nuon-Org-ID header."
	}

	return apiPkg.MCPJSONResult(out)
}
