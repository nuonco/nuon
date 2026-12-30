package buildselection

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

var ErrBuildNotAllowed = errors.New("build is not allowed by the app config")

func Component(ctx context.Context, db *gorm.DB, cccID string) (*app.ComponentBuild, error) {
	if cccID == "" {
		return nil, fmt.Errorf("component config connection ID is required")
	}
	var ccc app.ComponentConfigConnection
	if err := db.WithContext(ctx).
		Preload("AppConfig").
		Where(app.ComponentConfigConnection{ID: cccID}).
		First(&ccc).Error; err != nil {
		return nil, fmt.Errorf("unable to load component config connection: %w", err)
	}

	builds, err := Components(ctx, db, []app.ComponentConfigConnection{ccc})
	if err != nil {
		return nil, err
	}
	build := builds[ccc.ID]
	if build == nil && ccc.AppConfig.BuildsPinned {
		return nil, fmt.Errorf("%w: app config %s has no successful selected build for component %s", ErrBuildNotAllowed, ccc.AppConfigID, ccc.ComponentID)
	}
	if build != nil {
		var pinned app.ComponentBuild
		if err := db.WithContext(ctx).
			Preload("ComponentConfigConnection").
			Where(app.ComponentBuild{ID: build.ID}).
			First(&pinned).Error; err != nil {
			return nil, fmt.Errorf("unable to load pinned component build: %w", err)
		}
		return &pinned, nil
	}
	return build, nil
}

func Components(ctx context.Context, db *gorm.DB, configs []app.ComponentConfigConnection) (map[string]*app.ComponentBuild, error) {
	selected := make(map[string]*app.ComponentBuild, len(configs))
	if len(configs) == 0 {
		return selected, nil
	}
	configIDs := make([]string, 0, len(configs))
	for _, cfg := range configs {
		configIDs = append(configIDs, cfg.ID)
	}
	var rows []struct {
		ComponentConfigConnectionID string
		SelectedBuildID             string
	}
	if err := db.WithContext(ctx).
		Table("component_config_connections_selected_build_view_v1").
		Select("component_config_connection_id", "selected_build_id").
		Where("component_config_connection_id IN ? AND selected_build_id IS NOT NULL", configIDs).
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("unable to load selected component builds: %w", err)
	}
	for _, row := range rows {
		selected[row.ComponentConfigConnectionID] = &app.ComponentBuild{ID: row.SelectedBuildID, Status: app.ComponentBuildStatusActive}
	}
	return selected, nil
}

func ValidateComponent(ctx context.Context, db *gorm.DB, appConfigID, componentID, buildID string) error {
	if appConfigID == "" {
		return nil
	}
	var cfg app.AppConfig
	if err := db.WithContext(ctx).Where(app.AppConfig{ID: appConfigID}).First(&cfg).Error; err != nil {
		return err
	}
	if !cfg.BuildsPinned {
		return nil
	}
	if !cfg.BuildsLocked {
		return fmt.Errorf("%w: app config %s has not completed its builds", ErrBuildNotAllowed, appConfigID)
	}
	if componentID == "" || buildID == "" {
		return fmt.Errorf("component ID and build ID are required")
	}
	var build app.ComponentBuild
	if err := db.WithContext(ctx).
		Preload("AppBranchRun.Preview").
		Preload("ComponentConfigConnection").
		Where(app.ComponentBuild{ID: buildID}).
		First(&build).Error; err != nil {
		return err
	}
	if build.ComponentConfigConnection.ComponentID == componentID &&
		OnPinnedBranch(&build, cfg.AppBranchID.String) {
		return nil
	}
	var ccc app.ComponentConfigConnection
	if err := db.WithContext(ctx).
		Where(app.ComponentConfigConnection{AppConfigID: appConfigID, ComponentID: componentID}).
		First(&ccc).Error; err != nil {
		return err
	}
	selected, err := Component(ctx, db, ccc.ID)
	if err != nil {
		return err
	}
	if selected == nil || selected.ID != buildID {
		return fmt.Errorf("%w: build %s is not selected by app config %s for component %s", ErrBuildNotAllowed, buildID, appConfigID, componentID)
	}
	return nil
}

func OnPinnedBranch(build *app.ComponentBuild, branchID string) bool {
	if branchID == "" || build == nil || build.AppBranchRun == nil {
		return false
	}
	return build.AppBranchRun.AppBranchID == branchID
}

func ValidateDeploy(ctx context.Context, db *gorm.DB, deploy *app.InstallDeploy) error {
	if err := ValidatePreparedDeploy(ctx, db, deploy); err != nil {
		return err
	}
	if deploy.Type == app.InstallDeployTypeTeardown {
		return nil
	}
	installComponent := deploy.InstallComponent
	if installComponent == nil || installComponent.Install == nil {
		return fmt.Errorf("deploy %s has no install component or install loaded", deploy.ID)
	}
	appConfigID, err := InstallConfigID(ctx, db, installComponent.Install, generics.FromPtrStr(deploy.InstallWorkflowID))
	if err != nil {
		return err
	}
	return ValidateComponent(ctx, db, appConfigID, installComponent.ComponentID, deploy.ComponentBuildID)
}

func ValidatePreparedDeploy(ctx context.Context, db *gorm.DB, deploy *app.InstallDeploy) error {
	if generics.FromPtrStr(deploy.InstallWorkflowID) == "" {
		return nil
	}
	var flow app.Workflow
	if err := db.WithContext(ctx).Where(&app.Workflow{ID: *deploy.InstallWorkflowID}).First(&flow).Error; err != nil {
		return err
	}
	var install *app.Install
	if deploy.InstallComponent != nil {
		install = deploy.InstallComponent.Install
	}
	if _, err := flow.PreparedInstallConfigID(install); err != nil {
		return err
	}
	targets, err := flow.ExecutionTargets()
	if err != nil || targets == nil {
		return err
	}
	component := deploy.InstallComponent
	if component == nil {
		return fmt.Errorf("deploy has no installed component")
	}
	if err := targets.CheckComponent(component.ComponentID, component); err != nil {
		return err
	}
	configID := targets.Components[component.ComponentID].ConfigID
	var build app.ComponentBuild
	if err := db.WithContext(ctx).Preload("ComponentConfigConnection").Where(&app.ComponentBuild{ID: deploy.ComponentBuildID, OrgID: targets.OrgID}, "ID", "OrgID").First(&build).Error; err != nil {
		return err
	}
	if build.ComponentConfigConnection.ComponentID != component.ComponentID || build.ComponentConfigConnection.OrgID != targets.OrgID {
		return fmt.Errorf("build does not belong to prepared runbook component")
	}
	if component.ComponentID == targets.PrimaryComponentID && build.ID != targets.PrimaryBuildID {
		return fmt.Errorf("build does not match prepared manual deploy primary target")
	}
	if deploy.ID != "" {
		if deploy.AppConfigID != targets.AppConfigID {
			return fmt.Errorf("deployment does not belong to prepared runbook app config")
		}
		return nil
	}
	if deploy.Type == app.InstallDeployTypeTeardown {
		if configID := targets.TeardownComponents[component.ComponentID].ConfigID; configID != "" && build.ComponentConfigConnectionID == configID {
			return nil
		}
		var count int64
		if err := db.WithContext(ctx).Model(&app.InstallDeploy{}).
			Where(&app.InstallDeploy{OrgID: targets.OrgID, InstallWorkflowID: deploy.InstallWorkflowID, InstallComponentID: component.ID, ComponentBuildID: build.ID, Type: app.InstallDeployTypeApply}).
			Where("status IN ?", app.AppliedDeployStatuses()).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return fmt.Errorf("teardown build does not match prepared runbook target or a deployment applied by this runbook")
		}
		return nil
	}
	if component.ComponentID == targets.PrimaryComponentID {
		return nil
	}
	if configID == "" {
		return fmt.Errorf("missing prepared runbook component config")
	}
	selected, err := Component(ctx, db, configID)
	if err != nil {
		return err
	}
	if selected == nil || selected.ID != build.ID {
		return fmt.Errorf("deploy config does not match prepared runbook target")
	}
	return nil
}
