package generateinstallstackversion

import (
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
)

// sharedTemplateVersion gates the shared Install Stack template path. A
// history recorded before this change replays with workflow.DefaultVersion
// and keeps rendering per-install, since GetVersion returns DefaultVersion
// for a changeID that history never recorded.
const sharedTemplateVersion = "generate-install-stack-version-shared-template-v1"

// resolveSharedAppStackTemplate reports the shared AppStackTemplate this AWS
// install may reuse instead of rendering its own. It returns nil whenever the
// install does not meet every eligibility condition the plan lists -- AWS
// only, the org feature on, an active App Branch connection, a pinned and
// locked app config naming a template with no skip reason, and no structural
// override -- and also whenever an activity needed to decide that returns an
// error: falling back to a per-install render is safer than failing the whole
// signal over an eligibility check.
func resolveSharedAppStackTemplate(ctx workflow.Context, install *app.Install, cfg *app.AppConfig, settings *app.RunnerGroupSettings) *app.AppStackTemplate {
	if cfg.RunnerConfig.Type != app.AppRunnerTypeAWS {
		return nil
	}
	if !cfg.BuildsPinned || !cfg.BuildsLocked || !cfg.StackTemplateID.Valid || cfg.StackTemplateID.String == "" {
		return nil
	}
	if settings != nil && len(settings.AWSTags) > 0 {
		return nil
	}

	// Pure, local check: no activity call, so an install whose config isn't
	// locked, or has no StackTemplateID, or has a structural override never
	// reaches the activities below.
	structural, _, err := app.ClassifyInstallStackOverrides(install)
	if err != nil || structural {
		return nil
	}

	hasFeature, err := activities.AwaitHasOrgFeature(ctx, activities.HasOrgFeatureRequest{
		OrgID:   install.OrgID,
		Feature: string(app.OrgFeatureAppBranchStackTemplates),
	})
	if err != nil || !hasFeature {
		return nil
	}

	connection, err := activities.AwaitGetInstallActiveAppBranchConnection(ctx, activities.GetInstallActiveAppBranchConnectionRequest{
		InstallID: install.ID,
	})
	if err != nil || connection == nil || !connection.Active {
		return nil
	}

	template, err := activities.AwaitGetAppStackTemplateByID(ctx, activities.GetAppStackTemplateByIDRequest{
		ID: cfg.StackTemplateID.String,
	})
	if err != nil || template == nil || template.SkipReason != "" || template.TemplateURL == "" {
		return nil
	}

	return template
}
