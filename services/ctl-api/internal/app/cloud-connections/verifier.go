package cloudconnections

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	aws "github.com/aws/aws-sdk-go-v2/aws"
	awsarn "github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/marketplacecatalog"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	stsTypes "github.com/aws/aws-sdk-go-v2/service/sts/types"
	"github.com/aws/smithy-go"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/oidcissuer"
)

type VerificationResult struct {
	Status  app.CloudConnectionStatus
	Message string
}

type VerifyOptions struct {
	RetryIAMPropagation bool
}

type Verifier interface {
	Verify(context.Context, *app.CloudConnection, VerifyOptions) (VerificationResult, error)
}

type stsAPI interface {
	AssumeRoleWithWebIdentity(context.Context, *sts.AssumeRoleWithWebIdentityInput, ...func(*sts.Options)) (*sts.AssumeRoleWithWebIdentityOutput, error)
	GetCallerIdentity(context.Context, *sts.GetCallerIdentityInput, ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error)
}

type cloudFormationAPI interface {
	DescribeStacks(context.Context, *cloudformation.DescribeStacksInput, ...func(*cloudformation.Options)) (*cloudformation.DescribeStacksOutput, error)
}

type providerVerifier struct {
	issuer          *oidcissuer.Issuer
	federatedIssuer *oidcissuer.Issuer
	l               *zap.Logger
	sleep           func(context.Context, time.Duration) error
	now             func() time.Time
}

func NewVerifier(issuer *oidcissuer.Issuer, l *zap.Logger) Verifier {
	return &providerVerifier{issuer: issuer, l: l, sleep: sleepWithContext, now: time.Now}
}

func (v *providerVerifier) Verify(ctx context.Context, connection *app.CloudConnection, options VerifyOptions) (VerificationResult, error) {
	if connection.Platform == app.CloudPlatformAzure {
		return v.verifyACR(ctx, connection, options)
	}
	if connection.Platform == app.CloudPlatformGCP {
		return v.verifyGAR(ctx, connection, options)
	}
	if connection.Platform != app.CloudPlatformAWS {
		return VerificationResult{}, fmt.Errorf("only aws cloud connections are supported")
	}
	issuer := IssuerFor(connection, v.issuer, v.federatedIssuer)
	if issuer == nil {
		return VerificationResult{}, fmt.Errorf("cloud connection OIDC issuer is unavailable")
	}
	timeout := 30 * time.Second
	if options.RetryIAMPropagation {
		timeout = 80 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	base, err := config.LoadDefaultConfig(ctx, config.WithRegion(connection.DefaultRegion), config.WithRetryMaxAttempts(1))
	if err != nil {
		return VerificationResult{}, fmt.Errorf("load AWS config: %w", err)
	}
	client := sts.NewFromConfig(base)
	token, err := issuer.Mint(ctx, Subject(connection), "sts.amazonaws.com", 10*time.Minute)
	if err != nil {
		return VerificationResult{}, err
	}
	output, err := v.assumeRole(ctx, connection.ID, client, &sts.AssumeRoleWithWebIdentityInput{RoleArn: &connection.Principal, RoleSessionName: aws.String("nuon-cloud-connection-verification"), WebIdentityToken: &token, DurationSeconds: aws.Int32(900)}, options.RetryIAMPropagation)
	if err != nil {
		var apiErr smithy.APIError
		if errors.As(err, &apiErr) {
			return verificationFailure(AssumeRoleErrorMessage(err)), nil
		}
		return VerificationResult{}, err
	}
	foreignToken, err := issuer.Mint(ctx, ForeignSubject, "sts.amazonaws.com", 10*time.Minute)
	if err != nil {
		return VerificationResult{}, err
	}
	if _, err := client.AssumeRoleWithWebIdentity(ctx, &sts.AssumeRoleWithWebIdentityInput{RoleArn: &connection.Principal, RoleSessionName: aws.String("nuon-cloud-connection-negative-probe"), WebIdentityToken: &foreignToken, DurationSeconds: aws.Int32(900)}); err == nil {
		return verificationFailure("The role trust policy accepts a foreign Nuon connection subject."), nil
	} else if !IsAccessDenied(err) {
		return VerificationResult{}, fmt.Errorf("probe foreign subject: %w", err)
	}
	assumed, err := awsConfigWithCredentials(base, output.Credentials)
	if err != nil {
		return VerificationResult{}, err
	}
	identity, err := sts.NewFromConfig(assumed).GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return VerificationResult{}, fmt.Errorf("verify assumed role identity: %w", err)
	}
	if identity.Account == nil || *identity.Account != connection.TargetID || identity.Arn == nil || !matchesRole(*identity.Arn, connection.Principal) {
		return verificationFailure("The assumed identity does not match the configured target and principal."), nil
	}
	if connection.Preset == app.CloudConnectionPresetStacks {
		if _, err := cloudformation.NewFromConfig(assumed).DescribeStacks(ctx, &cloudformation.DescribeStacksInput{}); err != nil {
			if IsAccessDenied(err) {
				return verificationFailure("The role lacks CloudFormation read access required to manage install stacks. " + VerificationErrorMessage(err)), nil
			}
			return VerificationResult{}, fmt.Errorf("probe CloudFormation access: %w", err)
		}
	}
	if connection.Preset == app.CloudConnectionPresetECR {
		client := ecr.NewFromConfig(assumed)
		if _, err := client.GetAuthorizationToken(ctx, &ecr.GetAuthorizationTokenInput{}); err != nil {
			if IsAccessDenied(err) {
				return verificationFailure("The role lacks ecr:GetAuthorizationToken. Attach the ECR permissions policy in step 3. " + VerificationErrorMessage(err)), nil
			}
			return VerificationResult{}, fmt.Errorf("probe ECR authorization: %w", err)
		}
		return VerificationResult{Status: app.CloudConnectionStatusVerified, Message: "AWS role trust, foreign-subject rejection, and ECR token retrieval passed. Cloud IAM controls repository access; component builds check image pull permissions."}, nil
	}
	if connection.Preset == app.CloudConnectionPresetAWSMarketplaceSeller {
		_, err := marketplacecatalog.NewFromConfig(assumed).ListEntities(ctx, &marketplacecatalog.ListEntitiesInput{
			Catalog: aws.String("AWSMarketplace"), EntityType: aws.String("SaaSProduct"), MaxResults: aws.Int32(1),
		})
		if err != nil {
			if IsAccessDenied(err) {
				return verificationFailure("The role lacks aws-marketplace:ListEntities. Attach the AWS Marketplace seller permissions policy in step 3. " + VerificationErrorMessage(err)), nil
			}
			return VerificationResult{}, fmt.Errorf("probe AWS Marketplace Catalog access: %w", err)
		}
		return VerificationResult{Status: app.CloudConnectionStatusVerified, Message: "AWS role trust, foreign-subject rejection, and AWS Marketplace Catalog access passed."}, nil
	}
	return VerificationResult{Status: app.CloudConnectionStatusVerified, Message: "Cloud connection verified."}, nil
}

func verificationFailure(message string) VerificationResult {
	return VerificationResult{Status: app.CloudConnectionStatusError, Message: message}
}

func sleepWithContext(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (v *providerVerifier) assumeRole(ctx context.Context, connectionID string, client stsAPI, input *sts.AssumeRoleWithWebIdentityInput, retry bool) (output *sts.AssumeRoleWithWebIdentityOutput, err error) {
	if !retry {
		return client.AssumeRoleWithWebIdentity(ctx, input)
	}
	retryCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	started := v.now()
	deadline := started.Add(time.Minute)
	attempts := 0
	l := v.l.With(zap.String("connection_id", connectionID))
	defer func() {
		fields := []zap.Field{zap.Int("attempts", attempts), zap.Duration("elapsed", v.now().Sub(started))}
		if err != nil {
			l.Warn("cloud connection IAM propagation check gave up", append(fields, zap.Error(err))...)
		} else {
			l.Info("cloud connection IAM propagation check succeeded", fields...)
		}
	}()
	var lastDenied error
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if lastDenied != nil && (retryCtx.Err() != nil || !v.now().Before(deadline)) {
			return nil, lastDenied
		}
		output, err = client.AssumeRoleWithWebIdentity(retryCtx, input)
		attempts++
		var code string
		var apiErr smithy.APIError
		if errors.As(err, &apiErr) {
			code = apiErr.ErrorCode()
		}
		sleep := time.Duration(0)
		if IsAccessDenied(err) {
			sleep = min(5*time.Second, max(0, deadline.Sub(v.now())))
		}
		l.Debug("cloud connection IAM propagation attempt", zap.Int("attempt", attempts), zap.String("aws_error_code", code), zap.Duration("sleep", sleep))
		if !IsAccessDenied(err) {
			if lastDenied != nil && retryCtx.Err() != nil && ctx.Err() == nil {
				return nil, lastDenied
			}
			return output, err
		}
		lastDenied = err
		if err := v.sleep(retryCtx, sleep); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, lastDenied
		}
	}
}

func awsConfigWithCredentials(base aws.Config, value *stsTypes.Credentials) (aws.Config, error) {
	if value == nil || value.AccessKeyId == nil || value.SecretAccessKey == nil || value.SessionToken == nil {
		return aws.Config{}, fmt.Errorf("assume role response did not include credentials")
	}
	result := base.Copy()
	result.Credentials = credentials.NewStaticCredentialsProvider(*value.AccessKeyId, *value.SecretAccessKey, *value.SessionToken)
	return result, nil
}

func matchesRole(actual, requested string) bool {
	actualARN, err := awsarn.Parse(actual)
	if err != nil {
		return false
	}
	requestedARN, err := awsarn.Parse(requested)
	if err != nil {
		return false
	}
	roleName := requestedARN.Resource[strings.LastIndex(requestedARN.Resource, "/")+1:]
	return actualARN.Partition == requestedARN.Partition && actualARN.Service == "sts" && actualARN.AccountID == requestedARN.AccountID && strings.HasPrefix(actualARN.Resource, "assumed-role/"+roleName+"/")
}
