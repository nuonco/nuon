package stderr

import (
	"context"
	"errors"
)

type bindingSuggestionsKey struct{}

type bindingSuggestions func(context.Context, error) []SuggestedBinding

func WithBindingSuggestions(ctx context.Context, suggest bindingSuggestions) context.Context {
	return context.WithValue(ctx, bindingSuggestionsKey{}, suggest)
}

func ConcealedResource() ErrNotFound {
	return ErrNotFound{Err: errors.New("resource not found"), Description: "resource not found or unavailable to this account"}
}

func AuthorizationResponse(ctx context.Context, err error) (ErrResponse, bool) {
	var denied ErrAuthorization
	if !errors.As(err, &denied) {
		return ErrResponse{}, false
	}
	response := ErrResponse{
		Error: denied.Error(), UserError: true, Description: denied.Description,
		Code: denied.Code, RequiredPermission: denied.RequiredPermission, Authorization: denied.Authorization,
	}
	if denied.Code == "missing_permission" && denied.Authorization != nil && denied.Authorization.SuggestedBindings == nil {
		if suggest, ok := ctx.Value(bindingSuggestionsKey{}).(bindingSuggestions); ok {
			details := *denied.Authorization
			details.SuggestedBindings = suggest(ctx, err)
			response.Authorization = &details
		}
	}
	return response, true
}
