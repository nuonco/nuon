package activities_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/apps/signals/branches/activities"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

// A successful AWS render must be uploadable and downloadable: with no bucket or
// no base URL the activity would succeed with no template_url.
func TestCheckAppStackTemplateStorage(t *testing.T) {
	tests := []struct {
		name    string
		bucket  string
		baseURL string
		wantErr bool
	}{
		{name: "both set", bucket: "b", baseURL: "https://x.example.com", wantErr: false},
		{name: "empty bucket", bucket: "", baseURL: "https://x.example.com", wantErr: true},
		{name: "empty base url", bucket: "b", baseURL: "", wantErr: true},
		{name: "both empty", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := activities.CheckAppStackTemplateStorage(tt.bucket, tt.baseURL)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

type ensureAppStackTemplateSuite struct {
	tests.BaseDBTestSuite

	app  *fxtest.App
	deps struct {
		fx.In

		DB     *gorm.DB `name:"psql"`
		Seeder *testseed.Seeder
	}
}

func TestEnsureAppStackTemplateSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}
	suite.Run(t, new(ensureAppStackTemplateSuite))
}

func (s *ensureAppStackTemplateSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	s.app = fxtest.New(s.T(), append(tests.CtlApiFXOptions(s.T()), fx.Populate(&s.deps))...)
	s.app.RequireStart()
	s.SetDB(s.deps.DB)
}

func (s *ensureAppStackTemplateSuite) TearDownSuite() { s.app.RequireStop() }

// TestRetryDoesNotDuplicate verifies that calling ensure twice for the same
// (app_config_id, app_branch_run_id), as a Temporal retry does, leaves one row and
// returns the same ID.
func (s *ensureAppStackTemplateSuite) TestRetryDoesNotDuplicate() {
	ctx := context.Background()
	ctx, acc := s.deps.Seeder.EnsureAccount(ctx, s.T())
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, s.T())
	a := s.deps.Seeder.CreateApp(ctx, s.T())
	db := s.deps.DB

	cfg := &app.AppConfig{OrgID: org.ID, AppID: a.ID, Status: app.AppConfigStatusActive, StatusDescription: "test"}
	require.NoError(s.T(), db.WithContext(ctx).Create(cfg).Error)
	branch := &app.AppBranch{ID: domains.NewAppBranchID(), OrgID: org.ID, AppID: a.ID, CreatedByID: acc.ID, Name: "main", ManagedBy: app.AppBranchManagedByManually}
	require.NoError(s.T(), db.WithContext(ctx).Create(branch).Error)
	bc := &app.AppBranchConfig{ID: domains.NewAppBranchConfigID(), OrgID: org.ID, AppBranchID: branch.ID, CreatedByID: acc.ID}
	require.NoError(s.T(), db.WithContext(ctx).Create(bc).Error)
	run := &app.AppBranchRun{ID: domains.NewAppBranchRunID(), OrgID: org.ID, AppBranchID: branch.ID, AppBranchConfigID: bc.ID, CreatedByID: acc.ID, Status: "pending", RunType: app.AppBranchRunTypeManual, AppConfigID: cfg.ID}
	require.NoError(s.T(), db.WithContext(ctx).Create(run).Error)

	newTmpl := func() *app.AppStackTemplate {
		return &app.AppStackTemplate{
			AppID: a.ID, AppConfigID: cfg.ID, AppBranchRunID: run.ID,
			Platform: app.CloudPlatformAWS,
			Status:   app.NewCompositeStatus(ctx, app.StatusSuccess),
			Checksum: "abc",
		}
	}

	first, err := activities.EnsureAppStackTemplate(ctx, db, newTmpl())
	require.NoError(s.T(), err)
	second, err := activities.EnsureAppStackTemplate(ctx, db, newTmpl())
	require.NoError(s.T(), err)

	require.Equal(s.T(), first.ID, second.ID)

	var n int64
	require.NoError(s.T(), db.WithContext(ctx).Model(&app.AppStackTemplate{}).
		Where("app_config_id = ? AND app_branch_run_id = ?", cfg.ID, run.ID).Count(&n).Error)
	require.EqualValues(s.T(), 1, n)
}
