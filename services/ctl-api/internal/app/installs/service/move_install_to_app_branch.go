package service

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/labels"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/appbranchchanged"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	validatorPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/validator"
)

type MoveInstallToAppBranchRequest struct {
	// AppBranchID is the branch to move the install to. It must belong to the
	// install's app. A branch with no completed run still accepts the install.
	AppBranchID    string            `json:"app_branch_id" validate:"required"`
	AppBranchGroup string            `json:"app_branch_group,omitempty"`
	Labels         map[string]string `json:"labels,omitempty"`
}

func (r *MoveInstallToAppBranchRequest) Validate(v *validator.Validate) error {
	if err := v.Struct(r); err != nil {
		return validatorPkg.FormatValidationError(err)
	}
	return nil
}

// @ID						MoveInstallToAppBranch
// @Summary				move an install to another app branch
// @Description			Moves the install to the given app branch and reconciles it onto that branch's current app config when one exists. An install belongs to exactly one app branch and this is the only way to change which one; labels and install group selectors decide which group inside the owning branch deploys it. The destination branch must belong to the same app. A branch with no completed run still accepts the install, and the deploy waits until a branch run completes. There is no way to move an install off a branch without naming another.
// @Param					install_id	path	string							true	"install ID"
// @Param					req			body	MoveInstallToAppBranchRequest	true	"Input"
// @Tags					installs
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	app.Install
// @Router					/v1/installs/{install_id}/app-branch [PATCH]
func (s *service) MoveInstallToAppBranch(ctx *gin.Context) {
	installID := ctx.Param("install_id")
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	var req MoveInstallToAppBranchRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	if err := req.Validate(s.v); err != nil {
		ctx.Error(fmt.Errorf("invalid request: %w", err))
		return
	}

	var install app.Install
	if err := s.db.WithContext(ctx).Where(&app.Install{ID: installID, OrgID: orgID}, "ID", "OrgID").First(&install).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to get install %s: %w", installID, err))
		return
	}

	var branch app.AppBranch
	if err := s.db.WithContext(ctx).Where(&app.AppBranch{ID: req.AppBranchID, OrgID: orgID}, "ID", "OrgID").First(&branch).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			ctx.Error(stderr.ErrUser{
				Err:         fmt.Errorf("app branch %s not found", req.AppBranchID),
				Description: "The selected app branch does not exist.",
			})
			return
		}
		ctx.Error(fmt.Errorf("unable to get app branch %s: %w", req.AppBranchID, err))
		return
	}

	if branch.AppID != install.AppID {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("app branch %s belongs to app %s, install %s to app %s", branch.ID, branch.AppID, install.ID, install.AppID),
			Description: "The selected app branch belongs to a different app.",
		})
		return
	}

	// Group membership is resolved before the pin, including when the branch has
	// no completed run yet. The deploy waits for that run.
	candidate := install
	candidate.Labels = make(labels.Labels, len(install.Labels)+len(req.Labels))
	candidate.LabelTemplates = make(labels.Labels, len(install.LabelTemplates))
	for key, value := range install.Labels {
		candidate.Labels[key] = value
	}
	for key, value := range install.LabelTemplates {
		candidate.LabelTemplates[key] = value
	}
	for key, value := range req.Labels {
		if defaultValue, managed := install.AppDefaultLabels[key]; managed && value != install.Labels[key] && value != defaultValue {
			ctx.Error(stderr.ErrUser{
				Err:         fmt.Errorf("label %q is managed by the app default labels", key),
				Description: fmt.Sprintf("Label %q is managed by the app config and cannot be changed here.", key),
			})
			return
		}
		candidate.Labels[key] = value
		delete(candidate.LabelTemplates, key)
	}
	candidate.AppBranchGroup = req.AppBranchGroup
	candidate.AppBranchGroupAssignmentSource = ""
	if req.AppBranchGroup != "" {
		candidate.AppBranchGroupAssignmentSource = app.InstallAppBranchGroupAssignmentSourceExplicit
	}
	target, err := s.helpers.ResolveAppBranchRunForInstall(ctx, branch.ID, &candidate)
	if err != nil {
		ctx.Error(err)
		return
	}

	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(req.Labels) > 0 {
			if err := tx.Model(&app.Install{}).
				Where(app.Install{ID: install.ID}).
				Updates(map[string]any{
					"labels":          candidate.Labels,
					"label_templates": candidate.LabelTemplates,
				}).Error; err != nil {
				return fmt.Errorf("unable to add install labels: %w", err)
			}
		}
		return appshelpers.SetInstallAppBranchGroupAssignmentWithDB(ctx, tx, install.ID, branch.ID, target.InstallGroupName, target.InstallGroupAssignmentSource)
	}); err != nil {
		ctx.Error(fmt.Errorf("unable to move install to app branch: %w", err))
		return
	}

	if err := appbranchchanged.Enqueue(cctx.Snapshot(ctx), s.queueClient, install.ID, branch.ID, target.InstallGroupID); err != nil {
		ctx.Error(fmt.Errorf("unable to enqueue app branch install update: %w", err))
		return
	}

	if err := s.db.WithContext(ctx).First(&install, "id = ?", installID).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to reload install %s: %w", installID, err))
		return
	}

	ctx.JSON(http.StatusOK, install)
}
