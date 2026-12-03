package nuon

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func TestRoleBindingsHTTP(t *testing.T) {
	assignment := &models.AccountBindingAssignment{RoleID: "role-acme", Scope: &models.PermissionsBindingScope{Kind: "app", ID: "app-acme"}}
	const definition = `{"id":"role-acme","org_id":"org-acme","system_key":null,"title":"Reader","description":"Read app","permissions":["app.inspect"],"scopes":["app"],"managed":true,"workload_only":true}`
	const binding = `{"id":"binding-acme","org_id":"org-acme","principal_type":"account","principal_id":"account-acme","role_id":"role-acme","scope_kind":"app","scope_id":"app-acme","source":"explicit","role":` + definition + `}`
	const body = `{"role_id":"role-acme","scope":{"kind":"app","id":"app-acme"}}`
	for name, tc := range map[string]struct {
		method, path, body, response string
		status                       int
		call                         func(context.Context, Client) (any, error)
	}{
		"catalog": {http.MethodGet, "/v1/role-definitions", "", "[" + definition + "]", http.StatusOK, func(ctx context.Context, c Client) (any, error) { return c.ListRoleDefinitions(ctx) }},
		"list": {http.MethodGet, "/v1/accounts/account%2Facme/bindings", "", "[" + binding + "]", http.StatusOK, func(ctx context.Context, c Client) (any, error) {
			return c.ListAccountBindings(ctx, "account/acme")
		}},
		"grant": {http.MethodPost, "/v1/accounts/account%2Facme/bindings", body, binding, http.StatusCreated, func(ctx context.Context, c Client) (any, error) {
			return c.GrantAccountBinding(ctx, "account/acme", assignment)
		}},
		"replace": {http.MethodPatch, "/v1/accounts/account%2Facme/bindings/binding%2Facme", body, binding, http.StatusOK, func(ctx context.Context, c Client) (any, error) {
			return c.ReplaceAccountBinding(ctx, "account/acme", "binding/acme", assignment)
		}},
		"revoke": {http.MethodDelete, "/v1/accounts/account%2Facme/bindings/binding%2Facme", "", "", http.StatusNoContent, func(ctx context.Context, c Client) (any, error) {
			return nil, c.RevokeAccountBinding(ctx, "account/acme", "binding/acme")
		}},
		"scoped create": {http.MethodPost, "/v1/service-accounts", `{"name":"acme automation","bindings":[` + body + `]}`, `{"id":"account-acme","name":"acme automation","email":"automation@example.com","role_bindings":[` + binding + `]}`, http.StatusCreated, func(ctx context.Context, c Client) (any, error) {
			name := "acme automation"
			return c.CreateServiceAccount(ctx, &models.ServiceCreateServiceAccountRequest{Name: &name, Bindings: []*models.AccountBindingAssignment{assignment}})
		}},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.EscapedPath(), tc.method, tc.path)
				}
				for header, want := range map[string]string{"Authorization": "Bearer token-acme", "X-Nuon-Org-ID": "org-acme", "X-Nuon-Agent": "acme-agent", "X-Nuon-Command": "nuon roles bindings"} {
					if got := r.Header.Get(header); got != want {
						t.Errorf("%s = %q, want %q", header, got, want)
					}
				}
				data, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				if tc.body == "" {
					if len(data) != 0 {
						t.Errorf("unexpected body: %s", data)
					}
				} else {
					var got, want any
					if err := json.Unmarshal(data, &got); err != nil {
						t.Error(err)
					}
					if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
						t.Error(err)
					}
					if !reflect.DeepEqual(got, want) {
						t.Errorf("body = %s, want %s", data, tc.body)
					}
				}
				if tc.body != "" && r.Header.Get("Content-Type") != "application/json" {
					t.Error("missing JSON content type")
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.response)
			}))
			defer server.Close()
			c, err := New(WithURL(server.URL), WithAuthToken("token-acme"), WithOrgID("old-org"), WithHTTPTransport(server.Client().Transport))
			if err != nil {
				t.Fatal(err)
			}
			c.SetOrgID("org-acme")
			c.SetAgentClient("acme-agent")
			c.SetCommand("nuon roles bindings")
			result, err := tc.call(context.Background(), c)
			if err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("made %d requests, want exactly one", calls)
			}
			if name == "scoped create" {
				account := result.(*models.AppAccount)
				if account.ID != "account-acme" || len(account.RoleBindings) != 1 || account.RoleBindings[0].ScopeID != "app-acme" {
					t.Fatalf("unexpected scoped account: %#v", account)
				}
				encoded, err := json.Marshal(account)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(encoded), `"role_bindings":[`) {
					t.Fatalf("missing bindings: %s", encoded)
				}
			} else if tc.response != "" {
				encoded, err := json.Marshal(result)
				if err != nil {
					t.Fatal(err)
				}
				want := reflect.New(reflect.TypeOf(result))
				if err := json.Unmarshal([]byte(tc.response), want.Interface()); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(result, want.Elem().Interface()) {
					t.Fatalf("response = %s, want %s", encoded, tc.response)
				}
				if name == "catalog" && result.([]*models.AppRoleDefinition)[0].SystemKey != "" {
					t.Fatal("null system key should decode as the generated zero value")
				}
			}
		})
	}
}

func TestRoleBindingsHTTPErrors(t *testing.T) {
	for status, classify := range map[int]func(error) bool{400: IsBadRequest, 401: IsUnauthorized, 403: IsForbidden, 404: IsNotFound, 500: IsServerError} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				fmt.Fprint(w, `{"error":"denied","description":"binding unavailable"}`)
			}))
			defer server.Close()
			c, err := New(WithURL(server.URL))
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.GrantAccountBinding(context.Background(), "account-acme", &models.AccountBindingAssignment{
				RoleID: "role-acme", Scope: &models.PermissionsBindingScope{Kind: "app", ID: "app-acme"},
			})
			if err == nil || !classify(err) {
				t.Fatalf("unexpected error: %v", err)
			}
			message, ok := ToAPIError(err)
			if !ok || message != "binding unavailable" {
				t.Fatalf("message = %q, ok = %t", message, ok)
			}
		})
	}
}
