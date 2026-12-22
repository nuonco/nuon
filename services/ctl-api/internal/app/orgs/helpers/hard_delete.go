package helpers

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
)

func (h *Helpers) HardDelete(ctx context.Context, orgID string) error {
	childObjs := []interface{}{
		&app.RoleBinding{},
		&app.ManagedServiceAccount{},
		&app.EventDispatch{},
		&app.TriggerRule{},
		&app.EventRunbookWaiter{},
		&app.TriggerEvent{},
		&app.TriggerSecret{},
		&app.Trigger{},
		&app.RunnerJobExecutionResult{},
		&app.RunnerJobExecutionOutputs{},
		&app.RunnerJobExecution{},
		&app.RunnerJobPlan{},
		&app.InstallIntermediateData{},
		&app.RunnerJob{},
		&app.RunnerProcess{},
		&app.RunnerOperation{},
		&app.RunnerCloudIdentity{},
		&app.Runner{},
		&app.RunnerGroupSettings{},
		&app.RunnerGroup{},
		&app.LogStream{},
		&app.InstallComponent{},
		&app.InstallDeploy{},
		&app.ComponentReleaseStep{},
		&app.ComponentRelease{},
		&app.ComponentBuild{},
		&app.AWSECRImageConfig{},
		&app.GCPGARImageConfig{},
		&app.AzureACRImageConfig{},
		&app.PublicGitVCSConfig{},
		&app.ConnectedGithubVCSConfig{},
		&app.ActionWorkflowTriggerConfig{},
		&app.ActionWorkflowStepConfig{},
		&app.InstallActionWorkflow{},
		&app.InstallActionWorkflowRun{},
		&app.ActionWorkflowConfig{},
		&app.ExternalImageComponentConfig{},
		&app.JobComponentConfig{},
		&app.KubernetesManifestComponentConfig{},
		&app.TerraformModuleComponentConfig{},
		&app.HelmComponentConfig{},
		&app.InstallActionWorkflowRunStep{},
		&app.InstallActionWorkflowRun{},
		&app.InstallActionWorkflow{},
		&app.ComponentConfigConnection{},
		&app.ComponentDependency{},
		&app.Component{},
		&app.InstallSandboxRun{},
		&app.InstallSandbox{},
		&app.InstallInputs{},
		&app.InstallEvent{},
		&app.Install{},
		&app.AzureAccount{},
		&app.AWSAccount{},
		&app.AppSecret{},
		&app.AppInputConfig{},
		&app.AppInputGroup{},
		&app.AppInput{},
		&app.AppRunnerConfig{},
		&app.AppSandboxConfig{},
		&app.AppConfig{},
		&app.App{},
		&app.VCSConnectionCommit{},
		&app.VCSConnection{},
		&app.InstallerMetadata{},
		&app.Installer{},
		&app.OrgInvite{},
		&app.OrgSignupOffer{},
		&app.NotificationsConfig{},
		&app.Policy{},
		&app.AccountRole{},
		&app.Role{},
		&app.QueueSignal{},
		&app.QueueEmitter{},
		&app.Queue{},
	}
	return h.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := account.New(account.Params{DB: tx}).DeleteOrgServiceAccounts(ctx, orgID); err != nil {
			return err
		}
		for _, obj := range childObjs {
			res := tx.Unscoped().Where("org_id = ?", orgID).Delete(obj)
			if res.Error != nil {
				return fmt.Errorf("unable to delete %T for org: %w", obj, res.Error)
			}
		}

		if err := tx.Session(&gorm.Session{SkipHooks: true}).Unscoped().Where(app.RoleDefinition{OrgID: orgID}).Delete(&app.RoleDefinition{}).Error; err != nil {
			return fmt.Errorf("unable to delete org role definitions: %w", err)
		}
		res := tx.Unscoped().Delete(&app.Org{ID: orgID})
		if res.Error != nil {
			return fmt.Errorf("unable to delete org: %w", res.Error)
		}
		if res.RowsAffected != 1 {
			return fmt.Errorf("org not found %w", gorm.ErrRecordNotFound)
		}
		return nil
	})
}
