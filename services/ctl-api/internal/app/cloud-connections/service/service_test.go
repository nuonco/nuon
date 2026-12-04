package service

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	cloudconnections "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections/signals/reverify"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *CloudConnectionsServiceTestSuite) grant(ctx context.Context, caller *app.Account, org *app.Org, op permissions.OperationID) {
	role := app.RoleDefinition{OrgID: org.ID, Title: "Acme integration capability", Description: "One integration capability",
		Permissions: []permissions.PermissionRef{op.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
	require.NoError(s.T(), s.deps.DB.WithContext(ctx).Create(&role).Error)
	require.NoError(s.T(), s.deps.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID,
		PrincipalType: app.BindingPrincipalAccount, PrincipalID: caller.ID, RoleID: role.ID,
		ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceCustomer}).Error)
}

func (s *CloudConnectionsServiceTestSuite) connection(ctx context.Context, orgID string) app.CloudConnection {
	connection := app.CloudConnection{OrgID: orgID, Name: "acme", Platform: app.CloudPlatformAWS,
		TargetID: "123456789012", Principal: "arn:aws:iam::123456789012:role/acme", DefaultRegion: "us-east-1", Preset: app.CloudConnectionPresetECR}
	require.NoError(s.T(), s.deps.DB.WithContext(ctx).Create(&connection).Error)
	return connection
}

func (s *CloudConnectionsServiceTestSuite) repository(ctx context.Context, connection app.CloudConnection, name string) app.ImageRepository {
	resource := "arn:aws:ecr:us-east-1:123456789012:repository/" + name
	key, prefix, err := cloudconnections.ImageRepositoryCoordinates(&connection, resource)
	require.NoError(s.T(), err)
	repository := app.ImageRepository{OrgID: connection.OrgID, Platform: connection.Platform, CloudConnectionID: connection.ID,
		Repository: resource, CanonicalKey: key, ImageURLPrefix: prefix}
	require.NoError(s.T(), s.deps.DB.WithContext(ctx).Create(&repository).Error)
	return repository
}

func (s *CloudConnectionsServiceTestSuite) TestNativeCapabilities() {
	for name, route := range map[string]struct {
		method, path string
		op           permissions.OperationID
		status       int
	}{
		"list connections":  {http.MethodGet, "/v1/cloud-connections", permissions.CloudConnectionRead, http.StatusOK},
		"read connection":   {http.MethodGet, "/v1/cloud-connections/:id", permissions.CloudConnectionRead, http.StatusOK},
		"read setup":        {http.MethodGet, "/v1/cloud-connections/:id/setup", permissions.CloudConnectionRead, http.StatusOK},
		"create connection": {http.MethodPost, "/v1/cloud-connections", permissions.CloudConnectionCreate, http.StatusCreated},
		"delete connection": {http.MethodDelete, "/v1/cloud-connections/:id", permissions.CloudConnectionDelete, http.StatusNoContent},
		"verify connection": {http.MethodPost, "/v1/cloud-connections/:id/verify", permissions.CloudConnectionVerify, http.StatusAccepted},
		"list repositories": {http.MethodGet, "/v1/image-repositories", permissions.ImageRepositoryRead, http.StatusOK},
		"read repository":   {http.MethodGet, "/v1/image-repositories/:id", permissions.ImageRepositoryRead, http.StatusOK},
		"create repository": {http.MethodPost, "/v1/image-repositories", permissions.ImageRepositoryCreate, http.StatusCreated},
		"delete repository": {http.MethodDelete, "/v1/image-repositories/:id", permissions.ImageRepositoryDelete, http.StatusNoContent},
	} {
		s.Run(name, func() {
			for scenario, tc := range map[string]struct{ wrongCapability, foreignTarget, readOnly bool }{
				"allowed": {}, "wrong capability": {wrongCapability: true}, "foreign target": {foreignTarget: true}, "read-only credential": {readOnly: true},
			} {
				s.Run(scenario, func() {
					t := s.T()
					ctx, caller := s.deps.Seeder.EnsureAccount(t.Context(), t)
					ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
					_, other := s.deps.Seeder.EnsureOrg(ctx, t)
					op := route.op
					if tc.wrongCapability {
						op = permissions.CloudConnectionRead
						if route.method == http.MethodGet {
							op = permissions.CloudConnectionCreate
						}
					}
					s.grant(ctx, caller, org, op)
					token := s.deps.Seeder.CreateToken(ctx, t, caller, time.Now().Add(time.Hour))
					if tc.readOnly {
						require.NoError(t, s.deps.DB.Model(token).Updates(app.Token{TokenType: app.TokenTypeOAuth, Role: string(app.RoleTypeOrgReadOnly)}).Error)
					}
					own, foreign := s.connection(ctx, org.ID), s.connection(ctx, other.ID)
					target := own
					if tc.foreignTarget {
						target = foreign
					}
					isRepository := strings.HasPrefix(route.path, "/v1/image-repositories")
					id := target.ID
					var repository, otherRepository app.ImageRepository
					if isRepository {
						repository = s.repository(ctx, own, "acme-existing")
						otherRepository = s.repository(ctx, foreign, "acme-foreign")
						id = repository.ID
						if tc.foreignTarget {
							id = otherRepository.ID
						}
					}
					var body any = map[string]any{"name": "acme-created", "org_id": other.ID, "platform": "aws", "preset": "ecr",
						"target_id": "123456789012", "principal": "arn:aws:iam::123456789012:role/acme-created", "default_region": "us-east-1"}
					if isRepository {
						body = CreateImageRepositoryRequest{CloudConnectionID: target.ID, Repository: "arn:aws:ecr:us-east-1:123456789012:repository/acme-created"}
					}
					status := route.status
					if tc.wrongCapability || (tc.readOnly && route.method != http.MethodGet) {
						status = http.StatusForbidden
					} else if tc.foreignTarget && (strings.Contains(route.path, ":id") || (isRepository && route.method == http.MethodPost)) {
						status = http.StatusNotFound
					}
					rr := s.request(route.method, strings.ReplaceAll(route.path, ":id", id), body, token.Token, org.ID)
					require.Equal(t, status, rr.Code, rr.Body.String())
					var stored, untouched app.CloudConnection
					require.NoError(t, s.deps.DB.Unscoped().Where(app.CloudConnection{ID: own.ID}).Take(&stored).Error)
					require.NoError(t, s.deps.DB.Where(app.CloudConnection{ID: foreign.ID}).Take(&untouched).Error)
					require.Zero(t, untouched.DeletedAt)
					require.Nil(t, untouched.VerificationRequestedAt)
					require.Empty(t, tests.GetQueueSignalsByOwner(t, s.deps.DB, foreign.ID))
					require.Equal(t, !isRepository && status == http.StatusNoContent, stored.DeletedAt != 0)
					signals := tests.GetQueueSignalsByOwner(t, s.deps.DB, own.ID)
					if status == http.StatusAccepted {
						require.NotNil(t, stored.VerificationRequestedAt)
						require.Len(t, signals, 1)
						require.Equal(t, reverify.SignalType, signals[0].Type)
						require.Equal(t, &reverify.Signal{CloudConnectionID: own.ID, OnDemand: true}, signals[0].Signal.Signal)
						require.Equal(t, org.ID, *signals[0].OrgID)
					} else {
						require.Nil(t, stored.VerificationRequestedAt)
						require.Empty(t, signals)
					}
					var connectionCount, repositoryCount int64
					require.NoError(t, s.deps.DB.Model(&app.CloudConnection{}).Where(app.CloudConnection{OrgID: org.ID}).Count(&connectionCount).Error)
					require.NoError(t, s.deps.DB.Model(&app.ImageRepository{}).Where(app.ImageRepository{OrgID: org.ID}).Count(&repositoryCount).Error)
					wantConnections, wantRepositories := int64(1), int64(0)
					if isRepository {
						wantRepositories = 1
					}
					if status == http.StatusCreated {
						if isRepository {
							wantRepositories++
						} else {
							wantConnections++
						}
					}
					if status == http.StatusNoContent {
						if isRepository {
							wantRepositories--
						} else {
							wantConnections--
						}
					}
					require.Equal(t, wantConnections, connectionCount)
					require.Equal(t, wantRepositories, repositoryCount)
					if isRepository {
						var saved, otherSaved app.ImageRepository
						require.NoError(t, s.deps.DB.Unscoped().Where(app.ImageRepository{ID: repository.ID}).Take(&saved).Error)
						require.NoError(t, s.deps.DB.Where(app.ImageRepository{ID: otherRepository.ID}).Take(&otherSaved).Error)
						require.Equal(t, status == http.StatusNoContent, saved.DeletedAt != 0)
						require.Zero(t, otherSaved.DeletedAt)
					}
					if status >= 400 || status == http.StatusNoContent {
						return
					}
					require.NotContains(t, rr.Body.String(), other.ID)
					require.NotContains(t, rr.Body.String(), foreign.ID)
					switch {
					case route.method == http.MethodGet && !strings.Contains(route.path, ":id"):
						var rows []struct{ ID string }
						require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &rows))
						require.Len(t, rows, 1)
						if isRepository {
							require.Equal(t, repository.ID, rows[0].ID)
						} else {
							require.Equal(t, own.ID, rows[0].ID)
						}
					case strings.HasSuffix(route.path, "/setup"):
						var setup SetupResponse
						require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &setup))
						require.Equal(t, cloudconnections.Subject(&own), setup.Subject)
					case isRepository:
						var got app.ImageRepository
						require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got))
						require.Equal(t, org.ID, got.OrgID)
						require.Equal(t, own.ID, got.CloudConnectionID)
						require.Equal(t, own.ID, got.CloudConnection.ID)
						var saved app.ImageRepository
						require.NoError(t, s.deps.DB.Where(app.ImageRepository{ID: got.ID, OrgID: org.ID}).Take(&saved).Error)
						require.Equal(t, got.Repository, saved.Repository)
					default:
						var got ConnectionResponse
						require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got))
						require.Equal(t, org.ID, got.OrgID)
						if status == http.StatusCreated {
							var created app.CloudConnection
							require.NoError(t, s.deps.DB.Where(app.CloudConnection{ID: got.ID, OrgID: org.ID}).Take(&created).Error)
							require.Equal(t, "acme-created", created.Name)
							var queues []app.Queue
							require.NoError(t, s.deps.DB.Where(app.Queue{OwnerID: got.ID}).Find(&queues).Error)
							require.Len(t, queues, 1)
						} else {
							require.Equal(t, own.ID, got.ID)
						}
					}
				})
			}
		})
	}
}

func (s *CloudConnectionsServiceTestSuite) TestNativeCollectionsAndReferences() {
	t := s.T()
	ctx, caller := s.deps.Seeder.EnsureAccount(t.Context(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	_, other := s.deps.Seeder.EnsureOrg(ctx, t)
	for _, op := range []permissions.OperationID{permissions.CloudConnectionRead, permissions.ImageRepositoryRead, permissions.CloudConnectionDelete} {
		s.grant(ctx, caller, org, op)
	}
	token := s.deps.Seeder.CreateToken(ctx, t, caller, time.Now().Add(time.Hour))
	oldest := s.connection(ctx, org.ID)
	foreign := s.connection(ctx, other.ID)
	newest := s.connection(ctx, org.ID)
	s.connection(ctx, other.ID)
	firstRepository := s.repository(ctx, newest, "acme-first")
	s.repository(ctx, foreign, "acme-first")
	secondRepository := s.repository(ctx, newest, "acme-second")
	s.repository(ctx, foreign, "acme-second")
	for name, tc := range map[string]struct {
		path, id, next string
		usage          int64
	}{
		"connections first page":  {"/v1/cloud-connections?limit=1&q=acme", newest.ID, "true", 2},
		"connections second page": {"/v1/cloud-connections?limit=1&offset=1&q=acme", oldest.ID, "false", 0},
		"repositories first page": {"/v1/image-repositories?limit=1&q=acme", secondRepository.ID, "true", 0},
		"repositories last page":  {"/v1/image-repositories?limit=1&offset=1&q=acme", firstRepository.ID, "false", 0},
	} {
		s.Run(name, func() {
			t := s.T()
			rr := s.request(http.MethodGet, tc.path, nil, token.Token, org.ID)
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			require.Equal(t, tc.next, rr.Header().Get("X-Nuon-Page-Next"))
			require.NotContains(t, rr.Body.String(), other.ID)
			if strings.HasPrefix(tc.path, "/v1/cloud-connections") {
				var rows []ConnectionListResponse
				require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &rows))
				require.Len(t, rows, 1)
				require.Equal(t, tc.id, rows[0].ID)
				require.Equal(t, tc.usage, rows[0].UsedBy.ImageRepositories)
			} else {
				var rows []app.ImageRepository
				require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &rows))
				require.Len(t, rows, 1)
				require.Equal(t, tc.id, rows[0].ID)
				require.Equal(t, newest.ID, rows[0].CloudConnection.ID)
			}
		})
	}
	rr := s.request(http.MethodDelete, "/v1/cloud-connections/"+newest.ID, nil, token.Token, org.ID)
	require.Equal(t, http.StatusConflict, rr.Code, rr.Body.String())
	var stored app.CloudConnection
	require.NoError(t, s.deps.DB.Where(app.CloudConnection{ID: newest.ID}).Take(&stored).Error)
	require.Zero(t, stored.DeletedAt)
}

func (s *CloudConnectionsServiceTestSuite) TestAppEditorCloudConnectionSelection() {
	t := s.T()
	ctx, caller := s.deps.Seeder.EnsureAccount(t.Context(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	_, other := s.deps.Seeder.EnsureOrg(ctx, t)
	target, sibling := s.deps.Seeder.CreateApp(ctx, t), s.deps.Seeder.CreateApp(ctx, t)
	client := authz.New(authz.Params{DB: s.deps.DB})
	require.NoError(t, client.EnsureStandardRoles(ctx, org.ID))
	role, err := client.StandardRole(ctx, org.ID, roles.AppEditor)
	require.NoError(t, err)
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount,
		PrincipalID: caller.ID, RoleID: role.ID, ScopeKind: permissions.KindApp, ScopeID: target.ID, Source: app.BindingSourceCustomer}).Error)
	create := func(orgID string, preset app.CloudConnectionPreset, platform app.CloudPlatform, status app.CloudConnectionStatus) app.CloudConnection {
		c := app.CloudConnection{OrgID: orgID, Name: "acme", Platform: platform, TargetID: "123456789012",
			Principal: "arn:aws:iam::123456789012:role/acme-secret-principal", DefaultRegion: "us-east-1", Preset: preset}
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(&c).Error)
		require.NoError(t, s.deps.DB.Model(&c).Update("status", status).Error)
		return c
	}
	stacks := create(org.ID, app.CloudConnectionPresetStacks, app.CloudPlatformAWS, app.CloudConnectionStatusVerified)
	custom := create(org.ID, app.CloudConnectionPresetCustom, app.CloudPlatformAWS, app.CloudConnectionStatusVerified)
	create(org.ID, app.CloudConnectionPresetStacks, app.CloudPlatformAWS, app.CloudConnectionStatusPending)
	create(org.ID, app.CloudConnectionPresetECR, app.CloudPlatformAWS, app.CloudConnectionStatusVerified)
	create(org.ID, app.CloudConnectionPresetGAR, app.CloudPlatformGCP, app.CloudConnectionStatusVerified)
	create(other.ID, app.CloudConnectionPresetStacks, app.CloudPlatformAWS, app.CloudConnectionStatusVerified)
	token := s.deps.Seeder.CreateToken(ctx, t, caller, time.Now().Add(time.Hour))

	rr := s.request(http.MethodGet, "/v1/apps/"+target.Name+"/cloud-connections?limit=1", nil, token.Token, org.ID)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(t, "true", rr.Header().Get("X-Nuon-Page-Next"))
	require.NotContains(t, rr.Body.String(), "principal")
	var rows []AppCloudConnection
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &rows))
	require.Equal(t, []AppCloudConnection{{ID: custom.ID, Name: "acme", Platform: app.CloudPlatformAWS, Preset: app.CloudConnectionPresetCustom,
		Status: app.CloudConnectionStatusVerified, TargetID: "123456789012"}}, rows)
	rr = s.request(http.MethodGet, "/v1/apps/"+target.ID+"/cloud-connections?limit=1&offset=1", nil, token.Token, org.ID)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(t, "false", rr.Header().Get("X-Nuon-Page-Next"))
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &rows))
	require.Len(t, rows, 1)
	require.Equal(t, stacks.ID, rows[0].ID)

	rr = s.request(http.MethodGet, "/v1/apps/"+sibling.ID+"/cloud-connections", nil, token.Token, org.ID)
	require.Equal(t, http.StatusNotFound, rr.Code, rr.Body.String())
	rr = s.request(http.MethodGet, "/v1/cloud-connections", nil, token.Token, org.ID)
	require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
}
