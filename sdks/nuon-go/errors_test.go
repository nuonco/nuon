package nuon

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nuonco/nuon/sdks/nuon-go/client/operations"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func TestHTTPAPIErrorDecodesResponse(t *testing.T) {
	decoded := newHTTPAPIError(
		409,
		`{"error":"runner unavailable","user_error":true,"description":"Wait for the runner and try again."}`,
	)

	userErr, ok := ToUserError(decoded)
	if !ok {
		t.Fatal("expected a user error")
	}
	if userErr.Error != "runner unavailable" {
		t.Fatalf("unexpected error: %q", userErr.Error)
	}
	if userErr.Description != "Wait for the runner and try again." {
		t.Fatalf("unexpected description: %q", userErr.Description)
	}
	if !decoded.(stderrResponse).IsCode(409) {
		t.Fatal("expected status 409")
	}
}

func TestHTTPAPIErrorPreservesNonJSONBody(t *testing.T) {
	input := newHTTPAPIError(502, "upstream unavailable")
	payload := input.(stderrResponse).GetPayload()
	if payload.Description != "HTTP 502" {
		t.Fatalf("unexpected description: %q", payload.Description)
	}
	if payload.Error != "upstream unavailable" {
		t.Fatalf("unexpected error: %q", payload.Error)
	}
}

func TestCreateCloudConnectionErrorIncludesDescription(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/cloud-connections" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":"invalid role","user_error":true,"description":"principal must be an IAM role ARN in account 133456789012"}`)
	}))
	defer server.Close()

	client, err := New(WithURL(server.URL), WithOrgID("org-example"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.CreateCloudConnection(context.Background(), &models.ServiceCreateRequest{
		Name: "acme-production", Platform: "aws", TargetID: "133456789012",
		Principal: "arn:aws:iam::123456789012:role/nuon-cloud-connection", Preset: models.AppCloudConnectionPresetStacks,
	})
	userErr, ok := ToUserError(err)
	if !ok {
		t.Fatalf("expected decoded user error, got %v", err)
	}
	if userErr.Description != "principal must be an IAM role ARN in account 133456789012" {
		t.Fatalf("unexpected description: %q", userErr.Description)
	}
}

func TestCreateOrgInviteRejectsUnsupportedScopedRequests(t *testing.T) {
	for name, req := range map[string]*models.ServiceCreateScopedOrgInviteRequest{
		"scoped":  {Bindings: []*models.AppOrgInviteBinding{{RoleID: "role-acme", Scope: &models.PermissionsBindingScope{Kind: "app", ID: "app-acme"}}}},
		"empty":   {Bindings: []*models.AppOrgInviteBinding{}},
		"missing": {},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/orgs/current/invites/scoped" {
					t.Errorf("unsafe fallback request: %s %s", r.Method, r.URL.Path)
				}
				http.NotFound(w, r)
			}))
			defer server.Close()
			client, err := New(WithURL(server.URL), WithOrgID("org-acme"))
			if err != nil {
				t.Fatal(err)
			}
			email := "dev@example.com"
			req.Email = &email
			if _, err := client.CreateScopedOrgInvite(context.Background(), req); err == nil {
				t.Fatal("expected scoped invite to fail against an old server")
			}
		})
	}
}

func TestCreateOrgInviteErrorClassification(t *testing.T) {
	for _, scoped := range []bool{false, true} {
		for name, tc := range map[string]struct {
			status   int
			classify func(error) bool
		}{
			"bad request":  {http.StatusBadRequest, IsBadRequest},
			"forbidden":    {http.StatusForbidden, IsForbidden},
			"not found":    {http.StatusNotFound, IsNotFound},
			"unauthorized": {http.StatusUnauthorized, IsUnauthorized},
			"server error": {http.StatusInternalServerError, IsServerError},
		} {
			t.Run(fmt.Sprintf("scoped=%t/%s", scoped, name), func(t *testing.T) {
				path := "/v1/orgs/current/invites"
				if scoped {
					path += "/scoped"
				}
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodPost || r.URL.Path != path {
						t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
					}
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tc.status)
					fmt.Fprint(w, `{"error":"denied","user_error":true,"description":"Cannot grant this role","code":"role_exceeds_caller_authority","binding_index":1,"required_permission":"app.update"}`)
				}))
				defer server.Close()
				client, err := New(WithURL(server.URL), WithOrgID("org-acme"))
				if err != nil {
					t.Fatal(err)
				}
				email := "dev@example.com"
				if scoped {
					_, err = client.CreateScopedOrgInvite(context.Background(), &models.ServiceCreateScopedOrgInviteRequest{
						Email: &email, Bindings: []*models.AppOrgInviteBinding{{RoleID: "role-acme", Scope: &models.PermissionsBindingScope{Kind: "app", ID: "app-acme"}}},
					})
				} else {
					_, err = client.CreateOrgInvite(context.Background(), &models.ServiceCreateOrgInviteRequest{Email: &email})
				}
				if err == nil || !tc.classify(err) {
					t.Fatalf("expected status %d to be classified, got %v", tc.status, err)
				}
				status, ok := err.(interface {
					Code() int
					IsSuccess() bool
					IsRedirect() bool
					IsClientError() bool
					IsServerError() bool
					IsCode(int) bool
				})
				if !ok || status.Code() != tc.status || !status.IsCode(tc.status) || status.IsSuccess() || status.IsRedirect() || status.IsClientError() != (tc.status < 500) || status.IsServerError() != (tc.status >= 500) {
					t.Fatalf("status methods were lost or changed: %v", err)
				}
				userErr, ok := ToUserError(err)
				if !ok || userErr.Description != "Cannot grant this role" {
					t.Fatalf("expected decoded user error, got %+v", userErr)
				}
				message, ok := ToAPIError(err)
				if !ok || message != userErr.Description {
					t.Fatalf("unexpected API error message %q", message)
				}
				if tc.status == http.StatusForbidden {
					var payload *models.ServiceAccessErrorResponse
					if scoped {
						var forbidden *operations.CreateScopedOrgInviteForbidden
						if !errors.As(err, &forbidden) {
							t.Fatalf("original typed error was lost: %v", err)
						}
						payload = forbidden.Payload
					} else {
						var forbidden *operations.CreateOrgInviteForbidden
						if !errors.As(err, &forbidden) {
							t.Fatalf("original typed error was lost: %v", err)
						}
						payload = forbidden.Payload
					}
					if payload.Code != "role_exceeds_caller_authority" || payload.BindingIndex == nil || *payload.BindingIndex != 1 || payload.RequiredPermission != "app.update" {
						t.Fatalf("permission details were lost: %+v", payload)
					}
				}
			})
		}
	}
}
