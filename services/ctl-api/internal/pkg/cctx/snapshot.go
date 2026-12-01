package cctx

import (
	"context"

	"github.com/gin-gonic/gin"
)

// Snapshot preserves Gin and request values without retaining the pooled Gin
// context. Cancellation and deadlines follow the supplied context.
func Snapshot(ctx context.Context) context.Context {
	gc, ok := ctx.(*gin.Context)
	if !ok {
		return ctx
	}
	result := gc.Request.Context()
	if gc.Done() == nil {
		result = context.WithoutCancel(result)
	}
	for key, value := range gc.Copy().Keys {
		result = context.WithValue(result, key, value)
	}
	return result
}
