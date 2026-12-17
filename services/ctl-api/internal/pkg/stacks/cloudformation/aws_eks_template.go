package cloudformation

import (
	"maps"

	"github.com/awslabs/goformation/v7/cloudformation"
	"github.com/iancoleman/strcase"

	pkggenerics "github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks"
)

func (t *Templates) getAWSTemplate(inp *stacks.TemplateInput) (*cloudformation.Template, error) {
	if inp.CustomStacksOnly {
		return t.getAWSCustomStacksOnlyTemplate(inp)
	}

	tmpl := cloudformation.NewTemplate()

	tb := tagBuilder{
		installID:         inp.Install.ID,
		orgID:             inp.Install.OrgID,
		appID:             inp.Install.AppID,
		resourceTagDomain: inp.MarketplaceResourceTagDomain,
		additional:        generics.ToStringMap(inp.Settings.AWSTags),
	}

	// build nested resources
	stack, vpcParams, vpcOutputs, err := t.getVPCNestedStack(inp, tb)
	if err != nil {
		return nil, err
	}
	tmpl.Resources["VPC"] = stack
	// vpcParams := t.getVPCNestedStackParams(inp)
	maps.Copy(tmpl.Parameters, vpcParams)

	// Top-level Runner parameters: exposed on the parent stack so customers can
	// override the defaults; the runner ASG nested stack references these.
	runnerParams := t.getRunnerParameters(inp)
	maps.Copy(tmpl.Parameters, runnerParams)
	paramlabels := map[string]any{}

	// Always created: sandboxes look the runner security group up by tag to grant
	// it access to the cluster, so omitting it fails their plan even when nothing
	// is attached to it.
	tmpl.Resources["RunnerSecurityGroup"] = t.getRunnerSecurityGroup(inp, tb)

	// When using local runners (dev mode), skip the ASG and runner-EC2-specific
	// resources to save ~5-6 minutes during stack creation.
	// PhoneHome resources are always created as the provision workflow depends on
	// the phone home callback to proceed.
	telemetryEndpoint := ""
	if !t.cfg.UseLocalRunners {
		// NOTE(fd): this uses the configurable nested runner asg cf stack
		runnerASG, supportsTelemetryIngress, err := t.getRunnerASGNestedStack(inp, tb)
		if err != nil {
			return nil, err
		}
		tmpl.Resources["RunnerAutoScalingGroup"] = runnerASG

		if _, hasPrefixList := vpcOutputs["VpcIpv4PrefixListId"]; hasPrefixList && supportsTelemetryIngress {
			parameter := cloudformation.Parameter{
				Type:          "String",
				Description:   ptr("Provision an internal OTLP HTTP endpoint for this install (additional AWS charges apply)"),
				Default:       "true",
				AllowedValues: []any{"true", "false"},
			}
			runnerParams["EnableTelemetryIngress"] = parameter
			tmpl.Parameters["EnableTelemetryIngress"] = parameter
			tmpl.Conditions["TelemetryIngressEnabled"] = cloudformation.Equals(cloudformation.Ref("EnableTelemetryIngress"), "true")
			runnerASG.Parameters["EnableTelemetryIngress"] = cloudformation.Ref("EnableTelemetryIngress")
			runnerASG.Parameters["VpcId"] = cloudformation.GetAtt("VPC", "Outputs.VPC")
			runnerASG.Parameters["TelemetrySourcePrefixListId"] = cloudformation.GetAtt("VPC", "Outputs.VpcIpv4PrefixListId")
			telemetryEndpoint = cloudformation.If("TelemetryIngressEnabled",
				cloudformation.GetAtt("RunnerAutoScalingGroup", "Outputs.TelemetryEndpoint"), "")
		}

		if err := t.applyNestedStackParameters(inp, "RunnerAutoScalingGroup", inp.AppCfg.StackConfig.RunnerNestedTemplateURL, runnerASG.Parameters, nil); err != nil {
			return nil, err
		}

		// CloudWatch: logs
		tmpl.Resources["RunnerCloudWatchLogGroup"] = t.getRunnerCloudWatchLogGroup(inp, tb)
		// Nothing writes to this stream. A log stream cannot be updated in place, so in a Marketplace
		// stack any change to the reference that names it fails the stack update; leave it out there.
		if !inp.MarketplaceCompile {
			tmpl.Resources["RunnerCloudWatchLogStream"] = t.getRunnerCloudWatchLogStream(inp, tb)
		}
		tmpl.Resources["RunnerCloudWatchLogPolicy"] = t.getRunnerCloudWatchLogPolicy(inp, tb)
		maps.Copy(tmpl.Resources, t.getTelemetryExportResources(inp, tb))
	}

	// build roles (before custom nested stacks so they can depend on them)
	roles := t.getRolesResources(inp, tb)
	maps.Copy(tmpl.Resources, roles)
	roleParams := t.getRolesParameters(inp)
	maps.Copy(tmpl.Parameters, roleParams)
	roleConditions := t.getRoleConditions(inp)
	maps.Copy(tmpl.Conditions, roleConditions)
	roleParamLabels := t.getRolesParamLabels(inp)
	maps.Copy(paramlabels, roleParamLabels)
	maps.Copy(tmpl.Resources, t.getEKSAccessResources(inp, tb))
	eksAccessParams := t.getEKSAccessParameters(inp)
	maps.Copy(tmpl.Parameters, eksAccessParams)
	maps.Copy(tmpl.Conditions, t.getEKSAccessConditions(inp))
	maps.Copy(paramlabels, t.getEKSAccessParamLabels(inp))

	// custom nested stacks
	existingResourceKeys := map[string]bool{}
	for k := range tmpl.Resources {
		existingResourceKeys[k] = true
	}
	customResult, err := t.getCustomNestedStacks(inp, tb, existingResourceKeys)
	if err != nil {
		return nil, err
	}
	for k, v := range customResult.resources {
		tmpl.Resources[k] = v
	}
	maps.Copy(tmpl.Parameters, customResult.params)
	if inp.BundleCompile && len(customResult.inputParameters) > 0 {
		tmpl.Metadata[customStacksInputParametersMetadataKey] = customResult.inputParameters
	}

	// Phone home Lambda + props — AFTER custom stacks so we have their output metadata
	if err := validatePhoneHomeScript(inp.PhonehomeScript); err != nil {
		return nil, err
	}
	phoneHomeProps := t.getRunnerPhoneHomeProps(inp, customResult)
	phoneHomeProps.Properties["telemetry_endpoint"] = telemetryEndpoint
	tmpl.Resources["PhoneHomeProps"] = phoneHomeProps
	tmpl.Outputs["TelemetryEndpoint"] = cloudformation.Output{
		Description: ptr("Private OTLP HTTP endpoint, empty when not provisioned"),
		Value:       telemetryEndpoint,
	}
	tmpl.Resources["RunnerPhoneHome"] = t.getRunnerPhoneHomeLambda(inp, tb)
	if inp.BundleCompile {
		maps.Copy(tmpl.Parameters, t.getPhoneHomeS3Parameters())
		maps.Copy(tmpl.Conditions, t.getPhoneHomeS3Conditions())
	}
	tmpl.Resources["RunnerPhoneHomeRole"] = t.getRunnerPhoneHomeLambdaRole(inp, tb)

	// NOTE(fd): if there are no secrets in the config, the section is not rendered.
	// build secrets
	if len(inp.AppCfg.SecretsConfig.Secrets) > 0 {
		secrets := t.getSecretsResources(inp, tb)
		maps.Copy(tmpl.Resources, secrets)
		secretParams := t.getSecretsParameters(inp)
		maps.Copy(tmpl.Parameters, secretParams)
		secretConditions := t.getSecretsConditions(inp)
		maps.Copy(tmpl.Conditions, secretConditions)
		secretParamLabels := t.getSecretsParamLabels(inp)
		maps.Copy(paramlabels, secretParamLabels)
	}

	// build app input parameters for install_stack sourced inputs
	installGroupParameters := t.getInstallInputGroupParameters(inp)
	for _, installGroupParameter := range installGroupParameters {
		maps.Copy(tmpl.Parameters, installGroupParameter)
	}
	installGroupInputParamLables := t.getInstallInputGroupParamLable(inp)
	for _, installGroupParameLables := range installGroupInputParamLables {
		maps.Copy(paramlabels, installGroupParameLables)
	}

	// parameter groups
	var pgs []map[string]any
	paramGroups := []map[string]any{
		{
			"Label": map[string]any{
				"default": "Runner Configuration",
			},
			"Parameters": pkggenerics.SortedMapToKeys(runnerParams),
		},
		{
			"Label": map[string]any{
				"default": "VPC Configuration",
			},
			"Parameters": pkggenerics.SortedMapToKeys(vpcParams),
		},
	}
	if len(inp.AppCfg.SecretsConfig.Secrets) > 0 {
		paramGroups = append(paramGroups, map[string]any{
			"Label": map[string]any{
				"default": "Application Secrets",
			},
			"Parameters": pkggenerics.SortedMapToKeys(t.getSecretsParameters(inp)),
		})
	}
	paramGroups = append(paramGroups, map[string]any{
		"Label": map[string]any{
			"default": "Access Permissions",
		},
		"Parameters": append(pkggenerics.SortedMapToKeys(t.getRolesParameters(inp)), pkggenerics.SortedMapToKeys(eksAccessParams)...),
	})
	pgs = append(pgs, paramGroups...)

	// add app input parameter group if there are any install_stack sourced inputs
	for _, groupName := range pkggenerics.SortedMapToKeys(installGroupParameters) {
		pgs = append(pgs, map[string]any{
			"Label": map[string]any{
				"default": "Install Inputs: " + strcase.ToCamel(groupName),
			},
			"Parameters": pkggenerics.SortedMapToKeys(installGroupParameters[groupName]),
		})
	}

	// add custom nested stack parameter groups
	pgs = append(pgs, customResult.paramGroups...)

	tmpl.Metadata["AWS::CloudFormation::Interface"] = map[string]any{
		"ParameterLabels": paramlabels,
		"ParameterGroups": pgs,
	}

	if inp.MarketplaceCompile {
		if err := validateManagedPolicySizes(tmpl); err != nil {
			return nil, err
		}
		if err := validateTemplateLimits(tmpl); err != nil {
			return nil, err
		}
	}

	return tmpl, nil
}

func ptr[T any](v T) *T {
	return &v
}
