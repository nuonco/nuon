package cctx

import (
	"context"

	"github.com/gin-gonic/gin"
)

// Snapshot preserves request cancellation and Gin values without retaining a
// pooled Gin context. Capture it before passing a request to asynchronous code.
func Snapshot(ctx context.Context) context.Context {
	gc, ok := ctx.(*gin.Context)
	if !ok {
		return ctx
	}
	result := gc.Request.Context()
	for key, value := range gc.Copy().Keys {
		result = context.WithValue(result, key, value)
	}
	return result
}
