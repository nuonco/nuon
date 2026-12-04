package nuon

import (
	"context"

	"github.com/nuonco/nuon/sdks/nuon-go/client/operations"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (c *client) ListRoleDefinitions(ctx context.Context) ([]*models.AppRoleDefinition, error) {
	resp, err := c.genClient.Operations.ListRoleDefinitions(&operations.ListRoleDefinitionsParams{
		Context: ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) ListAccountBindings(ctx context.Context, accountID string) ([]*models.AppRoleBinding, error) {
	resp, err := c.genClient.Operations.ListAccountBindings(&operations.ListAccountBindingsParams{
		Context: ctx, AccountID: accountID,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) GrantAccountBinding(ctx context.Context, accountID string, req *models.AccountBindingAssignment) (*models.AppRoleBinding, error) {
	resp, err := c.genClient.Operations.GrantAccountBinding(&operations.GrantAccountBindingParams{
		Context: ctx, AccountID: accountID, Req: req,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) ReplaceAccountBinding(ctx context.Context, accountID, bindingID string, req *models.AccountBindingAssignment) (*models.AppRoleBinding, error) {
	resp, err := c.genClient.Operations.ReplaceAccountBinding(&operations.ReplaceAccountBindingParams{
		Context: ctx, AccountID: accountID, BindingID: bindingID, Req: req,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) RevokeAccountBinding(ctx context.Context, accountID, bindingID string) error {
	_, err := c.genClient.Operations.RevokeAccountBinding(&operations.RevokeAccountBindingParams{
		Context: ctx, AccountID: accountID, BindingID: bindingID,
	}, c.getOrgIDAuthInfo())
	return err
}
