package require

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
)

// RouteDescription records registered admission checks, not an effective-access
// decision. Routes without requirements need a listener-specific disposition.
type RouteDescription struct {
	Listener     string                   `json:"listener"`
	Method       string                   `json:"method"`
	Path         string                   `json:"path"`
	Requirements []RequirementDescription `json:"requirements,omitempty"`
}

type registryProbeKey struct{}
type registryProbe struct {
	path         string
	requirements []RequirementDescription
}

const registryKey = "nuon.authz.registry"

// RouteRegistry captures Gin's actual route declarations before serving traffic.
// Its first root middleware stops in-process probes before authentication,
// resource resolvers, or handlers. HTTP input cannot activate a probe.
type RouteRegistry struct {
	listener string
	router   *gin.Engine
	routes   []RouteDescription
}

func NewRouteRegistry(router *gin.Engine, listener string) *RouteRegistry {
	if len(router.Handlers) != 0 {
		panic("route registry must precede root middleware")
	}
	r := &RouteRegistry{router: router, listener: listener}
	router.Use(func(ctx *gin.Context) {
		if probe, ok := ctx.Request.Context().Value(registryProbeKey{}).(*registryProbe); ok {
			probe.path, probe.requirements = ctx.FullPath(), RouteRequirements(ctx)
			ctx.AbortWithStatus(http.StatusNoContent)
			return
		}
		ctx.Set(registryKey, r)
	})
	return r
}

// Capture runs once after all services register, before concurrent requests.
func (r *RouteRegistry) Capture() error {
	var routes []RouteDescription
	for _, route := range r.router.Routes() {
		// Gin accepts parameter names as parameter values too. Keeping them avoids
		// collisions with static siblings such as /apps/current.
		path := strings.ReplaceAll(route.Path, "*", ":")
		probe := &registryProbe{}
		request := httptest.NewRequest(route.Method, path, nil)
		request = request.WithContext(context.WithValue(request.Context(), registryProbeKey{}, probe))
		r.router.ServeHTTP(httptest.NewRecorder(), request)
		if probe.path != route.Path {
			return fmt.Errorf("unable to inspect route %s %s", route.Method, route.Path)
		}
		routes = append(routes, RouteDescription{Listener: r.listener, Method: route.Method, Path: route.Path, Requirements: probe.requirements})
	}
	slices.SortFunc(routes, func(a, b RouteDescription) int {
		return strings.Compare(a.Method+" "+a.Path, b.Method+" "+b.Path)
	})
	r.routes = routes
	return nil
}

// RegisteredRoutes exposes a copy of this listener's captured contract to docs.
func RegisteredRoutes(ctx *gin.Context) []RouteDescription {
	value, _ := ctx.Get(registryKey)
	r, ok := value.(*RouteRegistry)
	if !ok {
		return nil
	}
	routes := slices.Clone(r.routes)
	for i := range routes {
		routes[i].Requirements = slices.Clone(routes[i].Requirements)
		for j := range routes[i].Requirements {
			routes[i].Requirements[j].Operations = slices.Clone(routes[i].Requirements[j].Operations)
			routes[i].Requirements[j].Conditional = slices.Clone(routes[i].Requirements[j].Conditional)
		}
	}
	return routes
}
