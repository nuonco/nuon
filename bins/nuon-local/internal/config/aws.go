package config

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

var awsAccountIDPattern = regexp.MustCompile(`^[0-9]{12}$`)

// ValidAWSAccountID reports whether s is a 12-digit AWS account ID.
func ValidAWSAccountID(s string) bool {
	return awsAccountIDPattern.MatchString(s)
}

// AWSSettings are the AWS values written into ~/.nuon-local/.env. None of them
// have defaults: a placeholder account or bucket would make ctl-api talk to
// resources that do not exist.
type AWSSettings struct {
	AccountID  string
	Region     string
	BlobBucket string
	CFNBucket  string
	RoleARN    string
}

// ResolveAWS takes each setting from the matching EnvOptions field, then from
// its NUON_LOCAL_* variable. Any missing or invalid value is an error.
func ResolveAWS(opts EnvOptions) (AWSSettings, error) {
	s := AWSSettings{
		AccountID:  pickSetting(opts.AWSAccountID, "NUON_LOCAL_AWS_ACCOUNT_ID"),
		Region:     pickSetting(opts.AWSRegion, "NUON_LOCAL_AWS_REGION"),
		BlobBucket: pickSetting(opts.BlobStorageBucket, "NUON_LOCAL_BLOB_STORAGE_BUCKET"),
		CFNBucket:  pickSetting(opts.CFNTemplateBucket, "NUON_LOCAL_CFN_TEMPLATE_BUCKET"),
		RoleARN:    pickSetting(opts.ManagementIAMRoleARN, "NUON_LOCAL_MANAGEMENT_IAM_ROLE_ARN"),
	}

	var missing []string
	if !ValidAWSAccountID(s.AccountID) {
		missing = append(missing, "AWS account ID, 12 digits (--aws-account-id or NUON_LOCAL_AWS_ACCOUNT_ID)")
	}
	if s.Region == "" {
		missing = append(missing, "AWS region (--aws-region or NUON_LOCAL_AWS_REGION)")
	}
	if s.BlobBucket == "" {
		missing = append(missing, "blob storage bucket (--blob-storage-bucket or NUON_LOCAL_BLOB_STORAGE_BUCKET)")
	}
	if s.CFNBucket == "" {
		missing = append(missing, "CloudFormation template bucket (--cfn-template-bucket or NUON_LOCAL_CFN_TEMPLATE_BUCKET)")
	}
	if s.RoleARN == "" {
		missing = append(missing, "management IAM role ARN (--management-iam-role-arn or NUON_LOCAL_MANAGEMENT_IAM_ROLE_ARN)")
	}
	if len(missing) > 0 {
		return AWSSettings{}, fmt.Errorf(
			"missing AWS settings:\n  - %s\n\nrun `terraform apply` in bins/nuon-local/terraform and re-run init with --from-terraform, or pass the flags above",
			strings.Join(missing, "\n  - "),
		)
	}
	return s, nil
}

func pickSetting(flagValue, envName string) string {
	return firstNonEmpty(strings.TrimSpace(flagValue), strings.TrimSpace(os.Getenv(envName)))
}

// ValidateEnvFile checks an existing .env file for required AWS keys and
// rejects legacy 000000000000 placeholders. Returns the list of missing or
// placeholder key names.
func ValidateEnvFile(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	vals := make(map[string]string)
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		vals[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
	}

	var missing []string
	acct := vals["MANAGEMENT_ACCOUNT_ID"]
	if !ValidAWSAccountID(acct) || acct == "000000000000" {
		missing = append(missing, "MANAGEMENT_ACCOUNT_ID")
	}
	if vals["MANAGEMENT_REGION"] == "" {
		missing = append(missing, "MANAGEMENT_REGION")
	}
	if vals["BLOB_STORAGE_BUCKET"] == "" {
		missing = append(missing, "BLOB_STORAGE_BUCKET")
	}
	if vals["AWS_CLOUDFORMATION_STACK_TEMPLATE_BUCKET"] == "" {
		missing = append(missing, "AWS_CLOUDFORMATION_STACK_TEMPLATE_BUCKET")
	}
	role := vals["MANAGEMENT_IAM_ROLE_ARN"]
	if role == "" || strings.Contains(role, "000000000000") {
		missing = append(missing, "MANAGEMENT_IAM_ROLE_ARN")
	}
	return missing, nil
}
