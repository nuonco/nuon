package stderr

import (
	"context"
	"errors"
)

func ConcealedResource() ErrNotFound {
	return ErrNotFound{Err: errors.New("resource not found"), Description: "resource not found or unavailable to this account"}
}

func AuthorizationResponse(ctx context.Context, err error) (ErrResponse, bool) {
	var denied ErrAuthorization
	if !errors.As(err, &denied) {
		return ErrResponse{}, false
	}
	return ErrResponse{
		Error: denied.Error(), UserError: true, Description: denied.Description,
		Code: denied.Code, RequiredPermission: denied.RequiredPermission, Authorization: denied.Authorization,
	}, true
}
