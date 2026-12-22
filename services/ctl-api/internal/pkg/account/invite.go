package account

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/pkg/analytics/events"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (c *Client) CreateOrgInvite(ctx context.Context, invite *app.OrgInvite) error {
	ctx = cctx.Snapshot(ctx)
	return c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		client := c.withDB(tx)
		if err := client.lockManagementCaller(ctx, invite.OrgID, ""); err != nil {
			return err
		}
		authority, err := client.authzClient.LoadManagementAuthority(ctx, invite.OrgID)
		if err != nil {
			return err
		}
		if err := authority.RequireAnyOrgOperation(invite.OrgID, permissions.InviteCreate); err != nil {
			return err
		}
		if invite.Bindings == nil {
			key, err := orgRoleKey(invite.RoleType)
			if err != nil {
				return accessFailure(http.StatusBadRequest, "invalid_invite", "role_type must be org_admin or org_read_only")
			}
			definition, err := authz.New(authz.Params{DB: tx}).StandardRole(ctx, invite.OrgID, key)
			if err != nil {
				return err
			}
			invite.Bindings = []app.OrgInviteBinding{{RoleID: definition.ID, Scope: permissions.BindingScope{Kind: permissions.KindOrg, ID: invite.OrgID}}}
		} else if invite.RoleType != "" {
			return accessFailure(http.StatusBadRequest, "invalid_invite", "send either role_type or bindings, not both")
		}
		if len(invite.Bindings) == 0 {
			return accessFailure(http.StatusBadRequest, "invalid_invite", "an invite requires at least one binding")
		}
		callerID, err := cctx.AccountIDFromContext(ctx)
		if err != nil {
			return err
		}
		for index, binding := range invite.Bindings {
			if err := client.requireStandardRole(invite.OrgID, index, binding.RoleID); err != nil {
				return err
			}
			if _, err := client.checkBinding(ctx, invite.OrgID, callerID, BindingAssignment(binding), authority); err != nil {
				return assignmentError(err, index)
			}
		}
		if err := supersedeSignupOffersByEmail(tx, invite.OrgID, invite.Email); err != nil {
			return err
		}
		return tx.Create(invite).Error
	})
}

func (h *Client) AcceptInvite(ctx context.Context, invite *app.OrgInvite, acct *app.Account) error {
	ctx = cctx.Snapshot(ctx)
	accepted := false
	if err := h.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockOrgMembership(tx, invite.OrgID); err != nil {
			return err
		}
		member, err := lockCustomerAccount(tx, invite.OrgID, acct.ID)
		if err != nil {
			return err
		}
		var matches []app.OrgInvite
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Scopes(app.InviteEmail(member.Email)).
			Where(app.OrgInvite{OrgID: invite.OrgID}).
			Order("created_at DESC, id DESC").Find(&matches).Error; err != nil {
			return err
		}
		if len(matches) == 0 {
			return gorm.ErrRecordNotFound
		}
		current := matches[0]
		if len(matches) > 1 {
			if err := tx.Where(app.OrgInvite{Status: app.OrgInviteStatusPending}).Delete(matches[1:]).Error; err != nil {
				return err
			}
		}
		if current.Status == app.OrgInviteStatusAccepted {
			return nil
		}
		if current.ID != invite.ID || current.Status != app.OrgInviteStatusPending {
			return fmt.Errorf("invite is not the latest pending invite")
		}
		if err := h.withDB(tx).auditAccess(ctx, current.OrgID, member.ID, "invite_accept", func(ctx context.Context, client *Client) error {
			return client.applyInvite(ctx, &current, member.ID)
		}); err != nil {
			return fmt.Errorf("unable to add account role: %w", err)
		}
		res := tx.Model(&current).Updates(app.OrgInvite{Status: app.OrgInviteStatusAccepted})
		if res.Error != nil {
			return fmt.Errorf("unable to update invite: %w", res.Error)
		}
		if res.RowsAffected < 1 {
			return fmt.Errorf("invite not found %w", gorm.ErrRecordNotFound)
		}
		accepted = true
		return nil
	}); err != nil {
		return err
	}
	if !accepted {
		return nil
	}

	// send a notification to the correct org event flow that it was accepted
	cctx.SetOrgContext(ctx, &invite.Org)

	h.analyticsClient.Track(ctx, events.InviteAccepted, map[string]interface{}{
		"invite_id": invite.ID,
		"email":     invite.Email,
		"org_id":    invite.OrgID,
		"role_type": invite.RoleType,
	})

	// return nil
	return nil
}

func (c *Client) applyInvite(ctx context.Context, invite *app.OrgInvite, accountID string) error {
	if len(invite.Bindings) == 0 {
		return accessFailure(http.StatusConflict, "invalid_invite", "invite grants no access; revoke it and send a new invite")
	}
	return c.applyInviteBindings(ctx, invite.OrgID, accountID, invite.Bindings)
}

func (c *Client) applyInviteBindings(ctx context.Context, orgID, accountID string, bindings []app.OrgInviteBinding) error {
	for index, binding := range bindings {
		if err := c.requireStandardRole(orgID, index, binding.RoleID); err != nil {
			return err
		}
		if _, err := c.grantBinding(ctx, orgID, accountID, BindingAssignment(binding), nil); err != nil {
			return assignmentError(err, index)
		}
	}
	return nil
}

func (c *Client) RevokeOrgInvite(ctx context.Context, orgID, inviteID string) (*app.OrgInvite, error) {
	var invite app.OrgInvite
	err := c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(app.OrgInvite{ID: inviteID, OrgID: orgID}).Take(&invite).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return stderr.ErrNotFound{Err: err}
			}
			return err
		}
		if invite.Status != app.OrgInviteStatusPending {
			return stderr.ErrUser{Err: fmt.Errorf("only pending invites can be revoked"), Description: "only pending invites can be revoked"}
		}
		invite.Status = app.OrgInviteStatusRevoked
		if err := tx.Model(&invite).Updates(app.OrgInvite{Status: app.OrgInviteStatusRevoked}).Error; err != nil {
			return err
		}
		if err := tx.Scopes(app.InviteEmail(invite.Email)).
			Where(app.OrgInvite{OrgID: orgID, Status: app.OrgInviteStatusPending}).
			Where("created_at <= ?", invite.CreatedAt).
			Delete(&app.OrgInvite{}).Error; err != nil {
			return err
		}
		return tx.Delete(&invite).Error
	})
	if err != nil {
		return nil, err
	}
	return &invite, nil
}
