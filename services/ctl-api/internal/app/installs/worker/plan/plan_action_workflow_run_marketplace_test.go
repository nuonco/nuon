package plan

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	awscredentials "github.com/nuonco/nuon/pkg/aws/credentials"
	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/pkg/plugins/configs"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func TestSetActionImagePlanMarketplaceECR(t *testing.T) {
	t.Run("uses us-east-1 ECR auth and skips mirror for digest-pinned Marketplace ECR image in eu-west-1 install", func(t *testing.T) {
		var ts testsuite.WorkflowTestSuite
		env := ts.NewTestWorkflowEnvironment()

		p := &Planner{}
		imgRef := "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/rehearsal/tools@sha256:4444444444444444444444444444444444444444444444444444444444444444"
		stack := &app.InstallStack{
			InstallStackOutputs: app.InstallStackOutputs{
				AWSStackOutputs: &app.AWSStackOutputs{Region: "eu-west-1"},
			},
		}
		awsCred := &awscredentials.Config{Region: "eu-west-1"}

		wf := func(ctx workflow.Context) (*plantypes.ActionWorkflowRunPlan, error) {
			runPlan := &plantypes.ActionWorkflowRunPlan{InstallID: "ins_123"}
			if err := p.setActionImagePlan(ctx, runPlan, imgRef, "run_1", stack, map[string]any{}, &CloudAuth{AWS: awsCred}); err != nil {
				return nil, err
			}
			return runPlan, nil
		}
		env.RegisterWorkflow(wf)
		env.ExecuteWorkflow(wf)

		require.True(t, env.IsWorkflowCompleted())
		require.NoError(t, env.GetWorkflowError())

		var got plantypes.ActionWorkflowRunPlan
		require.NoError(t, env.GetWorkflowResult(&got))
		assert.Equal(t, imgRef, got.ImageDigestRef)
		assert.Empty(t, got.ImageTag)
		require.NotNil(t, got.ImageRegistry)
		assert.Equal(t, configs.OCIRegistryTypeECR, got.ImageRegistry.RegistryType)
		assert.Equal(t, "us-east-1", got.ImageRegistry.Region)
		assert.Equal(t, app.AWSMarketplaceECRDomain, got.ImageRegistry.LoginServer)
		assert.Equal(t, "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/rehearsal/tools", got.ImageRegistry.Repository)
	})

	t.Run("rejects non-digest-pinned Marketplace ECR image", func(t *testing.T) {
		var ts testsuite.WorkflowTestSuite
		env := ts.NewTestWorkflowEnvironment()

		p := &Planner{}
		imgRef := "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/rehearsal/tools:latest"
		stack := &app.InstallStack{
			InstallStackOutputs: app.InstallStackOutputs{
				AWSStackOutputs: &app.AWSStackOutputs{Region: "us-east-1"},
			},
		}
		awsCred := &awscredentials.Config{Region: "us-east-1"}

		wf := func(ctx workflow.Context) error {
			runPlan := &plantypes.ActionWorkflowRunPlan{InstallID: "ins_123"}
			return p.setActionImagePlan(ctx, runPlan, imgRef, "run_1", stack, map[string]any{}, &CloudAuth{AWS: awsCred})
		}
		env.RegisterWorkflow(wf)
		env.ExecuteWorkflow(wf)

		require.True(t, env.IsWorkflowCompleted())
		require.ErrorContains(t, env.GetWorkflowError(), "not digest-pinned")
	})
}
