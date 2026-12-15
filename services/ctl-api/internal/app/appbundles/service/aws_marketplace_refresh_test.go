package service

import (
	"context"
	"errors"
	"time"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
)

type describeOnlyCatalog struct {
	awsmarketplace.CatalogClient
	changeSet *awsmarketplace.ChangeSet
	err       error
}

func (c *describeOnlyCatalog) DescribeChangeSet(context.Context, string) (*awsmarketplace.ChangeSet, error) {
	return c.changeSet, c.err
}

func (s *AppBundlesServiceTestSuite) TestRefreshMarketplaceChangeSetReleasesClaimOnError() {
	previous := time.Now().Add(-time.Minute).Truncate(time.Microsecond)
	cases := map[string]struct {
		refreshedAt *time.Time
		catalog     *describeOnlyCatalog
		wantErr     bool
		wantStatus  app.AWSMarketplaceChangeSetStatus
	}{
		"never refreshed": {
			catalog:    &describeOnlyCatalog{err: errors.New("throttled")},
			wantErr:    true,
			wantStatus: app.AWSMarketplaceChangeSetStatusApplying,
		},
		"refreshed before": {
			refreshedAt: &previous,
			catalog:     &describeOnlyCatalog{err: errors.New("throttled")},
			wantErr:     true,
			wantStatus:  app.AWSMarketplaceChangeSetStatusApplying,
		},
		"read succeeds": {
			refreshedAt: &previous,
			catalog:     &describeOnlyCatalog{changeSet: &awsmarketplace.ChangeSet{Status: awsmarketplace.ChangeSetSucceeded}},
			wantStatus:  app.AWSMarketplaceChangeSetStatusSucceeded,
		},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			a := s.service.Seeder.CreateApp(s.ctx, s.T())
			cs := &app.AppAWSMarketplaceChangeSet{
				OrgID: s.testOrg.ID, AppID: a.ID, ChangeSetID: "cs-" + a.ID, EntityID: "prod-acme",
				Kind: app.AWSMarketplaceChangeSetKindListingUpdate, Status: app.AWSMarketplaceChangeSetStatusApplying,
				RefreshedAt: tc.refreshedAt,
			}
			s.Require().NoError(s.service.DB.WithContext(s.ctx).Create(cs).Error)

			err := s.service.AppBundlesService.refreshMarketplaceChangeSet(s.ctx, tc.catalog, cs)
			if tc.wantErr {
				s.Error(err)
			} else {
				s.NoError(err)
			}

			var got app.AppAWSMarketplaceChangeSet
			s.Require().NoError(s.service.DB.First(&got, "id = ?", cs.ID).Error)
			s.Equal(tc.wantStatus, got.Status)
			switch {
			case !tc.wantErr:
				s.Require().NotNil(got.RefreshedAt)
				s.True(got.RefreshedAt.After(previous))
			case tc.refreshedAt == nil:
				s.Nil(got.RefreshedAt)
			default:
				s.Require().NotNil(got.RefreshedAt)
				s.True(got.RefreshedAt.Equal(previous), "refreshed_at %s, want %s", got.RefreshedAt, previous)
			}
		})
	}
}
