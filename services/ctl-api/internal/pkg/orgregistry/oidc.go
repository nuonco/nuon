package orgregistry

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/aws/credentials"
	ecrauthorization "github.com/nuonco/nuon/pkg/aws/ecr-authorization"
	"github.com/nuonco/nuon/pkg/aws/ecr/sessionpolicy"
	"github.com/nuonco/nuon/pkg/azure/acr"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	cloudconnections "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/oidcissuer"
)

// imageConnection returns the verified image connection assigned to this
// repository. A nil connection means OIDC is not set up for it.
func (c *Client) imageConnection(ctx context.Context, orgID, repositoryURI string) (*app.CloudConnection, error) {
	if c.db == nil || orgID == "" {
		return nil, nil
	}
	var mappings []app.ImageRepository
	if err := c.db.WithContext(ctx).Where(app.ImageRepository{OrgID: orgID}).Find(&mappings).Error; err != nil {
		return nil, fmt.Errorf("unable to list image repositories for org %s: %w", orgID, err)
	}

	var match *app.ImageRepository
	for i := range mappings {
		if !coversRepository(mappings[i].ImageURLPrefix, repositoryURI) {
			continue
		}
		if match == nil || len(mappings[i].ImageURLPrefix) > len(match.ImageURLPrefix) {
			match = &mappings[i]
		}
	}
	if match == nil || match.CloudConnectionID == "" {
		return nil, nil
	}

	var connection app.CloudConnection
	err := c.db.WithContext(ctx).Where(app.CloudConnection{
		ID:     match.CloudConnectionID,
		OrgID:  orgID,
		Status: app.CloudConnectionStatusVerified,
	}).First(&connection).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("image repository connection %s is not verified", match.CloudConnectionID)
		}
		return nil, fmt.Errorf("unable to get image connection %s: %w", match.CloudConnectionID, err)
	}
	switch connection.Preset {
	case app.CloudConnectionPresetECR, app.CloudConnectionPresetGAR, app.CloudConnectionPresetACR:
		return &connection, nil
	default:
		return nil, fmt.Errorf("image connection %s cannot mint registry credentials", connection.ID)
	}
}

func coversRepository(prefix, uri string) bool {
	prefix = strings.Trim(strings.TrimPrefix(strings.ToLower(prefix), "https://"), "/")
	uri = strings.Trim(strings.TrimPrefix(strings.ToLower(uri), "https://"), "/")
	if prefix == "" {
		return false
	}
	return uri == prefix || strings.HasPrefix(uri, prefix+"/")
}

func (c *Client) mintOIDC(ctx context.Context, connection *app.CloudConnection, repo *app.AppRepository, repository string, push bool) (*Credential, error) {
	issuer, _, err := cloudconnections.IssuerFromConfig(c.cfg)
	if err != nil {
		return nil, err
	}
	if issuer == nil {
		return nil, fmt.Errorf("cloud connection OIDC issuer is unavailable")
	}

	switch connection.Preset {
	case app.CloudConnectionPresetECR:
		return c.mintECROIDC(ctx, issuer, connection, repo, push)
	case app.CloudConnectionPresetGAR:
		return c.mintGAROIDC(ctx, issuer, connection)
	case app.CloudConnectionPresetACR:
		return c.mintACROIDC(ctx, issuer, connection, repository, push)
	default:
		return nil, fmt.Errorf("image connection %s cannot mint registry credentials", connection.ID)
	}
}

func (c *Client) mintECROIDC(ctx context.Context, issuer *oidcissuer.Issuer, connection *app.CloudConnection, repo *app.AppRepository, push bool) (*Credential, error) {
	repositoryARN, err := sessionpolicy.RepositoryARN(repo.RepositoryURI)
	if err != nil {
		return nil, fmt.Errorf("unable to build ecr repository arn: %w", err)
	}
	policy, err := sessionpolicy.Document(repositoryARN, push)
	if err != nil {
		return nil, err
	}

	token, err := issuer.Mint(ctx, cloudconnections.Subject(connection), "sts.amazonaws.com", 15*time.Minute)
	if err != nil {
		return nil, fmt.Errorf("mint registry OIDC token: %w", err)
	}

	region := connection.DefaultRegion
	if repo.Region != "" {
		region = repo.Region
	}
	awsCfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}
	output, err := sts.NewFromConfig(awsCfg).AssumeRoleWithWebIdentity(ctx, &sts.AssumeRoleWithWebIdentityInput{
		RoleArn:          &connection.Principal,
		RoleSessionName:  aws.String(registrySessionName(connection.OrgID)),
		WebIdentityToken: &token,
		DurationSeconds:  aws.Int32(900),
		Policy:           &policy,
	})
	if err != nil {
		return nil, fmt.Errorf("assume image connection role: %w", err)
	}
	value := output.Credentials
	if value == nil || value.AccessKeyId == nil || value.SecretAccessKey == nil || value.SessionToken == nil {
		return nil, fmt.Errorf("assume role response did not include credentials")
	}

	authorizer, err := ecrauthorization.New(c.v, ecrauthorization.WithCredentials(&credentials.Config{
		Region: region,
		Static: &credentials.StaticCredentials{
			AccessKeyID:     *value.AccessKeyId,
			SecretAccessKey: *value.SecretAccessKey,
			SessionToken:    *value.SessionToken,
		},
	}))
	if err != nil {
		return nil, fmt.Errorf("unable to create ecr authorizer: %w", err)
	}
	auth, err := authorizer.GetAuthorization(ctx)
	if err != nil {
		return nil, fmt.Errorf("unable to get ecr authorization: %w", err)
	}
	return &Credential{Username: auth.Username, Password: auth.RegistryToken}, nil
}

func (c *Client) mintGAROIDC(ctx context.Context, issuer *oidcissuer.Issuer, connection *app.CloudConnection) (*Credential, error) {
	source, err := cloudconnections.GARTokenSource(ctx, issuer, connection, cloudconnections.Subject(connection))
	if err != nil {
		return nil, err
	}
	token, err := source.Token()
	if err != nil {
		return nil, fmt.Errorf("unable to get GAR access token: %w", err)
	}
	return &Credential{Username: garUsername, Password: token.AccessToken}, nil
}

func (c *Client) mintACROIDC(ctx context.Context, issuer *oidcissuer.Issuer, connection *app.CloudConnection, repository string, push bool) (*Credential, error) {
	credential, err := cloudconnections.ACRCredential(issuer, connection, cloudconnections.Subject(connection))
	if err != nil {
		return nil, err
	}
	loginServer := connection.AzureRegistryLoginServer
	refreshToken, err := acr.GetRepositoryTokenWithCredential(ctx, credential, connection.AzureTenantID, loginServer)
	if err != nil {
		return nil, fmt.Errorf("unable to get ACR repository token: %w", err)
	}
	actions := "pull"
	if push {
		actions = "pull,push"
	}
	token, err := acr.AccessToken(ctx, loginServer, "repository:"+repository+":"+actions, refreshToken)
	if err != nil {
		return nil, fmt.Errorf("unable to scope ACR access token: %w", err)
	}
	return &Credential{Username: acr.DefaultACRUsername, Password: token}, nil
}

func registrySessionName(orgID string) string {
	name := "nuon-registry-" + orgID
	if len(name) > 64 {
		return name[:64]
	}
	return name
}
