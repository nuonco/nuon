package account_test

import (
	"context"
	"sync"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func (s *DeleteServiceAccountTestSuite) TestEnsureAWSMarketplaceIsStablePerOrg() {
	t := s.T()
	ctx := context.Background()

	org := s.deps.Seeder.CreateOrg(ctx, t)
	other := s.deps.Seeder.CreateOrg(ctx, t)

	accounts := make([]*app.Account, 4)
	var wg sync.WaitGroup
	for i := range accounts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			acct, err := s.deps.Client.EnsureAWSMarketplace(ctx, org.ID)
			assert.NoError(t, err)
			accounts[i] = acct
		}(i)
	}
	wg.Wait()
	for _, acct := range accounts {
		require.NotNil(t, acct)
		assert.Equal(t, accounts[0].ID, acct.ID)
	}
	assert.Equal(t, app.AccountTypeService, accounts[0].AccountType)
	assert.Equal(t, "AWS Marketplace", accounts[0].Name)

	var bindings []app.ManagedServiceAccount
	require.NoError(t, s.deps.DB.Where(app.ManagedServiceAccount{OrgID: org.ID, Purpose: app.ManagedServiceAccountPurposeAWSMarketplace}).Find(&bindings).Error)
	require.Len(t, bindings, 1)
	assert.Equal(t, org.ID, bindings[0].OwnerID)

	var roleBindings int64
	require.NoError(t, s.deps.DB.Model(&app.RoleBinding{}).Where(app.RoleBinding{PrincipalID: accounts[0].ID}).Count(&roleBindings).Error)
	assert.Zero(t, roleBindings, "the marketplace account must not hold any role")

	otherAcct, err := s.deps.Client.EnsureAWSMarketplace(ctx, other.ID)
	require.NoError(t, err)
	assert.NotEqual(t, accounts[0].ID, otherAcct.ID)
}
