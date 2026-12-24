package account

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type accessAuditContextKey struct{}

func (c *Client) auditAccess(ctx context.Context, orgID, accountID, source string, mutate func(context.Context, *Client) error) error {
	ctx = cctx.Snapshot(ctx)
	if ctx.Value(accessAuditContextKey{}) != nil {
		return mutate(ctx, c.withDB(c.db.WithContext(ctx)))
	}
	if orgID == "" || accountID == "" || source == "" {
		return fmt.Errorf("access audit requires org, account, and source")
	}
	read := func() ([]app.AccessBindingSnapshot, error) {
		var bindings []app.RoleBinding
		if err := c.db.WithContext(ctx).
			Where(app.RoleBinding{OrgID: orgID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID}).
			Order("role_id, scope_kind, scope_id, source, id").Find(&bindings).Error; err != nil {
			return nil, err
		}
		snapshot := make([]app.AccessBindingSnapshot, 0, len(bindings))
		for _, binding := range bindings {
			snapshot = append(snapshot, app.AccessBindingSnapshot{
				ID: binding.ID, RoleID: binding.RoleID, ScopeKind: binding.ScopeKind,
				ScopeID: binding.ScopeID, Source: binding.Source,
			})
		}
		return snapshot, nil
	}
	before, err := read()
	if err != nil {
		return fmt.Errorf("read access before mutation: %w", err)
	}
	mutationCtx := context.WithValue(ctx, accessAuditContextKey{}, true)
	if err := mutate(mutationCtx, c.withDB(c.db.WithContext(mutationCtx))); err != nil {
		return err
	}
	after, err := read()
	if err != nil {
		return fmt.Errorf("read access after mutation: %w", err)
	}
	if slices.Equal(before, after) {
		return nil
	}
	if err := supersedeSignupOffers(c.db.WithContext(ctx), orgID, accountID); err != nil {
		return fmt.Errorf("close signup offers: %w", err)
	}
	roleCatalog, err := c.authzClient.LoadRoleCatalog(ctx, orgID)
	if err != nil {
		return err
	}
	fingerprint := func(bindings []app.AccessBindingSnapshot) (string, error) {
		data, err := json.Marshal(struct {
			OrgID           string                      `json:"org_id"`
			AccountID       string                      `json:"account_id"`
			CatalogRevision string                      `json:"catalog_revision"`
			Bindings        []app.AccessBindingSnapshot `json:"bindings"`
		}{orgID, accountID, roleCatalog.Revision, bindings})
		if err != nil {
			return "", err
		}
		hash := sha256.Sum256(data)
		return hex.EncodeToString(hash[:]), nil
	}
	actorID, _ := cctx.AccountIDFromContext(ctx)
	event := app.AccessAuditEvent{
		OrgID: orgID, AccountID: accountID, ActorAccountID: actorID,
		ActorCredentialID: cctx.TokenIDFromContext(ctx), TraceID: cctx.TraceIDFromContext(ctx),
		Source: source, BeforeBindings: before, AfterBindings: after, CatalogRevision: roleCatalog.Revision,
	}
	if event.BeforeFingerprint, err = fingerprint(before); err != nil {
		return err
	}
	if event.AfterFingerprint, err = fingerprint(after); err != nil {
		return err
	}
	if err := c.db.WithContext(ctx).Create(&event).Error; err != nil {
		return fmt.Errorf("create access audit event: %w", err)
	}
	return nil
}
