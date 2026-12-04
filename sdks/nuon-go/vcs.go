package nuon

import (
	"context"

	"github.com/nuonco/nuon/sdks/nuon-go/client/operations"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

// vcs connections
func (c *client) CreateVCSConnectionCallback(ctx context.Context, req *models.ServiceCreateConnectionCallbackRequest) (*models.AppVCSConnection, error) {
	resp, err := c.genClient.Operations.CreateVCSConnectionCallback(&operations.CreateVCSConnectionCallbackParams{
		Req:     req,
		Context: ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload, nil
}

func (c *client) GetVCSConnections(ctx context.Context, query *models.GetPaginatedQuery) ([]*models.AppVCSConnection, bool, error) {
	params := &operations.GetOrgVCSConnectionsParams{
		Context: ctx,
	}

	params.Offset, params.Limit = applyPaginationQuery(query)

	hr := newResponseHeaderReader(&operations.GetOrgVCSConnectionsReader{})
	resp, err := c.genClient.Operations.GetOrgVCSConnections(params, c.getOrgIDAuthInfo(), hr.ClientOption())
	if err != nil {
		return nil, false, err
	}

	return resp.Payload, hasNextPage(hr), nil
}

func (c *client) GetVCSConnection(ctx context.Context, connID string) (*models.AppVCSConnection, error) {
	resp, err := c.genClient.Operations.GetVCSConnection(&operations.GetVCSConnectionParams{
		ConnectionID: connID,
		Context:      ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload, nil
}

func (c *client) GetVCSConnectionRepos(ctx context.Context, connID string) (*models.ServiceVCSConnectionReposResponse, error) {
	resp, err := c.genClient.Operations.GetV1VcsConnectionsConnectionIDRepos(&operations.GetV1VcsConnectionsConnectionIDReposParams{
		ConnectionID: connID,
		Context:      ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload, nil
}

func (c *client) DeleteVCSConnection(ctx context.Context, connID string) error {
	_, err := c.genClient.Operations.DeleteVCSConnection(&operations.DeleteVCSConnectionParams{
		ConnectionID: connID,
		Context:      ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return err
	}

	return nil
}

func (c *client) GetAppVCSConnections(ctx context.Context, appID string, query *models.GetPaginatedQuery) ([]*models.ServiceAppVCSConnection, bool, error) {
	params := &operations.GetAppVCSConnectionsParams{
		AppID:   appID,
		Context: ctx,
	}

	params.Offset, params.Limit = applyPaginationQuery(query)

	hr := newResponseHeaderReader(&operations.GetAppVCSConnectionsReader{})
	resp, err := c.genClient.Operations.GetAppVCSConnections(params, c.getOrgIDAuthInfo(), hr.ClientOption())
	if err != nil {
		return nil, false, err
	}

	return resp.Payload, hasNextPage(hr), nil
}

func (c *client) GetAppVCSConnectionRepos(ctx context.Context, appID, connID string) (*models.ServiceAppVCSConnectionReposResponse, error) {
	resp, err := c.genClient.Operations.GetAppVCSConnectionRepos(&operations.GetAppVCSConnectionReposParams{
		AppID:        appID,
		ConnectionID: connID,
		Context:      ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload, nil
}
