package require

import (
	"bufio"
	"errors"
	"net"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

// Collection declares the operation and domain-owned resource query for a list.
// A nested list also declares a Point or Organization rule for its parent.
func Collection(operation permissions.OperationID, resources func(*gin.Context) (*authz.Resources, error)) Rule {
	return Rule{collection: resources, operation: operation,
		description: RequirementDescription{Kind: "collection", Operations: []permissions.OperationID{operation}}}
}

// ParentOrChild is the parent rule for a nested list. It admits callers that can
// perform parentOp on the parent, and callers whose narrower grants reach at
// least one child, so they can list what they see. Everyone else gets 404, as
// for a point read of the parent. child returns the target of one child of the
// resolved parent that the selection admits, or gorm.ErrRecordNotFound.
func ParentOrChild(parentOp permissions.OperationID, parent func(*gin.Context) (permissions.Target, error),
	childOp permissions.OperationID, children func(*gin.Context) (*authz.Resources, error),
	child func(*gin.Context, *authz.Selection) (permissions.Target, error),
) Rule {
	return All(func(ctx *gin.Context) ([]authz.Requirement, error) {
		target, err := parent(ctx)
		if err != nil {
			return nil, err
		}
		authority, err := authz.RequestAuthority(ctx.Request.Context())
		if err != nil {
			return nil, err
		}
		if authority.Check(parentOp, target).Matched {
			return []authz.Requirement{{Operation: parentOp, Target: target}}, nil
		}
		resources, err := children(ctx)
		if err != nil {
			return nil, err
		}
		selection, err := authority.Select(childOp, resources)
		if err != nil {
			return nil, err
		}
		target, err = child(ctx, selection)
		if err != nil {
			return nil, err
		}
		return []authz.Requirement{{Operation: childOp, Target: target}}, nil
	}).Describe(RequirementDescription{Kind: "dynamic", Operations: []permissions.OperationID{parentOp},
		Conditional: []ConditionalOperation{{Operation: childOp, When: "the caller can read one of the parent's children but not the parent"}}})
}

// CollectionScope returns a GORM scope that filters a handler's query to the
// resources authorized by its route's Collection rule. Use it with db.Scopes;
// column identifies the declared resource, such as apps.id or a child's app_id.
// Qualify the column when joining tables, and apply the scope to each query that
// produces rows, counts or aggregates so filtering precedes pagination.
// Execute the scoped query before returning success, even for empty results:
// dry-run subqueries do not satisfy the route's collection-consumption check.
// Missing collection authority or prebuilt Raw SQL adds an error to the query.
func CollectionScope(ctx *gin.Context, column clause.Column) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		access, err := Access(ctx)
		if err != nil {
			db.AddError(err)
			return db
		}
		selection, err := access.Collection()
		if err != nil {
			db.AddError(err)
			return db
		}
		return selection.Scope(column)(db)
	}
}

// collectionWriter checks consumption before committing any successful response,
// including streamed bodies. An omitted filter produces an error response.
type collectionWriter struct {
	gin.ResponseWriter
	selection *authz.Selection
	blocked   bool
}

func (w *collectionWriter) allow() bool {
	if w.blocked {
		return false
	}
	if !w.selection.Applied() && w.Status() < http.StatusBadRequest {
		w.blocked = true
		for key := range w.Header() {
			delete(w.Header(), key)
		}
		w.Header().Set("Content-Type", "application/json")
		w.ResponseWriter.WriteHeader(http.StatusInternalServerError)
		_, _ = w.ResponseWriter.WriteString(`{"error":"collection authorization was not applied"}`)
		return false
	}
	return true
}

func (w *collectionWriter) WriteHeaderNow() {
	if w.allow() {
		w.ResponseWriter.WriteHeaderNow()
	}
}

func (w *collectionWriter) Write(data []byte) (int, error) {
	if !w.allow() {
		return 0, errors.New("unconsumed collection authorization")
	}
	return w.ResponseWriter.Write(data)
}

func (w *collectionWriter) WriteString(data string) (int, error) {
	if !w.allow() {
		return 0, errors.New("unconsumed collection authorization")
	}
	return w.ResponseWriter.WriteString(data)
}

func (w *collectionWriter) Flush() {
	if w.allow() {
		w.ResponseWriter.Flush()
	}
}

func (w *collectionWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return nil, nil, errors.New("collection responses cannot hijack the connection")
}
