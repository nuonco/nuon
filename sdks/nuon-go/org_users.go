package nuon

import (
	"context"

	"github.com/nuonco/nuon/sdks/nuon-go/client/operations"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (c *client) GetOrgInvites(ctx context.Context, query *models.GetPaginatedQuery) ([]*models.AppOrgInvite, bool, error) {
	params := &operations.GetOrgInvitesParams{
		Context: ctx,
	}

	params.Offset, params.Limit = applyPaginationQuery(query)

	hr := newResponseHeaderReader(&operations.GetOrgInvitesReader{})
	resp, err := c.genClient.Operations.GetOrgInvites(params, c.getOrgIDAuthInfo(), hr.ClientOption())
	if err != nil {
		return nil, false, err
	}

	return resp.Payload, hasNextPage(hr), nil
}

func (c *client) GetOrgMembers(ctx context.Context, query *models.GetPaginatedQuery) ([]*models.AppOrgMember, bool, error) {
	params := &operations.GetOrgMembersParams{
		Context: ctx,
	}

	params.Offset, params.Limit = applyPaginationQuery(query)

	if query != nil && query.Q != "" {
		q := query.Q
		params.Q = &q
	}

	hr := newResponseHeaderReader(&operations.GetOrgMembersReader{})
	resp, err := c.genClient.Operations.GetOrgMembers(params, c.getOrgIDAuthInfo(), hr.ClientOption())
	if err != nil {
		return nil, false, err
	}

	return resp.Payload, hasNextPage(hr), nil
}

func (c *client) CreateOrgInvite(ctx context.Context, req *models.ServiceCreateOrgInviteRequest) (*models.AppOrgInvite, error) {
	resp, err := c.genClient.Operations.CreateOrgInvite(&operations.CreateOrgInviteParams{
		Req:     req,
		Context: ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, wrapAccessError(err)
	}

	return resp.Payload, nil
}

func (c *client) CreateScopedOrgInvite(ctx context.Context, req *models.ServiceCreateScopedOrgInviteRequest) (*models.AppOrgInvite, error) {
	resp, err := c.genClient.Operations.CreateScopedOrgInvite(&operations.CreateScopedOrgInviteParams{
		Req: req, Context: ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, wrapAccessError(err)
	}
	return resp.Payload, nil
}

func (c *client) UpdateOrgAccountRole(ctx context.Context, accountID string, req *models.ServiceUpdateOrgAccountRoleRequest) (*models.AppAccount, error) {
	resp, err := c.genClient.Operations.UpdateOrgAccountRole(&operations.UpdateOrgAccountRoleParams{
		AccountID: accountID,
		Req:       req,
		Context:   ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}

	return resp.Payload, nil
}
