package nuon

import (
	"context"

	"github.com/nuonco/nuon/sdks/nuon-go/client/operations"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (c *client) ListRoleDefinitions(ctx context.Context) ([]*models.AppRoleDefinition, error) {
	views, err := c.ListRoleDefinitionViews(ctx)
	if err != nil {
		return nil, err
	}
	if views == nil {
		return nil, nil
	}
	definitions := make([]*models.AppRoleDefinition, len(views))
	for i, view := range views {
		if view == nil {
			continue
		}
		definitions[i] = &models.AppRoleDefinition{
			CreatedAt: view.CreatedAt, CreatedByID: view.CreatedByID,
			Description: view.Description, ID: view.ID, Managed: view.Managed,
			OrgID: view.OrgID, Permissions: view.Permissions, Scopes: view.Scopes,
			SystemKey: view.SystemKey, Title: view.Title, UpdatedAt: view.UpdatedAt,
			WorkloadOnly: view.WorkloadOnly,
		}
	}
	return definitions, nil
}

func (c *client) ListRoleDefinitionViews(ctx context.Context) ([]*models.AuthzRoleDefinitionView, error) {
	resp, err := c.genClient.Operations.ListRoleDefinitions(&operations.ListRoleDefinitionsParams{
		Context: ctx,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) GetAccountAccess(ctx context.Context, accountID string) (*models.AccountAccountAccess, string, error) {
	resp, err := c.genClient.Operations.GetAccountAccess(&operations.GetAccountAccessParams{
		Context: ctx, AccountID: accountID,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, "", err
	}
	return resp.Payload, resp.ETag, nil
}

func (c *client) SetAccountAccess(ctx context.Context, accountID, ifMatch string, req *models.AccountSetAccountAccessRequest) (*models.AccountAccountAccess, string, error) {
	resp, err := c.genClient.Operations.SetAccountAccess(&operations.SetAccountAccessParams{
		Context: ctx, AccountID: accountID, IfMatch: ifMatch, Req: req,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, "", wrapAccessError(err)
	}
	return resp.Payload, resp.ETag, nil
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
