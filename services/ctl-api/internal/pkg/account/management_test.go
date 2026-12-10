package account_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type managementCase struct {
	operation permissions.OperationID
	grants    bool
	mutate    func(context.Context, *account.Client) error
}

func (s *DeleteServiceAccountTestSuite) managementCases(ctx context.Context, orgID string) map[string]managementCase {
	t := s.T()
	client := s.deps.Client
	member := s.deps.Seeder.CreateAccount(ctx, t)
	require.NoError(t, client.AddOrgRole(ctx, orgID, member.ID, app.RoleTypeOrgReadOnly))
	serviceAccount, err := client.CreateOrgServiceAccount(ctx, orgID, domains.NewAccountID(), "acme target", app.RoleTypeOrgReadOnly)
	require.NoError(t, err)
	creatorID, err := cctx.AccountIDFromContext(ctx)
	require.NoError(t, err)
	policy := app.OIDCTrustPolicy{OrgID: orgID, CreatedByID: creatorID, Name: "acme policy", Enabled: true, IssuerURL: "https://idp.example.com",
		Audience: "nuon", ClaimConditions: map[string]string{"sub": "acme"}, Role: string(app.RoleTypeOrgReadOnly), TokenDurationSeconds: 3600}
	require.NoError(t, client.CreateTrustPolicy(ctx, &policy))
	require.NoError(t, s.deps.DB.Where(app.OIDCTrustPolicy{ID: policy.ID}).Take(&policy).Error)
	return map[string]managementCase{
		"service account create": {permissions.ServiceAccountCreate, true, func(ctx context.Context, c *account.Client) error {
			_, err := c.CreateCustomerServiceAccount(ctx, orgID, domains.NewAccountID(), "acme", app.RoleTypeOrgAdmin)
			return err
		}},
		"service account role": {permissions.ServiceAccountRoleUpdate, true, func(ctx context.Context, c *account.Client) error {
			return c.SetCustomerOrgRole(ctx, orgID, serviceAccount.ID, app.RoleTypeOrgAdmin)
		}},
		"member role": {permissions.OrgMemberRoleUpdate, true, func(ctx context.Context, c *account.Client) error {
			return c.SetCustomerOrgRole(ctx, orgID, member.ID, app.RoleTypeOrgAdmin)
		}},
		"member add": {permissions.OrgMemberAdd, true, func(ctx context.Context, c *account.Client) error {
			return c.AddCustomerOrgRole(ctx, orgID, member.ID, app.RoleTypeOrgAdmin)
		}},
		"member remove": {permissions.OrgMemberRemove, false, func(ctx context.Context, c *account.Client) error {
			return c.RemoveCustomerOrgAccess(ctx, orgID, member.ID, false)
		}},
		"service account remove": {permissions.ServiceAccountDelete, false, func(ctx context.Context, c *account.Client) error {
			return c.RemoveCustomerOrgAccess(ctx, orgID, serviceAccount.ID, true)
		}},
		"invite": {permissions.OrgInviteCreate, true, func(ctx context.Context, c *account.Client) error {
			return c.CreateOrgInvite(ctx, &app.OrgInvite{OrgID: orgID, Email: domains.NewAccountID() + "@example.com", Status: app.OrgInviteStatusPending, RoleType: app.RoleTypeOrgAdmin})
		}},
		"dedicated token": {permissions.TokenCreate, true, func(ctx context.Context, c *account.Client) error {
			callerID, _ := cctx.AccountIDFromContext(ctx)
			_, err := c.CreateDedicatedStaticToken(ctx, account.StaticTokenRequest{OrgID: orgID, CreatedByID: callerID, Name: "acme", Role: app.RoleTypeOrgAdmin, Duration: time.Hour})
			return err
		}},
		"trust policy create": {permissions.TrustPolicyCreate, true, func(ctx context.Context, c *account.Client) error {
			callerID, _ := cctx.AccountIDFromContext(ctx)
			return c.CreateTrustPolicy(ctx, &app.OIDCTrustPolicy{OrgID: orgID, CreatedByID: callerID, Name: "acme new policy", Enabled: true,
				IssuerURL: "https://idp.example.com", Audience: "nuon", ClaimConditions: map[string]string{"sub": "acme"}, Role: string(app.RoleTypeOrgAdmin), TokenDurationSeconds: 3600})
		}},
		"trust policy update": {permissions.TrustPolicyUpdate, true, func(ctx context.Context, c *account.Client) error {
			updated := policy
			updated.Role = string(app.RoleTypeOrgAdmin)
			return c.UpdateTrustPolicy(ctx, &updated)
		}},
		"trust policy subject update": {permissions.TrustPolicyUpdate, true, func(ctx context.Context, c *account.Client) error {
			updated := policy
			updated.ClaimConditions = map[string]string{"sub": "other"}
			return c.UpdateTrustPolicy(ctx, &updated)
		}},
		"trust policy delete": {permissions.TrustPolicyDelete, false, func(ctx context.Context, c *account.Client) error {
			return c.DeleteTrustPolicy(ctx, orgID, policy.ID)
		}},
	}
}

func managementSnapshot(t *testing.T, db *gorm.DB) map[string]any {
	t.Helper()
	var accounts []app.Account
	var bindings []app.RoleBinding
	var invites []app.OrgInvite
	var tokens []app.Token
	var policies []app.OIDCTrustPolicy
	for _, model := range []any{&accounts, &bindings, &invites, &tokens, &policies} {
		require.NoError(t, db.Unscoped().Order("id").Find(model).Error)
	}
	return map[string]any{"accounts": accounts, "bindings": bindings, "invites": invites, "tokens": tokens, "policies": policies}
}

func (s *DeleteServiceAccountTestSuite) TestManagementGrantContainment() {
	ctx, admin := s.deps.Seeder.EnsureAccount(context.Background(), s.T())
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, s.T())
	require.NoError(s.T(), authz.New(authz.Params{DB: s.deps.DB}).EnsureStandardRoles(ctx, org.ID))
	require.NoError(s.T(), s.deps.Client.AddOrgRole(ctx, org.ID, admin.ID, app.RoleTypeOrgAdmin))
	for name, tc := range s.managementCases(ctx, org.ID) {
		for authority, managementOnly := range map[string]bool{"no authority": false, "management only": true} {
			if managementOnly && !tc.grants {
				continue
			}
			s.Run(name+"/"+authority, func() {
				t := s.T()
				caller := s.deps.Seeder.CreateAccount(ctx, t)
				if managementOnly {
					role := app.RoleDefinition{OrgID: org.ID, Title: "Acme manager", Description: "Management only",
						Permissions: []permissions.PermissionRef{tc.operation.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
					require.NoError(t, s.deps.DB.WithContext(ctx).Create(&role).Error)
					require.NoError(t, s.deps.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount,
						PrincipalID: caller.ID, RoleID: role.ID, ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceCustomer}).Error)
				}
				before := managementSnapshot(t, s.deps.DB)
				err := tc.mutate(cctx.SetAccountContext(ctx, caller), s.deps.Client)
				var denied stderr.ErrAuthorization
				var accessDenied account.AccessError
				if !errors.As(err, &accessDenied) || accessDenied.Status != http.StatusForbidden {
					require.ErrorAs(t, err, &denied)
				}
				require.Equal(t, before, managementSnapshot(t, s.deps.DB))
			})
		}
	}
}

func (s *DeleteServiceAccountTestSuite) TestManagementMissingTargets() {
	ctx, admin := s.deps.Seeder.EnsureAccount(context.Background(), s.T())
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, s.T())
	require.NoError(s.T(), authz.New(authz.Params{DB: s.deps.DB}).EnsureStandardRoles(ctx, org.ID))
	require.NoError(s.T(), s.deps.Client.AddOrgRole(ctx, org.ID, admin.ID, app.RoleTypeOrgAdmin))
	member := s.deps.Seeder.CreateAccount(ctx, s.T())
	for name, mutate := range map[string]func() error{
		"missing account": func() error {
			return s.deps.Client.SetCustomerOrgRole(ctx, org.ID, domains.NewAccountID(), app.RoleTypeOrgReadOnly)
		},
		"missing membership update": func() error {
			return s.deps.Client.SetCustomerOrgRole(ctx, org.ID, member.ID, app.RoleTypeOrgReadOnly)
		},
		"missing membership removal": func() error {
			return s.deps.Client.RemoveCustomerOrgAccess(ctx, org.ID, member.ID, false)
		},
		"missing token target": func() error {
			_, err := s.deps.Client.IssueCustomerStaticToken(ctx, account.StaticTokenRequest{OrgID: org.ID, AccountID: domains.NewAccountID()})
			return err
		},
		"non-service token target": func() error {
			_, err := s.deps.Client.IssueCustomerStaticToken(ctx, account.StaticTokenRequest{OrgID: org.ID, AccountID: member.ID})
			return err
		},
	} {
		s.Run(name, func() {
			before := managementSnapshot(s.T(), s.deps.DB)
			var missing stderr.ErrNotFound
			require.ErrorAs(s.T(), mutate(), &missing)
			require.Equal(s.T(), before, managementSnapshot(s.T(), s.deps.DB))
		})
	}
}

func (s *DeleteServiceAccountTestSuite) TestManagementSerializesCallerDemotion() {
	ctx, admin := s.deps.Seeder.EnsureAccount(context.Background(), s.T())
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, s.T())
	require.NoError(s.T(), authz.New(authz.Params{DB: s.deps.DB}).EnsureStandardRoles(ctx, org.ID))
	require.NoError(s.T(), s.deps.Client.AddOrgRole(ctx, org.ID, admin.ID, app.RoleTypeOrgAdmin))
	for name, tc := range s.managementCases(ctx, org.ID) {
		s.Run(name, func() {
			t := s.T()
			caller := s.deps.Seeder.CreateAccount(ctx, t)
			require.NoError(t, s.deps.Client.AddOrgRole(ctx, org.ID, caller.ID, app.RoleTypeOrgAdmin))
			callerCtx := cctx.SetAccountContext(ctx, caller)
			demotion := s.deps.DB.WithContext(ctx).Begin()
			require.NoError(t, demotion.Error)
			defer demotion.Rollback()
			require.NoError(t, demotion.Clauses(clause.Locking{Strength: "UPDATE"}).Where(app.Org{ID: org.ID}).Take(&app.Org{}).Error)
			require.NoError(t, account.New(account.Params{DB: demotion}).SetOrgRole(ctx, org.ID, caller.ID, app.RoleTypeOrgReadOnly))
			worker := s.deps.DB.WithContext(callerCtx).Begin()
			require.NoError(t, worker.Error)
			defer worker.Rollback()
			var pid int
			require.NoError(t, worker.Raw("SELECT pg_backend_pid()").Scan(&pid).Error)
			result := make(chan error, 1)
			go func() { result <- tc.mutate(callerCtx, account.New(account.Params{DB: worker})) }()
			require.Eventually(t, func() bool {
				var blocked bool
				return s.deps.DB.Raw("SELECT cardinality(pg_blocking_pids(?)) > 0", pid).Scan(&blocked).Error == nil && blocked
			}, 5*time.Second, 10*time.Millisecond)
			require.NoError(t, demotion.Commit().Error)
			before := managementSnapshot(t, s.deps.DB)
			select {
			case err := <-result:
				var denied stderr.ErrAuthorization
				require.ErrorAs(t, err, &denied)
			case <-time.After(5 * time.Second):
				t.Fatal("management operation did not finish after demotion committed")
			}
			require.NoError(t, worker.Commit().Error)
			require.Equal(t, before, managementSnapshot(t, s.deps.DB))
		})
	}
}
