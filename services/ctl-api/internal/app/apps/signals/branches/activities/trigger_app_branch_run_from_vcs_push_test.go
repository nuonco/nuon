package activities

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

func TestPusherAttributionUsesEffectiveMembership(t *testing.T) {
	tests.SkipIfNotIntegration(t)
	var deps struct {
		fx.In
		DB      *gorm.DB `name:"psql"`
		Seeder  *testseed.Seeder
		Account *account.Client
		Authz   *authz.Client
	}
	f := fxtest.New(t, append(tests.CtlApiFXOptions(t), fx.Populate(&deps))...)
	f.RequireStart()
	defer f.RequireStop()
	ctx, fallback := deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := deps.Seeder.EnsureOrg(ctx, t)
	_, other := deps.Seeder.EnsureOrg(ctx, t)
	require.NoError(t, deps.Authz.EnsureStandardRoles(ctx, org.ID))
	require.NoError(t, deps.Authz.EnsureStandardRoles(ctx, other.ID))
	a := &Activities{db: deps.DB, authzClient: deps.Authz, l: zap.NewNop()}
	for name, firstBinding := range map[string]string{
		"first account belongs elsewhere": "other",
		"first account was revoked":       "revoked",
		"first account has no binding":    "none",
	} {
		t.Run(name, func(t *testing.T) {
			accounts := []*app.Account{deps.Seeder.CreateAccount(ctx, t), deps.Seeder.CreateAccount(ctx, t)}
			slices.SortFunc(accounts, func(a, b *app.Account) int { return strings.Compare(a.ID, b.ID) })
			first, member := accounts[0], accounts[1]
			email := member.ID + "@example.com"
			for _, acct := range accounts {
				require.NoError(t, deps.DB.WithContext(ctx).Model(acct).Update("email", email).Error)
			}
			if firstBinding == "other" {
				require.NoError(t, deps.Account.AddOrgRole(ctx, other.ID, first.ID, app.RoleTypeOrgReadOnly))
			} else if firstBinding == "revoked" {
				require.NoError(t, deps.Account.AddOrgRole(ctx, org.ID, first.ID, app.RoleTypeOrgReadOnly))
				require.NoError(t, deps.DB.Where(app.RoleBinding{PrincipalID: first.ID}).Delete(&app.RoleBinding{}).Error)
			}
			require.NoError(t, deps.Account.AddOrgRole(ctx, org.ID, member.ID, app.RoleTypeOrgReadOnly))
			for _, revoked := range []bool{false, true} {
				want := member.ID
				if revoked {
					require.NoError(t, deps.DB.Where(app.RoleBinding{PrincipalID: member.ID}).Delete(&app.RoleBinding{}).Error)
					want = fallback.ID
				}
				got, err := cctx.AccountIDFromContext(a.resolvePusherAccount(ctx, org.ID, []string{strings.ToUpper(email)}, fallback.ID))
				require.NoError(t, err)
				require.Equal(t, want, got)
			}
		})
	}
}
