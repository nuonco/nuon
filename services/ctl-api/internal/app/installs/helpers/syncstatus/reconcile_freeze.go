package syncstatus

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/pkg/shortid"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx/keys"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/driftresolution"
)

type SetFreezeRequest struct {
	ResourceID      string     `json:"resource_id" validate:"required"`
	Scope           string     `json:"scope" validate:"required,oneof=resource dependents both release" enums:"resource,dependents,both,release"`
	FreezeID        string     `json:"freeze_id,omitempty" validate:"required_if=Scope release"`
	ExpectedEdits   int        `json:"expected_edits,omitempty" validate:"min=0"`
	Reason          string     `json:"reason,omitempty" validate:"max=500"`
	Reminder        string     `json:"reminder,omitempty" validate:"omitempty,datetime=2006-01-02"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	DurationMinutes int        `json:"duration_minutes,omitempty" validate:"omitempty,min=1,max=525600,excluded_with=ExpiresAt"`
}

func (view *InstallReconcile) applyFreezes(children map[string][]string, stack *app.InstallStack, preview bool) {
	if len(view.Freezes) == 0 && !preview {
		return
	}
	byID := map[string]*InstallReconcileResource{}
	for i := range view.Resources {
		r := &view.Resources[i]
		byID[r.ID] = r
		if stack != nil {
			children[stack.ID] = append(children[stack.ID], r.ID)
		}
	}
	for _, root := range byID {
		if !preview && !slices.ContainsFunc(view.Freezes, func(h app.InstallReconcileFreeze) bool { return h.ResourceID == root.ID && h.Scope != "resource" }) {
			continue
		}
		seen := map[string]bool{root.ID: true}
		var visit func(string)
		visit = func(id string) {
			for _, child := range children[id] {
				if !seen[child] && byID[child] != nil {
					seen[child] = true
					root.DependentIDs = append(root.DependentIDs, child)
					visit(child)
				}
			}
		}
		visit(root.ID)
	}
	for _, hold := range view.Freezes {
		root := byID[hold.ResourceID]
		ids := children[hold.ResourceID]
		if root != nil {
			if hold.Scope != "dependents" {
				root.FrozenBy = append(root.FrozenBy, root.ID)
			}
			ids = root.DependentIDs
		}
		if hold.Scope != "resource" {
			for _, id := range ids {
				byID[id].FrozenBy = append(byID[id].FrozenBy, hold.ResourceID)
			}
		}
	}
	for _, r := range view.Resources {
		if len(r.FrozenBy) > 0 {
			for _, child := range children[r.ID] {
				if downstream := byID[child]; downstream != nil {
					downstream.FrozenUpstreams = append(downstream.FrozenUpstreams, r.Name)
				}
			}
		}
	}
}

func (view *InstallReconcile) retryTouchesFreeze() bool {
	return slices.ContainsFunc(view.Resources, func(r InstallReconcileResource) bool {
		return len(r.FrozenBy) > 0 && slices.Contains(view.LatestRun.resourceIDs, r.ID)
	})
}

type FreezeHistory struct {
	Freezes []app.InstallReconcileFreeze `json:"freezes"`
	Next    string                       `json:"next,omitempty"`
}

func (s *Helpers) ReleasedFreezes(ctx context.Context, install *app.Install, before string) (*FreezeHistory, error) {
	q := s.db.WithContext(ctx).Model(&app.InstallReconcileFreeze{}).Where(app.InstallReconcileFreeze{OrgID: install.OrgID, InstallID: install.ID}).Where("released_at IS NOT NULL").Session(&gorm.Session{})
	if before != "" {
		q = q.Where("(released_at,id) < (?)", q.Select("released_at,id").Where(app.InstallReconcileFreeze{ID: before}))
	}
	page := &FreezeHistory{}
	if err := q.Order("released_at DESC, id DESC").Limit(26).Find(&page.Freezes).Error; err != nil {
		return nil, err
	}
	if len(page.Freezes) > 25 {
		page.Freezes = page.Freezes[:25]
		page.Next = page.Freezes[24].ID
	}
	return page, nil
}

const activeFreeze = "released_at IS NULL AND (expires_at IS NULL OR expires_at > statement_timestamp())"

func expireDueFreezes(db *gorm.DB) error {
	return db.Model(&app.InstallReconcileFreeze{}).Where("released_at IS NULL AND expires_at <= statement_timestamp()").Updates(map[string]any{
		"released_at": gorm.Expr("expires_at"), "expired": true, "recheck_pending": true,
	}).Error
}

func (s *Helpers) ExpireFreezes(ctx context.Context) error {
	db := s.db.WithContext(ctx)
	if err := expireDueFreezes(db); err != nil {
		return err
	}
	var ids []string
	if err := db.Model(&app.InstallReconcileFreeze{}).Where("recheck_pending = true").Pluck("id", &ids).Error; err != nil {
		return err
	}
	var failures []error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			var hold app.InstallReconcileFreeze
			result := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where(app.InstallReconcileFreeze{ID: id, RecheckPending: true}).Find(&hold)
			if result.Error != nil || result.RowsAffected == 0 {
				return result.Error
			}
			ctx := cctx.SetAccountIDContext(cctx.SetOrgIDContext(ctx, hold.OrgID), hold.Revisions[len(hold.Revisions)-1].ActorID)
			mode, err := s.installs.InstallReconcileMode(ctx, hold.InstallID)
			if err != nil {
				return err
			}
			if mode == app.InstallReconcileModeContinuous {
				if err := s.NotifyTargetChanged(ctx, hold.OrgID, hold.InstallID, "unfreeze", 1, app.ReconcileSource{Kind: "unfreeze", ID: hold.ID}); err != nil {
					return err
				}
			}
			return tx.Model(&hold).Update("recheck_pending", false).Error
		})
		if err != nil {
			failures = append(failures, fmt.Errorf("recheck freeze %s: %w", id, err))
		}
	}
	return errors.Join(failures...)
}

func (s *Helpers) SetFreeze(ctx context.Context, install *app.Install, req *SetFreezeRequest) (*InstallReconcile, error) {
	conflict := stderr.ErrConflict{Err: errors.New("stale freeze"), Description: "The freeze changed. Review the latest state and try again."}
	var released bool
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		locked, err := driftresolution.LockInstall(ctx, tx, install.ID)
		if err != nil {
			return err
		}
		install.AppConfigID, install.ReconcileMode = locked.AppConfigID, locked.ReconcileMode
		actor := keys.CreatedByIDFromContext(ctx)
		now := time.Now().UTC()
		var hold app.InstallReconcileFreeze
		if req.FreezeID != "" {
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(app.InstallReconcileFreeze{OrgID: install.OrgID, InstallID: install.ID, ResourceID: req.ResourceID, ID: req.FreezeID}).Where(activeFreeze).Take(&hold).Error
			if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && len(hold.Revisions) != req.ExpectedEdits+1) {
				return conflict
			}
			if err != nil {
				return err
			}
		}
		if req.Scope == "release" {
			if hold.ID == "" {
				return conflict
			}
			released = true
			return tx.Model(&hold).Updates(app.InstallReconcileFreeze{ReleasedAt: &now, ReleasedByID: actor}).Error
		}
		expires := req.ExpiresAt
		if req.DurationMinutes > 0 {
			end := now.Add(time.Duration(req.DurationMinutes) * time.Minute)
			expires = &end
		}
		if expires != nil {
			end := expires.UTC().Truncate(time.Microsecond)
			if !end.After(now) {
				return stderr.ErrUser{Err: errors.New("invalid expiration"), Description: "Choose a future expiration time."}
			}
			expires = &end
		}
		view, err := s.WithDB(tx).reconcileState(ctx, install, stateRead{stackDiff: true})
		if err != nil {
			return err
		}
		if hold.ID == "" && slices.ContainsFunc(view.Freezes, func(h app.InstallReconcileFreeze) bool { return h.ResourceID == req.ResourceID }) {
			return conflict
		}
		name := "stack"
		valid := view.Stack != nil && view.Stack.ID == req.ResourceID && req.Scope == "dependents"
		for _, r := range view.Resources {
			if r.ID == req.ResourceID {
				name = r.Name
				valid = req.Scope == "resource" || (len(r.DependentIDs) > 0 && (req.Scope == "both" || req.Scope == "dependents"))
			}
		}
		if !valid && (hold.ID == "" || req.Scope != hold.Scope) {
			return stderr.ErrUser{Err: errors.New("invalid freeze scope"), Description: "Select an available freeze scope for this resource."}
		}
		reason := strings.TrimSpace(req.Reason)
		if hold.ID == "" {
			hold = app.InstallReconcileFreeze{ID: shortid.NewNanoID("irf"), OrgID: install.OrgID, InstallID: install.ID, ResourceID: req.ResourceID, ResourceName: name, CreatedAt: now, CreatedByID: actor}
		} else if hold.Scope == req.Scope && hold.Reason == reason && hold.Reminder == req.Reminder && (hold.ExpiresAt == expires || (expires != nil && hold.ExpiresAt != nil && expires.Equal(*hold.ExpiresAt))) {
			return nil
		} else {
			released = hold.Scope != req.Scope && req.Scope != "both"
		}
		hold.Scope, hold.Reason, hold.Reminder = req.Scope, reason, req.Reminder
		hold.ExpiresAt = expires
		hold.Revisions = append(hold.Revisions, app.ReconcileFreezeRevision{Scope: req.Scope, Reason: reason, Reminder: req.Reminder, ExpiresAt: expires, At: now, ActorID: actor})
		if req.FreezeID == "" {
			if err := expireDueFreezes(tx.Where(app.InstallReconcileFreeze{InstallID: install.ID, ResourceID: req.ResourceID})); err != nil {
				return err
			}
			return tx.Create(&hold).Error
		}
		return tx.Model(&hold).Select("Scope", "Reason", "Reminder", "ExpiresAt", "Revisions").Updates(&hold).Error
	})
	if err != nil {
		return nil, err
	}
	if released && install.EffectiveReconcileMode() == app.InstallReconcileModeContinuous {
		source := app.ReconcileSource{Kind: "unfreeze", ID: fmt.Sprintf("%s:%d", req.FreezeID, req.ExpectedEdits)}
		if err := s.NotifyTargetChanged(ctx, install.OrgID, install.ID, "unfreeze", 1, source); err != nil {
			return nil, stderr.ErrConflict{Err: err, Description: "The freeze changed, but Continuous reconciliation could not start. Check the install and reconcile again."}
		}
	}
	return s.ReadReconcileSummary(ctx, install)
}
