package org

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

const (
	orgIDHeaderKey string = "X-Nuon-Org-ID"
)

func RequestedID(ctx *gin.Context) string {
	if id := ctx.GetHeader(orgIDHeaderKey); id != "" {
		return id
	}
	return ctx.Query("org_id")
}

type Params struct {
	fx.In

	L           *zap.Logger
	DB          *gorm.DB `name:"psql"`
	AuthzClient *authz.Client
}

type middleware struct {
	l           *zap.Logger
	db          *gorm.DB
	authzClient *authz.Client
}

func (m middleware) Name() string {
	return "org"
}

func (m middleware) Handler() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if cctx.IsGlobal(ctx) || cctx.IsPublic(ctx) {
			ctx.Next()
			return
		}

		orgID := RequestedID(ctx)
		if orgID == "" {
			ctx.Error(stderr.ErrAuthorization{
				Err:         fmt.Errorf("org ID was empty"),
				Description: fmt.Sprintf("please retry request with %s header or org query param", orgIDHeaderKey),
				Code:        "org_context_required",
			})
			ctx.Abort()
			return
		}

		acct, err := cctx.AccountFromGinContext(ctx)
		if err != nil {
			ctx.Error(stderr.ErrAuthorization{
				Err:         fmt.Errorf("no account identified"),
				Description: "no account was set in the middleware",
			})
			ctx.Abort()
			return
		}

		denied := stderr.ErrAuthorization{Err: fmt.Errorf("organization access denied"), Code: "org_access_unavailable", Description: "organization not found or unavailable to this account; check the selected organization or ask an administrator to review your access"}
		if !utf8.ValidString(orgID) || strings.ContainsRune(orgID, 0) {
			ctx.Error(denied)
			ctx.Abort()
			return
		}
		org, err := m.loadOrg(ctx, acct, orgID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				ctx.Error(denied)
			} else {
				ctx.Error(err)
			}
			ctx.Abort()
			return
		}

		authority, err := m.authzClient.LoadRequestAuthority(cctx.SetOrgContext(ctx.Request.Context(), org))
		if err != nil {
			ctx.Error(err)
			ctx.Abort()
			return
		}
		if !authority.HasGrants() {
			ctx.Error(denied)
			ctx.Abort()
			return
		}
		if len(acct.OrgIDs) == 0 {
			acct.OrgIDs = []string{org.ID}
			acct.Orgs = []*app.Org{org}
		}

		cctx.SetOrgGinContext(ctx, org)
		requestCtx := authz.WithAuthority(ctx.Request.Context(), authority)
		ctx.Request = ctx.Request.WithContext(stderr.WithBindingSuggestions(requestCtx, m.authzClient.SuggestBindings))
		metricCtx, err := cctx.MetricsContextFromGinContext(ctx)
		if err == nil {
			metricCtx.OrgID = orgID
		}

		ctx.Next()
	}
}

func (m middleware) loadOrg(ctx *gin.Context, acct *app.Account, orgID string) (*app.Org, error) {
	db := m.db.WithContext(ctx.Request.Context())
	if len(acct.Orgs) == 1 && acct.Orgs[0].ID == orgID {
		org := acct.Orgs[0]
		if err := db.Model(org).Association("NotificationsConfig").Find(&org.NotificationsConfig); err != nil {
			return nil, err
		}
		return org, nil
	}
	org := app.Org{}
	if err := db.Preload("NotificationsConfig").Where(app.Org{ID: orgID}).First(&org).Error; err != nil {
		return nil, err
	}
	return &org, nil
}

func New(params Params) *middleware {
	return &middleware{
		l:           params.L,
		db:          params.DB,
		authzClient: params.AuthzClient,
	}
}
