package testseed

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// BuildAccount creates an app.Account with fake defaults.
func BuildAccount() *app.Account {
	subjectID := generics.GetFakeObj[string]()
	return &app.Account{
		ID:           domains.NewAccountID(),
		Subject:      subjectID,
		Email:        fmt.Sprintf("%s@test.nuon.co", subjectID),
		AccountType:  app.AccountTypeAuth0,
		UserJourneys: app.UserJourneys{},
	}
}

// CreateAccount builds and persists an account to the database.
func (s *Seeder) CreateAccount(ctx context.Context, t *testing.T) *app.Account {
	acct := BuildAccount()
	res := s.db.WithContext(ctx).Create(acct)
	require.NoError(t, res.Error)
	return acct
}

// CreateServiceAccount persists a service account for the given entity ID, following
// the ServiceAccountEmail convention.
func (s *Seeder) CreateServiceAccount(ctx context.Context, t *testing.T, svcAcctID string) *app.Account {
	acct := BuildAccount()
	acct.Subject = svcAcctID
	acct.Email = account.ServiceAccountEmail(svcAcctID)
	acct.AccountType = app.AccountTypeService
	res := s.db.WithContext(ctx).Create(acct)
	require.NoError(t, res.Error)
	return acct
}

// EnsureAccount creates a test account and sets its ID in the context via cctx.SetAccountIDContext.
func (s *Seeder) EnsureAccount(ctx context.Context, t *testing.T) (context.Context, *app.Account) {
	acct := s.CreateAccount(ctx, t)
	return cctx.SetAccountIDContext(ctx, acct.ID), acct
}

func (s *Seeder) CreateLegacyOrgAdmin(ctx context.Context, t *testing.T, orgID, accountID string) {
	t.Helper()
	s.CreateLegacyRole(ctx, t, orgID, accountID, app.RoleTypeOrgAdmin,
		`{"kind":"bundle","api":"ctl-api","binding_kind":"org","permissions":["org.read","org.write"]}`)
}

func (s *Seeder) CreateLegacyRole(ctx context.Context, t *testing.T, orgID, accountID string, kind app.RoleType, document string) {
	t.Helper()
	db := s.db.WithContext(ctx)
	org := generics.NewNullString(orgID)
	role := app.Role{OrgID: org, RoleType: kind, Version: app.RoleVersionV3, Managed: kind == app.RoleTypeOrgAdmin,
		Policies: []app.Policy{{OrgID: org, Document: []byte(document)}}}
	require.NoError(t, db.Create(&role).Error)
	require.NoError(t, db.Create(&app.AccountRole{OrgID: org, RoleID: role.ID, AccountID: accountID}).Error)
}
