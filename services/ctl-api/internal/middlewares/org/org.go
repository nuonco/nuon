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

		denied := stderr.ErrAuthorization{Err: fmt.Errorf("organization access denied"), Description: "organization access denied"}
		if !utf8.ValidString(orgID) || strings.ContainsRune(orgID, 0) {
			ctx.Error(denied)
			ctx.Abort()
			return
		}
		org := app.Org{}
		res := m.db.WithContext(ctx.Request.Context()).
			Preload("NotificationsConfig").
			Where(app.Org{ID: orgID}).First(&org)
		if res.Error != nil {
			if errors.Is(res.Error, gorm.ErrRecordNotFound) {
				ctx.Error(denied)
			} else {
				ctx.Error(res.Error)
			}
			ctx.Abort()
			return
		}

		authority, err := m.authzClient.LoadAuthority(ctx.Request.Context(), authz.Identity{
			AccountID: acct.ID, CredentialID: cctx.TokenIDFromContext(ctx), OrgID: org.ID,
		})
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
			acct.Orgs = []*app.Org{&org}
		}

		cctx.SetOrgGinContext(ctx, &org)
		ctx.Request = ctx.Request.WithContext(authz.WithAuthority(ctx.Request.Context(), authority))
		metricCtx, err := cctx.MetricsContextFromGinContext(ctx)
		if err == nil {
			metricCtx.OrgID = orgID
		}

		ctx.Next()
	}
}

func New(params Params) *middleware {
	return &middleware{
		l:           params.L,
		db:          params.DB,
		authzClient: params.AuthzClient,
	}
}
