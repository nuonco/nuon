package require

import (
	"errors"
	"fmt"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type Rule struct {
	resolve      func(*gin.Context) ([]authz.Requirement, error)
	organization bool
	collection   func(*gin.Context) (*authz.Resources, error)
	operation    permissions.OperationID
	description  RequirementDescription
}

// Point checks one canonical resource. The resolver must establish ownership and
// ancestry from trusted data.
func Point(operation permissions.OperationID, resolve func(*gin.Context) (permissions.Target, error)) Rule {
	if resolve == nil {
		return Rule{}
	}
	rule := All(func(ctx *gin.Context) ([]authz.Requirement, error) {
		target, err := resolve(ctx)
		if err != nil {
			return nil, err
		}
		return []authz.Requirement{{Operation: operation, Target: target}}, nil
	}, operation)
	rule.description.Kind = "point"
	return rule
}

// All authorizes a non-empty set of operation/target pairs when every check passes.
// Operations describe a fixed set; omit them when the resolver chooses at runtime.
func All(resolve func(*gin.Context) ([]authz.Requirement, error), operations ...permissions.OperationID) Rule {
	kind := "all"
	if len(operations) == 0 {
		kind = "dynamic"
	}
	return Rule{resolve: resolve, description: RequirementDescription{Kind: kind, Operations: operationIDs(operations)}}
}

// Describe supplies the request-dependent part of a resolver's admission contract.
func (r Rule) Describe(description RequirementDescription) Rule {
	r.description = description
	return r
}

// Organization checks a capability against the selected org.
// Denials return 403; resource-level rules return 404 to avoid disclosing existence.
func Organization(operation permissions.OperationID) Rule {
	rule := Point(operation, func(ctx *gin.Context) (permissions.Target, error) {
		org, err := cctx.OrgFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		return permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
			Scope: permissions.Scope{Kind: permissions.KindOrg, OrgID: org.ID, ID: org.ID},
		}}, nil
	})
	rule.organization = true
	rule.description.Kind = "organization"
	return rule
}

// AnyOrganization admits one of several org capabilities. When the operation
// depends on a request's principal type, the handler must check that specific
// capability after resolving the principal.
func AnyOrganization(operations ...permissions.OperationID) Rule {
	rule := All(func(ctx *gin.Context) ([]authz.Requirement, error) {
		org, err := cctx.OrgFromContext(ctx)
		if err != nil {
			return nil, err
		}
		authority, err := authz.RequestAuthority(ctx.Request.Context())
		if err != nil {
			return nil, err
		}
		target := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
			Scope: permissions.Scope{Kind: permissions.KindOrg, OrgID: org.ID, ID: org.ID},
		}}
		for _, operation := range operations {
			if authority.Check(operation, target).Matched {
				return []authz.Requirement{{Operation: operation, Target: target}}, nil
			}
		}
		return nil, authz.ErrDenied
	})
	rule.organization = true
	rule.description = RequirementDescription{Kind: "any_organization", Operations: operationIDs(operations)}
	return rule
}

const accessKey = "nuon.authz.access"

// NativeRoute runs all rules after inherited authentication and org resolution.
// Native authority and its identity must be present on ctx.Request.Context().
// Nested groups extend their parent's checked targets with their own rules.
func NativeRoute(router gin.IRouter, rules ...Rule) *gin.RouterGroup {
	route := router.Group("", func(ctx *gin.Context) {
		authority, err := authz.RequestAuthority(ctx.Request.Context())
		if err != nil {
			nativeFailure(ctx, stderr.ErrAuthorization{Err: errors.New("native authorization required"), Description: "native authorization required"})
			return
		}
		if len(rules) == 0 {
			nativeFailure(ctx, stderr.ErrSystem{Err: errors.New("missing authorization rule"), Description: "unable to authorize request"})
			return
		}
		var access *authz.AccessContext
		if _, exists := ctx.Get(accessKey); exists {
			access, err = Access(ctx)
			if err != nil {
				nativeFailure(ctx, stderr.ErrSystem{Err: err, Description: "unable to authorize request"})
				return
			}
		}
		for _, rule := range rules {
			if rule.collection != nil {
				resources, err := rule.collection(ctx)
				if err == nil {
					if access == nil {
						access, err = authority.RequireCollection(rule.operation, resources)
					} else {
						access, err = access.Select(rule.operation, resources)
					}
				}
				if err != nil {
					nativeFailure(ctx, err)
					return
				}
				continue
			}
			if rule.resolve == nil {
				nativeFailure(ctx, stderr.ErrSystem{Err: errors.New("missing authorization resolver"), Description: "unable to authorize request"})
				return
			}
			requirements, err := rule.resolve(ctx)
			if err == nil {
				if access == nil {
					access, err = authority.Require(requirements...)
				} else {
					access, err = access.Require(requirements...)
				}
			}
			if errors.Is(err, authz.ErrDenied) || errors.Is(err, gorm.ErrRecordNotFound) {
				if rule.organization {
					nativeFailure(ctx, stderr.ErrAuthorization{Err: errors.New("organization access denied"), Description: "organization access denied"})
				} else {
					nativeFailure(ctx, stderr.ErrNotFound{Err: errors.New("resource not found"), Description: "resource not found"})
				}
				return
			}
			if err != nil {
				nativeFailure(ctx, err)
				return
			}
		}
		ctx.Set(accessKey, access)
		if selection, err := access.Collection(); err == nil {
			writer := &collectionWriter{ResponseWriter: ctx.Writer, selection: selection}
			ctx.Writer = writer
			defer func() {
				if len(ctx.Errors) == 0 {
					writer.WriteHeaderNow()
				}
				ctx.Writer = writer.ResponseWriter
			}()
		}
		ctx.Next()
	})
	descriptions := make([]RequirementDescription, len(rules))
	for i, rule := range rules {
		descriptions[i] = rule.description
	}
	route.Handlers = append(gin.HandlersChain{declareRoute(descriptions)}, route.Handlers...)
	return route
}

const nativeRouteKey = "nuon.authz.native_route"

func IsNativeDeclared(ctx *gin.Context) bool { return ctx.GetBool(nativeRouteKey) }

// Access retrieves the targets authorized by the route's rules, verifying that
// they belong to the request's current authority snapshot.
func Access(ctx *gin.Context) (*authz.AccessContext, error) {
	authority, err := authz.RequestAuthority(ctx.Request.Context())
	if err != nil {
		return nil, err
	}
	value, _ := ctx.Get(accessKey)
	access, ok := value.(*authz.AccessContext)
	if !ok || !access.Matches(authority) {
		return nil, fmt.Errorf("missing or mismatched checked request access")
	}
	return access, nil
}

func nativeFailure(ctx *gin.Context, err error) {
	ctx.Error(err)
	ctx.Abort()
}
