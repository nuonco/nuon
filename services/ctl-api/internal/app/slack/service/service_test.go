package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	slackclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/slack/client"
)

func (s *SlackServiceTestSuite) grant(ctx context.Context, acct *app.Account, org *app.Org, op permissions.OperationID) {
	role := app.RoleDefinition{OrgID: org.ID, Title: "Acme Slack capability", Description: "One Slack capability",
		Permissions: []permissions.PermissionRef{op.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
	require.NoError(s.T(), s.deps.DB.WithContext(ctx).Create(&role).Error)
	require.NoError(s.T(), s.deps.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID,
		PrincipalType: app.BindingPrincipalAccount, PrincipalID: acct.ID, RoleID: role.ID,
		ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceCustomer}).Error)
}

func (s *SlackServiceTestSuite) resources(ctx context.Context, acct *app.Account, org *app.Org) (app.SlackInstallation, app.SlackOrgLink, app.SlackChannelSubscription) {
	installation := app.SlackInstallation{TeamID: org.ID, TeamName: "acme", InstalledByAccountID: acct.ID, BotAccessToken: "acme-bot-secret"}
	require.NoError(s.T(), s.deps.DB.WithContext(ctx).Create(&installation).Error)
	link := app.SlackOrgLink{TeamID: installation.TeamID, OrgID: org.ID, LinkedByAccountID: acct.ID}
	require.NoError(s.T(), s.deps.DB.WithContext(ctx).Create(&link).Error)
	sub := app.SlackChannelSubscription{OrgLinkID: link.ID, TeamID: link.TeamID, OrgID: org.ID,
		ChannelID: "CEXISTING", ChannelName: "existing", CreatedByAccountID: &acct.ID}
	require.NoError(s.T(), s.deps.DB.WithContext(ctx).Create(&sub).Error)
	return installation, link, sub
}

type slackTransport func(*http.Request) (*http.Response, error)

func (f slackTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func (s *SlackServiceTestSuite) TestNativeCapabilities() {
	for name, route := range map[string]struct {
		method, path string
		op           permissions.OperationID
		status       int
	}{
		"connect":             {http.MethodGet, "/install-url", permissions.SlackConnectionStart, http.StatusOK},
		"installations":       {http.MethodGet, "/installations", permissions.SlackConnectionRead, http.StatusOK},
		"channels":            {http.MethodGet, "/installations/:installation/channels?cursor=acme-cursor&limit=7", permissions.SlackConnectionRead, http.StatusOK},
		"links":               {http.MethodGet, "/org-links", permissions.SlackConnectionRead, http.StatusOK},
		"disconnect":          {http.MethodDelete, "/org-links/:link", permissions.SlackConnectionDelete, http.StatusNoContent},
		"subscriptions":       {http.MethodGet, "/channel-subscriptions", permissions.SlackConnectionRead, http.StatusOK},
		"create subscription": {http.MethodPost, "/channel-subscriptions", permissions.SlackSubscriptionManage, http.StatusCreated},
		"update subscription": {http.MethodPatch, "/channel-subscriptions/:sub", permissions.SlackSubscriptionManage, http.StatusOK},
		"delete subscription": {http.MethodDelete, "/channel-subscriptions/:sub", permissions.SlackSubscriptionManage, http.StatusNoContent},
	} {
		s.Run(name, func() {
			for scenario, tc := range map[string]struct{ wrongCapability, foreignTarget, wrongPath, readOnly bool }{
				"allowed": {}, "wrong capability": {wrongCapability: true}, "foreign target": {foreignTarget: true},
				"path org mismatch": {wrongPath: true}, "read-only OAuth": {readOnly: true},
			} {
				s.Run(scenario, func() {
					t := s.T()
					ctx, acct := s.deps.Seeder.EnsureAccount(t.Context(), t)
					ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
					_, other := s.deps.Seeder.EnsureOrg(ctx, t)
					op := route.op
					if tc.wrongCapability {
						op = permissions.SlackConnectionRead
						if route.op == op {
							op = permissions.SlackSubscriptionManage
						}
					}
					s.grant(ctx, acct, org, op)
					token := s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
					if tc.readOnly {
						require.NoError(t, s.deps.DB.Model(token).Updates(app.Token{TokenType: app.TokenTypeOAuth, Role: string(app.RoleTypeOrgReadOnly)}).Error)
					}
					installation, link, sub := s.resources(ctx, acct, org)
					foreignInstall, foreignLink, foreignSub := s.resources(ctx, acct, other)
					installID, linkID, subID, pathOrg := installation.ID, link.ID, sub.ID, org.ID
					if tc.foreignTarget {
						installID, linkID, subID = foreignInstall.ID, foreignLink.ID, foreignSub.ID
					}
					if tc.wrongPath {
						pathOrg = other.ID
					}
					body := map[string]any{"org_link_id": linkID, "channel_id": "CNEW", "channel_name": "updated", "org_id": other.ID}
					status := route.status
					if tc.wrongPath {
						status = http.StatusNotFound
					} else if tc.wrongCapability || (tc.readOnly && route.method != http.MethodGet) {
						status = http.StatusForbidden
					} else if tc.foreignTarget && (strings.Contains(route.path, ":") || route.method == http.MethodPost) {
						status = http.StatusNotFound
					}
					svc := *s.svc
					svc.slackClient = slackclient.New(slackclient.WithHTTPClient(&http.Client{Transport: slackTransport(func(req *http.Request) (*http.Response, error) {
						require.Equal(t, "channels", name)
						require.Equal(t, http.StatusOK, status, "denied calls must not reach Slack")
						require.Equal(t, "/api/conversations.list", req.URL.Path)
						require.Equal(t, "Bearer "+installation.BotAccessToken, req.Header.Get("Authorization"))
						require.Equal(t, "acme-cursor", req.URL.Query().Get("cursor"))
						require.Equal(t, "7", req.URL.Query().Get("limit"))
						return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"ok":true,"channels":[{"id":"CACME","name":"deploys"}],"response_metadata":{"next_cursor":"next-acme"}}`)), Request: req}, nil
					})}))
					path := "/v1/orgs/" + pathOrg + "/slack" + strings.NewReplacer(":installation", installID, ":link", linkID, ":sub", subID).Replace(route.path)
					rr := s.request(s.router(&svc), route.method, path, body, token.Token, org.ID)
					require.Equal(t, status, rr.Code, rr.Body.String())
					require.NotContains(t, rr.Body.String(), installation.BotAccessToken)
					var saved app.SlackChannelSubscription
					require.NoError(t, s.deps.DB.Unscoped().Where(app.SlackChannelSubscription{ID: sub.ID}).Take(&saved).Error)
					require.Equal(t, status == http.StatusNoContent, saved.DeletedAt != 0)
					wantChannel := "existing"
					if status == http.StatusOK && route.method == http.MethodPatch {
						wantChannel = "updated"
					}
					require.Equal(t, wantChannel, saved.ChannelName)
					var savedLink app.SlackOrgLink
					require.NoError(t, s.deps.DB.Unscoped().Where(app.SlackOrgLink{ID: link.ID}).Take(&savedLink).Error)
					require.Equal(t, name == "disconnect" && status == http.StatusNoContent, savedLink.DeletedAt != 0)
					var untouched app.SlackChannelSubscription
					require.NoError(t, s.deps.DB.Where(app.SlackChannelSubscription{ID: foreignSub.ID}).Take(&untouched).Error)
					require.Equal(t, "existing", untouched.ChannelName)
					require.Zero(t, untouched.DeletedAt)
					var created []app.SlackChannelSubscription
					require.NoError(t, s.deps.DB.Where(app.SlackChannelSubscription{OrgID: org.ID, ChannelID: "CNEW"}).Find(&created).Error)
					if status == http.StatusCreated || (status == http.StatusOK && route.method == http.MethodPatch) {
						require.Len(t, created, 1)
						require.Equal(t, link.ID, created[0].OrgLinkID)
						require.Equal(t, link.TeamID, created[0].TeamID)
					} else {
						require.Empty(t, created)
					}
					if status == http.StatusOK {
						switch name {
						case "connect":
							var resp GetInstallURLResponse
							require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
							u, err := url.Parse(resp.URL)
							require.NoError(t, err)
							claims, err := svc.stateJWT.Decode(u.Query().Get("state"))
							require.NoError(t, err)
							require.Equal(t, org.ID, claims.OrgID)
							require.Equal(t, acct.ID, claims.AccountID)
						case "installations":
							require.Contains(t, rr.Body.String(), installation.ID)
							require.NotContains(t, rr.Body.String(), foreignInstall.ID)
						case "links":
							require.Contains(t, rr.Body.String(), link.ID)
							require.NotContains(t, rr.Body.String(), foreignLink.ID)
						case "subscriptions":
							require.Contains(t, rr.Body.String(), sub.ID)
							require.NotContains(t, rr.Body.String(), foreignSub.ID)
						case "channels":
							require.Contains(t, rr.Body.String(), "CACME")
							require.Contains(t, rr.Body.String(), "next-acme")
						}
					}
				})
			}
		})
	}
}
