package authz

import (
	"context"
	"errors"
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

var ErrDenied = errors.New("authorization denied")

// Identity ties an authority snapshot to an authenticated credential and selected org.
type Identity struct {
	AccountID    string
	CredentialID string
	OrgID        string
}

// Requirement pairs an operation with a canonical target resolved by the caller.
// Target ownership and ancestry come from trusted resource lookups.
type Requirement struct {
	Operation permissions.OperationID
	Target    permissions.Target
}

// Authority evaluates operations against a request-local snapshot of native grants.
// Load it again for each request so subsequent requests observe binding revocation.
type Authority struct {
	identity Identity
	catalog  *permissions.Catalog
	grants   []*permissions.CompiledGrant
}

// LoadAuthority builds the request's authority from the account's native bindings
// in the selected org. It requires an authenticated identity: the caller validates
// the credential, its account association and its restrictions before loading.
func (c *Client) LoadAuthority(ctx context.Context, identity Identity) (*Authority, error) {
	if identity.AccountID == "" || identity.CredentialID == "" {
		return nil, fmt.Errorf("authority requires authenticated account and credential IDs")
	}
	catalog, err := permissions.DefaultCatalog()
	if err != nil {
		return nil, err
	}
	grants, err := c.LoadBindingGrants(ctx, identity.OrgID, identity.AccountID)
	if err != nil {
		return nil, err
	}
	return &Authority{identity: identity, catalog: catalog, grants: grants}, nil
}

func (a *Authority) HasGrants() bool {
	return len(a.grants) > 0
}

// Check reports whether the snapshot grants the operation on the resolved target.
func (a *Authority) Check(operation permissions.OperationID, target permissions.Target) permissions.PermissionMatch {
	if a == nil || a.catalog == nil {
		return permissions.PermissionMatch{Reason: permissions.ReasonInvalidGrant}
	}
	if target.OrgID != a.identity.OrgID {
		return permissions.PermissionMatch{Reason: permissions.ReasonInvalidTarget}
	}
	return a.catalog.Match(permissions.Check{Operation: operation, Target: target, Grants: a.grants})
}

// Require checks every requirement and returns the checked targets for downstream use.
// An empty set is denied rather than treated as a successful check.
func (a *Authority) Require(requirements ...Requirement) (*AccessContext, error) {
	return (&AccessContext{authority: a}).Require(requirements...)
}

func (a *Authority) RequireCollection(operation permissions.OperationID, resources *Resources) (*AccessContext, error) {
	return (&AccessContext{authority: a}).Select(operation, resources)
}

const authorityKey = "nuon.authz.authority"

func WithAuthority(ctx context.Context, authority *Authority) context.Context {
	return context.WithValue(ctx, authorityKey, authority)
}

func (c *Client) LoadRequestAuthority(ctx context.Context) (*Authority, error) {
	if ctx.Value(authorityKey) != nil {
		return RequestAuthority(ctx)
	}
	accountID, err := cctx.AccountIDFromContext(ctx)
	if err != nil {
		return nil, err
	}
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return nil, err
	}
	return c.LoadAuthority(ctx, Identity{
		AccountID: accountID, CredentialID: cctx.TokenIDFromContext(ctx), OrgID: orgID,
	})
}

// RequestAuthority retrieves the snapshot and verifies that its identity matches
// the request's authenticated account, credential and selected org.
func RequestAuthority(ctx cctx.ValueContext) (*Authority, error) {
	authority, _ := ctx.Value(authorityKey).(*Authority)
	if authority == nil || authority.catalog == nil {
		return nil, fmt.Errorf("%w: native request authority was not loaded", ErrDenied)
	}
	account, err := cctx.AccountFromContext(ctx)
	if err != nil {
		return nil, err
	}
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if account == nil || authority.identity != (Identity{
		AccountID: account.ID, CredentialID: cctx.TokenIDFromContext(ctx), OrgID: orgID,
	}) {
		return nil, fmt.Errorf("%w: authority does not match the authenticated request", ErrDenied)
	}
	return authority, nil
}
