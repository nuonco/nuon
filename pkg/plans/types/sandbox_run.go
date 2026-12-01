package plantypes

import (
	"github.com/nuonco/nuon/pkg/aws/credentials"
	awscredentials "github.com/nuonco/nuon/pkg/aws/credentials"
	azurecredentials "github.com/nuonco/nuon/pkg/azure/credentials"
	gcpcredentials "github.com/nuonco/nuon/pkg/gcp/credentials"
	"github.com/nuonco/nuon/pkg/plugins/configs"
	"github.com/nuonco/nuon/pkg/types/state"
)

type TerraformRunType string

const (
	TerraformRunTypeApply   TerraformRunType = "apply"
	TerraformRunTypeDestroy TerraformRunType = "destroy"

	// TODO(jm): support when we use plans
	// TerraformRunTypeApplyWithPlan   TerraformRunType = "apply-with-plan"
	// TerraformRunTypeDestroyWithPlan TerraformRunType = "destroy-with-plan"
	// TerraformRunTypeCreateApplyPlan TerraformRunType = "destroy-with-plan"
)

type TerraformBackend struct {
	WorkspaceID string `validate:"required"`
}

type TerraformLocalArchive struct {
	Path string `json:"local_archive"`
}

type PulumiBackend struct {
	WorkspaceID   string            `json:"workspace_id" validate:"required"`
	StackName     string            `json:"stack_name" validate:"required"`
	Runtime       string            `json:"runtime" validate:"required"`
	PulumiVersion string            `json:"pulumi_version,omitempty"`
	Config        map[string]string `json:"config,omitempty"`
	UpdatePlans   bool              `json:"update_plans,omitempty"`
}

type OCISource struct {
	Registry *configs.OCIRegistryRepository `json:"registry"`
	Tag      string                         `json:"tag"`
}

type SandboxRunPlan struct {
	InstallID       string                       `json:"install_id"`
	AppID           string                       `json:"app_id"`
	AppConfigID     string                       `json:"app_config_id"`
	InputsDigest    string                       `json:"inputs_digest,omitempty"`
	DigestInputs    map[string]string            `json:"digest_inputs" swaggerignore:"true"`
	ConsumedOutputs map[string]state.OutputValue `json:"consumed_outputs" swaggerignore:"true"`

	Vars             map[string]any         `json:"vars" faker:"-"`
	EnvVars          map[string]string      `json:"env_vars"`
	VarsFiles        []string               `json:"vars_files"`
	GitSource        *GitSource             `json:"git_source"`
	OCISource        *OCISource             `json:"oci_source,omitempty"`
	LocalArchive     *TerraformLocalArchive `json:"local_archive"`
	TerraformBackend *TerraformBackend      `json:"terraform_backend"`
	PulumiBackend    *PulumiBackend         `json:"pulumi_backend,omitempty"`

	AzureAuth *azurecredentials.Config `json:"azure_auth"`
	AWSAuth   *awscredentials.Config   `json:"aws_auth"`
	GCPAuth   *gcpcredentials.Config   `json:"gcp_auth"`

	Hooks *TerraformDeployHooks `json:"hooks"`

	Policies           map[string]string `json:"policies"`
	KyvernoPoliciesDir string            `json:"kyverno_policies_dir,omitempty"`

	State *state.State `json:"state"`

	// The following field is for applying a plan that is already saved
	ApplyPlanContents string `json:"apply_plan_contents,omitempty"`
	// This field is for storing a human legible plan or corollary representation
	ApplyPlanDisplay []byte `json:"apply_plan_display,omitempty,omitzero"`

	SandboxMode *SandboxMode `json:"sandbox_mode,omitzero,omitempty"`
}

type TerraformDeployHooks struct {
	Enabled bool               `hcl:"enabled"`
	EnvVars map[string]string  `hcl:"env_vars"`
	RunAuth credentials.Config `hcl:"run_auth,block"`
}
