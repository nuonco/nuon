package require

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	assert "github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

func TestRouteMetadata(t *testing.T) {
	for name, tc := range map[string]struct {
		register func(gin.IRouter) *gin.RouterGroup
		want     string
	}{
		"identity": {IdentityRoute, `[{"kind":"identity"}]`},
		"organization": {func(r gin.IRouter) *gin.RouterGroup {
			return NativeRoute(r, Organization(permissions.OrgInspect))
		}, `[{"kind":"organization","operations":["org.inspect"]}]`},
		"alternatives": {func(r gin.IRouter) *gin.RouterGroup {
			return NativeRoute(r, AnyOrganization(permissions.AppInspect, permissions.OrgInspect))
		}, `[{"kind":"any_organization","operations":["app.inspect","org.inspect"]}]`},
		"nested point and collection": {func(r gin.IRouter) *gin.RouterGroup {
			parent := NativeRoute(r, Point(permissions.AppInspect, func(*gin.Context) (permissions.Target, error) {
				t.Fatal("metadata executed a resolver")
				return permissions.Target{}, nil
			}))
			return NativeRoute(parent, Collection(permissions.InstallInspect, func(*gin.Context) (*authz.Resources, error) {
				t.Fatal("metadata executed a collection query")
				return nil, nil
			}))
		}, `[{"kind":"point","operations":["app.inspect"]},{"kind":"collection","operations":["install.inspect"]}]`},
		"dynamic": {func(r gin.IRouter) *gin.RouterGroup {
			return NativeRoute(r, All(func(*gin.Context) ([]authz.Requirement, error) {
				t.Fatal("metadata executed a dynamic resolver")
				return nil, nil
			}))
		}, `[{"kind":"dynamic"}]`},
		"conditional": {func(r gin.IRouter) *gin.RouterGroup {
			return NativeRoute(r, All(func(*gin.Context) ([]authz.Requirement, error) {
				t.Fatal("metadata executed a conditional resolver")
				return nil, nil
			}).Describe(RequirementDescription{Kind: "dynamic", Operations: []permissions.OperationID{permissions.InstallExecute}, Conditional: []ConditionalOperation{
				{Operation: permissions.InstallConfigure, When: "configuration workflow"},
			}}))
		}, `[{"kind":"dynamic","operations":["install.execute"],"conditional":[{"operation":"install.configure","when":"configuration workflow"}]}]`},
	} {
		t.Run(name, func(t *testing.T) {
			router := gin.New()
			registry := NewRouteRegistry(router, "public")
			router.Use(func(ctx *gin.Context) {
				if ctx.FullPath() != "/registry" {
					ctx.AbortWithStatus(http.StatusUnauthorized)
				}
			})
			tc.register(router).GET("/resources/:id", func(*gin.Context) { t.Fatal("metadata executed a handler") })
			router.GET("/resources/current", func(*gin.Context) { t.Fatal("metadata executed a static sibling") })
			router.GET("/assets/*path", func(*gin.Context) { t.Fatal("metadata executed a wildcard handler") })
			router.GET("/registry", func(ctx *gin.Context) { ctx.JSON(200, RegisteredRoutes(ctx)) })
			assert.NoError(t, registry.Capture())
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, httptest.NewRequest("GET", "/resources/acme", nil))
			assert.Equal(t, http.StatusUnauthorized, rr.Code)
			assert.JSONEq(t, tc.want, rr.Header().Get(AcceptedPermissionsHeader))
			rr = httptest.NewRecorder()
			router.ServeHTTP(rr, httptest.NewRequest("GET", "/registry", nil))
			var routes []RouteDescription
			assert.NoError(t, json.Unmarshal(rr.Body.Bytes(), &routes))
			assert.Len(t, routes, 4)
			for _, route := range routes {
				assert.Equal(t, "public", route.Listener)
				if route.Path == "/resources/:id" {
					data, err := json.Marshal(route.Requirements)
					assert.NoError(t, err)
					assert.JSONEq(t, tc.want, string(data))
				} else {
					assert.Empty(t, route.Requirements)
				}
			}
		})
	}
}
