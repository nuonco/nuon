package generateinstallstackversion

import (
	"context"
	"net/url"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/testsuite"

	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
)

// SignalSharedEligibleParametersTestSuite checks the AppStackTemplateID and
// ParameterValues fields the plan adds to CreateInstallStackVersionRequest and
// SaveInstallStackVersionTemplateRequest. It captures the real requests Execute
// sends via SetOnActivityStartedListener (the same pattern signal_test.go uses
// for SetInstallStackVersionCompositeError) rather than through OnActivity.Run,
// since the fixture's mocked return values are not the thing under test here.
type SignalSharedEligibleParametersTestSuite struct {
	suite.Suite
	testsuite.WorkflowTestSuite
}

func TestSignalSharedEligibleParametersTestSuite(t *testing.T) {
	suite.Run(t, new(SignalSharedEligibleParametersTestSuite))
}

// requestCapture wires a started-activity listener that decodes the
// CreateInstallStackVersion and SaveInstallStackVersionTemplate activity inputs
// into the two requests. Both are populated (even if some fields stay at their
// zero value) as long as Execute invokes each activity at least once.
type requestCapture struct {
	createReq activities.CreateInstallStackVersionRequest
	saveReq   activities.SaveInstallStackVersionTemplateRequest
}

func attachRequestCapture(env *testsuite.TestWorkflowEnvironment, t *testing.T) *requestCapture {
	c := &requestCapture{}
	env.SetOnActivityStartedListener(func(info *activity.Info, _ context.Context, args converter.EncodedValues) {
		switch info.ActivityType.Name {
		case "CreateInstallStackVersion":
			require.NoError(t, args.Get(&c.createReq))
		case "SaveInstallStackVersionTemplate":
			require.NoError(t, args.Get(&c.saveReq))
		}
	})
	return c
}

// TestExecute_EligibleAWSInstall_RequestsCarryTemplateIDAndParameterValues
// verifies the CreateInstallStackVersion request carries the shared template's
// ID, and the SaveInstallStackVersionTemplate request carries that same ID plus
// a ParameterValues entry for every parameter the template declares. Fails
// today: signal.go never sets either field on either request, regardless of
// eligibility.
func (s *SignalSharedEligibleParametersTestSuite) TestExecute_EligibleAWSInstall_RequestsCarryTemplateIDAndParameterValues() {
	f := newEligibleAWSFixture()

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
	s.Equal(fixtureTemplateID, capture.createReq.AppStackTemplateID,
		"CreateInstallStackVersion request must carry the shared template's AppStackTemplateID")
	s.Equal(fixtureTemplateID, capture.saveReq.AppStackTemplateID,
		"SaveInstallStackVersionTemplate request must carry the shared template's AppStackTemplateID")
	for _, p := range f.template.Parameters {
		_, ok := capture.saveReq.ParameterValues[p.Name]
		s.True(ok, "SaveInstallStackVersionTemplate.ParameterValues is missing an entry for template parameter %q", p.Name)
	}
	env.AssertExpectations(s.T())
}

// TestExecute_EligibleAWSInstall_QuickLinkPointsAtSharedTemplate verifies the
// quick-create link saved for a shared-template version opens the shared
// template, not the per-install key the version was created with (which is
// never uploaded), and pre-fills every template parameter.
func (s *SignalSharedEligibleParametersTestSuite) TestExecute_EligibleAWSInstall_QuickLinkPointsAtSharedTemplate() {
	f := newEligibleAWSFixture()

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
	link := capture.saveReq.QuickLinkURL
	s.Contains(link, "https://us-east-1.console.aws.amazon.com/cloudformation/home?region=us-east-1#/stacks/quickcreate")
	s.Contains(link, "templateUrl="+f.template.TemplateURL)
	s.Contains(link, "stackName="+f.cfg.StackConfig.Name)
	s.NotContains(link, "isv01HZZZZZZZZZZZZZZZZZZZZ")
	s.Contains(link, "param_InstallID="+url.QueryEscape(f.install.ID))
	s.Contains(link, "param_RunnerID="+url.QueryEscape(f.runner.ID))
}
