package adminops

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	orgshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/helpers"
	orgdeprovision "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/signals/deprovision"
	runnershelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
)

type OrgResult struct {
	OrgID   string `json:"org_id"`
	OrgName string `json:"org_name"`
	Force   bool   `json:"force,omitempty"`
}

func (o *Ops) GetOrg(ctx context.Context, orgID string) (*app.Org, error) {
	if orgID == "" {
		return nil, errors.New("org id is required")
	}

	var org app.Org
	res := o.db.WithContext(ctx).Where(app.Org{ID: orgID}).First(&org)
	if errors.Is(res.Error, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("org %s not found", orgID)
	}
	if res.Error != nil {
		return nil, fmt.Errorf("unable to get org: %w", res.Error)
	}

	return &org, nil
}

func (o *Ops) ForgetOrg(ctx context.Context, org *app.Org) (*OrgResult, error) {
	if err := o.orgsHelpers.Forget(ctx, org.ID); err != nil {
		return nil, err
	}

	return &OrgResult{OrgID: org.ID, OrgName: org.Name}, nil
}

func (o *Ops) DeprovisionOrg(ctx context.Context, org *app.Org, force bool) (*OrgResult, error) {
	if err := o.orgsHelpers.EnqueueOrgSignal(ctx, orgshelpers.EnqueueOrgSignalParams{
		OrgID:  org.ID,
		Signal: &orgdeprovision.Signal{OrgID: org.ID, Force: force},
	}); err != nil {
		return nil, err
	}

	return &OrgResult{OrgID: org.ID, OrgName: org.Name, Force: force}, nil
}

func (o *Ops) BackfillOrgRunnerCloudIdentities(ctx context.Context, org *app.Org, opts runnershelpers.RunnerCloudIdentityBackfillOptions) (*runnershelpers.RunnerCloudIdentityBackfill, error) {
	res, err := o.runnersHelpers.BackfillOrgRunnerCloudIdentities(ctx, org.ID, opts)
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return res, fmt.Errorf("unable to backfill %d installs or runners in org %s", len(res.Failed), org.ID)
	}

	return res, nil
}
