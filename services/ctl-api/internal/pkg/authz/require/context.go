package require

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx/keys"
)

// Org returns the org ID from context. Empty org means the caller did not pass
// X-Nuon-Org-ID. Use for non-Gin callers (MCP tool handlers).
func Org(ctx context.Context) (string, error) {
	orgID := keys.OrgIDFromContext(ctx)
	if orgID == "" {
		return "", fmt.Errorf("X-Nuon-Org-ID is required")
	}
	return orgID, nil
}
