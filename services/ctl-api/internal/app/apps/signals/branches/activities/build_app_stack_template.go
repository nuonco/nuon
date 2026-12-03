package activities

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/nuonco/nuon/pkg/aws/s3uploader"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installsactivities "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks/shared"
)

// ErrBuildAppStackTemplateNotImplemented is returned until the stack template render,
// create and upload flow is implemented in Phase 3.
var ErrBuildAppStackTemplateNotImplemented = errors.New("BuildAppStackTemplate not implemented")

type BuildAppStackTemplateInput struct {
	RunID       string `json:"run_id" validate:"required"`
	AppConfigID string `json:"app_config_id" validate:"required"`
}

type BuildAppStackTemplateOutput struct {
	StackTemplateID string            `json:"stack_template_id,omitempty"`
	Status          app.Status        `json:"status,omitempty"`
	Platform        app.CloudPlatform `json:"platform,omitempty"`
	SkipReason      string            `json:"skip_reason,omitempty"`
	DownloadURL     string            `json:"download_url,omitempty"`
	Checksum        string            `json:"checksum,omitempty"`
}

// BuildAppStackTemplate renders the shared, parametrized Install Stack template for
// one app version (app config) during an App Branch run, persists an
// app.AppStackTemplate row, and -- for a successful AWS render -- uploads the
// template to the template storage bucket, matching the per-install upload in
// installs/worker/activities/upload_aws_cloudformation_stack_template.go.
//
// @temporal-gen-v2 activity
// @start-to-close-timeout 15m
func (a *Activities) BuildAppStackTemplate(ctx context.Context, input *BuildAppStackTemplateInput) (*BuildAppStackTemplateOutput, error) {
	cfg, err := a.helpers.GetFullAppConfig(ctx, input.AppConfigID, true)
	if err != nil {
		return nil, fmt.Errorf("unable to load app config: %w", err)
	}

	platform := cfg.RunnerConfig.Type.CloudPlatform()

	phoneHomeAuthActive, err := a.features.OrgHasFeature(ctx, cfg.OrgID, app.OrgFeaturePhoneHomeAuth)
	if err != nil {
		return nil, fmt.Errorf("unable to check phone-home auth feature: %w", err)
	}

	var phoneHomeScript []byte
	if platform == app.CloudPlatformAWS && cfg.RunnerConfig.PhoneHomeScriptURL == "" {
		phoneHomeScript, err = installsactivities.FetchPhoneHomeScriptRaw(
			installsactivities.WithPhoneHomeRedirectCheck(ctx, a.cfg.URLPolicy, ""),
			"",
			a.cfg.PhoneHomeScriptURL,
		)
		if err != nil {
			return nil, fmt.Errorf("unable to fetch phone-home script: %w", err)
		}
	}

	result, err := shared.RenderAppStackTemplate(&shared.Input{
		AppConfig:               cfg,
		AppBranchRunID:          input.RunID,
		Platform:                platform,
		Cfg:                     a.cfg,
		PhoneHomeAuthActive:     phoneHomeAuthActive,
		PhoneHomeScript:         string(phoneHomeScript),
		RunnerContainerImageTag: a.cfg.RunnerContainerImageTag,
	})
	if err != nil {
		return nil, fmt.Errorf("unable to render app stack template: %w", err)
	}

	tmpl := &app.AppStackTemplate{
		AppID:          cfg.AppID,
		AppConfigID:    cfg.ID,
		AppBranchRunID: input.RunID,
		Platform:       platform,
	}

	if result.SkipReason != "" {
		tmpl.Status = app.NewCompositeStatus(ctx, app.AppStackTemplateStatusSkipped)
		tmpl.SkipReason = result.SkipReason
	} else {
		tmpl.Status = app.NewCompositeStatus(ctx, app.StatusSuccess)
		tmpl.Contents = result.Contents
		tmpl.Checksum = result.Checksum
		tmpl.TerraformContents = result.TerraformContents
		tmpl.TerraformChecksum = result.TerraformChecksum
		tmpl.Parameters = result.Parameters
	}

	if err := a.db.WithContext(ctx).Create(tmpl).Error; err != nil {
		return nil, fmt.Errorf("unable to persist app stack template: %w", err)
	}

	output := &BuildAppStackTemplateOutput{
		StackTemplateID: tmpl.ID,
		Status:          tmpl.Status.Status,
		Platform:        platform,
		SkipReason:      tmpl.SkipReason,
		Checksum:        tmpl.Checksum,
	}

	if result.SkipReason != "" {
		return output, nil
	}

	bucketKey := fmt.Sprintf("templates/%s.json", tmpl.ID)
	if a.cfg.AWSCloudFormationStackTemplateBucket == "" {
		return output, nil
	}

	uploader, err := s3uploader.NewS3Uploader(a.v,
		s3uploader.WithBucketName(a.cfg.AWSCloudFormationStackTemplateBucket),
		s3uploader.WithCredentials(a.cfg.CFTemplateUploadCreds()),
	)
	if err != nil {
		return nil, fmt.Errorf("unable to create s3 uploader: %w", err)
	}
	if err := uploader.UploadBlob(ctx, result.Contents, bucketKey); err != nil {
		return nil, fmt.Errorf("unable to upload app stack template: %w", err)
	}

	templateURL := bucketKey
	if a.cfg.AWSCloudFormationStackTemplateBaseURL != "" {
		templateURL = strings.TrimSuffix(a.cfg.AWSCloudFormationStackTemplateBaseURL, "/") + "/" + bucketKey
	}

	if err := a.db.WithContext(ctx).Model(&app.AppStackTemplate{}).
		Where(app.AppStackTemplate{ID: tmpl.ID}).
		Updates(map[string]any{
			"storage_bucket_key": bucketKey,
			"template_url":       templateURL,
		}).Error; err != nil {
		return nil, fmt.Errorf("unable to record app stack template upload: %w", err)
	}

	output.DownloadURL = templateURL
	return output, nil
}
