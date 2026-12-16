package helpers

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx/keys"
)

func TestQueueOwnerContext(t *testing.T) {
	orgID := "org-queue"
	q := &app.Queue{CreatedByID: "acct-queue", OrgID: &orgID}

	ctx := queueOwnerContext(context.Background(), q)
	require.Equal(t, "acct-queue", keys.CreatedByIDFromContext(ctx))
	require.Equal(t, "org-queue", keys.OrgIDFromContext(ctx))

	caller := cctx.SetOrgIDContext(cctx.SetAccountIDContext(context.Background(), "acct-caller"), "org-caller")
	ctx = queueOwnerContext(caller, q)
	require.Equal(t, "acct-caller", keys.CreatedByIDFromContext(ctx))
	require.Equal(t, "org-caller", keys.OrgIDFromContext(ctx))
}
