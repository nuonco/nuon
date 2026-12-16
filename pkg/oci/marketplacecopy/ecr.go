package marketplacecopy

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/google/go-containerregistry/pkg/authn"
)

const (
	// Registry hosts every AWS Marketplace container product's repositories.
	Registry       = "709825985650.dkr.ecr.us-east-1.amazonaws.com"
	RegistryRegion = "us-east-1"
)

// ECRAuthenticator exchanges AWS credentials for an ECR registry login. The
// caller's config must be for RegistryRegion to reach the Marketplace registry.
func ECRAuthenticator(ctx context.Context, cfg aws.Config) (authn.Authenticator, error) {
	out, err := ecr.NewFromConfig(cfg).GetAuthorizationToken(ctx, &ecr.GetAuthorizationTokenInput{})
	if err != nil {
		return nil, fmt.Errorf("unable to get ECR authorization token: %w", err)
	}
	if len(out.AuthorizationData) == 0 || out.AuthorizationData[0].AuthorizationToken == nil {
		return nil, fmt.Errorf("ECR returned no authorization token")
	}
	return decodeECRToken(*out.AuthorizationData[0].AuthorizationToken)
}

func decodeECRToken(token string) (authn.Authenticator, error) {
	raw, err := base64.StdEncoding.DecodeString(token)
	if err != nil {
		return nil, fmt.Errorf("unable to decode ECR authorization token: %w", err)
	}
	user, pass, ok := strings.Cut(string(raw), ":")
	if !ok || user == "" || pass == "" {
		return nil, fmt.Errorf("ECR authorization token is malformed")
	}
	return &authn.Basic{Username: user, Password: pass}, nil
}
