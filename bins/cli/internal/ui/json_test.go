package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/sdks/nuon-go/client/operations"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func TestAuthorizationErrorOutput(t *testing.T) {
	const body = `{"error":"organization access denied","user_error":true,"code":"missing_permission","description":"Ask an administrator to review your access.","authorization":{"requirement":{"kind":"check","operation":"org.members.read","target":{"kind":"org","id":"org-acme"}},"suggested_bindings":[{"role_key":"org_editor","scope":{"kind":"org","id":"org-acme"}},{"role_key":"org_reader","scope":{"kind":"org","id":"org-acme"}}]}}`
	var payload models.StderrErrResponse
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatal(err)
	}
	err := fmt.Errorf("wrapped: %w", &operations.AddAppActionLabelsForbidden{Payload: &payload})
	human := captureStdout(t, func() { _ = printHumanError(err) })
	if strings.Count(human, "administrator") != 1 || !strings.Contains(human, "Org Editor (org: org-acme) or Org Reader (org: org-acme)") {
		t.Fatalf("unexpected human message: %s", human)
	}
	raw := captureStdout(t, func() { _ = emitJSONError(err) })
	agent := captureStdout(t, func() { _ = emitAgentError(err) })
	var envelope struct {
		Error struct {
			Code    string
			Details json.RawMessage
		}
	}
	if json.Unmarshal([]byte(agent), &envelope) != nil || envelope.Error.Code != "forbidden" {
		t.Fatalf("unexpected agent envelope: %s", agent)
	}
	for _, output := range []string{raw, string(envelope.Error.Details)} {
		var want, got any
		if json.Unmarshal([]byte(body), &want) != nil || json.Unmarshal([]byte(output), &got) != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("authorization payload changed: %s", output)
		}
	}
	proxy := &operations.AddAppActionLabelsForbidden{Payload: &models.StderrErrResponse{Error: "<html>proxy denied</html>", Description: "HTTP 403"}}
	if unstructured := captureStdout(t, func() { _ = emitAgentError(proxy) }); strings.Contains(unstructured, "details") {
		t.Fatalf("unstructured error forwarded details: %s", unstructured)
	}
}

func TestEmitJSONErrorRendersConfigError(t *testing.T) {
	cfgErr := config.ErrConfig{
		Description: `branch "seed": one install group must be default`,
		Err:         errors.New(`branch "seed": one install group must be default`),
	}

	out := captureStdout(t, func() {
		_ = emitJSONError(fmt.Errorf("unable to load branch configs: %w", cfgErr))
	})

	var got jsonError
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("unmarshal %q: %v", out, err)
	}
	want := fmt.Sprintf("%s %s", cfgErr.Description, cfgErr.Error())
	if got.Error != want {
		t.Fatalf("error = %q, want %q", got.Error, want)
	}
}

func TestEmitJSONErrorRendersCLIUserError(t *testing.T) {
	out := captureStdout(t, func() {
		_ = emitJSONError(&CLIUserError{Msg: "--file is required"})
	})

	var got jsonError
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("unmarshal %q: %v", out, err)
	}
	if got.Error != "--file is required" {
		t.Fatalf("error = %q, want --file is required", got.Error)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	orig := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = orig }()

	fn()
	w.Close()

	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(out)
}
