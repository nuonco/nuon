package docs

import (
	"strings"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
)

// addSpecTags will add tags for each operation into the top level, general section
func addSpecTags(doc *openapi2.T) {
	allTags := make(map[string]struct{}, 0)
	for _, pathItem := range doc.Paths {
		for _, op := range pathItem.Operations() {
			for _, tag := range op.Tags {
				allTags[tag] = struct{}{}
			}
		}
	}

	doc.Tags = make([]*openapi3.Tag, 0, len(allTags))
	for tag := range allTags {
		doc.Tags = append(doc.Tags, &openapi3.Tag{
			Name:        tag,
			Description: tag,
		})
	}
}

// removeSecurity removes the security params
func removeSecurity(doc *openapi2.T) {
	doc.SecurityDefinitions = nil
}

func removeOrgIDSecurity(doc *openapi2.T) {
	delete(doc.SecurityDefinitions, "OrgID")
}

// addAuthorization describes the running listener, including routes missing from
// the generated spec. Static specs stay independent of a particular deployment.
func addAuthorization(doc *openapi2.T, ctx *gin.Context) {
	routes := require.RegisteredRoutes(ctx)
	if routes == nil {
		return
	}
	if doc.Extensions == nil {
		doc.Extensions = make(map[string]any)
	}
	doc.Extensions["x-nuon-authorization-routes"] = routes
	for _, route := range routes {
		segments := strings.Split(route.Path, "/")
		for i, segment := range segments {
			if strings.HasPrefix(segment, ":") || strings.HasPrefix(segment, "*") {
				segments[i] = "{" + segment[1:] + "}"
			}
		}
		path := strings.Join(segments, "/")
		path = strings.TrimPrefix(path, strings.TrimSuffix(doc.BasePath, "/"))
		item := doc.Paths[path]
		if item == nil || len(route.Requirements) == 0 {
			continue
		}
		op := item.Operations()[route.Method]
		if op == nil {
			continue
		}
		if op.Extensions == nil {
			op.Extensions = make(map[string]any)
		}
		op.Extensions["x-nuon-authorization"] = route.Requirements
	}
}
