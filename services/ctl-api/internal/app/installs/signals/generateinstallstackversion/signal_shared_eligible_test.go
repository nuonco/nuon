package generateinstallstackversion

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.temporal.io/sdk/testsuite"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
)

// assertNoTemplateParameters is the guard this file's fallback tests share: on
// the per-install path, neither CreateInstallStackVersion nor
// SaveInstallStackVersionTemplate should ever carry AppStackTemplateID or
// ParameterValues, since the plan reserves both for the shared-template path.
func assertNoTemplateParameters(s *SignalSharedEligibleTestSuite, capture *requestCapture) {
	s.Empty(capture.createReq.AppStackTemplateID, "CreateInstallStackVersion must not carry an AppStackTemplateID on the per-install path")
	s.Empty(capture.createReq.ParameterValues, "CreateInstallStackVersion must not carry ParameterValues on the per-install path")
	s.Empty(capture.saveReq.AppStackTemplateID, "SaveInstallStackVersionTemplate must not carry an AppStackTemplateID on the per-install path")
	s.Empty(capture.saveReq.ParameterValues, "SaveInstallStackVersionTemplate must not carry ParameterValues on the per-install path")
	s.Empty(capture.saveReq.QuickLinkURL, "SaveInstallStackVersionTemplate must keep the version's own quick link on the per-install path")
}

// SignalSharedEligibleTestSuite exercises Signal.Execute against the plan's
// shared-template eligibility rules, using the fixtures and default activity
// mocks in signal_shared_test.go. Each test registers at most one OnActivity per
// activity name: a second On() for the same activity races the first under
// testify/temporal's mock matching, so call tracking goes through the fixture's
// RenderAWSCalled/RenderARMCalled/EnsureServiceAccountCalled/
// EnsurePhoneHomeSecretCalled fields instead of a duplicate registration.
type SignalSharedEligibleTestSuite struct {
	suite.Suite
	testsuite.WorkflowTestSuite
}

func TestSignalSharedEligibleTestSuite(t *testing.T) {
	suite.Run(t, new(SignalSharedEligibleTestSuite))
}

// TestExecute_EligibleAWSInstall_UsesSharedTemplate verifies that an install
// meeting every plan eligibility condition (org feature on, active App Branch
// connection, app config pinned+locked with a successful shared AppStackTemplate,
// no structural overrides) resolves the shared template and skips the per-install
// AWS render. Fails today: Execute never calls GetInstallActiveAppBranchConnection,
// HasOrgFeature or GetAppStackTemplateByID (the AssertExpectations .Once() calls
// below never happen), and it always calls RenderAWSStackTemplate regardless of
// eligibility.
func (s *SignalSharedEligibleTestSuite) TestExecute_EligibleAWSInstall_UsesSharedTemplate() {
	f := newEligibleAWSFixture()

	env := s.NewTestWorkflowEnvironment()
	registerDefaultExecuteMocks(env, f)

	// Eligibility inputs the shared path needs. Execute does not call any of
	// these today, so each unmet expectation below is a reason this test fails.
	env.OnActivity((*activities.Activities).HasOrgFeature, mock.Anything, mock.Anything, mock.Anything).
		Return(true, nil).Once()
	env.OnActivity((*activities.Activities).GetInstallActiveAppBranchConnection, mock.Anything, mock.Anything, mock.Anything).
		Return(f.connection, nil).Once()
	env.OnActivity((*activities.Activities).GetAppStackTemplateByID, mock.Anything, mock.Anything, mock.Anything).
		Return(f.template, nil).Once()

	sig := newSignalWithTestConfig(f.installStackID)
	env.ExecuteWorkflow(sig.Execute)

	require.NoError(s.T(), env.GetWorkflowError())
	s.False(f.RenderAWSCalled, "RenderAWSStackTemplate must not run for an eligible install: the shared template is reused as-is")
	env.AssertExpectations(s.T())
}

// TestExecute_EligibleAWSInstall_StillEnsuresServiceAccountAndPhoneHomeSecret
// verifies that even on the shared path, the install still gets its stack
// service account and phone-home secret ensured, since the shared template
// carries no install-specific credentials and the install still needs both to
// authenticate. GUARD: passes today too, since Execute always calls these two
// regardless of path. Kept so an implementer adding the shared branch doesn't
// drop either call.
func (s *SignalSharedEligibleTestSuite) TestExecute_EligibleAWSInstall_StillEnsuresServiceAccountAndPhoneHomeSecret() {
	f := newEligibleAWSFixture()

	env := s.NewTestWorkflowEnvironment()
	registerDefaultExecuteMocks(env, f)
	env.OnActivity((*activities.Activities).HasOrgFeature, mock.Anything, mock.Anything, mock.Anything).
		Return(true, nil).Maybe()
	env.OnActivity((*activities.Activities).GetInstallActiveAppBranchConnection, mock.Anything, mock.Anything, mock.Anything).
		Return(f.connection, nil).Maybe()
	env.OnActivity((*activities.Activities).GetAppStackTemplateByID, mock.Anything, mock.Anything, mock.Anything).
		Return(f.template, nil).Maybe()

	sig := newSignalWithTestConfig(f.installStackID)
	env.ExecuteWorkflow(sig.Execute)

	require.NoError(s.T(), env.GetWorkflowError())
	s.True(f.EnsureServiceAccountCalled, "EnsureInstallStackServiceAccount must still run on the shared path")
	s.True(f.EnsurePhoneHomeSecretCalled, "EnsureInstallPhoneHomeSecret must still run on the shared path")
	env.AssertExpectations(s.T())
}

// TestExecute_AzureInstall_FallsBackToPerInstallRender verifies that an Azure
// install renders per-install even when the feature is on, the install tracks
// a branch and its locked app config names a stack template. Shared stack
// templates are AWS only. GUARD: passes today, since Execute always renders
// per-install.
func (s *SignalSharedEligibleTestSuite) TestExecute_AzureInstall_FallsBackToPerInstallRender() {
	f := newAzureFixture()

	env := s.NewTestWorkflowEnvironment()
	registerDefaultExecuteMocks(env, f)
	env.OnActivity((*activities.Activities).HasOrgFeature, mock.Anything, mock.Anything, mock.Anything).
		Return(true, nil).Maybe()
	env.OnActivity((*activities.Activities).GetInstallActiveAppBranchConnection, mock.Anything, mock.Anything, mock.Anything).
		Return(f.connection, nil).Maybe()
	env.OnActivity((*activities.Activities).GetAppStackTemplateByID, mock.Anything, mock.Anything, mock.Anything).
		Return(f.template, nil).Maybe()
	capture := attachRequestCapture(env, s.T())

	sig := newSignalWithTestConfig(f.installStackID)
	env.ExecuteWorkflow(sig.Execute)

	require.NoError(s.T(), env.GetWorkflowError())
	s.True(f.RenderARMCalled, "per-install ARM render must still run for an Azure install")
	assertNoTemplateParameters(s, capture)
	env.AssertExpectations(s.T())
}

// TestExecute_FeatureOff_FallsBackToPerInstallRender verifies that with the org
// feature off, an otherwise-eligible install still renders per-install.
// GUARD: passes today, since Execute never checks the feature at all and
// always renders per-install. Flags a regression if an implementer makes the
// shared path the default instead of gating it on the feature.
func (s *SignalSharedEligibleTestSuite) TestExecute_FeatureOff_FallsBackToPerInstallRender() {
	f := newEligibleAWSFixture()

	env := s.NewTestWorkflowEnvironment()
	registerDefaultExecuteMocks(env, f)
	env.OnActivity((*activities.Activities).HasOrgFeature, mock.Anything, mock.Anything, mock.Anything).
		Return(false, nil).Maybe()
	capture := attachRequestCapture(env, s.T())

	sig := newSignalWithTestConfig(f.installStackID)
	env.ExecuteWorkflow(sig.Execute)

	require.NoError(s.T(), env.GetWorkflowError())
	s.True(f.RenderAWSCalled, "per-install render must still run when the org feature is off")
	assertNoTemplateParameters(s, capture)
	env.AssertExpectations(s.T())
}

// TestExecute_NoActiveBranchConnection_FallsBackToPerInstallRender verifies
// that an install with no active App Branch connection renders per-install even
// if its app config otherwise qualifies. GUARD: passes today, since Execute
// never looks at branch connections and always renders per-install.
func (s *SignalSharedEligibleTestSuite) TestExecute_NoActiveBranchConnection_FallsBackToPerInstallRender() {
	f := newEligibleAWSFixture()
	f.connection = nil

	env := s.NewTestWorkflowEnvironment()
	registerDefaultExecuteMocks(env, f)
	env.OnActivity((*activities.Activities).GetInstallActiveAppBranchConnection, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil).Maybe()
	capture := attachRequestCapture(env, s.T())

	sig := newSignalWithTestConfig(f.installStackID)
	env.ExecuteWorkflow(sig.Execute)

	require.NoError(s.T(), env.GetWorkflowError())
	s.True(f.RenderAWSCalled, "per-install render must still run when the install has no active App Branch connection")
	assertNoTemplateParameters(s, capture)
	env.AssertExpectations(s.T())
}

// TestExecute_ConfigNotLocked_FallsBackToPerInstallRender verifies that an app
// config which is pinned but not yet locked renders per-install, since the plan
// requires BuildsLocked for the shared template to be considered stable. GUARD:
// passes today, since Execute never checks BuildsLocked and always renders
// per-install.
func (s *SignalSharedEligibleTestSuite) TestExecute_ConfigNotLocked_FallsBackToPerInstallRender() {
	f := newEligibleAWSFixture()
	f.cfg.BuildsLocked = false

	env := s.NewTestWorkflowEnvironment()
	registerDefaultExecuteMocks(env, f)
	capture := attachRequestCapture(env, s.T())

	sig := newSignalWithTestConfig(f.installStackID)
	env.ExecuteWorkflow(sig.Execute)

	require.NoError(s.T(), env.GetWorkflowError())
	s.True(f.RenderAWSCalled, "per-install render must still run when the app config is not locked")
	assertNoTemplateParameters(s, capture)
	env.AssertExpectations(s.T())
}

// TestExecute_ConfigWithoutStackTemplateID_FallsBackToPerInstallRender verifies
// that a locked app config with no StackTemplateID renders per-install. GUARD:
// passes today, since Execute never looks at StackTemplateID at all.
func (s *SignalSharedEligibleTestSuite) TestExecute_ConfigWithoutStackTemplateID_FallsBackToPerInstallRender() {
	f := newEligibleAWSFixture()
	f.cfg.StackTemplateID.Valid = false
	f.cfg.StackTemplateID.String = ""

	env := s.NewTestWorkflowEnvironment()
	registerDefaultExecuteMocks(env, f)
	capture := attachRequestCapture(env, s.T())

	sig := newSignalWithTestConfig(f.installStackID)
	env.ExecuteWorkflow(sig.Execute)

	require.NoError(s.T(), env.GetWorkflowError())
	s.True(f.RenderAWSCalled, "per-install render must still run when the app config has no StackTemplateID")
	assertNoTemplateParameters(s, capture)
	env.AssertExpectations(s.T())
}

// TestExecute_TemplateWithSkipReason_FallsBackToPerInstallRender verifies that
// when the app config's StackTemplateID names a skipped AppStackTemplate (no
// usable contents), the install still renders per-install. GUARD: passes today
// since Execute never conditions rendering on a GetAppStackTemplateByID lookup
// at all, so the per-install render runs regardless of what the (uncalled)
// lookup would have returned.
func (s *SignalSharedEligibleTestSuite) TestExecute_TemplateWithSkipReason_FallsBackToPerInstallRender() {
	f := newEligibleAWSFixture()
	f.template.StatusValue = "skipped"
	f.template.SkipReason = "runner nested template predates v0.4.0"
	f.template.TemplateURL = ""

	env := s.NewTestWorkflowEnvironment()
	registerDefaultExecuteMocks(env, f)
	env.OnActivity((*activities.Activities).GetAppStackTemplateByID, mock.Anything, mock.Anything, mock.Anything).
		Return(f.template, nil).Maybe()
	capture := attachRequestCapture(env, s.T())

	sig := newSignalWithTestConfig(f.installStackID)
	env.ExecuteWorkflow(sig.Execute)

	require.NoError(s.T(), env.GetWorkflowError())
	s.True(f.RenderAWSCalled, "per-install render must still run when the shared template was skipped")
	assertNoTemplateParameters(s, capture)
	env.AssertExpectations(s.T())
}

// TestExecute_StructuralOverride_FallsBackToPerInstallRender verifies that an
// otherwise-eligible install with a structural override (a custom VPC nested
// stack template, which app.ClassifyInstallStackOverrides should flag as
// structural) still renders per-install. GUARD: passes today, since Execute
// never classifies overrides at all and always renders per-install regardless
// of what the install's InstallConfig contains.
func (s *SignalSharedEligibleTestSuite) TestExecute_StructuralOverride_FallsBackToPerInstallRender() {
	f := newEligibleAWSFixture()
	customURL := "https://example.com/custom-vpc.json"
	f.install.InstallConfig = &app.InstallConfig{VPCNestedTemplateURL: &customURL}

	env := s.NewTestWorkflowEnvironment()
	registerDefaultExecuteMocks(env, f)
	capture := attachRequestCapture(env, s.T())

	sig := newSignalWithTestConfig(f.installStackID)
	env.ExecuteWorkflow(sig.Execute)

	require.NoError(s.T(), env.GetWorkflowError())
	s.True(f.RenderAWSCalled, "per-install render must still run for an install with a structural override")
	assertNoTemplateParameters(s, capture)
	env.AssertExpectations(s.T())
}

// TestExecute_ReplayOldHistory_PerInstallPathUnchanged verifies that a workflow
// with no recorded shared-template workflow.GetVersion history — the same
// starting state a replay of pre-feature history would have for that gate —
// keeps using the per-install render path. GUARD against a new shared-template
// workflow.GetVersion gate defaulting to "on" instead of DefaultVersion for
// histories that never recorded it.
func (s *SignalSharedEligibleTestSuite) TestExecute_ReplayOldHistory_PerInstallPathUnchanged() {
	f := newEligibleAWSFixture()

	env := s.NewTestWorkflowEnvironment()
	registerDefaultExecuteMocks(env, f)
	capture := attachRequestCapture(env, s.T())

	sig := newSignalWithTestConfig(f.installStackID)
	env.ExecuteWorkflow(sig.Execute)

	require.NoError(s.T(), env.GetWorkflowError())
	s.True(f.RenderAWSCalled, "a pre-feature history replay must keep rendering per-install")
	assertNoTemplateParameters(s, capture)
	env.AssertExpectations(s.T())
}
