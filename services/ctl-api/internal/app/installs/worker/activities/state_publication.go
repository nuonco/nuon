package activities

import (
	"context"
	"encoding/json"
	"time"

	"github.com/pkg/errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	pkgstate "github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/blobstore"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
	statepartials "github.com/nuonco/nuon/services/ctl-api/internal/pkg/state"
)

type StatePublicationScope struct {
	Partials            []statepartials.PartialName
	ComponentNames      []string
	ActionWorkflowNames []string
}

func (a *Activities) publishState(ctx context.Context, tx *gorm.DB, req *SaveStateRequest) (*app.InstallState, error) {
	if err := lockInstallForStatePublication(tx, req.InstallID); err != nil {
		return nil, err
	}

	latest, err := latestPublishedStateRow(tx, req.InstallID, req.Scope != nil)
	if err != nil {
		return nil, err
	}

	var latestState *pkgstate.State
	if latest != nil && req.Scope != nil {
		latestState, _ = latest.GetState(ctx, a.cfg != nil && a.cfg.BlobReadEnabled)
		if latestState == nil {
			return nil, errors.New("latest install state is unreadable; refusing partial publication")
		}
	}

	published, err := mergeStatePublication(latestState, req.State, req.Scope)
	if err != nil {
		return nil, err
	}

	var previousCreatedAt time.Time
	if latest != nil {
		previousCreatedAt = latest.CreatedAt
	}
	createdAt, err := statePublicationTime(tx, previousCreatedAt)
	if err != nil {
		return nil, err
	}

	stateJSON, err := json.Marshal(published)
	if err != nil {
		return nil, errors.Wrap(err, "unable to marshal install state for blob")
	}

	obj := &app.InstallState{
		CreatedAt:       createdAt,
		UpdatedAt:       createdAt,
		InstallID:       req.InstallID,
		TriggeredByID:   req.TriggeredByID,
		TriggeredByType: req.TriggeredByType,
		State:           published,
		GeneratedBy:     req.GeneratedBy,
		StateBlob:       &blobstore.Blob{},
	}
	obj.StateBlob.Set(string(stateJSON))

	if res := tx.Create(obj); res.Error != nil {
		return nil, errors.Wrap(res.Error, "unable to create install state")
	}
	return obj, nil
}

func lockInstallForStatePublication(tx *gorm.DB, installID string) error {
	var install app.Install
	res := tx.Unscoped().
		Scopes(scopes.WithDisableViews).
		Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).
		Select("id").
		Where(app.Install{ID: installID}).
		First(&install)
	if res.Error != nil {
		return errors.Wrap(res.Error, "unable to lock install for state publication")
	}
	return nil
}

func latestPublishedStateRow(tx *gorm.DB, installID string, withState bool) (*app.InstallState, error) {
	var row app.InstallState
	q := tx.Where(app.InstallState{InstallID: installID}).
		Order("created_at DESC").
		Limit(1)
	if !withState {
		q = q.Select("id", "created_at")
	}
	res := q.Find(&row)
	if res.Error != nil {
		return nil, errors.Wrap(res.Error, "unable to read latest install state")
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return &row, nil
}

func statePublicationTime(tx *gorm.DB, previous time.Time) (time.Time, error) {
	var now time.Time
	if err := tx.Raw("SELECT clock_timestamp()").Row().Scan(&now); err != nil {
		return time.Time{}, errors.Wrap(err, "unable to read database clock")
	}
	now = now.Truncate(time.Microsecond)
	if !previous.IsZero() && !now.After(previous) {
		now = previous.Add(time.Microsecond)
	}
	return now, nil
}

func mergeStatePublication(latest, update *pkgstate.State, scope *StatePublicationScope) (*pkgstate.State, error) {
	if update == nil {
		return nil, errors.New("state update is required")
	}
	if scope == nil {
		return update, nil
	}

	merged := latest
	if merged == nil {
		merged = pkgstate.New()
	}
	if update.ID != "" {
		merged.ID = update.ID
	}
	if update.Name != "" {
		merged.Name = update.Name
	}

	for _, partial := range scope.Partials {
		if err := replaceStatePartial(merged, update, partial); err != nil {
			return nil, err
		}
	}

	if len(scope.ComponentNames) > 0 {
		if merged.Components == nil {
			merged.Components = make(map[string]any, len(scope.ComponentNames))
		}
		for _, name := range scope.ComponentNames {
			if entry, ok := update.Components[name]; ok {
				merged.Components[name] = entry
				continue
			}
			delete(merged.Components, name)
		}
	}

	if len(scope.ActionWorkflowNames) > 0 {
		if merged.Actions == nil {
			merged.Actions = pkgstate.NewActionsState()
			merged.Actions.Populated = true
		}
		if merged.Actions.Workflows == nil {
			merged.Actions.Workflows = make(map[string]*pkgstate.ActionWorkflowState, len(scope.ActionWorkflowNames))
		}
		var source map[string]*pkgstate.ActionWorkflowState
		if update.Actions != nil {
			source = update.Actions.Workflows
		}
		for _, name := range scope.ActionWorkflowNames {
			if entry, ok := source[name]; ok {
				merged.Actions.Workflows[name] = entry
				continue
			}
			delete(merged.Actions.Workflows, name)
		}
	}

	helpers.MapLegacyFields(merged)
	return merged, nil
}

func replaceStatePartial(dst, src *pkgstate.State, partial statepartials.PartialName) error {
	switch partial {
	case statepartials.PartialOrg:
		dst.Org = src.Org
	case statepartials.PartialApp:
		dst.App = src.App
	case statepartials.PartialDomain:
		dst.Domain = src.Domain
	case statepartials.PartialRunner:
		dst.Runner = src.Runner
	case statepartials.PartialCloud:
		dst.Cloud = src.Cloud
	case statepartials.PartialActions:
		dst.Actions = src.Actions
	case statepartials.PartialInputs:
		dst.Inputs = src.Inputs
	case statepartials.PartialComponents:
		dst.Components = src.Components
	case statepartials.PartialSandbox:
		dst.Sandbox = src.Sandbox
	case statepartials.PartialStack:
		dst.InstallStack = src.InstallStack
	case statepartials.PartialSecrets:
		dst.Secrets = src.Secrets
	default:
		return errors.Errorf("unknown state partial: %s", partial)
	}
	return nil
}
