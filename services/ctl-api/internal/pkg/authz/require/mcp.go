package require

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx/keys"
)

type mcpDeclarationKey struct{}
type mcpAccessKey struct{}
type mcpRequestedOrgKey struct{}

func WithMCPRequestedOrg(ctx context.Context, requested bool) context.Context {
	return context.WithValue(ctx, mcpRequestedOrgKey{}, requested)
}

func mcpOrgError(ctx context.Context) error {
	if requested, _ := ctx.Value(mcpRequestedOrgKey{}).(bool); requested {
		return stderr.ErrAuthorization{Err: fmt.Errorf("organization access denied"), Code: "org_access_unavailable", Description: "organization not found or unavailable to this account; check the selected organization or ask an administrator to review your access"}
	}
	return stderr.ErrAuthorization{Err: fmt.Errorf("org ID was empty"), Code: "org_context_required", Description: "select an organization with nuon orgs select, or retry with the X-Nuon-Org-ID header"}
}

const MCPAuthorizationMetadata = "nuon.co/authorization"

// MCPRule keeps a typed resolver and its discovery metadata together, allowing
// domain helpers to share one declaration across several tools.
type MCPRule[In any] struct {
	resolve     func(context.Context, In, *authz.Authority) (*authz.AccessContext, error)
	description RequirementDescription
}

func MCPResolve[In any](description RequirementDescription, resolve func(context.Context, In, *authz.Authority) (*authz.AccessContext, error)) MCPRule[In] {
	return MCPRule[In]{resolve: resolve, description: description}
}

// MCPMiddleware rejects undeclared tools before their handlers run. Install it
// before registering tools; each native registration wraps it with its declaration.
func MCPMiddleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if method == "tools/call" {
			call, ok := req.(*mcp.CallToolRequest)
			if !ok || call.Params == nil || ctx.Value(mcpDeclarationKey{}) != call.Params.Name {
				return nil, fmt.Errorf("tool has no native authorization declaration")
			}
		}
		return next(ctx, method, req)
	}
}

// MCPTool resolves and checks canonical resources before invoking a typed tool.
// The resolver uses Authority.Require/RequireCollection, shared with HTTP domains.
func MCPTool[In, Out any](server *mcp.Server, tool *mcp.Tool,
	rule MCPRule[In], handler mcp.ToolHandlerFor[In, Out]) {
	if tool.Meta == nil {
		tool.Meta = make(mcp.Meta)
	}
	tool.Meta[MCPAuthorizationMetadata] = []RequirementDescription{rule.description}
	declareMCP(server, tool.Name)
	mcp.AddTool(server, tool, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		var zero Out
		if err := mcpIdentity(ctx, tool); err != nil {
			return mcpToolError[Out](ctx, err)
		}
		if keys.OrgIDFromContext(ctx) == "" {
			return mcpToolError[Out](ctx, mcpOrgError(ctx))
		}
		authority, err := authz.RequestAuthority(ctx)
		if err != nil || rule.resolve == nil {
			return nil, zero, fmt.Errorf("native authorization required")
		}
		access, err := rule.resolve(ctx, in, authority)
		if err != nil {
			return mcpToolError[Out](ctx, err)
		}
		if !access.Matches(authority) {
			return nil, zero, fmt.Errorf("missing or mismatched checked tool access")
		}
		result, out, err := handler(context.WithValue(ctx, mcpAccessKey{}, access), req, in)
		if err != nil {
			return mcpToolError[Out](ctx, err)
		}
		if selection, collectionErr := access.Collection(); collectionErr == nil && !selection.Applied() {
			return nil, zero, fmt.Errorf("collection authorization was not applied")
		}
		return result, out, nil
	})
}

// MCPIdentityTool registers an account-self tool that needs no selected org.
func MCPIdentityTool[In, Out any](server *mcp.Server, tool *mcp.Tool, handler mcp.ToolHandlerFor[In, Out]) {
	if tool.Meta == nil {
		tool.Meta = make(mcp.Meta)
	}
	tool.Meta[MCPAuthorizationMetadata] = []RequirementDescription{{Kind: "identity"}}
	declareMCP(server, tool.Name)
	mcp.AddTool(server, tool, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		if err := mcpIdentity(ctx, tool); err != nil {
			return mcpToolError[Out](ctx, err)
		}
		result, out, err := handler(ctx, req, in)
		if err != nil {
			return mcpToolError[Out](ctx, err)
		}
		return result, out, nil
	})
}

func MCPAccess(ctx context.Context) (*authz.AccessContext, error) {
	authority, err := authz.RequestAuthority(ctx)
	if err != nil {
		return nil, err
	}
	access, _ := ctx.Value(mcpAccessKey{}).(*authz.AccessContext)
	if !access.Matches(authority) {
		return nil, fmt.Errorf("missing or mismatched checked tool access")
	}
	return access, nil
}

func declareMCP(server *mcp.Server, name string) {
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if call, ok := req.(*mcp.CallToolRequest); method == "tools/call" && ok && call.Params != nil && call.Params.Name == name {
				ctx = context.WithValue(ctx, mcpDeclarationKey{}, name)
			}
			return next(ctx, method, req)
		}
	})
}

func mcpIdentity(ctx context.Context, tool *mcp.Tool) error {
	acct, err := cctx.AccountFromContext(ctx)
	if err != nil || acct == nil || acct.ID == "" || cctx.TokenIDFromContext(ctx) == "" {
		return fmt.Errorf("authentication required")
	}
	if keys.TokenRoleFromContext(ctx) == string(app.RoleTypeOrgReadOnly) && (tool.Annotations == nil || !tool.Annotations.ReadOnlyHint) {
		return stderr.ErrAuthorization{Err: fmt.Errorf("this access token is read-only"), Code: "credential_read_only", Description: "This access token is read-only. Re-authorize with a write-capable OAuth scope before making changes."}
	}
	return nil
}

func mcpToolError[Out any](ctx context.Context, err error) (*mcp.CallToolResult, Out, error) {
	var zero Out
	response, ok := stderr.AuthorizationResponse(ctx, err)
	if !ok {
		var notFound stderr.ErrNotFound
		if !errors.As(err, &notFound) && !errors.Is(err, gorm.ErrRecordNotFound) && !errors.Is(err, authz.ErrDenied) {
			return nil, zero, err
		}
		hidden := stderr.ConcealedResource()
		response = stderr.ErrResponse{Error: hidden.Error(), Description: hidden.Description, UserError: true}
	}
	data, marshalErr := json.Marshal(response)
	if marshalErr != nil {
		return nil, zero, marshalErr
	}
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, zero, nil
}
