package docs

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi2conv"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	guard "github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
)

func TestAuthorizationSpec(t *testing.T) {
	for name, tc := range map[string]struct {
		base, path string
		v3         bool
	}{
		"v2":           {"", "/v1/apps/{id}", false},
		"v2 base path": {"/v1", "/apps/{id}", false},
		"v3":           {"", "/v1/apps/{id}", true},
	} {
		t.Run(name, func(t *testing.T) {
			router := gin.New()
			registry := guard.NewRouteRegistry(router, "public")
			guard.NativeRoute(router, guard.All(nil).Describe(guard.RequirementDescription{
				Kind: "dynamic", Operations: []permissions.OperationID{permissions.InstallExecute},
				Conditional: []guard.ConditionalOperation{{Operation: permissions.InstallConfigure, When: "configuration workflow"}},
			})).GET("/v1/apps/:id", func(*gin.Context) { t.Fatal("spec executed a domain handler") })
			router.GET("/spec", func(ctx *gin.Context) {
				doc := &openapi2.T{Swagger: "2.0", BasePath: tc.base, Paths: map[string]*openapi2.PathItem{
					tc.path: {Get: &openapi2.Operation{Responses: map[string]*openapi2.Response{"200": {Description: "ok"}}}},
				}}
				addAuthorization(doc, ctx)
				if tc.v3 {
					v3, err := openapi2conv.ToV3(doc)
					require.NoError(t, err)
					ctx.JSON(200, v3)
				} else {
					ctx.JSON(200, doc)
				}
			})
			require.NoError(t, registry.Capture())
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, httptest.NewRequest("GET", "/spec", nil))
			require.Equal(t, 200, rr.Code)
			var result struct {
				Routes []guard.RouteDescription `json:"x-nuon-authorization-routes"`
				Paths  map[string]map[string]struct {
					Requirements []guard.RequirementDescription `json:"x-nuon-authorization"`
				} `json:"paths"`
			}
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &result))
			require.Len(t, result.Routes, 2)
			require.Equal(t, []guard.RequirementDescription{{Kind: "dynamic", Operations: []permissions.OperationID{permissions.InstallExecute},
				Conditional: []guard.ConditionalOperation{{Operation: permissions.InstallConfigure, When: "configuration workflow"}},
			}}, result.Paths[tc.path]["get"].Requirements)
		})
	}
}
