package stderr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/jackc/pgx/v5/pgconn"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// Response Writer that caches the response body
type CachedResponseWriter struct {
	gin.ResponseWriter
	Body *bytes.Buffer
	CFG  *internal.Config
}

func (w *CachedResponseWriter) Write(b []byte) (int, error) {
	w.Body.Write(b)
	return w.ResponseWriter.Write(b)
}

func NewCachedResponseWriter(w gin.ResponseWriter) *CachedResponseWriter {
	return &CachedResponseWriter{
		ResponseWriter: w,
		Body:           bytes.NewBufferString(""),
	}
}

const statusClientClosedRequest = 499

// maxLoggedRequestBody bounds how much of a request body is buffered for error logs.
const maxLoggedRequestBody = 64 << 10

// HasSecretBody reports whether a route takes AWS Marketplace registration tokens and buyer
// secrets in its body. The HTML pages also return the token, so neither body may be logged.
func HasSecretBody(route string) bool {
	_, action, ok := strings.Cut(route, "/aws-marketplace/")
	return ok && (action == "enroll" || action == "launch" || action == "fulfillment")
}

type prefixedBody struct {
	io.Reader
	io.Closer
}

func isBodyTooLarge(err error) bool {
	var tooLarge *http.MaxBytesError
	return errors.As(err, &tooLarge)
}

type middleware struct {
	l   *zap.Logger
	cfg *internal.Config
}

func (m *middleware) Name() string {
	return "error"
}

func (m *middleware) Handler() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Keep only a prefix for error logs and stream the rest, so a handler's own checks (signatures,
		// per-route caps) run before the full body is in memory.
		var requestBody string
		if c.Request.Body != nil {
			prefix, err := io.ReadAll(io.LimitReader(c.Request.Body, maxLoggedRequestBody))
			if isBodyTooLarge(err) {
				c.AbortWithStatus(http.StatusRequestEntityTooLarge)
				return
			}
			requestBody = string(prefix)
			c.Request.Body = &prefixedBody{
				Reader: io.MultiReader(bytes.NewReader(prefix), c.Request.Body),
				Closer: c.Request.Body,
			}
		}

		// Capture the response body
		writer := NewCachedResponseWriter(c.Writer)
		c.Writer = writer

		// Log server errors
		defer func() {
			m.LogErrors(c, requestBody, writer.Body.String())
		}()

		// Panic recovery (called last, executes first)
		// Execute this first because it writes the response after recovering
		defer func() {
			m.RecoverFromPanic(c)
		}()

		c.Next()

		if len(c.Errors) < 1 {
			return
		}

		err := c.Errors[0]

		if isBodyTooLarge(err) {
			c.JSON(http.StatusRequestEntityTooLarge, ErrResponse{
				Error:       "request body too large",
				UserError:   true,
				Description: err.Error(),
			})
			return
		}

		// Check if this is a binding error
		if err.Type == gin.ErrorTypeBind {
			m.l.Error("response already set, this usually means the endpoint is using ctx.BindJSON instead of ctx.ShouldBindJSON")
			c.JSON(http.StatusBadRequest, ErrResponse{
				Error:       "invalid request format",
				UserError:   true,
				Description: err.Error(),
			})
			return
		}

		// define common error handlers here
		var uErr ErrUser
		if errors.As(err, &uErr) {
			c.JSON(http.StatusBadRequest, ErrResponse{
				Error:       err.Error(),
				UserError:   true,
				Description: uErr.Description,
			})
			return
		}

		var cfgErr config.ErrConfig
		if errors.As(err, &cfgErr) {
			c.JSON(http.StatusBadRequest, ErrResponse{
				Error:       err.Error(),
				UserError:   true,
				Description: cfgErr.Description,
			})
			return
		}

		var authnErr ErrAuthentication
		if errors.As(err, &authnErr) {
			c.JSON(http.StatusUnauthorized, ErrResponse{
				Error:       err.Error(),
				UserError:   true,
				Description: authnErr.Description,
			})
			return
		}

		var sysErr ErrSystem
		if errors.As(err, &sysErr) {
			c.JSON(http.StatusInternalServerError, ErrResponse{
				Error:       err.Error(),
				UserError:   false,
				Description: sysErr.Description,
			})
			return
		}

		var nrErr ErrNotReady
		if errors.As(err, &nrErr) {
			// NOTE(jm): there really is not a good status code for "not ready".
			//
			// our options are:
			// 503 which implies a service issue.
			// 404 which implies not found
			// 3xx
			c.JSON(http.StatusConflict, ErrResponse{
				Error:       err.Error(),
				UserError:   true,
				Description: nrErr.Description,
			})
			return
		}

		var nfErr ErrNotFound
		if errors.As(err, &nfErr) {
			c.JSON(http.StatusNotFound, ErrResponse{
				Error:       err.Error(),
				UserError:   true,
				Description: nfErr.Description,
			})
			return
		}

		var authzErr ErrAuthorization
		if errors.As(err, &authzErr) {
			c.JSON(http.StatusForbidden, ErrResponse{
				Error:       err.Error(),
				UserError:   true,
				Description: authzErr.Description,
			})
			return
		}

		// gorm not found errors are usually user errors
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, ErrResponse{
				Error:       err.Error(),
				UserError:   true,
				Description: "not found",
			})
			return
		}

		var conflictErr ErrConflict
		if errors.As(err, &conflictErr) {
			c.JSON(http.StatusConflict, ErrResponse{
				Error:       err.Error(),
				UserError:   true,
				Description: conflictErr.Description,
			})
			return
		}

		if errors.Is(err, gorm.ErrDuplicatedKey) {
			c.JSON(http.StatusConflict, ErrResponse{
				Error:       err.Error(),
				UserError:   true,
				Description: "duplicate key",
			})
			return
		}

		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			if pgErr.Code == "25303" || pgErr.Code == "23503" {
				c.JSON(http.StatusBadRequest, ErrResponse{
					Error:       err.Error(),
					UserError:   true,
					Description: "invalid foreign key - usually from using an invalid parent object ID",
				})
				return
			}
		}

		// validation errors for any request inputs
		var vErr validator.ValidationErrors
		if errors.As(err, &vErr) {
			c.JSON(http.StatusBadRequest, ErrResponse{
				Error:       fmt.Sprintf("invalid input for %s", vErr[0].Field()),
				UserError:   true,
				Description: fmt.Sprintf("invalid request input: %s", err),
			})
			return
		}

		// bad or unparseable request
		var ivReqErr ErrInvalidRequest
		if errors.As(err, &ivReqErr) {
			c.JSON(http.StatusBadRequest, ErrResponse{
				Error:       "invalid request",
				UserError:   true,
				Description: fmt.Sprintf("invalid request input: %s", err),
			})
			return
		}

		if errors.Is(err, context.Canceled) && c.Request.Context().Err() != nil {
			c.JSON(statusClientClosedRequest, ErrResponse{
				Error:       "client closed request",
				UserError:   true,
				Description: err.Error(),
			})
			return
		}

		if errors.Is(err, context.DeadlineExceeded) {
			c.JSON(http.StatusInternalServerError, ErrResponse{
				Error:       "timeout",
				UserError:   true,
				Description: "we were unable to complete this request within time.",
			})
			return
		}

		c.JSON(http.StatusInternalServerError, ErrResponse{
			Error:       err.Error(),
			UserError:   false,
			Description: err.Error(),
		})
	}
}

func (m *middleware) RecoverFromPanic(c *gin.Context) {
	if r := recover(); r != nil {
		// Log the panic
		m.l.Error("panic recovered",
			zap.Any("panic", r),
			zap.Stack("stack"),
		)

		// Return a system error response
		c.JSON(http.StatusInternalServerError, ErrResponse{
			Error:       "internal server error",
			UserError:   false,
			Description: "An unexpected error occurred",
		})
		c.Abort()
	}
}

// helper func to add headers to zap fields
func headerToZapField(header string) zap.Field {
	parts := strings.SplitN(header, ": ", 2)
	if len(parts) != 2 {
		return zap.String("header", header)
	}
	key := parts[0]
	value := parts[1]

	// Mask sensitive headers
	sensitiveHeaders := map[string]struct{}{
		"Authorization": {},
		"Cookie":        {},
		"Set-Cookie":    {},
	}

	if _, ok := sensitiveHeaders[key]; ok {
		value = "*"
	}

	return zap.String(fmt.Sprintf("header_%s", strings.ToLower(strings.ReplaceAll(key, "-", "_"))), value)
}

func (m *middleware) LogErrors(c *gin.Context, requestBody, responseBody string) {
	cl := cctx.GetLogger(c, m.l)
	status := c.Writer.Status()
	hasErrors := len(c.Errors) > 0

	// Always log 5xx. Also log 4xx when gin recorded an error (e.g. Forbidden)
	// so authz failures are visible without org debug mode.
	if status < 400 || (status < 500 && !hasErrors) {
		return
	}

	if HasSecretBody(c.FullPath()) {
		requestBody, responseBody = "[redacted]", "[redacted]"
	}

	fields := []zap.Field{
		zap.String("method", c.Request.Method),
		zap.Int("status_code", status),
		zap.String("host", c.Request.Host),
		zap.String("url", c.Request.URL.String()),
		zap.String("path", c.FullPath()),
		zap.String("query", c.Request.URL.RawQuery),
		zap.String("ip", c.ClientIP()),
		zap.String("request_body", requestBody),
		zap.String("response_body", responseBody),
	}

	for key, values := range c.Request.Header {
		for _, value := range values {
			fields = append(fields, headerToZapField(fmt.Sprintf("%s: %s", key, value)))
		}
	}

	var msg string
	if hasErrors {
		errorList := strings.Join(c.Errors.Errors(), ", ")
		if status >= 500 {
			msg = fmt.Sprintf("stderr 5xx errors: %s", errorList)
		} else {
			msg = fmt.Sprintf("stderr 4xx errors: %s", errorList)
		}
	} else {
		msg = "internal server error."
	}

	if status >= 500 {
		cl.Error(msg, fields...)
	} else {
		cl.Warn(msg, fields...)
	}
}

func New(l *zap.Logger, cfg *internal.Config) *middleware {
	return &middleware{
		l:   l,
		cfg: cfg,
	}
}
