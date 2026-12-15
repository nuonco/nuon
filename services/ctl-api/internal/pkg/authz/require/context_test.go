package require

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx/keys"
)

func TestOrg(t *testing.T) {
	_, err := Org(context.Background())
	assert.Error(t, err)

	ctx := context.WithValue(context.Background(), keys.OrgIDCtxKey, "org_abc")
	orgID, err := Org(ctx)
	require.NoError(t, err)
	assert.Equal(t, "org_abc", orgID)
}
