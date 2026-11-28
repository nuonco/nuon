package activities

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	cloudformationtypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

type CreateManagedAWSCloudFormationStackRequest struct {
	InstallID      string `json:"install_id" validate:"required"`
	StackVersionID string `json:"stack_version_id" validate:"required"`
	ConnectionID   string `json:"connection_id" validate:"required"`
}

type cloudFormationCreateStackAPI interface {
	CreateStack(context.Context, *cloudformation.CreateStackInput, ...func(*cloudformation.Options)) (*cloudformation.CreateStackOutput, error)
	UpdateStack(context.Context, *cloudformation.UpdateStackInput, ...func(*cloudformation.Options)) (*cloudformation.UpdateStackOutput, error)
	DescribeStackEvents(context.Context, *cloudformation.DescribeStackEventsInput, ...func(*cloudformation.Options)) (*cloudformation.DescribeStackEventsOutput, error)
}

func managedCreateStackInput(stackName, templateURL, requestToken string, parameters ...cloudformationtypes.Parameter) *cloudformation.CreateStackInput {
	return &cloudformation.CreateStackInput{
		StackName:          aws.String(stackName),
		TemplateURL:        aws.String(templateURL),
		ClientRequestToken: aws.String(requestToken),
		Capabilities:       []cloudformationtypes.Capability{cloudformationtypes.CapabilityCapabilityNamedIam, cloudformationtypes.CapabilityCapabilityAutoExpand},
		Parameters:         parameters,
	}
}

type ssmParameterAPI interface {
	GetParameter(context.Context, *ssm.GetParameterInput, ...func(*ssm.Options)) (*ssm.GetParameterOutput, error)
	PutParameter(context.Context, *ssm.PutParameterInput, ...func(*ssm.Options)) (*ssm.PutParameterOutput, error)
}

type cloudFormationTemplateSummaryAPI interface {
	GetTemplateSummary(context.Context, *cloudformation.GetTemplateSummaryInput, ...func(*cloudformation.Options)) (*cloudformation.GetTemplateSummaryOutput, error)
}

// Writes only when missing or changed so activity retries don't mint new SSM versions.
func ensureSSMStackPolicyParameter(ctx context.Context, client ssmParameterAPI, name, document string) (int64, error) {
	getOutput, err := client.GetParameter(ctx, &ssm.GetParameterInput{Name: aws.String(name)})
	var notFound *ssmtypes.ParameterNotFound
	if err != nil && !errors.As(err, &notFound) {
		return 0, err
	}
	if err == nil && aws.ToString(getOutput.Parameter.Value) == document {
		return getOutput.Parameter.Version, nil
	}
	putOutput, err := client.PutParameter(ctx, &ssm.PutParameterInput{
		Name:      aws.String(name),
		Value:     aws.String(document),
		Type:      ssmtypes.ParameterTypeString,
		Tier:      ssmtypes.ParameterTierIntelligentTiering,
		Overwrite: aws.Bool(true),
	})
	if err != nil {
		return 0, err
	}
	if putOutput.Version != 0 {
		return putOutput.Version, nil
	}
	getOutput, err = client.GetParameter(ctx, &ssm.GetParameterInput{Name: aws.String(name)})
	if err != nil {
		return 0, err
	}
	return getOutput.Parameter.Version, nil
}

func ensureSSMStackPolicyParameters(ctx context.Context, client ssmParameterAPI, policies map[string]app.AWSStackPolicy, parameters map[string]string) error {
	for _, key := range generics.SortedMapToKeys(policies) {
		policy := policies[key]
		version, err := ensureSSMStackPolicyParameter(ctx, client, policy.SSMParameterName, policy.Document)
		if err != nil {
			return fmt.Errorf("ensure ssm parameter %q: %w", policy.SSMParameterName, err)
		}
		parameters[key] = strconv.FormatInt(version, 10)
	}
	return nil
}

func filterVendorTemplateParameters(ctx context.Context, client cloudFormationTemplateSummaryAPI, templateURL string, parameters []cloudformationtypes.Parameter) ([]cloudformationtypes.Parameter, error) {
	summary, err := client.GetTemplateSummary(ctx, &cloudformation.GetTemplateSummaryInput{TemplateURL: aws.String(templateURL)})
	if err != nil {
		return nil, err
	}
	declared := make(map[string]struct{}, len(summary.Parameters))
	for _, p := range summary.Parameters {
		declared[aws.ToString(p.ParameterKey)] = struct{}{}
	}
	filtered := make([]cloudformationtypes.Parameter, 0, len(parameters))
	for _, p := range parameters {
		if _, ok := declared[aws.ToString(p.ParameterKey)]; ok {
			filtered = append(filtered, p)
		}
	}
	return filtered, nil
}

func createManagedStack(ctx context.Context, client cloudFormationCreateStackAPI, input *cloudformation.CreateStackInput) error {
	if _, err := client.CreateStack(ctx, input); err != nil {
		var alreadyExists *cloudformationtypes.AlreadyExistsException
		var tokenAlreadyExists *cloudformationtypes.TokenAlreadyExistsException
		if errors.As(err, &alreadyExists) {
			_, updateErr := client.UpdateStack(ctx, &cloudformation.UpdateStackInput{
				StackName:          input.StackName,
				TemplateURL:        input.TemplateURL,
				ClientRequestToken: input.ClientRequestToken,
				Capabilities:       input.Capabilities,
				Parameters:         input.Parameters,
			})
			if updateErr != nil && !strings.Contains(updateErr.Error(), "No updates are to be performed") {
				return updateErr
			}
			return nil
		}
		if !errors.As(err, &tokenAlreadyExists) {
			return err
		}

		events, describeErr := client.DescribeStackEvents(ctx, &cloudformation.DescribeStackEventsInput{StackName: input.StackName})
		if describeErr != nil {
			return fmt.Errorf("reconcile create stack after duplicate response: %v: %w", describeErr, err)
		}
		for _, event := range events.StackEvents {
			if aws.ToString(event.ClientRequestToken) == aws.ToString(input.ClientRequestToken) {
				return nil
			}
		}
		return err
	}
	return nil
}

// @temporal-gen-v2 activity
func (a *Activities) CreateManagedAWSCloudFormationStack(ctx context.Context, req *CreateManagedAWSCloudFormationStackRequest) error {
	version, awsConfig, err := a.managedStackSession(ctx, req.InstallID, req.StackVersionID, req.ConnectionID, "nuon-install-stack")
	if err != nil {
		return err
	}
	if version.TemplateURL == "" {
		return fmt.Errorf("install stack version %s has no template URL", version.ID)
	}
	if version.StackName == "" {
		return fmt.Errorf("install stack version %s has no stack name", version.ID)
	}
	namedParameters := make(map[string]string, len(version.AWSStackParameters))
	for name, value := range version.AWSStackParameters {
		namedParameters[name] = value
	}
	if len(version.AWSStackPolicies) > 0 {
		if err := ensureSSMStackPolicyParameters(ctx, ssm.NewFromConfig(awsConfig), version.AWSStackPolicies, namedParameters); err != nil {
			return err
		}
	}
	parameters := make([]cloudformationtypes.Parameter, 0, len(namedParameters))
	for _, name := range generics.SortedMapToKeys(namedParameters) {
		parameters = append(parameters, cloudformationtypes.Parameter{
			ParameterKey:   aws.String(name),
			ParameterValue: aws.String(namedParameters[name]),
		})
	}
	cfnClient := cloudformation.NewFromConfig(awsConfig)
	if version.VendorTemplate {
		filtered, err := filterVendorTemplateParameters(ctx, cfnClient, version.TemplateURL, parameters)
		if err != nil {
			return fmt.Errorf("get template summary for %q: %w", version.TemplateURL, err)
		}
		parameters = filtered
	}
	if err := createManagedStack(ctx, cfnClient, managedCreateStackInput(version.StackName, version.TemplateURL, version.ID, parameters...)); err != nil {
		return fmt.Errorf("create or update cloudformation stack %q: %w", version.StackName, err)
	}
	return nil
}
