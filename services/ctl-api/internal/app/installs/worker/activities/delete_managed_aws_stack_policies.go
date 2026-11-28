package activities

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
)

type DeleteManagedAWSStackPoliciesRequest struct {
	InstallID      string `json:"install_id" validate:"required"`
	StackVersionID string `json:"stack_version_id" validate:"required"`
	ConnectionID   string `json:"connection_id" validate:"required"`
}

type ssmDeleteParametersAPI interface {
	GetParametersByPath(context.Context, *ssm.GetParametersByPathInput, ...func(*ssm.Options)) (*ssm.GetParametersByPathOutput, error)
	DeleteParameters(context.Context, *ssm.DeleteParametersInput, ...func(*ssm.Options)) (*ssm.DeleteParametersOutput, error)
}

func deleteManagedAWSStackPolicies(ctx context.Context, client ssmDeleteParametersAPI, installID string) error {
	path := fmt.Sprintf("/nuon/%s/", installID)
	var names []string
	var nextToken *string
	for {
		output, err := client.GetParametersByPath(ctx, &ssm.GetParametersByPathInput{
			Path:      aws.String(path),
			Recursive: aws.Bool(true),
			NextToken: nextToken,
		})
		if err != nil {
			return err
		}
		for _, parameter := range output.Parameters {
			names = append(names, aws.ToString(parameter.Name))
		}
		if output.NextToken == nil || aws.ToString(output.NextToken) == "" {
			break
		}
		nextToken = output.NextToken
	}
	for start := 0; start < len(names); start += 10 {
		end := start + 10
		if end > len(names) {
			end = len(names)
		}
		if _, err := client.DeleteParameters(ctx, &ssm.DeleteParametersInput{Names: names[start:end]}); err != nil {
			return err
		}
	}
	return nil
}

// @temporal-gen-v2 activity
func (a *Activities) DeleteManagedAWSStackPolicies(ctx context.Context, req *DeleteManagedAWSStackPoliciesRequest) error {
	_, awsConfig, err := a.managedStackSession(ctx, req.InstallID, req.StackVersionID, req.ConnectionID, "nuon-install-stack-delete-policies")
	if err != nil {
		return err
	}
	if err := deleteManagedAWSStackPolicies(ctx, ssm.NewFromConfig(awsConfig), req.InstallID); err != nil {
		return fmt.Errorf("delete ssm stack policy parameters for install %s: %w", req.InstallID, err)
	}
	return nil
}
