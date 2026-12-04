package nuon

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/nuonco/nuon/sdks/nuon-go/client/operations"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

type getinstallcomponentsquery struct {
	Offset int
	Limit  int
}

// install components
type GetInstallComponentsOpts struct {
	Synced *bool
}

func (c *client) GetInstallComponents(ctx context.Context, installID string, query *models.GetPaginatedQuery, opts ...GetInstallComponentsOpts) ([]*models.AppInstallComponent, bool, error) {
	params := &operations.GetInstallComponentsParams{
		InstallID: installID,
		Context:   ctx,
	}

	params.Offset, params.Limit = applyPaginationQuery(query)

	if len(opts) > 0 && opts[0].Synced != nil {
		params.Synced = opts[0].Synced
	}

	hr := newResponseHeaderReader(&operations.GetInstallComponentsReader{})
	resp, err := c.genClient.Operations.GetInstallComponents(params, c.getOrgIDAuthInfo(), hr.ClientOption())
	if err != nil {
		return nil, false, err
	}

	return resp.Payload, hasNextPage(hr), nil
}

func (c *client) GetInstallComponentBuilds(ctx context.Context, installID, componentID string, query *models.GetPaginatedQuery) ([]*models.AppComponentBuild, bool, error) {
	params := &operations.GetInstallComponentBuildsParams{
		InstallID:   installID,
		ComponentID: componentID,
		Context:     ctx,
	}

	params.Offset, params.Limit = applyPaginationQuery(query)

	hr := newResponseHeaderReader(&operations.GetInstallComponentBuildsReader{})
	resp, err := c.genClient.Operations.GetInstallComponentBuilds(params, c.getOrgIDAuthInfo(), hr.ClientOption())
	if err != nil {
		return nil, false, err
	}

	return resp.Payload, hasNextPage(hr), nil
}

func (c *client) GetInstallComponentDeploys(ctx context.Context, installID string, componentID string, query *models.GetPaginatedQuery) ([]*models.AppInstallDeploy, bool, error) {
	params := &operations.GetInstallComponentDeploysParams{
		InstallID:   installID,
		ComponentID: componentID,
		Context:     ctx,
	}

	params.Offset, params.Limit = applyPaginationQuery(query)

	hr := newResponseHeaderReader(&operations.GetInstallComponentDeploysReader{})
	resp, err := c.genClient.Operations.GetInstallComponentDeploys(params, c.getOrgIDAuthInfo(), hr.ClientOption())
	if err != nil {
		return nil, false, err
	}

	return resp.Payload, hasNextPage(hr), nil
}

func (c *client) GetInstallComponent(ctx context.Context, installID string, componentID string) (*models.AppInstallComponent, error) {
	resp, err := c.genClient.Operations.GetInstallComponent(&operations.GetInstallComponentParams{
		ComponentID: componentID,
		InstallID:   installID,
		Context:     ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload, nil
}

func (c *client) GetInstallComponentLatestDeploy(ctx context.Context, installID string, componentID string) (*models.AppInstallDeploy, error) {
	resp, err := c.genClient.Operations.GetInstallComponentLatestDeploy(&operations.GetInstallComponentLatestDeployParams{
		ComponentID: componentID,
		InstallID:   installID,
		Context:     ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload, nil
}

func (c *client) GetInstallComponentOutputs(ctx context.Context, installID, componentID string) (any, error) {
	resp, err := c.genClient.Operations.GetInstallComponentOutputs(&operations.GetInstallComponentOutputsParams{
		InstallID:   installID,
		ComponentID: componentID,
		Context:     ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload, nil
}

func (c *client) ToggleInstallComponent(ctx context.Context, installID, componentID string, req *models.ServiceToggleInstallComponentRequest) (*models.AppWorkflowResponse, error) {
	resp, err := c.genClient.Operations.ToggleInstallComponent(&operations.ToggleInstallComponentParams{
		InstallID:   installID,
		ComponentID: componentID,
		Context:     ctx,
		Req:         req,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload, nil
}

func (c *client) TeardownInstallComponent(ctx context.Context, installID, componentID string, roleName string, requestID ...string) (*models.AppWorkflowResponse, error) {
	var result models.AppWorkflowResponse
	path := fmt.Sprintf(
		"%s/v1/installs/%s/components/%s/teardown",
		c.APIURL,
		url.PathEscape(installID),
		url.PathEscape(componentID),
	)
	err := c.triggerRequest(
		ctx,
		http.MethodPost,
		path,
		&models.ServiceTeardownInstallComponentRequest{
			Role:      roleName,
			RequestID: optionalRequestID(requestID),
		},
		http.StatusCreated,
		&result,
	)
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *client) RecoverInstallComponentHelmRelease(ctx context.Context, installID, componentID string, roleName string, requestID ...string) (*models.AppWorkflowResponse, error) {
	resp, err := c.genClient.Operations.RecoverInstallComponentHelmRelease(&operations.RecoverInstallComponentHelmReleaseParams{
		InstallID:   installID,
		ComponentID: componentID,
		Context:     ctx,
		Req: &models.ServiceRecoverInstallComponentHelmReleaseRequest{
			Role:      roleName,
			RequestID: optionalRequestID(requestID),
		},
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload, nil
}

func (c *client) ForgetInstallComponent(ctx context.Context, installID, componentID string) error {
	_, err := c.genClient.Operations.ForgetInstallComponent(&operations.ForgetInstallComponentParams{
		InstallID:   installID,
		ComponentID: componentID,
		Context:     ctx,
		Req:         map[string]any{},
	}, c.getOrgIDAuthInfo())
	return err
}

func (c *client) TeardownInstallComponents(ctx context.Context, installID string, role string, requestID ...string) (*models.AppWorkflowResponse, error) {
	var result models.AppWorkflowResponse
	path := fmt.Sprintf("%s/v1/installs/%s/components/teardown-all", c.APIURL, url.PathEscape(installID))
	err := c.triggerRequest(
		ctx,
		http.MethodPost,
		path,
		&models.ServiceTeardownInstallComponentsRequest{
			Role:      role,
			RequestID: optionalRequestID(requestID),
		},
		http.StatusCreated,
		&result,
	)
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *client) DeployInstallComponents(ctx context.Context, installID string, roleName string, planOnly bool, requestID ...string) (*models.AppWorkflowResponse, error) {
	var result models.AppWorkflowResponse
	path := fmt.Sprintf("%s/v1/installs/%s/components/deploy-all", c.APIURL, url.PathEscape(installID))
	err := c.triggerRequest(
		ctx,
		http.MethodPost,
		path,
		&models.ServiceDeployInstallComponentsRequest{
			PlanOnly:  planOnly,
			Role:      roleName,
			RequestID: optionalRequestID(requestID),
		},
		http.StatusCreated,
		&result,
	)
	if err != nil {
		return nil, err
	}
	return &result, nil
}
