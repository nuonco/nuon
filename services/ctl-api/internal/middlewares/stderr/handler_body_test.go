package stderr

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/nuonco/nuon/services/ctl-api/internal"
)

type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

func newRouter(handler gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(New(zap.NewNop(), &internal.Config{}).Handler())
	r.POST("/", handler)
	return r
}

func TestErrorMiddlewareBuffersOnlyALoggingPrefix(t *testing.T) {
	body := &countingReader{r: bytes.NewReader(make([]byte, 4*maxLoggedRequestBody))}
	r := newRouter(func(c *gin.Context) {
		// a handler that rejects before reading, like a missing webhook signature
		c.Status(http.StatusUnauthorized)
	})

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", body))

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.LessOrEqual(t, body.n, maxLoggedRequestBody)
}

func TestErrorMiddlewareHandlerSeesFullBody(t *testing.T) {
	want := bytes.Repeat([]byte("abc"), maxLoggedRequestBody)
	var got []byte
	r := newRouter(func(c *gin.Context) {
		got, _ = io.ReadAll(c.Request.Body)
		c.Status(http.StatusOK)
	})

	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(want)))
	assert.Equal(t, want, got)
}

func TestErrorMiddlewareMapsHandlerBodyLimitTo413(t *testing.T) {
	const routeCap = 1024
	r := newRouter(func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, routeCap)
		if _, err := io.ReadAll(c.Request.Body); err != nil {
			c.Error(err)
			return
		}
		c.Status(http.StatusOK)
	})

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(make([]byte, 2*routeCap))))
	require.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
}

func TestErrorMiddlewareKeepsMarketplaceSecretsOutOfLogs(t *testing.T) {
	for _, route := range []string{"/v1/apps/:app_id/aws-marketplace/enroll", "/v1/apps/:app_id/aws-marketplace/launch", "/v1/aws-marketplace/launch", "/v1/aws-marketplace/fulfillment"} {
		core, logs := observer.New(zap.DebugLevel)
		gin.SetMode(gin.TestMode)
		r := gin.New()
		r.Use(New(zap.New(core), &internal.Config{}).Handler())
		r.POST(route, func(c *gin.Context) {
			c.Error(ErrUser{Err: errors.New("missing input")})
			c.String(http.StatusBadRequest, `<input type="hidden" value="s3cret-value">`)
		})
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, strings.Replace(route, ":app_id", "app-acme", 1), strings.NewReader(`{"inputs":{"token":"s3cret-value"}}`)))

		require.NotEmpty(t, logs.All(), route)
		for _, entry := range logs.All() {
			assert.NotContains(t, fmt.Sprint(entry.ContextMap()), "s3cret-value", route)
		}
	}
	assert.False(t, HasSecretBody("/v1/aws-marketplace/agreement-check"))
	assert.False(t, HasSecretBody("/v1/installs"))
}
