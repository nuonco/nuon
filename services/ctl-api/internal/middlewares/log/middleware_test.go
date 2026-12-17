package log

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/nuonco/nuon/services/ctl-api/internal"
)

func TestMarketplacePagesKeepTokenOutOfResponseLogs(t *testing.T) {
	for route, logged := range map[string]bool{
		"/v1/aws-marketplace/fulfillment": false,
		"/v1/aws-marketplace/launch":      false,
		"/v1/installs":                    true,
	} {
		t.Run(route, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			core, logs := observer.New(zap.DebugLevel)
			r := gin.New()
			r.Use(New(Params{L: zap.New(core), Cfg: &internal.Config{}}).Handler())
			r.POST(route, func(c *gin.Context) { c.String(http.StatusBadRequest, `value="token-acme"`) })
			r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, route, nil))

			var all string
			for _, entry := range logs.All() {
				all += fmt.Sprint(entry.ContextMap())
			}
			require.Contains(t, all, route)
			if logged {
				require.Contains(t, all, "token-acme")
			} else {
				require.NotContains(t, all, "token-acme")
			}
		})
	}
}
