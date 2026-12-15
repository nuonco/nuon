package service

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

func TestActAsMarketplaceAccountSurvivesOffboardedConnectionCreator(t *testing.T) {
	tests.SkipIfNotIntegration(t)

	var deps struct {
		fx.In
		DB     *gorm.DB `name:"psql"`
		Client *account.Client
		Seeder *testseed.Seeder
	}
	fxApp := fxtest.New(t, append(tests.CtlApiFXOptions(t), fx.Populate(&deps))...)
	fxApp.RequireStart()
	defer fxApp.RequireStop()

	ctx := context.Background()
	creatorCtx, creator := deps.Seeder.EnsureAccount(ctx, t)
	org := deps.Seeder.CreateOrg(creatorCtx, t)
	require.NoError(t, deps.DB.Delete(&app.Account{ID: creator.ID}).Error)

	s := &service{db: deps.DB, acctClient: deps.Client, l: zap.NewNop()}
	gctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	gctx.Request = httptest.NewRequest("POST", "/", nil)
	require.NoError(t, s.actAsMarketplaceAccount(gctx, org.ID))

	acct, err := cctx.AccountFromGinContext(gctx)
	require.NoError(t, err)
	require.Equal(t, app.AccountTypeService, acct.AccountType)
	require.NotEqual(t, creator.ID, acct.ID)
	orgID, err := cctx.OrgIDFromContext(gctx)
	require.NoError(t, err)
	require.Equal(t, org.ID, orgID)

	var binding app.ManagedServiceAccount
	require.NoError(t, deps.DB.Where(app.ManagedServiceAccount{AccountID: acct.ID}).Take(&binding).Error)
	require.Equal(t, app.ManagedServiceAccountPurposeAWSMarketplace, binding.Purpose)
	require.Equal(t, org.ID, binding.OrgID)
}
