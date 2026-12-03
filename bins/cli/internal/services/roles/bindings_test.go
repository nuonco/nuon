package roles

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/bins/cli/internal/agentmode"
	"github.com/nuonco/nuon/bins/cli/internal/config"
	"github.com/nuonco/nuon/sdks/nuon-go"
)

func TestBindingErrorsEmitOneAgentEnvelope(t *testing.T) {
	for name, tc := range map[string]struct {
		orgID    string
		code     string
		requests int
	}{
		"missing org":   {"", "user_error", 0},
		"API forbidden": {"org-acme", "forbidden", 1},
	} {
		t.Run(name, func(t *testing.T) {
			previous := agentmode.Enabled()
			agentmode.SetEnabled(true)
			t.Cleanup(func() { agentmode.SetEnabled(previous) })
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `{"error":"forbidden","description":"role catalog access denied"}`)
			}))
			defer server.Close()
			api, err := nuon.New(nuon.WithURL(server.URL))
			require.NoError(t, err)
			svc := New(api, &config.Config{OrgID: tc.orgID})
			file, err := os.CreateTemp(t.TempDir(), "stdout")
			require.NoError(t, err)
			stdout := os.Stdout
			os.Stdout = file
			defer func() { os.Stdout = stdout; file.Close() }()
			require.Error(t, svc.Catalog(context.Background(), true))
			require.Equal(t, tc.requests, calls)
			_, err = file.Seek(0, io.SeekStart)
			require.NoError(t, err)
			output, err := io.ReadAll(file)
			require.NoError(t, err)
			decoder := json.NewDecoder(strings.NewReader(string(output)))
			var envelope struct {
				OK    bool `json:"ok"`
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			require.NoError(t, decoder.Decode(&envelope))
			require.False(t, envelope.OK)
			require.Equal(t, tc.code, envelope.Error.Code)
			require.Equal(t, io.EOF, decoder.Decode(new(any)))
		})
	}
}
