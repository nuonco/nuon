package nuon

import (
	"context"
	"encoding/json"
	"errors"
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
		"catalog":               {http.MethodGet, "/v1/role-definitions", "", "[" + definition + "]", http.StatusOK, func(ctx context.Context, c Client) (any, error) { return c.ListRoleDefinitions(ctx) }},
		"catalog standard role": {http.MethodGet, "/v1/role-definitions", "", "[" + strings.ReplaceAll(definition, `"system_key":null`, `"system_key":"app_reader"`) + "]", http.StatusOK, func(ctx context.Context, c Client) (any, error) { return c.ListRoleDefinitions(ctx) }},
		"catalog null":          {http.MethodGet, "/v1/role-definitions", "", "null", http.StatusOK, func(ctx context.Context, c Client) (any, error) { return c.ListRoleDefinitions(ctx) }},
		"catalog empty":         {http.MethodGet, "/v1/role-definitions", "", "[]", http.StatusOK, func(ctx context.Context, c Client) (any, error) { return c.ListRoleDefinitions(ctx) }},
		"catalog null entry":    {http.MethodGet, "/v1/role-definitions", "", "[null]", http.StatusOK, func(ctx context.Context, c Client) (any, error) { return c.ListRoleDefinitions(ctx) }},
		"catalog metadata": {http.MethodGet, "/v1/role-definitions", "", `[{"id":"role-acme","system_key":"install_editor","assignment":{
			"catalog_revision":"catalog-acme","presentation":{"grid":{"row":"install","column":"editor"}},
			"eligible":true,"supported_scopes":["install"],"operations":["install.execute"],
			"permission_details":{
				"bundles":[{"id":"install:editor","title":"Install Editor","description":"Execute configured operations","members":["install.execute"],"scopes":["install"]}],
				"operations":[{"id":"install.execute","title":"Execute install operations","description":"Run configured install operations","scopes":["install"],"targets":["install","workflow"],"cautions":[{"code":"infrastructure_teardown","description":"Includes teardown and deprovisioning."}]}]
			},"warnings":["standard_definition_drift"]
		}}]`, http.StatusOK, func(ctx context.Context, c Client) (any, error) {
			return c.ListRoleDefinitionViews(ctx)
		}},
		"service account detail": {http.MethodGet, "/v1/service-accounts/account%2Facme", "", `{"id":"account-acme","name":"acme automation","system_account":true,"purposes":["install_telemetry_collector"],"managed_service_account":{"owner_type":"install","owner_id":"install-acme","purpose":"install_telemetry_collector"}}`, http.StatusOK, func(ctx context.Context, c Client) (any, error) {
			return c.GetServiceAccount(ctx, "account/acme")
		}},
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
				if name == "catalog metadata" {
					var gotJSON, wantJSON []map[string]any
					if err := json.Unmarshal(encoded, &gotJSON); err != nil {
						t.Fatal(err)
					}
					if err := json.Unmarshal([]byte(tc.response), &wantJSON); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(gotJSON[0]["assignment"], wantJSON[0]["assignment"]) {
						t.Fatalf("assignment metadata changed during decoding: got %s, want %s", encoded, tc.response)
					}
				}
				if name == "catalog" && result.([]*models.AppRoleDefinition)[0].SystemKey != "" {
					t.Fatal("null system key should decode as the generated zero value")
				}
			}
		})
	}
}

func TestAccountAccessHTTP(t *testing.T) {
	const snapshot = `{"account_id":"account-acme","org_id":"org-acme","revision":"revision-acme","catalog_revision":"catalog-acme","manage":{"allowed":true},"bindings":[{"id":"binding-acme","role_id":"role-acme","scope_kind":"app","scope_id":"app-acme","editable":true,"status":"active","role":{"id":"role-acme","system_key":"app_reader"}}],"protected_bindings":[{"id":"binding-protected","editable":false,"source":"system"}]}`
	for name, tc := range map[string]struct {
		method string
		req    *models.AccountSetAccountAccessRequest
		body   string
	}{
		"snapshot": {method: http.MethodGet},
		"desired set": {
			method: http.MethodPut,
			req: &models.AccountSetAccountAccessRequest{
				CatalogRevision: "catalog-acme",
				Bindings: []*models.AccountAccessAssignment{
					{BindingID: "binding-acme"},
					{RoleID: "role-new", Scope: &models.PermissionsBindingScope{Kind: "app", ID: "app-new"}},
				},
			},
			body: `{"catalog_revision":"catalog-acme","bindings":[{"binding_id":"binding-acme"},{"role_id":"role-new","scope":{"kind":"app","id":"app-new"}}]}`,
		},
		"empty desired set": {
			method: http.MethodPut,
			req:    &models.AccountSetAccountAccessRequest{CatalogRevision: "catalog-acme", Bindings: []*models.AccountAccessAssignment{}},
			body:   `{"catalog_revision":"catalog-acme","bindings":[]}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != tc.method || r.URL.EscapedPath() != "/v1/accounts/account%2Facme/access" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.EscapedPath())
				}
				for header, want := range map[string]string{"Authorization": "Bearer token-acme", "X-Nuon-Org-ID": "org-acme", "X-Nuon-Agent": "acme-agent", "X-Nuon-Command": "nuon accounts access"} {
					if got := r.Header.Get(header); got != want {
						t.Errorf("%s = %q, want %q", header, got, want)
					}
				}
				data, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatal(err)
				}
				if tc.method == http.MethodPut {
					if got := r.Header.Get("If-Match"); got != `"snapshot-reviewed"` {
						t.Errorf("If-Match = %q", got)
					}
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
					if r.Header.Get("Content-Type") != "application/json" {
						t.Error("missing JSON content type")
					}
				} else if len(data) != 0 || r.Header.Get("If-Match") != "" {
					t.Error("GET must not send a body or If-Match")
				}
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("ETag", `"snapshot-current"`)
				fmt.Fprint(w, snapshot)
			}))
			defer server.Close()
			c, err := New(WithURL(server.URL), WithAuthToken("token-acme"), WithOrgID("org-old"), WithHTTPTransport(server.Client().Transport))
			if err != nil {
				t.Fatal(err)
			}
			c.SetOrgID("org-acme")
			c.SetAgentClient("acme-agent")
			c.SetCommand("nuon accounts access")
			var result *models.AccountAccountAccess
			var etag string
			if tc.method == http.MethodGet {
				result, etag, err = c.GetAccountAccess(context.Background(), "account/acme")
			} else {
				result, etag, err = c.SetAccountAccess(context.Background(), "account/acme", `"snapshot-reviewed"`, tc.req)
			}
			if err != nil {
				t.Fatal(err)
			}
			var want models.AccountAccountAccess
			if err := json.Unmarshal([]byte(snapshot), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(result, &want) || etag != `"snapshot-current"` || calls != 1 {
				t.Fatalf("snapshot = %#v, ETag = %q, calls = %d", result, etag, calls)
			}
		})
	}
}

func TestAccountAccessHTTPErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		code   string
	}{
		"invalid assignment": {400, "invalid_assignment"},
		"denied":             {403, "binding_denied"},
		"catalog changed":    {409, "catalog_changed"},
		"snapshot changed":   {412, "access_changed"},
		"missing validator":  {428, "precondition_required"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"error":"access update failed","description":"review access","code":%q,"binding_index":0,"required_permission":"app.inspect","user_error":true,"authorization":{"requirement":{"kind":"check","operation":"org.member.role.update","target":{"kind":"org","id":"org-acme"}}}}`, tc.code)
			}))
			defer server.Close()
			c, err := New(WithURL(server.URL), WithHTTPTransport(server.Client().Transport))
			if err != nil {
				t.Fatal(err)
			}
			result, etag, err := c.SetAccountAccess(context.Background(), "account-acme", `"reviewed"`, &models.AccountSetAccountAccessRequest{Bindings: []*models.AccountAccessAssignment{}})
			var apiErr interface {
				IsCode(int) bool
				GetPayload() *models.ServiceAccessErrorResponse
			}
			if !errors.As(err, &apiErr) || !apiErr.IsCode(tc.status) {
				t.Fatalf("unexpected error: %T %v", err, err)
			}
			userErr, ok := ToUserError(err)
			if !ok || userErr.Description != "review access" {
				t.Fatalf("lost user error: %#v", userErr)
			}
			data, marshalErr := json.Marshal(userErr)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			var forwarded map[string]any
			if err := json.Unmarshal(data, &forwarded); err != nil {
				t.Fatal(err)
			}
			authorization, _ := forwarded["authorization"].(map[string]any)
			requirement, _ := authorization["requirement"].(map[string]any)
			_, hasBindings := authorization["suggested_bindings"]
			_, hasChildren := requirement["requirements"]
			if hasBindings || hasChildren || forwarded["binding_index"] != float64(0) || forwarded["code"] != tc.code || requirement["operation"] != "org.member.role.update" {
				t.Fatalf("lost forwarded authorization details: %s", data)
			}
			if tc.status == http.StatusForbidden && !IsForbidden(err) || tc.status == http.StatusBadRequest && !IsBadRequest(err) {
				t.Fatalf("lost error classification: %v", err)
			}
			payload := apiErr.GetPayload()
			if payload.Code != tc.code || payload.BindingIndex == nil || *payload.BindingIndex != 0 || payload.RequiredPermission != "app.inspect" || payload.Description != "review access" || !payload.UserError {
				t.Fatalf("lost structured error details: %#v", payload)
			}
			if calls != 1 || result != nil || etag != "" {
				t.Fatalf("calls = %d, snapshot = %#v, ETag = %q; conflicts must not retry", calls, result, etag)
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
