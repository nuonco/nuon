package listings

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func TestTemplateTitle(t *testing.T) {
	day := time.Date(2026, 12, 16, 23, 30, 0, 0, time.FixedZone("PST", -8*3600))
	assert.Equal(t, "Acme 2026-12-17", TemplateTitle("Acme", day, nil))
	taken := map[string]bool{"Acme 2026-12-17": true, "Acme 2026-12-17.2": true}
	assert.Equal(t, "Acme 2026-12-17.3", TemplateTitle("Acme", day, taken))

	assert.Equal(t, "Acme Payments", TemplateTitleBase("  Acme \n Payments "))
	assert.Equal(t, "Install", TemplateTitleBase(" "))
	assert.Len(t, []rune(TemplateTitleBase(strings.Repeat("a", 80))), templateTitleBaseMax)
}

func TestRevisionStatus(t *testing.T) {
	now := time.Now()
	statuses := map[string]app.AWSMarketplaceChangeSetStatus{
		"cs-ok": app.AWSMarketplaceChangeSetStatusSucceeded, "cs-bad": app.AWSMarketplaceChangeSetStatusFailed,
		"cs-run": app.AWSMarketplaceChangeSetStatusApplying,
	}
	cases := map[string]struct {
		rev  app.AppAWSMarketplaceTemplateRevision
		want app.AWSMarketplaceTemplateRevisionStatus
	}{
		"adopted":          {app.AppAWSMarketplaceTemplateRevision{}, app.AWSMarketplaceTemplateRevisionStatusLive},
		"pending":          {app.AppAWSMarketplaceTemplateRevision{ChangeSetID: "cs-run"}, app.AWSMarketplaceTemplateRevisionStatusPending},
		"applied":          {app.AppAWSMarketplaceTemplateRevision{ChangeSetID: "cs-ok"}, app.AWSMarketplaceTemplateRevisionStatusLive},
		"rejected":         {app.AppAWSMarketplaceTemplateRevision{ChangeSetID: "cs-bad"}, app.AWSMarketplaceTemplateRevisionStatusFailed},
		"seen live":        {app.AppAWSMarketplaceTemplateRevision{ChangeSetID: "cs-run", MarketplaceTemplateURL: "https://x"}, app.AWSMarketplaceTemplateRevisionStatusLive},
		"retiring":         {app.AppAWSMarketplaceTemplateRevision{RetireChangeSetID: "cs-run"}, app.AWSMarketplaceTemplateRevisionStatusRetiring},
		"retire applied":   {app.AppAWSMarketplaceTemplateRevision{RetireChangeSetID: "cs-ok"}, app.AWSMarketplaceTemplateRevisionStatusRetired},
		"retire rejected":  {app.AppAWSMarketplaceTemplateRevision{RetireChangeSetID: "cs-bad"}, app.AWSMarketplaceTemplateRevisionStatusLive},
		"no longer listed": {app.AppAWSMarketplaceTemplateRevision{RetiredAt: &now}, app.AWSMarketplaceTemplateRevisionStatusRetired},
	}
	for name, tc := range cases {
		assert.Equal(t, tc.want, revisionStatus(&tc.rev, statuses), name)
	}
}

func TestResolveInstallTemplate(t *testing.T) {
	revs := []app.AppAWSMarketplaceTemplateRevision{
		{ID: "mtr-new", Status: app.AWSMarketplaceTemplateRevisionStatusLive, Newest: true, KeyPrefix: "pkg/bbbb/", MarketplaceTemplateURL: "https://awsmp-cft.s3.amazonaws.com/new/template.json"},
		{ID: "mtr-failed", Status: app.AWSMarketplaceTemplateRevisionStatusFailed, KeyPrefix: "pkg/aaaa/"},
		{ID: "mtr-old", Status: app.AWSMarketplaceTemplateRevisionStatusLive, KeyPrefix: "pkg/aaaa/", MarketplaceTemplateURL: "https://awsmp-cft.s3.amazonaws.com/old/template.json"},
	}
	assert.Equal(t, "mtr-old", MatchRevision(revs, "old/").ID)
	assert.Equal(t, "mtr-old", MatchRevision(revs, "pkg/aaaa/").ID)
	assert.Nil(t, MatchRevision(revs, "other/"))
	assert.Nil(t, MatchRevision(revs, ""))

	none := ResolveInstallTemplate(revs, nil)
	assert.Equal(t, "mtr-new", none.Latest.ID)
	assert.Nil(t, none.Current)
	assert.Empty(t, none.UpdateURL)

	stack := "arn:aws:cloudformation:eu-west-1:111111111111:stack/nuon-install/0b5e6a70-1d2c-11ef-9c1b-0a1b2c3d4e5f"
	old := ResolveInstallTemplate(revs, &app.InstallAWSMarketplaceTemplate{KeyPrefix: "old/", StackID: stack})
	require.NotNil(t, old.Current)
	assert.Equal(t, "mtr-old", old.Current.ID)
	assert.False(t, old.UpToDate)
	assert.True(t, strings.HasPrefix(old.UpdateURL, "https://eu-west-1.console.aws.amazon.com/cloudformation/home?region=eu-west-1#/stacks/update/template?"))
	assert.Contains(t, old.UpdateURL, "param_MPS3KeyPrefix=new%2F")

	current := ResolveInstallTemplate(revs, &app.InstallAWSMarketplaceTemplate{KeyPrefix: "new/", RevisionID: "mtr-new", StackID: stack})
	assert.True(t, current.UpToDate)
	assert.Empty(t, current.UpdateURL)

	unknown := ResolveInstallTemplate(revs, &app.InstallAWSMarketplaceTemplate{KeyPrefix: "gone/", StackID: "not-an-arn", Region: "us-east-2"})
	assert.Nil(t, unknown.Current)
	assert.False(t, unknown.UpToDate)
	assert.Empty(t, unknown.UpdateURL)

	for name, reported := range map[string]app.InstallAWSMarketplaceTemplate{
		"region disagrees with stack": {KeyPrefix: "old/", StackID: stack, Region: "us-east-1"},
		"host injection in region":    {KeyPrefix: "old/", StackID: stack, Region: "evil.example.com/x?"},
		"host injection in stack":     {KeyPrefix: "old/", StackID: "arn:aws:cloudformation:evil.example.com:111111111111:stack/a/0b5e6a70-1d2c-11ef-9c1b-0a1b2c3d4e5f"},
		"non commercial partition":    {KeyPrefix: "old/", StackID: "arn:aws-us-gov:cloudformation:us-gov-west-1:111111111111:stack/a/0b5e6a70-1d2c-11ef-9c1b-0a1b2c3d4e5f"},
	} {
		got := ResolveInstallTemplate(revs, &reported)
		assert.False(t, got.UpToDate, name)
		assert.Empty(t, got.UpdateURL, name)
	}
}

func TestUnusedRevisions(t *testing.T) {
	revs := []app.AppAWSMarketplaceTemplateRevision{
		{ID: "mtr-5", Status: app.AWSMarketplaceTemplateRevisionStatusLive, Newest: true, SaaSProductID: "prod-acme", MarketplaceTemplateURL: "https://x/5"},
		{ID: "mtr-4", Status: app.AWSMarketplaceTemplateRevisionStatusLive, SaaSProductID: "prod-acme", MarketplaceTemplateURL: "https://x/4"},
		{ID: "mtr-3", Status: app.AWSMarketplaceTemplateRevisionStatusRetiring, SaaSProductID: "prod-acme", MarketplaceTemplateURL: "https://x/3"},
		{ID: "mtr-2", Status: app.AWSMarketplaceTemplateRevisionStatusLive, SaaSProductID: "prod-acme", MarketplaceTemplateURL: "https://x/2", InstallCount: 1},
		{ID: "mtr-1", Status: app.AWSMarketplaceTemplateRevisionStatusLive, SaaSProductID: "prod-other", MarketplaceTemplateURL: "https://x/1"},
		{ID: "mtr-0", Status: app.AWSMarketplaceTemplateRevisionStatusLive, SaaSProductID: "prod-acme", MarketplaceTemplateURL: "https://x/0"},
	}
	ids := func(rs []*app.AppAWSMarketplaceTemplateRevision) []string {
		var out []string
		for _, r := range rs {
			out = append(out, r.ID)
		}
		return out
	}
	assert.Equal(t, []string{"mtr-0"}, ids(unusedRevisions(revs, "prod-acme", 1)))
	assert.Equal(t, []string{"mtr-0", "mtr-4"}, ids(unusedRevisions(revs, "prod-acme", 5)))
}

func TestRequireIDs(t *testing.T) {
	assert.NoError(t, requireIDs(map[string]string{"app ID": "app1"}))
	assert.EqualError(t, requireIDs(map[string]string{"app ID": ""}), "app ID is required")

	_, err := Revisions(context.Background(), nil, "")
	assert.EqualError(t, err, "app ID is required")
	_, _, err = SyncRevisions(context.Background(), nil, RevisionScope{OrgID: "org1", ProductID: "prod-acme"}, nil)
	assert.EqualError(t, err, "app ID is required")
	_, _, err = SyncRevisions(context.Background(), nil, RevisionScope{AppID: "app1", ProductID: "prod-acme"}, nil)
	assert.EqualError(t, err, "org ID is required")
	assert.EqualError(t, CountInstalls(context.Background(), nil, "", "app1", nil), "org ID is required")
	_, err = AppTemplateTitleBase(context.Background(), nil, "")
	assert.EqualError(t, err, "app ID is required")
	assert.EqualError(t, ResolveSubmission(context.Background(), nil, "", "prod-acme", &LatestPackage{}), "app ID is required")
}
