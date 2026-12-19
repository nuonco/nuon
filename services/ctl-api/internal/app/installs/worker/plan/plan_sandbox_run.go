package plan

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
	"go.uber.org/zap"

	"github.com/pkg/errors"

	"github.com/nuonco/nuon/pkg/config"
	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/pkg/policies"
	"github.com/nuonco/nuon/pkg/render"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/stackerrors"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/log"
	operationroles "github.com/nuonco/nuon/services/ctl-api/internal/pkg/operation-roles"
)

func (p *Planner) createSandboxRunPlan(ctx workflow.Context, req *CreateSandboxRunPlanRequest) (*plantypes.SandboxRunPlan, *operationroles.RoleSelection, error) {
	l, err := log.WorkflowLogger(ctx)
	if err != nil {
		return nil, nil, err
	}

	install, err := activities.AwaitGetByInstallID(ctx, req.InstallID)
	if err != nil {
		return nil, nil, errors.Wrap(err, "unable to get install")
	}

	stack, err := activities.AwaitGetInstallStackByInstallID(ctx, req.InstallID)
	if err != nil {
		return nil, nil, errors.Wrap(err, "unable to get install stack")
	}

	appCfg, err := activities.AwaitGetAppConfigByID(ctx, install.AppConfigID)
	if err != nil {
		return nil, nil, errors.Wrap(err, "unable to get app config")
	}
	// Captured before appCfg moves to a pinned target; plan policies follow the desired ACV.
	desiredACV := appCfg

	run, err := activities.AwaitGetSandboxRunByRunID(ctx, req.RunID)
	if err != nil {
		return nil, nil, errors.Wrap(err, "unable to get sandbox run")
	}
	if run.InstallWorkflow != nil {
		if _, err := run.InstallWorkflow.PreparedInstallConfigID(install); err != nil {
			return nil, nil, err
		}
	}

	if run.AppSandboxConfig.AppConfigID != "" && run.AppSandboxConfig.AppConfigID != appCfg.ID {
		target, err := activities.AwaitGetAppConfigByID(ctx, run.AppSandboxConfig.AppConfigID)
		if err != nil {
			return nil, nil, errors.Wrap(err, "unable to get sandbox run app config")
		}
		if target.BuildsPinned {
			appCfg = target
		}
	}

	return p.RenderSandboxRunPlan(l, &RenderSandboxRunPlanInput{
		RootDomain: req.RootDomain,
		Install:    install,
		Stack:      stack,
		AppCfg:     appCfg,
		PolicyCfg:  desiredACV,
		Run:        run,

		LegacyAzureRoleFallback: p.legacyAzureRoleFallbackEnabled(ctx, l),
		LegacyGCPRoleFallback:   gcpLegacyRoleFallback,
		ResolveState: func() (*state.State, map[string]any, error) {
			st, err := activities.AwaitGetInstallState(ctx, activities.PlanStateRequest(install.ID, run.InstallWorkflow))
			if err != nil {
				return nil, nil, errors.Wrap(err, "unable to get install state")
			}
			stateData, err := st.WorkflowSafeAsMap(ctx)
			if err != nil {
				return nil, nil, errors.Wrap(err, "unable to get state")
			}
			return st, stateData, nil
		},
		ResolveSource: func() (*plantypes.GitSource, *plantypes.OCISource, error) {
			var gitSource *plantypes.GitSource
			var ociSource *plantypes.OCISource
			switch {
			case install.SandboxMode.Bool:
				// A sandbox-mode org never provisions a real app repository — the record
				// is faked — so its registry and region cannot mint credentials, and the
				// run does not pull the artifact anyway.
				l.Info("install is in sandbox mode, using git source")
			case req.OCISource != nil && !appCfg.BuildsPinned:
				l.Info("using OCI source from caller")
				ociSource = req.OCISource
			default:
				// Only a missing build falls back to git, which resolves branch HEAD rather
				// than the commit the artifact was built from.
				l.Info("checking for active sandbox build OCI artifact")
				buildReq := activities.GetLatestActiveSandboxBuildRequest{
					AppConfigID:  appCfg.ID,
					SandboxRunID: run.ID,
				}
				sandboxBuild, sbErr := activities.AwaitGetLatestActiveSandboxBuild(ctx, buildReq)
				if sbErr != nil {
					return nil, nil, errors.Wrap(sbErr, "unable to check for sandbox build")
				}

				if sandboxBuild != nil {
					l.Info("found active sandbox build, resolving OCI source", zap.String("sandbox_build_id", sandboxBuild.ID))
					if app.IsAWSMarketplaceInstall(install) && run.RunType != app.SandboxRunTypeDeprovision &&
						workflow.GetVersion(ctx, "sandbox-plan-marketplace-source-v1", workflow.DefaultVersion, 1) != workflow.DefaultVersion {
						res, mpErr := activities.WaitForMarketplaceSandboxArtifact(ctx, &activities.ResolveMarketplaceSandboxArtifactRequest{
							InstallID: install.ID, SandboxBuildID: sandboxBuild.ID,
						}, run.ID, activities.MarketplaceScanTimeout)
						if mpErr != nil {
							return nil, nil, errors.Wrap(mpErr, "unable to resolve AWS Marketplace sandbox source")
						}
						if res.CopySource {
							return nil, marketplaceSandboxSource(res.Outputs), nil
						}
					}
					registry, regErr := activities.AwaitGetOrgRegistryRepository(ctx, &activities.GetOrgRegistryRepositoryRequest{
						OrgID: install.OrgID,
						AppID: install.AppID,
					})
					if regErr != nil {
						return nil, nil, errors.Wrap(regErr, "unable to get oci registry for sandbox build")
					}
					ociSource = &plantypes.OCISource{
						Registry: registry,
						Tag:      sandboxBuild.ID,
					}
				}
			}

			if ociSource == nil {
				l.Info("fetching sandbox git source")
				gitSource, err = activities.AwaitGetSandboxRunGitSourceByAppConfigID(ctx, appCfg.ID)
				if err != nil {
					return nil, nil, errors.Wrap(err, "unable to get sandbox run git source")
				}
			}

			return gitSource, ociSource, nil
		},
	})
}

// RenderSandboxRunPlanInput carries the already-loaded data a sandbox run plan
// is rendered from.
type RenderSandboxRunPlanInput struct {
	RootDomain string
	Install    *app.Install
	Stack      *app.InstallStack
	AppCfg     *app.AppConfig
	Run        *app.InstallSandboxRun

	// PolicyCfg supplies the plan's policies; nil uses AppCfg.
	PolicyCfg *app.AppConfig

	// ResolveState loads the install state at this exact point in the plan
	// render: after the sandbox var/config preparation and before rendering.
	// Injected because the connected path resolves it via a Temporal activity
	// at that position; install-free callers can return precomputed state.
	ResolveState  func() (*state.State, map[string]any, error)
	ResolveSource func() (*plantypes.GitSource, *plantypes.OCISource, error)

	LegacyAzureRoleFallback bool
	LegacyGCPRoleFallback   bool
}

// RenderSandboxRunPlan renders a sandbox run plan from already-loaded inputs
// with no Temporal dependency.
func (p *Planner) RenderSandboxRunPlan(l *zap.Logger, in *RenderSandboxRunPlanInput) (*plantypes.SandboxRunPlan, *operationroles.RoleSelection, error) {
	install := in.Install
	stack := in.Stack
	appCfg := in.AppCfg
	run := in.Run
	policyCfg := appCfg
	if in.PolicyCfg != nil {
		policyCfg = in.PolicyCfg
	}

	isPulumi := appCfg.SandboxConfig.Type == config.AppSandboxTypePulumi

	l.Info("configuring environment variables to execute sandbox run as")
	envVars := p.getSandboxRunEnvVars(appCfg)

	var vars map[string]any
	var pulumiCfg map[string]string
	var err error
	if isPulumi {
		l.Info("configuring pulumi stack config")
		pulumiCfg, err = p.getSandboxRunPulumiConfig(appCfg, in.RootDomain)
		if err != nil {
			return nil, nil, errors.Wrap(err, "unable to get pulumi config")
		}
		for k, v := range appCfg.SandboxConfig.PulumiConfig {
			if v != nil {
				pulumiCfg[k] = *v
			}
		}
	} else {
		l.Info("configuring terraform variables")
		vars, err = p.getSandboxRunTerraformVars(appCfg, in.RootDomain, stack.InstallStackOutputs.AWSStackOutputs)
		if err != nil {
			return nil, nil, errors.Wrap(err, "unable to get vars")
		}
		for k, v := range appCfg.SandboxConfig.Variables {
			vars[k] = v
		}
	}

	state, stateData, err := in.ResolveState()
	if err != nil {
		return nil, nil, err
	}
	sandboxInputs := installhelpers.InputNames(appCfg.SandboxConfig.Refs)
	inputsDigest := installhelpers.InputsDigest(sandboxInputs, state.Inputs)
	digestInputs := installhelpers.DigestInputs(sandboxInputs, state.Inputs)
	consumedOutputs, err := installhelpers.OutputValues(appCfg.SandboxConfig.Refs, state)
	if err != nil {
		return nil, nil, errors.Wrap(err, "unable to record consumed outputs")
	}

	l.Info("rendering environment variables")
	if err := render.RenderMap(&envVars, stateData); err != nil {
		l.Error("error rendering environment vars",
			zap.Any("env-vars", envVars),
			zap.Error(err),
			zap.Any("state", stateData),
		)
		return nil, nil, sandboxPlanRenderFailed(err, "unable to render environment variables")
	}

	if err := render.RenderStruct(&appCfg.SandboxConfig, stateData); err != nil {
		l.Error("error rendering config",
			zap.Error(err),
			zap.Any("state", stateData),
		)
		return nil, nil, sandboxPlanRenderFailed(err, "unable to render config")
	}

	if isPulumi {
		l.Info("rendering pulumi config")
		if err := render.RenderMap(&pulumiCfg, stateData); err != nil {
			l.Error("error rendering pulumi config",
				zap.Any("pulumi_config", pulumiCfg),
				zap.Error(err),
				zap.Any("state", stateData),
			)
			return nil, nil, sandboxPlanRenderFailed(err, "unable to render pulumi config")
		}
		l.Info("rendered pulumi config", zap.Any("config", pulumiCfg))
	} else {
		l.Info("rendering terraform variables")
		if err := render.RenderMap(&vars, stateData); err != nil {
			l.Error("error rendering terraform variables",
				zap.Any("vars", vars),
				zap.Error(err),
				zap.Any("state", stateData),
			)
			return nil, nil, sandboxPlanRenderFailed(err, "unable to render variables")
		}
		l.Info("rendered terraform vars", zap.Any("vars", vars))
	}

	if err := render.RenderStruct(&policyCfg.PoliciesConfig, stateData); err != nil {
		l.Error("error rendering policies",
			zap.Any("policies", policyCfg.PoliciesConfig),
			zap.Error(err),
			zap.Any("state", stateData),
		)
		return nil, nil, sandboxPlanRenderFailed(err, "unable to render policies")
	}

	l.Info("getting policies")
	policies, err := p.getPolicies(&policyCfg.PoliciesConfig)
	if err != nil {
		return nil, nil, errors.Wrap(err, "unable to get policies")
	}

	gitSource, ociSource, err := in.ResolveSource()
	if err != nil {
		return nil, nil, err
	}

	l.Info("getting auth with role selection")
	cloudAuth, roleSelection, err := p.AuthForSandbox(l, stack.InstallStackOutputs, run, appCfg, stack, state, in.LegacyAzureRoleFallback, in.LegacyGCPRoleFallback)
	if err != nil {
		return nil, nil, errors.Wrap(err, "unable to get sandbox run auth")
	}

	if err := authorizeMarketplaceSource(ociSource, cloudAuth); err != nil {
		return nil, nil, err
	}

	plan := &plantypes.SandboxRunPlan{
		AppID:           install.AppID,
		AppConfigID:     appCfg.ID,
		InstallID:       install.ID,
		InputsDigest:    inputsDigest,
		DigestInputs:    digestInputs,
		ConsumedOutputs: consumedOutputs,

		Vars:               vars,
		EnvVars:            envVars,
		VarsFiles:          appCfg.SandboxConfig.VariablesFiles,
		GitSource:          gitSource,
		OCISource:          ociSource,
		State:              state,
		Policies:           policies,
		KyvernoPoliciesDir: fmt.Sprintf("kyverno-policies-%s", run.ID),

		LocalArchive: nil,

		AWSAuth:   cloudAuth.AWS,
		AzureAuth: cloudAuth.Azure,
		GCPAuth:   cloudAuth.GCP,

		Hooks: &plantypes.TerraformDeployHooks{
			Enabled: true,
			EnvVars: envVars,
		},
	}

	if isPulumi {
		plan.PulumiBackend = &plantypes.PulumiBackend{
			WorkspaceID:   install.InstallSandbox.TerraformWorkspace.ID,
			StackName:     fmt.Sprintf("install-%s", install.ID),
			Runtime:       appCfg.SandboxConfig.Runtime,
			PulumiVersion: appCfg.SandboxConfig.PulumiVersion,
			Config:        pulumiCfg,
			UpdatePlans:   true,
		}
	} else {
		plan.TerraformBackend = &plantypes.TerraformBackend{
			WorkspaceID: install.InstallSandbox.TerraformWorkspace.ID,
		}
	}

	if install.SandboxMode.Bool {
		pdcJSONByts := new(bytes.Buffer)
		if err := json.Compact(pdcJSONByts, []byte(FakeTerraformPlanDisplayContents)); err != nil {
			return nil, nil, errors.Wrap(err, "unable to get json")
		}

		plan.SandboxMode = &plantypes.SandboxMode{
			Enabled: true,
			Outputs: p.getSandboxModeOutputs(*install, *stack),
		}
		if isPulumi {
			plan.SandboxMode.Pulumi = &plantypes.PulumiSandboxMode{
				WorkspaceID:         install.InstallSandbox.TerraformWorkspace.ID,
				PlanContents:        FakeTerraformPlanContents,
				PlanDisplayContents: pdcJSONByts.String(),
			}
		} else {
			stJSONByts := new(bytes.Buffer)
			if err := json.Compact(stJSONByts, []byte(FakeTerraformStateJSON)); err != nil {
				return nil, nil, errors.Wrap(err, "unable to get json")
			}
			plan.SandboxMode.Terraform = &plantypes.TerraformSandboxMode{
				WorkspaceID:         install.InstallSandbox.TerraformWorkspace.ID,
				StateJSON:           stJSONByts.Bytes(),
				PlanContents:        FakeTerraformPlanContents,
				PlanDisplayContents: pdcJSONByts.String(),
			}
		}
	}

	return plan, roleSelection, nil
}

func (p *Planner) getPolicies(cfg *app.AppPoliciesConfig) (map[string]string, error) {
	obj := make(map[string]string, 0)

	for _, policy := range cfg.Policies {
		if policy.Type != config.AppPolicyTypeKubernetesCluster {
			continue
		}

		// The key is consumed as a Terraform `for_each` map key by the sandbox
		// module via fileset(). Deriving it from the manifest's kind/name keeps
		// the TF resource address bound to actual K8s object identity, so
		// reordering or inserting policies never reshuffles existing keys.
		key, err := policies.ManifestKeyFromYAML(policy.Contents)
		if err != nil {
			return nil, errors.Wrapf(err, "unable to derive key for policy %q", policy.Name)
		}

		if _, exists := obj[key]; exists {
			return nil, fmt.Errorf("duplicate policy manifest key %q (kind/name conflict)", key)
		}
		obj[key] = policy.Contents
	}

	return obj, nil
}

func (p *Planner) getSandboxRunEnvVars(appCfg *app.AppConfig) map[string]string {
	envVars := make(map[string]string, 0)
	maps.Copy(envVars, generics.ToStringMap(appCfg.SandboxConfig.EnvVars))

	switch appCfg.RunnerConfig.Type {
	case app.AppRunnerTypeAWS:
		envVars["AWS_REGION"] = "{{.nuon.install_stack.outputs.region}}"
	case app.AppRunnerTypeGCP:
		envVars["GOOGLE_PROJECT"] = "{{.nuon.install_stack.outputs.project_id}}"
		envVars["GOOGLE_REGION"] = "{{.nuon.install_stack.outputs.region}}"
	case app.AppRunnerTypeAzure:
		envVars["ARM_SUBSCRIPTION_ID"] = "{{.nuon.install_stack.outputs.subscription_id}}"
		envVars["ARM_TENANT_ID"] = "{{.nuon.install_stack.outputs.subscription_tenant_id}}"
		envVars["ARM_LOCATION"] = "{{.nuon.install_stack.outputs.resource_group_location}}"
	}

	return envVars
}

func sandboxAWSInstallTags(appCfg *app.AppConfig) map[string]string {
	tags := map[string]string{
		"install.nuon.co/id": "{{.nuon.install.id}}",
		"NUON_INSTALL_ID":    "{{.nuon.install.id}}",
	}
	if appCfg == nil {
		return tags
	}
	mp := appCfg.AWSMarketplaceConfig
	if mp.ID == "" && mp.SaaSProductID == "" && mp.ResourceTagDomain == "" {
		return tags
	}
	domain := mp.ResourceTagDomainOrDefault()
	installKey := mp.InstallTagKey()
	tags = map[string]string{installKey: "{{.nuon.install.id}}"}
	if domain == config.DefaultAWSMarketplaceResourceTagDomain {
		tags["NUON_INSTALL_ID"] = "{{.nuon.install.id}}"
	}
	return tags
}

func (p *Planner) getSandboxRunTerraformVars(appCfg *app.AppConfig, rootDomain string, awsOutputs *app.AWSStackOutputs) (map[string]any, error) {
	vars := make(map[string]any, 0)

	for k, v := range generics.ToStringMap(appCfg.SandboxConfig.Variables) {
		vars[k] = v
	}

	var builtin map[string]any
	switch appCfg.RunnerConfig.Type {
	case app.AppRunnerTypeAWS:
		builtin = map[string]any{
			"vpc_id":                   "{{.nuon.install_stack.outputs.vpc_id}}",
			"nuon_id":                  "{{.nuon.install.id}}",
			"region":                   "{{.nuon.install_stack.outputs.region}}",
			"public_root_domain":       fmt.Sprintf("{{.nuon.install.id}}.%s", rootDomain),
			"internal_root_domain":     fmt.Sprintf("{{.nuon.install.id}}.internal.%s", rootDomain),
			"provision_iam_role_arn":   "{{.nuon.install_stack.outputs.provision_iam_role_arn}}",
			"deprovision_iam_role_arn": "{{.nuon.install_stack.outputs.deprovision_iam_role_arn}}",
			"maintenance_iam_role_arn": "{{.nuon.install_stack.outputs.maintenance_iam_role_arn}}",
			"tags":                     sandboxAWSInstallTags(appCfg),
		}
	case app.AppRunnerTypeGCP:
		builtin = map[string]any{
			"nuon_id":              "{{.nuon.install.id}}",
			"project_id":           "{{.nuon.install_stack.outputs.project_id}}",
			"region":               "{{.nuon.install_stack.outputs.region}}",
			"network":              "{{.nuon.install_stack.outputs.network_name}}",
			"subnetwork":           "{{.nuon.install_stack.outputs.private_subnet_name}}",
			"public_root_domain":   fmt.Sprintf("{{.nuon.install.id}}.%s", rootDomain),
			"internal_root_domain": fmt.Sprintf("{{.nuon.install.id}}.internal.%s", rootDomain),
			"labels": map[string]string{
				"nuon-install-id": "{{.nuon.install.id}}",
			},
		}
	default:
		return vars, nil
	}

	if awsOutputs != nil && awsOutputs.WorkloadBoundaryARN != "" {
		builtin["workload_boundary_arn"] = "{{.nuon.install_stack.outputs.workload_boundary_arn}}"
	}

	maps.Copy(vars, builtin)

	return vars, nil
}

func (p *Planner) getSandboxRunPulumiConfig(appCfg *app.AppConfig, rootDomain string) (map[string]string, error) {
	cfg := make(map[string]string)

	for k, v := range generics.ToStringMap(appCfg.SandboxConfig.PulumiConfig) {
		cfg[k] = v
	}

	switch appCfg.RunnerConfig.Type {
	case app.AppRunnerTypeAWS:
		cfg["nuon:nuon_id"] = "{{.nuon.install.id}}"
		cfg["nuon:vpc_id"] = "{{.nuon.install_stack.outputs.vpc_id}}"
		cfg["nuon:region"] = "{{.nuon.install_stack.outputs.region}}"
		cfg["aws:region"] = "{{.nuon.install_stack.outputs.region}}"
		cfg["nuon:public_root_domain"] = fmt.Sprintf("{{.nuon.install.id}}.%s", rootDomain)
		cfg["nuon:internal_root_domain"] = fmt.Sprintf("{{.nuon.install.id}}.internal.%s", rootDomain)
		cfg["nuon:provision_iam_role_arn"] = "{{.nuon.install_stack.outputs.provision_iam_role_arn}}"
		cfg["nuon:deprovision_iam_role_arn"] = "{{.nuon.install_stack.outputs.deprovision_iam_role_arn}}"
		cfg["nuon:maintenance_iam_role_arn"] = "{{.nuon.install_stack.outputs.maintenance_iam_role_arn}}"
	case app.AppRunnerTypeGCP:
		cfg["nuon:nuon_id"] = "{{.nuon.install.id}}"
		cfg["nuon:project_id"] = "{{.nuon.install_stack.outputs.project_id}}"
		cfg["nuon:region"] = "{{.nuon.install_stack.outputs.region}}"
		cfg["nuon:network"] = "{{.nuon.install_stack.outputs.network_name}}"
		cfg["nuon:subnetwork"] = "{{.nuon.install_stack.outputs.private_subnet_name}}"
		cfg["gcp:project"] = "{{.nuon.install_stack.outputs.project_id}}"
		cfg["gcp:region"] = "{{.nuon.install_stack.outputs.region}}"
		cfg["nuon:public_root_domain"] = fmt.Sprintf("{{.nuon.install.id}}.%s", rootDomain)
		cfg["nuon:internal_root_domain"] = fmt.Sprintf("{{.nuon.install.id}}.internal.%s", rootDomain)
	}

	return cfg, nil
}

func (p *Planner) getRoleForSandbox(
	l *zap.Logger,
	appCfg *app.AppConfig,
	run *app.InstallSandboxRun,
	stack *app.InstallStack,
	installState *state.State,
	legacyAzureRoleFallback bool,
	legacyGCPRoleFallback bool,
) (*operationroles.RoleSelection, app.OperationType, error) {
	return operationroles.GetRoleForSandbox(l, appCfg, run, stack, installState, legacyAzureRoleFallback, legacyGCPRoleFallback)
}

func (p *Planner) getAuthForSandbox(
	ctx workflow.Context,
	outputs app.InstallStackOutputs,
	run *app.InstallSandboxRun,
	appCfg *app.AppConfig,
	stack *app.InstallStack,
	installState *state.State,
) (*CloudAuth, *operationroles.RoleSelection, error) {
	l, err := log.WorkflowLogger(ctx)
	if err != nil {
		return nil, nil, err
	}

	return p.AuthForSandbox(l, outputs, run, appCfg, stack, installState, p.legacyAzureRoleFallbackEnabled(ctx, l), gcpLegacyRoleFallback)
}

// AuthForSandbox is the pure core of getAuthForSandbox, usable outside a
// Temporal workflow by callers with already-loaded sandbox inputs.
func (p *Planner) AuthForSandbox(
	l *zap.Logger,
	outputs app.InstallStackOutputs,
	run *app.InstallSandboxRun,
	appCfg *app.AppConfig,
	stack *app.InstallStack,
	installState *state.State,
	legacyAzureRoleFallback bool,
	legacyGCPRoleFallback bool,
) (*CloudAuth, *operationroles.RoleSelection, error) {
	roleSelection, operation, err := p.getRoleForSandbox(l, appCfg, run, stack, installState, legacyAzureRoleFallback, legacyGCPRoleFallback)
	if err != nil {
		return nil, nil, err
	}

	l.Info("selected role for sandbox run plan",
		zap.String("role_name", roleSelection.RoleName),
		zap.String("role_arn", roleSelection.RoleARN),
		zap.String("source", string(roleSelection.Source)),
		zap.String("operation", string(operation)),
		zap.String("run_type", string(run.RunType)),
	)

	cloudAuth, err := getCloudAuth(roleSelection, &outputs, fmt.Sprintf("sandbox-run-%s", run.ID))
	if err != nil {
		return nil, nil, errors.Wrap(err, "unable to get cloud auth")
	}

	return cloudAuth, roleSelection, nil
}

// TODO(ja): flesh out sandbox mode for azure
func (p *Planner) getSandboxModeOutputs(install app.Install, stack app.InstallStack) map[string]any {
	switch {
	case stack.InstallStackOutputs.AzureStackOutputs != nil:
		return map[string]any{
			"namespaces": []string{
				"default",
				install.ID,
			},
			"location": stack.InstallStackOutputs.AzureStackOutputs.ResourceGroupLocation,
		}
	case stack.InstallStackOutputs.GCPStackOutputs != nil:
		return map[string]any{
			"namespaces": []string{
				"default",
				install.ID,
			},
			"region":     stack.InstallStackOutputs.GCPStackOutputs.Region,
			"project_id": stack.InstallStackOutputs.GCPStackOutputs.ProjectID,
			"network": map[string]any{
				"name": stack.InstallStackOutputs.GCPStackOutputs.NetworkName,
				"id":   stack.InstallStackOutputs.GCPStackOutputs.NetworkID,
			},
			"cluster": map[string]any{
				"name":                       fmt.Sprintf("gke-%s", install.ID),
				"endpoint":                   "https://10.0.0.1",
				"certificate_authority_data": "LS0tLS1CRUdJTiBDRVJUSUZJQ0FURS0tLS0tCk1JSUN5RENDQWJDZ0F3SUJBZ0lCQURBTkJna3Foa2lHOXcwQkFRc0ZBREF2TVMwd0t3WURWUVFERXlRME4yVTEK",
			},
			"gar": map[string]any{
				"repository_url": fmt.Sprintf("%s-docker.pkg.dev/%s/nuon-app", stack.InstallStackOutputs.GCPStackOutputs.Region, stack.InstallStackOutputs.GCPStackOutputs.ProjectID),
				"registry_url":   fmt.Sprintf("%s-docker.pkg.dev", stack.InstallStackOutputs.GCPStackOutputs.Region),
			},
		}
	default:
		return map[string]any{
			"namespaces": []string{
				"default",
				install.ID,
			},
			"region": stack.InstallStackOutputs.AWSStackOutputs.Region,
			"karpenter": map[string]any{
				"instance_profile": map[string]any{
					"id":   "karpenter-instance-profile-id",
					"arn":  "arn:aws:iam::123456789012:instance-profile/karpenter-profile",
					"name": "karpenter-instance-profile",
				},
				"discovery_key":   "karpenter-discovery-key",
				"discovery_value": "karpenter-discovery-value",
			},
			"account": map[string]any{
				"id":     "123456789012",
				"region": stack.InstallStackOutputs.AWSStackOutputs.Region,
			},
			"cluster": map[string]any{
				"arn":                        "arn:aws:eks:us-west-2:123456789012:cluster/nuon-cluster",
				"certificate_authority_data": "LS0tLS1CRUdJTiBDRVJUSUZJQ0FURS0tLS0tCk1JSUN5RENDQWJDZ0F3SUJBZ0lCQURBTkJna3Foa2lHOXcwQkFRc0ZBREF2TVMwd0t3WURWUVFERXlRME4yVTEKWkRNeE5DMDROelk...",
				"endpoint":                   "https://A1B2C3D4E5F6.gr7.us-west-2.eks.amazonaws.com",
				"name":                       "nuon-cluster",
				"platform_version":           "eks.9",
				"status":                     "ACTIVE",
				"oidc_issuer_url":            "https://oidc.eks.us-west-2.amazonaws.com/id/A1B2C3D4E5F6",
				"oidc_provider_arn":          "arn:aws:iam::123456789012:oidc-provider/oidc.eks.us-west-2.amazonaws.com/id/A1B2C3D4E5F6",
				"oidc_provider":              "123456789012:oidc-provider/oidc.eks.us-west-2.amazonaws.com/id/A1B2C3D4E5F6",
				"cluster_security_group_id":  "sg-0abc123def456",
				"node_security_group_id":     "sg-0xyz789uvw456",
			},
			"vpc": map[string]any{
				"id":                         "vpc-0abc123def456",
				"arn":                        "arn:aws:ec2:us-west-2:123456789012:vpc/vpc-0abc123def456",
				"cidr":                       "10.0.0.0/16",
				"azs":                        []string{"us-west-2a", "us-west-2b", "us-west-2c"},
				"private_subnet_cidr_blocks": []string{"10.0.1.0/24", "10.0.2.0/24", "10.0.3.0/24"},
				"private_subnet_ids":         []string{"subnet-0abc123def456", "subnet-0ghi789jkl012", "subnet-0mno345pqr678"},
				"public_subnet_cidr_blocks":  []string{"10.0.4.0/24", "10.0.5.0/24", "10.0.6.0/24"},
				"public_subnet_ids":          []string{"subnet-0stu901vwx234", "subnet-0yza567bcd890", "subnet-0efg123hij456"},
				"runner_subnet_id":           "subnet-0klm789nop012",
				"runner_subnet_cidr":         "10.0.7.0/24",
				"default_security_group_id":  "sg-0qrs345tuv678",
			},
			"ecr": map[string]any{
				"repository_url":  "123456789012.dkr.ecr.us-west-2.amazonaws.com/nuon-app",
				"repository_arn":  "arn:aws:ecr:us-west-2:123456789012:repository/nuon-app",
				"repository_name": "nuon-app",
				"registry_id":     "123456789012",
				"registry_url":    "123456789012.dkr.ecr.us-west-2.amazonaws.com",
			},
			"nuon_dns": map[string]any{
				"enabled": true,
				"public_domain": map[string]any{
					"zone_id":     "Z1A2B3C4D5E6F7",
					"name":        "example.com",
					"nameservers": []string{"ns-1234.awsdns-12.org", "ns-567.awsdns-34.com", "ns-890.awsdns-56.net", "ns-1234.awsdns-78.co.uk"},
				},
				"internal_domain": map[string]any{
					"zone_id":     "Z8G9H0I1J2K3L4",
					"name":        "internal.example.com",
					"nameservers": []string{"ns-5678.awsdns-90.org", "ns-123.awsdns-12.com", "ns-456.awsdns-34.net", "ns-789.awsdns-56.co.uk"},
				},
				"alb_ingress_controller": map[string]any{
					"enabled":  true,
					"id":       "alb-ingress-controller",
					"chart":    "aws-load-balancer-controller",
					"revision": "1.4.7",
				},
				"external_dns": map[string]any{
					"enabled":  true,
					"id":       "external-dns",
					"chart":    "external-dns",
					"revision": "1.12.1",
				},
				"cert_manager": map[string]any{
					"enabled":  true,
					"id":       "cert-manager",
					"chart":    "cert-manager",
					"revision": "1.11.0",
				},
				"ingress_nginx": map[string]any{
					"enabled":  true,
					"id":       "ingress-nginx",
					"chart":    "ingress-nginx",
					"revision": "4.7.1",
				},
			},
		}
	}
}

func sandboxPlanRenderFailed(err error, msg string) error {
	return temporal.NewNonRetryableApplicationError(msg, stackerrors.PlanRenderFailedTemporalType, errors.Wrap(err, msg))
}
