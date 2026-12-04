package account

import (
	"context"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/pkg/analytics/events"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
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
		if err := authority.RequireAnyOrgOperation(invite.OrgID, permissions.OrgInviteCreate); err != nil {
			return err
		}
		if err := client.requirePresetGrant(ctx, invite.OrgID, invite.RoleType, authority); err != nil {
			return err
		}
		return tx.Create(invite).Error
	})
}

func (h *Client) AcceptInvite(ctx context.Context, invite *app.OrgInvite, acct *app.Account) error {
	ctx = cctx.Snapshot(ctx)
	if err := h.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockOrgMembership(tx, invite.OrgID); err != nil {
			return err
		}
		member, err := lockCustomerAccount(tx, invite.OrgID, acct.ID)
		if err != nil {
			return err
		}
		var current app.OrgInvite
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where(app.OrgInvite{ID: invite.ID, OrgID: invite.OrgID, Email: member.Email}).Take(&current).Error; err != nil {
			return err
		}
		if current.Status == app.OrgInviteStatusAccepted {
			return nil
		}
		if current.Status != app.OrgInviteStatusPending {
			return fmt.Errorf("invite is not pending")
		}
		roleType := current.RoleType
		if roleType == "" {
			roleType = app.RoleTypeOrgAdmin
		}
		if err := h.withDB(tx).auditAccess(ctx, current.OrgID, member.ID, "invite_accept", func(ctx context.Context, client *Client) error {
			return client.AddOrgRole(ctx, current.OrgID, member.ID, roleType)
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
		return nil
	}); err != nil {
		return err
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
