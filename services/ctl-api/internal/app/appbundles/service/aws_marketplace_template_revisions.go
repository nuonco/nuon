package service

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

const (
	retireChangeSetPrefix = "nuon-retire-"
	retireTokenPrefix     = "nuon-ret-"
)

// @ID			GetAppAWSMarketplaceTemplateRevisions
// @Summary		list AWS Marketplace Quick Launch template revisions
// @Description	Returns the CloudFormation templates the app's Quick Launch delivery option lists, newest first, with how many installs run each one. Templates stay listed until they are retired.
// @Tags			app-bundles
// @Produce		json
// @Security		APIKey
// @Security		OrgID
// @Param			app_id	path	string	true	"app ID"
// @Success		200	{array}		app.AppAWSMarketplaceTemplateRevision
// @Failure		400	{object}	stderr.ErrResponse
// @Failure		404	{object}	stderr.ErrResponse
// @Failure		500	{object}	stderr.ErrResponse
// @Router			/v1/apps/{app_id}/aws-marketplace/template-revisions [get]
func (s *service) GetAppAWSMarketplaceTemplateRevisions(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	appID := ctx.Param("app_id")
	reqCtx := ctx.Request.Context()

	s.refreshRevisionChangeSets(reqCtx, appID)
	if err := s.syncTemplateRevisions(reqCtx, org.ID, appID); err != nil {
		s.l.Warn("unable to sync aws marketplace template revisions", zap.String("app_id", appID), zap.Error(err))
	}

	revs, err := listings.Revisions(reqCtx, s.db, appID)
	if err != nil {
		ctx.Error(err)
		return
	}
	if err := listings.CountInstalls(reqCtx, s.db, org.ID, appID, revs); err != nil {
		ctx.Error(err)
		return
	}
	if revs == nil {
		revs = []app.AppAWSMarketplaceTemplateRevision{}
	}
	ctx.JSON(http.StatusOK, revs)
}

// @ID			RetireAppAWSMarketplaceTemplateRevision
// @Summary		retire an AWS Marketplace Quick Launch template revision
// @Description	Removes a template from the app's Quick Launch delivery option through an AWS Marketplace change set. Buyers can no longer launch or update stacks from it. The newest revision cannot be retired.
// @Tags			app-bundles
// @Produce		json
// @Security		APIKey
// @Security		OrgID
// @Param			app_id		path	string	true	"app ID"
// @Param			revision_id	path	string	true	"template revision ID"
// @Success		202	{object}	app.AppAWSMarketplaceTemplateRevision
// @Failure		400	{object}	stderr.ErrResponse
// @Failure		404	{object}	stderr.ErrResponse
// @Failure		409	{object}	stderr.ErrResponse
// @Failure		500	{object}	stderr.ErrResponse
// @Router			/v1/apps/{app_id}/aws-marketplace/template-revisions/{revision_id}/retire [post]
func (s *service) RetireAppAWSMarketplaceTemplateRevision(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	appID, revisionID := ctx.Param("app_id"), ctx.Param("revision_id")
	reqCtx := ctx.Request.Context()

	mp, catalog, err := s.marketplaceCatalog(reqCtx, appID)
	if err != nil {
		ctx.Error(err)
		return
	}
	rev, err := s.retireTemplateRevision(reqCtx, catalog, mp, org.ID, revisionID)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusAccepted, rev)
}

func (s *service) retireTemplateRevision(ctx context.Context, catalog awsmarketplace.CatalogClient, mp *app.AppAWSMarketplaceConfig, orgID, revisionID string) (*app.AppAWSMarketplaceTemplateRevision, error) {
	if mp.SaaSProductID == "" {
		return nil, stderr.ErrUser{Err: fmt.Errorf("no saas product"), Description: "the app has no AWS Marketplace SaaS product yet"}
	}
	entity, entityRevision, err := catalog.DescribeEntityRevision(ctx, mp.SaaSProductID)
	if err != nil {
		return nil, marketplaceCatalogError(err)
	}
	revs, _, err := listings.SyncRevisions(ctx, s.db, listings.RevisionScope{
		OrgID:            orgID,
		AppID:            mp.AppID,
		ProductID:        mp.SaaSProductID,
		DeliveryOptionID: mp.DeliveryOptionID,
	}, entity)
	if err != nil {
		return nil, stderr.ErrUser{Err: err, Description: err.Error()}
	}

	var rev *app.AppAWSMarketplaceTemplateRevision
	for i := range revs {
		if revs[i].ID == revisionID && revs[i].OrgID == orgID {
			rev = &revs[i]
		}
	}
	if rev == nil {
		return nil, stderr.ErrNotFound{Err: fmt.Errorf("template revision %s not found", revisionID), Description: fmt.Sprintf("template revision %s not found", revisionID)}
	}
	if err := retirable(rev); err != nil {
		return nil, err
	}

	change, err := awsmarketplace.RetireQuickLaunchTemplateChange(mp.SaaSProductID, rev.DeliveryOptionID, rev.Title, entity)
	if err != nil {
		return nil, stderr.ErrUser{Err: err, Description: err.Error()}
	}
	entityRevision, err = listings.RetryRevision(ctx, s.db, mp.AppID, mp.SaaSProductID, entityRevision)
	if err != nil {
		return nil, err
	}
	name := retireChangeSetPrefix + rev.ID
	id, err := catalog.StartChangeSet(ctx, name, awsmarketplace.ChangeRequestToken(retireTokenPrefix, entityRevision, change), []awsmarketplace.Change{change})
	if err != nil {
		return nil, marketplaceCatalogError(err)
	}

	doneCtx := context.WithoutCancel(ctx)
	listings.RecordChangeSet(doneCtx, s.db, s.l, &app.AppAWSMarketplaceChangeSet{
		OrgID:       orgID,
		AppID:       mp.AppID,
		AppConfigID: mp.AppConfigID,
		ChangeSetID: id,
		Name:        name,
		EntityID:    mp.SaaSProductID,
		Kind:        app.AWSMarketplaceChangeSetKindQuickLaunchRetire,
		TemplateURL: rev.MarketplaceTemplateURL,
	})
	if err := s.db.WithContext(doneCtx).Model(rev).Update("retire_change_set_id", id).Error; err != nil {
		return nil, fmt.Errorf("started change set %s but unable to record it on revision %s: %w", id, rev.ID, err)
	}
	rev.RetireChangeSetID = id
	rev.Status = app.AWSMarketplaceTemplateRevisionStatusRetiring
	return rev, nil
}

func retirable(rev *app.AppAWSMarketplaceTemplateRevision) error {
	switch {
	case rev.Status == app.AWSMarketplaceTemplateRevisionStatusRetired:
		return stderr.ErrUser{Err: fmt.Errorf("revision %s is retired", rev.ID), Description: fmt.Sprintf("template revision %s is already retired", rev.ID)}
	case rev.Status == app.AWSMarketplaceTemplateRevisionStatusRetiring:
		return stderr.ErrConflict{Err: fmt.Errorf("revision %s is retiring", rev.ID), Description: fmt.Sprintf("template revision %s is already being retired", rev.ID)}
	case rev.Status != app.AWSMarketplaceTemplateRevisionStatusLive:
		return stderr.ErrUser{Err: fmt.Errorf("revision %s is %s", rev.ID, rev.Status), Description: fmt.Sprintf("template revision %s is %s, only listed revisions can be retired", rev.ID, rev.Status)}
	case rev.Newest:
		return stderr.ErrUser{Err: fmt.Errorf("revision %s is the newest", rev.ID), Description: fmt.Sprintf("template revision %s is the newest one buyers launch, it cannot be retired", rev.ID)}
	}
	return nil
}

func (s *service) syncTemplateRevisions(ctx context.Context, orgID, appID string) error {
	mp, catalog, err := s.marketplaceCatalog(ctx, appID)
	if err != nil {
		return err
	}
	if mp.SaaSProductID == "" {
		return nil
	}
	entity, err := catalog.DescribeEntity(ctx, mp.SaaSProductID)
	if err != nil {
		return err
	}
	_, _, err = listings.SyncRevisions(ctx, s.db, listings.RevisionScope{
		OrgID:            orgID,
		AppID:            appID,
		ProductID:        mp.SaaSProductID,
		DeliveryOptionID: mp.DeliveryOptionID,
	}, entity)
	return err
}

func (s *service) refreshRevisionChangeSets(ctx context.Context, appID string) {
	if appID == "" {
		return
	}
	var revs []app.AppAWSMarketplaceTemplateRevision
	if err := s.db.WithContext(ctx).
		Select("change_set_id", "retire_change_set_id").
		Where(app.AppAWSMarketplaceTemplateRevision{AppID: appID}).
		Where("retired_at IS NULL").
		Find(&revs).Error; err != nil {
		s.l.Warn("unable to list aws marketplace template revision change sets", zap.String("app_id", appID), zap.Error(err))
		return
	}
	var ids []string
	for _, r := range revs {
		for _, id := range []string{r.ChangeSetID, r.RetireChangeSetID} {
			if id != "" {
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	var sets []app.AppAWSMarketplaceChangeSet
	if err := s.db.WithContext(ctx).
		Where(app.AppAWSMarketplaceChangeSet{AppID: appID}).
		Where("change_set_id IN ?", ids).
		Where("status IN ?", []app.AWSMarketplaceChangeSetStatus{app.AWSMarketplaceChangeSetStatusPreparing, app.AWSMarketplaceChangeSetStatusApplying}).
		Find(&sets).Error; err != nil {
		s.l.Warn("unable to list pending aws marketplace change sets", zap.String("app_id", appID), zap.Error(err))
		return
	}
	if len(sets) > 0 {
		s.refreshPendingChangeSets(ctx, sets)
	}
}
