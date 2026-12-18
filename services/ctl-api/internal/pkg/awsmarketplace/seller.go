package awsmarketplace

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/marketplaceagreement"
	agreementtypes "github.com/aws/aws-sdk-go-v2/service/marketplaceagreement/types"
	"github.com/aws/aws-sdk-go-v2/service/marketplacedeployment"
	deploymenttypes "github.com/aws/aws-sdk-go-v2/service/marketplacedeployment/types"
	"github.com/aws/aws-sdk-go-v2/service/marketplacemetering"
	meteringtypes "github.com/aws/aws-sdk-go-v2/service/marketplacemetering/types"
)

const (
	Catalog                 = "AWSMarketplace"
	Region                  = "us-east-1"
	DeploymentParameterName = "NuonInstallSecretArn"
	AgreementStatusActive   = "ACTIVE"
	SaaSProductResourceType = "SaaSProduct"
)

// AWS Marketplace keeps one deployment parameter per buyer and product, and
// a secret that never expires is the only way to keep it for the agreement's life.
var DeploymentParameterExpiry = time.Date(2099, 12, 31, 0, 0, 0, 0, time.UTC)

var (
	ErrRegistrationToken = errors.New("aws marketplace registration token is invalid or expired")
	ErrAgreementRejected = errors.New("aws marketplace agreement does not match this subscription")
	ErrAgreementEnded    = errors.New("aws marketplace agreement has ended")
	ErrSetupIncomplete   = errors.New("aws marketplace quick launch permissions step is not finished")
)

// RENEWED and REPLACED also end an agreement, but the buyer continues on a new one.
var EndedStatuses = []string{"CANCELLED", "EXPIRED", "TERMINATED"}

func IsEndedStatus(status string) bool {
	return slices.Contains(EndedStatuses, strings.ToUpper(status))
}

type Customer struct {
	AccountID   string
	LicenseArn  string
	ProductCode string
}

type Agreement struct {
	ID                string
	Status            string
	AcceptorAccountID string
	ResourceIDs       []string
}

func (a *Agreement) Active() bool {
	return a != nil && a.Status == AgreementStatusActive
}

func (a *Agreement) HasResource(id string) bool {
	return a != nil && slices.Contains(a.ResourceIDs, id)
}

type Seller interface {
	ResolveCustomer(ctx context.Context, registrationToken string) (*Customer, error)
	DescribeAgreement(ctx context.Context, agreementID string) (*Agreement, error)
	ActiveAgreementIDs(ctx context.Context, productID, accountID string) ([]string, error)
	PutDeploymentParameter(ctx context.Context, productID, agreementID, secret string, expires time.Time) error
}

func NewSeller(cfg aws.Config) Seller {
	cfg = cfg.Copy()
	cfg.Region = Region
	return &seller{
		agreements: marketplaceagreement.NewFromConfig(cfg),
		deployment: marketplacedeployment.NewFromConfig(cfg),
		metering:   marketplacemetering.NewFromConfig(cfg),
	}
}

type seller struct {
	agreements *marketplaceagreement.Client
	deployment *marketplacedeployment.Client
	metering   *marketplacemetering.Client
}

func (s *seller) ResolveCustomer(ctx context.Context, registrationToken string) (*Customer, error) {
	out, err := s.metering.ResolveCustomer(ctx, &marketplacemetering.ResolveCustomerInput{
		RegistrationToken: aws.String(registrationToken),
	})
	if err != nil {
		var invalid *meteringtypes.InvalidTokenException
		var expired *meteringtypes.ExpiredTokenException
		if errors.As(err, &invalid) || errors.As(err, &expired) {
			return nil, fmt.Errorf("%w: %w", ErrRegistrationToken, err)
		}
		return nil, fmt.Errorf("resolve customer: %w", err)
	}
	return &Customer{
		AccountID:   aws.ToString(out.CustomerAWSAccountId),
		LicenseArn:  aws.ToString(out.LicenseArn),
		ProductCode: aws.ToString(out.ProductCode),
	}, nil
}

func (s *seller) DescribeAgreement(ctx context.Context, agreementID string) (*Agreement, error) {
	out, err := s.agreements.DescribeAgreement(ctx, &marketplaceagreement.DescribeAgreementInput{
		AgreementId: aws.String(agreementID),
	})
	if err != nil {
		var notFound *agreementtypes.ResourceNotFoundException
		var invalid *agreementtypes.ValidationException
		var denied *agreementtypes.AccessDeniedException
		if errors.As(err, &notFound) || errors.As(err, &invalid) || errors.As(err, &denied) {
			return nil, fmt.Errorf("%w: %w", ErrAgreementRejected, err)
		}
		return nil, fmt.Errorf("describe agreement: %w", err)
	}
	agreement := &Agreement{
		ID:     aws.ToString(out.AgreementId),
		Status: string(out.Status),
	}
	if out.Acceptor != nil {
		agreement.AcceptorAccountID = aws.ToString(out.Acceptor.AccountId)
	}
	if out.ProposalSummary != nil {
		for _, r := range out.ProposalSummary.Resources {
			agreement.ResourceIDs = append(agreement.ResourceIDs, aws.ToString(r.Id))
		}
	}
	return agreement, nil
}

func (s *seller) ActiveAgreementIDs(ctx context.Context, productID, accountID string) ([]string, error) {
	input := &marketplaceagreement.SearchAgreementsInput{
		Catalog: aws.String(Catalog),
		Filters: []agreementtypes.Filter{
			{Name: aws.String("PartyType"), Values: []string{"Proposer"}},
			{Name: aws.String("AgreementType"), Values: []string{"PurchaseAgreement"}},
			{Name: aws.String("ResourceIdentifier"), Values: []string{productID}},
			{Name: aws.String("AcceptorAccountId"), Values: []string{accountID}},
		},
	}
	var ids []string
	paginator := marketplaceagreement.NewSearchAgreementsPaginator(s.agreements, input)
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("search agreements: %w", err)
		}
		for _, summary := range page.AgreementViewSummaries {
			if string(summary.Status) == AgreementStatusActive {
				ids = append(ids, aws.ToString(summary.AgreementId))
			}
		}
	}
	return ids, nil
}

func (s *seller) PutDeploymentParameter(ctx context.Context, productID, agreementID, secret string, expires time.Time) error {
	_, err := s.deployment.PutDeploymentParameter(ctx, &marketplacedeployment.PutDeploymentParameterInput{
		Catalog:     aws.String(Catalog),
		ProductId:   aws.String(productID),
		AgreementId: aws.String(agreementID),
		DeploymentParameter: &deploymenttypes.DeploymentParameterInput{
			Name:         aws.String(DeploymentParameterName),
			SecretString: aws.String(secret),
		},
		ExpirationDate: aws.Time(expires),
	})
	if err != nil {
		var conflict *deploymenttypes.ConflictException
		if errors.As(err, &conflict) {
			return fmt.Errorf("%w: %w", ErrSetupIncomplete, err)
		}
		return fmt.Errorf("put deployment parameter: %w", err)
	}
	return nil
}

// VerifySubscription confirms the agreement belongs to the account that holds
// the registration token, covers the product, and is active.
func VerifySubscription(agreement *Agreement, accountID, productID string) error {
	if agreement == nil || accountID == "" || agreement.AcceptorAccountID != accountID || !agreement.HasResource(productID) {
		return ErrAgreementRejected
	}
	if IsEndedStatus(agreement.Status) {
		return fmt.Errorf("%w: %w", ErrAgreementRejected, ErrAgreementEnded)
	}
	if !agreement.Active() {
		return ErrAgreementRejected
	}
	return nil
}

func AgreementSuffix(agreementID string) string {
	parts := strings.Split(agreementID, "-")
	last := parts[len(parts)-1]
	if len(last) > 8 {
		last = last[len(last)-8:]
	}
	return strings.ToLower(last)
}

func InstallName(accountID, agreementID string) string {
	return "mp-" + accountID + "-" + AgreementSuffix(agreementID)
}

// Marketplace fixes the default stack name per listing, so a second agreement
// in the same account collides unless the buyer renames the stack.
func StackName(agreementID string) string {
	return "nuon-install-" + AgreementSuffix(agreementID)
}

func SubscribeURL(productID string) string {
	return "https://aws.amazon.com/marketplace/procurement?" + url.Values{"productId": {productID}}.Encode()
}

func StackConsoleURL(region, stackName string) string {
	return "https://" + region + ".console.aws.amazon.com/cloudformation/home?region=" + region + "#/stacks?" + url.Values{"filteringText": {stackName}}.Encode()
}

func LaunchURL(productID, agreementID string) string {
	return "https://us-east-1.console.aws.amazon.com/marketplace/subscriptions/" + url.PathEscape(productID) + "/launch?" + url.Values{"agreementId": {agreementID}}.Encode()
}
