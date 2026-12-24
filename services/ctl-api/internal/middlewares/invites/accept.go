package invites

import (
	"context"

	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func (m *middleware) handleInvites(ctx context.Context, acct *app.Account) error {
	var invites []app.OrgInvite
	res := m.db.
		WithContext(ctx).
		Scopes(app.InviteEmail(acct.Email)).
		Where(app.OrgInvite{Status: app.OrgInviteStatusPending}).
		Select("DISTINCT ON (org_id) *").Order("org_id, created_at DESC, id DESC").
		Find(&invites)
	if res.Error != nil {
		return res.Error
	}
	if len(invites) < 1 {
		return nil
	}

	for _, invite := range invites {
		if err := m.accounts.AcceptInvite(ctx, &invite, acct); err != nil {
			m.l.Warn("unable to accept org invite", zap.String("invite_id", invite.ID), zap.String("org_id", invite.OrgID), zap.Error(err))
		}
	}

	return nil
}
