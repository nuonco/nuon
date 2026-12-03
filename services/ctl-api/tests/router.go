package tests

import (
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/pagination"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/patcher"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// RouterOptions configures the test router setup.
type RouterOptions struct {
	// Logger for middlewares
	L *zap.Logger
	// Database for pagination and patcher middleware
	DB *gorm.DB
	// TestOrg to inject into context (optional)
	TestOrg *app.Org
	// TestAccount to inject into context (optional)
	TestAcc *app.Account
	// NativeAuth loads native authority for the injected identity without authenticating a bearer token.
	NativeAuth bool
	// CredentialOrgListener matches listeners such as the runner API, whose
	// credentials select the org and which do not classify global routes.
	CredentialOrgListener bool
	// AdditionalMiddlewares to add after standard middlewares (optional)
	AdditionalMiddlewares []gin.HandlerFunc
}

// NewTestRouter creates a gin router with standard test middlewares.
//
// Standard middlewares included (in order):
// 1. stderr - Error handling and JSON error responses (REQUIRED)
// 2. patcher - PATCH request field extraction for partial updates
// 3. pagination - Query parameter parsing for paginated endpoints
// 4. context injection - Injects test org and account into context
//
// Usage:
//
//	router := testfx.NewTestRouter(testfx.RouterOptions{
//	    L:       s.service.L,
//	    DB:      s.service.DB,
//	    TestOrg: s.testOrg,
//	    TestAcc: s.testAcc,
//	})
//
// With additional middlewares:
//
//	router := testfx.NewTestRouter(testfx.RouterOptions{
//	    L:       s.service.L,
//	    DB:      s.service.DB,
//	    TestOrg: s.testOrg,
//	    TestAcc: s.testAcc,
//	    AdditionalMiddlewares: []gin.HandlerFunc{
//	        myCustomMiddleware.Handler(),
//	    },
//	})
func NewTestRouter(opts RouterOptions) *gin.Engine {
	router := gin.New()

	// 1. CRITICAL: Add stderr middleware FIRST
	// Without this, error responses will have empty bodies
	errMiddleware := stderr.New(opts.L, nil)
	router.Use(errMiddleware.Handler())

	// 2. Add patcher middleware for PATCH request handling
	patcherMW := patcher.New(patcher.Params{
		L:  opts.L,
		DB: opts.DB,
	})
	router.Use(patcherMW.Handler())

	// 3. Add pagination middleware for paginated GET endpoints
	paginationMW := pagination.New(pagination.Params{
		L:  opts.L,
		DB: opts.DB,
	})
	router.Use(paginationMW.Handler())

	if opts.NativeAuth && !opts.CredentialOrgListener {
		router.Use(global.New(opts.L).Handler())
	}

	// 4. Add any additional middlewares provided by caller
	for _, mw := range opts.AdditionalMiddlewares {
		router.Use(mw)
	}

	// 5. Add context injection middleware (must be last)
	// This injects test org and account context for authentication
	router.Use(func(c *gin.Context) {
		if opts.TestOrg != nil {
			cctx.SetOrgGinContext(c, opts.TestOrg)
		}
		if opts.TestAcc != nil {
			acct, err := testAccount(c, opts)
			if err != nil {
				c.Error(err)
				c.Abort()
				return
			}
			cctx.SetAccountGinContext(c, acct)
			if opts.NativeAuth {
				cctx.SetTokenIDGinContext(c, "test_token")
				if opts.TestOrg != nil && !cctx.IsGlobal(c) {
					authority, err := authz.New(authz.Params{DB: opts.DB}).LoadAuthority(c.Request.Context(), authz.Identity{
						AccountID: acct.ID, CredentialID: "test_token", OrgID: opts.TestOrg.ID,
					})
					if err != nil {
						c.Error(err)
						c.Abort()
						return
					}
					c.Request = c.Request.WithContext(authz.WithAuthority(c.Request.Context(), authority))
				}
			}
		}
		c.Next()
	})

	return router
}

func testAccount(c *gin.Context, opts RouterOptions) (*app.Account, error) {
	if opts.NativeAuth {
		return account.New(account.Params{DB: opts.DB}).FetchNativeAccount(c.Request.Context(), opts.TestAcc.ID)
	}
	acct := *opts.TestAcc

	perms := permissions.Set(permissions.NewSet())
	for k, v := range acct.AllPermissions {
		perms[k] = v
	}
	if opts.DB != nil {
		loaded, err := account.New(account.Params{DB: opts.DB}).FetchAccount(c.Request.Context(), acct.ID)
		if err != nil {
			return nil, err
		}
		for _, role := range loaded.Roles {
			if role.HasPolicyDocument() {
				return loaded, nil
			}
		}
		for _, role := range loaded.Roles {
			for _, policy := range role.Policies {
				_ = perms.Add(policy.Permissions)
			}
		}
	}
	if opts.TestOrg != nil && len(perms) == 0 {
		perms[opts.TestOrg.ID] = permissions.PermissionAll
	}
	acct.AllPermissions = perms
	acct.Authority = &permissions.AccountPermissions{Sources: make(map[string]permissions.PermissionSource)}
	for object, verb := range perms {
		acct.Authority.Add(object, permissions.PermissionSource{Permission: verb})
	}

	return &acct, nil
}
