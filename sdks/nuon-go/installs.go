package nuon

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/nuonco/nuon/sdks/nuon-go/client/operations"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

// installs
func (c *client) CreateInstall(ctx context.Context, appID string, req *models.ServiceCreateInstallRequest) (*models.AppInstall, error) {
	resp, err := c.genClient.Operations.CreateInstall(&operations.CreateInstallParams{
		AppID:   appID,
		Req:     req,
		Context: ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload, nil
}

func (c *client) GetAppInstalls(ctx context.Context, appID string, query *models.GetPaginatedQuery) ([]*models.AppInstall, bool, error) {
	params := &operations.GetAppInstallsParams{
		AppID:   appID,
		Context: ctx,
	}

	params.Offset, params.Limit = applyPaginationQuery(query)
	if query != nil && query.Q != "" {
		params.Q = &query.Q
	}

	hr := newResponseHeaderReader(&operations.GetAppInstallsReader{})
	resp, err := c.genClient.Operations.GetAppInstalls(params, c.getOrgIDAuthInfo(), hr.ClientOption())
	if err != nil {
		return nil, false, err
	}

	return resp.Payload, hasNextPage(hr), nil
}

func (c *client) GetAllInstalls(ctx context.Context, query *models.GetPaginatedQuery) ([]*models.AppInstall, bool, error) {
	params := &operations.GetOrgInstallsParams{
		Context: ctx,
	}

	params.Offset, params.Limit = applyPaginationQuery(query)

	hr := newResponseHeaderReader(&operations.GetOrgInstallsReader{})
	resp, err := c.genClient.Operations.GetOrgInstalls(params, c.getOrgIDAuthInfo(), hr.ClientOption())
	if err != nil {
		return nil, false, err
	}

	return resp.Payload, hasNextPage(hr), nil
}

func (c *client) GetInstallReconcile(ctx context.Context, installID string) (*models.ServiceInstallReconcile, error) {
	resp, err := c.genClient.Operations.GetInstallReconcile(&operations.GetInstallReconcileParams{InstallID: installID, Context: ctx}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) GetInstallReconcileCycle(ctx context.Context, installID, cycleID string) (*models.ServiceInstallReconcileRun, error) {
	resp, err := c.genClient.Operations.GetInstallReconcileCycle(&operations.GetInstallReconcileCycleParams{
		InstallID: installID, CycleID: cycleID, Context: ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) GetInstallReconcileHistory(ctx context.Context, installID, resourceID, before string, failures bool) (*models.ServiceReconcileHistory, error) {
	resp, err := c.genClient.Operations.GetInstallReconcileHistory(&operations.GetInstallReconcileHistoryParams{
		InstallID: installID, Context: ctx, ResourceID: &resourceID, Before: &before, Failures: &failures,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) GetInstall(ctx context.Context, installID string) (*models.AppInstall, error) {
	resp, err := c.genClient.Operations.GetInstall(&operations.GetInstallParams{
		InstallID: installID,
		Context:   ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload, nil
}

func (c *client) GetAvailableRoles(ctx context.Context, installID string) ([]*models.ServiceAvailableRole, error) {
	resp, err := c.genClient.Operations.GetAvailableRoles(&operations.GetAvailableRolesParams{
		InstallID: installID,
		Context:   ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload.Roles, nil
}

func (c *client) UpdateInstall(ctx context.Context, installID string, req *models.ServiceUpdateInstallRequest) (*models.AppInstall, error) {
	resp, err := c.genClient.Operations.UpdateInstall(&operations.UpdateInstallParams{
		Req:       req,
		InstallID: installID,
		Context:   ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, fmt.Errorf("unable to update install: %w", err)
	}

	return resp.Payload, nil
}

func (c *client) MoveInstallToAppBranch(ctx context.Context, installID, appBranchID, appBranchGroup string) (*models.AppInstall, error) {
	resp, err := c.genClient.Operations.MoveInstallToAppBranch(&operations.MoveInstallToAppBranchParams{
		InstallID: installID,
		Req: &models.ServiceMoveInstallToAppBranchRequest{
			AppBranchID:    &appBranchID,
			AppBranchGroup: appBranchGroup,
		},
		Context: ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload, nil
}

func (c *client) DeleteInstall(ctx context.Context, installID string, requestID ...string) (*models.AppWorkflowResponse, error) {
	params := &operations.DeleteInstallParams{
		InstallID: installID,
		Context:   ctx,
	}
	if id := optionalRequestID(requestID); id != "" {
		params.Req = &models.ServiceDeleteInstallRequest{RequestID: id}
	}
	resp, err := c.genClient.Operations.DeleteInstall(params, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload, nil
}

func (c *client) ForgetInstall(ctx context.Context, installID string) (bool, error) {
	_, err := c.genClient.Operations.ForgetInstall(&operations.ForgetInstallParams{
		InstallID: installID,
		Context:   ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return false, err
	}

	return true, nil
}

func (c *client) ReprovisionInstall(ctx context.Context, installID string, role string, requestID ...string) (*models.AppWorkflowResponse, error) {
	resp, err := c.genClient.Operations.ReprovisionInstall(&operations.ReprovisionInstallParams{
		InstallID: installID,
		Context:   ctx,
		Req: &models.ServiceReprovisionInstallRequest{
			Role:      role,
			RequestID: optionalRequestID(requestID),
		},
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload, nil
}

func (c *client) ReprovisionInstallStack(ctx context.Context, installID string, role string, requestID ...string) (*models.AppWorkflowResponse, error) {
	resp, err := c.genClient.Operations.ReprovisionInstallStack(&operations.ReprovisionInstallStackParams{
		InstallID: installID,
		Context:   ctx,
		Req: &models.ServiceReprovisionInstallStackRequest{
			PlanOnly:  false,
			Role:      role,
			RequestID: optionalRequestID(requestID),
		},
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload, nil
}

func (c *client) DeprovisionInstall(ctx context.Context, installID string, role string, requestID ...string) (*models.AppWorkflowResponse, error) {
	var result models.AppWorkflowResponse
	path := fmt.Sprintf("%s/v1/installs/%s/deprovision", c.APIURL, url.PathEscape(installID))
	err := c.triggerRequest(ctx, http.MethodPost, path, &models.ServiceDeprovisionInstallRequest{
		Role:      role,
		RequestID: optionalRequestID(requestID),
	}, http.StatusCreated, &result)
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *client) AddInstallLabels(ctx context.Context, installID string, labels map[string]string) (*models.AppInstall, error) {
	resp, err := c.genClient.Operations.AddInstallLabels(&operations.AddInstallLabelsParams{
		InstallID: installID,
		Req:       &models.ServiceAddInstallLabelsRequest{Labels: labels},
		Context:   ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) RemoveInstallLabels(ctx context.Context, installID string, keys []string) (*models.AppInstall, error) {
	resp, err := c.genClient.Operations.RemoveInstallLabels(&operations.RemoveInstallLabelsParams{
		InstallID: installID,
		Req:       &models.ServiceRemoveInstallLabelsRequest{Keys: keys},
		Context:   ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) GenerateCLIInstallConfig(ctx context.Context, installID string) ([]byte, error) {
	var buf bytes.Buffer
	if _, err := c.genClient.Operations.GenerateCLIInstallConfig(&operations.GenerateCLIInstallConfigParams{
		InstallID: installID,
		Context:   ctx,
	}, c.getOrgIDAuthInfo(), &buf); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// GetInstallsHealth returns the fleet-wide component health rollup, optionally
// narrowed by app and by an install label selector. Empty appID or labels omit
// that filter.
func (c *client) GetInstallsHealth(ctx context.Context, appID, labels string) (*models.ServiceInstallsHealthResponse, error) {
	params := &operations.GetInstallsHealthParams{Context: ctx}
	if appID != "" {
		params.AppID = &appID
	}
	if labels != "" {
		params.Labels = &labels
	}

	resp, err := c.genClient.Operations.GetInstallsHealth(params, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}
