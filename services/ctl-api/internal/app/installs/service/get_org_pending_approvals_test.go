package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	authrequire "github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

func (s *InstallsServiceTestSuite) TestGetOrgPendingApprovalsEmpty() {
	rr := s.makeRequest(http.MethodGet, "/v1/workflows/pending-approvals", nil)
	require.Equal(s.T(), http.StatusOK, rr.Code, "body: %s", rr.Body.String())

	var result []app.WorkflowStepApproval
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &result))
	assert.Empty(s.T(), result)
}

func (s *InstallsServiceTestSuite) TestGetOrgPendingApprovals() {
	type testCase struct {
		name          string
		setupApproval func() *app.WorkflowStepApproval
		setupResponse func(approvalID string)
		wantInResult  bool
	}

	tcs := []testCase{
		{
			name: "pending approval with no response is returned",
			setupApproval: func() *app.WorkflowStepApproval {
				install := s.createTestInstall()
				workflow := s.deps.Seeder.CreateWorkflow(s.ctx, s.T(), install.ID, app.WorkflowTypeReprovision)
				step := s.deps.Seeder.CreateWorkflowStep(s.ctx, s.T(), workflow.ID, testseed.WithStepStatus(app.NewCompositeStatus(s.ctx, app.AwaitingApproval)))
				return s.deps.Seeder.CreateWorkflowStepApproval(s.ctx, s.T(), step.ID, app.TerraformPlanApprovalType, "plan output")
			},
			setupResponse: nil,
			wantInResult:  true,
		},
		{
			name: "approval with active response is not returned",
			setupApproval: func() *app.WorkflowStepApproval {
				install := s.createTestInstall()
				workflow := s.deps.Seeder.CreateWorkflow(s.ctx, s.T(), install.ID, app.WorkflowTypeReprovision)
				step := s.deps.Seeder.CreateWorkflowStep(s.ctx, s.T(), workflow.ID, testseed.WithStepStatus(app.NewCompositeStatus(s.ctx, app.AwaitingApproval)))
				return s.deps.Seeder.CreateWorkflowStepApproval(s.ctx, s.T(), step.ID, app.TerraformPlanApprovalType, "plan output")
			},
			setupResponse: func(approvalID string) {
				resp := &app.WorkflowStepApprovalResponse{
					InstallWorkflowStepApprovalID: approvalID,
					Type:                          app.WorkflowStepApprovalResponseTypeApprove,
					Note:                          "approved",
				}
				require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(resp).Error)
			},
			wantInResult: false,
		},
		{
			name: "approval with soft-deleted response is returned",
			setupApproval: func() *app.WorkflowStepApproval {
				install := s.createTestInstall()
				workflow := s.deps.Seeder.CreateWorkflow(s.ctx, s.T(), install.ID, app.WorkflowTypeReprovision)
				step := s.deps.Seeder.CreateWorkflowStep(s.ctx, s.T(), workflow.ID, testseed.WithStepStatus(app.NewCompositeStatus(s.ctx, app.AwaitingApproval)))
				return s.deps.Seeder.CreateWorkflowStepApproval(s.ctx, s.T(), step.ID, app.TerraformPlanApprovalType, "plan output")
			},
			setupResponse: func(approvalID string) {
				resp := &app.WorkflowStepApprovalResponse{
					InstallWorkflowStepApprovalID: approvalID,
					Type:                          app.WorkflowStepApprovalResponseTypeApprove,
					Note:                          "approved then revoked",
				}
				require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(resp).Error)
				require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Delete(resp).Error)
			},
			wantInResult: true,
		},
		{
			name: "approval on cancelled workflow is not returned",
			setupApproval: func() *app.WorkflowStepApproval {
				install := s.createTestInstall()
				workflow := s.deps.Seeder.CreateWorkflow(s.ctx, s.T(), install.ID, app.WorkflowTypeReprovision)
				now := time.Now()
				require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(workflow).Updates(map[string]any{
					"status":      app.NewCompositeStatus(s.ctx, app.StatusCancelled),
					"finished_at": now,
				}).Error)
				step := s.deps.Seeder.CreateWorkflowStep(s.ctx, s.T(), workflow.ID, testseed.WithStepStatus(app.NewCompositeStatus(s.ctx, app.AwaitingApproval)))
				return s.deps.Seeder.CreateWorkflowStepApproval(s.ctx, s.T(), step.ID, app.TerraformPlanApprovalType, "plan output")
			},
			setupResponse: nil,
			wantInResult:  false,
		},
	}

	for _, tc := range tcs {
		s.Run(tc.name, func() {
			approval := tc.setupApproval()
			if tc.setupResponse != nil {
				tc.setupResponse(approval.ID)
			}

			rr := s.makeRequest(http.MethodGet, "/v1/workflows/pending-approvals", nil)
			require.Equal(s.T(), http.StatusOK, rr.Code, "body: %s", rr.Body.String())

			var result []app.WorkflowStepApproval
			require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &result))

			found := false
			for _, a := range result {
				if a.ID == approval.ID {
					found = true
					assert.Equal(s.T(), approval.Type, a.Type)
					break
				}
			}
			assert.Equal(s.T(), tc.wantInResult, found, "approval %s: wantInResult=%v", approval.ID, tc.wantInResult)
		})
	}
}

func (s *InstallsServiceTestSuite) TestGetOrgPendingApprovalsOmitsContents() {
	install := s.createTestInstall()
	workflow := s.deps.Seeder.CreateWorkflow(s.ctx, s.T(), install.ID, app.WorkflowTypeReprovision)
	step := s.deps.Seeder.CreateWorkflowStep(s.ctx, s.T(), workflow.ID, testseed.WithStepStatus(app.NewCompositeStatus(s.ctx, app.AwaitingApproval)))
	approval := s.deps.Seeder.CreateWorkflowStepApproval(s.ctx, s.T(), step.ID, app.TerraformPlanApprovalType, "terraform plan output")

	// Contents is json:"-", so the omit can only be asserted against the
	// query result directly.
	var approvals []app.WorkflowStepApproval
	authrequire.NativeRoute(s.router, authrequire.Collection(permissions.WorkflowInspect, s.installsService.workflowCollection)).GET("/test-pending", func(c *gin.Context) {
		var err error
		approvals, err = s.installsService.getOrgPendingApprovals(c, s.testOrg.ID)
		require.NoError(s.T(), err)
		c.Status(http.StatusOK)
	})
	rr := s.makeRequest(http.MethodGet, "/test-pending", nil)
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())

	found := false
	for _, a := range approvals {
		if a.ID == approval.ID {
			found = true
			assert.Empty(s.T(), a.Contents)
		}
	}
	require.True(s.T(), found, "seeded approval not returned")
}

func (s *InstallsServiceTestSuite) TestGetOrgPendingApprovalsPagination() {
	install := s.createTestInstall()
	workflow := s.deps.Seeder.CreateWorkflow(s.ctx, s.T(), install.ID, app.WorkflowTypeReprovision)

	var approvalIDs []string
	for i := 0; i < 3; i++ {
		step := s.deps.Seeder.CreateWorkflowStep(s.ctx, s.T(), workflow.ID, testseed.WithStepStatus(app.NewCompositeStatus(s.ctx, app.AwaitingApproval)))
		approval := s.deps.Seeder.CreateWorkflowStepApproval(s.ctx, s.T(), step.ID, app.TerraformPlanApprovalType, "plan output")
		approvalIDs = append(approvalIDs, approval.ID)
	}

	rr := s.makeRequest(http.MethodGet, "/v1/workflows/pending-approvals?limit=2", nil)
	require.Equal(s.T(), http.StatusOK, rr.Code, "body: %s", rr.Body.String())
	assert.Equal(s.T(), "true", rr.Header().Get("X-Nuon-Page-Next"))

	var page1 []app.WorkflowStepApproval
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &page1))
	assert.Len(s.T(), page1, 2)

	rr2 := s.makeRequest(http.MethodGet, "/v1/workflows/pending-approvals?limit=2&offset=2", nil)
	require.Equal(s.T(), http.StatusOK, rr2.Code, "body: %s", rr2.Body.String())
	assert.Equal(s.T(), "false", rr2.Header().Get("X-Nuon-Page-Next"))

	var page2 []app.WorkflowStepApproval
	require.NoError(s.T(), json.Unmarshal(rr2.Body.Bytes(), &page2))
	assert.Len(s.T(), page2, 1)

	allIDs := make([]string, 0, 3)
	for _, a := range append(page1, page2...) {
		allIDs = append(allIDs, a.ID)
	}
	for _, id := range approvalIDs {
		assert.Contains(s.T(), allIDs, id)
	}
}

func (s *InstallsServiceTestSuite) TestGetOrgPendingApprovalsIsolation() {
	install := s.createTestInstall()
	workflow := s.deps.Seeder.CreateWorkflow(s.ctx, s.T(), install.ID, app.WorkflowTypeReprovision)
	step := s.deps.Seeder.CreateWorkflowStep(s.ctx, s.T(), workflow.ID, testseed.WithStepStatus(app.NewCompositeStatus(s.ctx, app.AwaitingApproval)))
	otherOrgApproval := s.deps.Seeder.CreateWorkflowStepApproval(s.ctx, s.T(), step.ID, app.TerraformPlanApprovalType, "other org plan")

	ctx2, acc2 := s.deps.Seeder.EnsureAccount(context.Background(), s.T())
	ctx2, org2 := s.deps.Seeder.EnsureOrg(ctx2, s.T())
	seedOrgQueues(s.T(), s.deps.DB, org2)
	role := app.RoleDefinition{OrgID: org2.ID, Title: "Acme workflow reader", Permissions: []permissions.PermissionRef{permissions.WorkflowInspect.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
	require.NoError(s.T(), s.deps.DB.WithContext(ctx2).Create(&role).Error)
	require.NoError(s.T(), s.deps.DB.WithContext(ctx2).Create(&app.RoleBinding{OrgID: org2.ID, PrincipalType: app.BindingPrincipalAccount,
		PrincipalID: acc2.ID, RoleID: role.ID, ScopeKind: permissions.KindOrg, ScopeID: org2.ID, Source: app.BindingSourceCustomer}).Error)

	router2 := tests.NewTestRouter(tests.RouterOptions{
		L:          s.deps.L,
		DB:         s.deps.DB,
		TestOrg:    org2,
		TestAcc:    acc2,
		NativeAuth: true,
	})
	require.NoError(s.T(), s.installsService.RegisterPublicRoutes(router2))

	req, err := http.NewRequest(http.MethodGet, "/v1/workflows/pending-approvals", nil)
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	router2.ServeHTTP(rr, req)
	require.Equal(s.T(), http.StatusOK, rr.Code, "body: %s", rr.Body.String())

	var result []app.WorkflowStepApproval
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &result))

	for _, a := range result {
		assert.NotEqual(s.T(), otherOrgApproval.ID, a.ID, "approval from another org leaked into results")
	}
}

func (s *InstallsServiceTestSuite) TestGetOrgPendingApprovalsScopesToAwaitingSteps() {
	install := s.createTestInstall()
	workflow := s.deps.Seeder.CreateWorkflow(s.ctx, s.T(), install.ID, app.WorkflowTypeReprovision)

	awaitingStep := s.deps.Seeder.CreateWorkflowStep(s.ctx, s.T(), workflow.ID, testseed.WithStepStatus(app.NewCompositeStatus(s.ctx, app.AwaitingApproval)))
	awaitingApproval := s.deps.Seeder.CreateWorkflowStepApproval(s.ctx, s.T(), awaitingStep.ID, app.TerraformPlanApprovalType, "plan output")

	executingStep := s.deps.Seeder.CreateWorkflowStep(s.ctx, s.T(), workflow.ID, testseed.WithStepStatus(app.NewCompositeStatus(s.ctx, app.StatusInProgress)))
	executingApproval := s.deps.Seeder.CreateWorkflowStepApproval(s.ctx, s.T(), executingStep.ID, app.TerraformPlanApprovalType, "plan output")

	rr := s.makeRequest(http.MethodGet, "/v1/workflows/pending-approvals", nil)
	require.Equal(s.T(), http.StatusOK, rr.Code, "body: %s", rr.Body.String())

	var result []app.WorkflowStepApproval
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &result))

	found := map[string]bool{}
	for _, a := range result {
		found[a.ID] = true
	}
	assert.True(s.T(), found[awaitingApproval.ID], "awaiting approval missing from results")
	assert.False(s.T(), found[executingApproval.ID], "executing-step approval should not be returned")
}
