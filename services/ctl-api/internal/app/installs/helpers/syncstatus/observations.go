package syncstatus

import (
	"context"
	"encoding/json"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/routing"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

func (s *Helpers) sourceVersion(ctx context.Context, installID string) (string, error) {
	var version string
	err := s.db.WithContext(ctx).Table("install_drift_sources_view_v1").
		Where("install_id = ?", installID).Pluck("source_version", &version).Error
	return version, err
}

func (s *Helpers) RefreshObservations(ctx context.Context, installID string) (string, error) {
	ctx = routing.WithoutReplica(ctx)
	before, err := s.sourceVersion(ctx, installID)
	if err != nil || before == "" {
		return before, err
	}
	var install app.Install
	if err := s.db.WithContext(ctx).Scopes(scopes.WithDisableViews).
		Where(app.Install{ID: installID}).First(&install).Error; err != nil {
		return "", err
	}
	status, err := s.Read(ctx, &install)
	if err != nil {
		return "", err
	}
	after, err := s.sourceVersion(ctx, installID)
	if err != nil || after != before {
		return "", err
	}
	observedAt := time.Now().UTC()
	observations := make([]app.InstallDriftObservation, 0, len(status.Resources))
	resourceIDs := make([]string, 0, len(status.Resources))
	for _, resource := range status.Resources {
		inputs, err := json.Marshal(resource.ChangedInputs)
		if err != nil {
			return "", err
		}
		outputs, err := json.Marshal(resource.ChangedOutputs)
		if err != nil {
			return "", err
		}
		resourceIDs = append(resourceIDs, resource.ID)
		observations = append(observations, app.InstallDriftObservation{
			OrgID: install.OrgID, InstallID: install.ID, ResourceID: resource.ID,
			SourceVersion: before, ObservedAt: observedAt,
			InputsState: resource.InputsState, ChangedInputs: inputs,
			OutputsState: resource.OutputsState, ChangedOutputs: outputs,
		})
	}
	return before, s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		stale := tx.Where(app.InstallDriftObservation{InstallID: install.ID})
		if len(resourceIDs) > 0 {
			stale = stale.Where("resource_id NOT IN ?", resourceIDs)
		}
		if err := stale.Delete(&app.InstallDriftObservation{}).Error; err != nil {
			return err
		}
		if len(observations) == 0 {
			return nil
		}
		return tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "org_id"}, {Name: "install_id"}, {Name: "resource_id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"source_version", "observed_at", "inputs_state", "changed_inputs", "outputs_state", "changed_outputs",
			}),
		}).Create(&observations).Error
	})
}
