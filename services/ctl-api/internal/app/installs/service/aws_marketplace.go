package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	appbundles "github.com/nuonco/nuon/services/ctl-api/internal/app/appbundles"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

const marketplaceStackNameInput = "stack_name"

type AWSMarketplaceEnrollmentStatus string

const (
	AWSMarketplaceEnrollmentStatusReady           AWSMarketplaceEnrollmentStatus = "ready"
	AWSMarketplaceEnrollmentStatusPending         AWSMarketplaceEnrollmentStatus = "pending"
	AWSMarketplaceEnrollmentStatusSetupIncomplete AWSMarketplaceEnrollmentStatus = "setup_incomplete"
	AWSMarketplaceEnrollmentStatusAddonRequired   AWSMarketplaceEnrollmentStatus = "addon_required"
	AWSMarketplaceEnrollmentStatusRegionRequired  AWSMarketplaceEnrollmentStatus = "region_required"
	AWSMarketplaceEnrollmentStatusEnded           AWSMarketplaceEnrollmentStatus = "ended"
)

// AWSMarketplaceEnrollment reports how far a Marketplace subscription got
// through setup. pending means the install is still creating its runner and
// stack version; call enroll again to finish sharing the launch values.
type AWSMarketplaceEnrollment struct {
	Status      AWSMarketplaceEnrollmentStatus `json:"status"`
	InstallID   string                         `json:"install_id,omitempty"`
	AccountID   string                         `json:"account_id"`
	AgreementID string                         `json:"agreement_id"`
	ProductID   string                         `json:"product_id"`
	Region      string                         `json:"region,omitempty"`
	StackName   string                         `json:"stack_name"`
	LaunchURL   string                         `json:"launch_url"`

	// Inputs and Regions are what to ask the buyer for while status is region_required.
	Inputs  []AWSMarketplaceInput  `json:"inputs,omitempty"`
	Regions []AWSMarketplaceRegion `json:"regions,omitempty"`
	// AddOnURL is where the buyer subscribes to the container add-on while status is addon_required.
	AddOnURL string `json:"add_on_url,omitempty"`
	// StackURL is where the buyer deletes the stack while status is ended.
	StackURL string `json:"stack_url,omitempty"`
}

type AWSMarketplaceRegion struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type marketplaceSubscription struct {
	cfg         *app.AppAWSMarketplaceConfig
	seller      awsmarketplace.Seller
	accountID   string
	licenseARN  string
	agreementID string
	productID   string
}

func (m *marketplaceSubscription) enrollment(status AWSMarketplaceEnrollmentStatus) *AWSMarketplaceEnrollment {
	return &AWSMarketplaceEnrollment{
		Status:      status,
		AccountID:   m.accountID,
		AgreementID: m.agreementID,
		ProductID:   m.productID,
		StackName:   awsmarketplace.StackName(m.agreementID),
		LaunchURL:   awsmarketplace.LaunchURL(m.productID, m.agreementID),
	}
}

func marketplaceUserError(err error) error {
	switch {
	case errors.Is(err, awsmarketplace.ErrRegistrationToken):
		return stderr.ErrUser{Err: err, Description: "the AWS Marketplace registration token is invalid or expired"}
	case errors.Is(err, awsmarketplace.ErrAgreementRejected):
		return stderr.ErrAuthorization{Err: err, Description: "the AWS Marketplace agreement does not belong to this account or is not active"}
	case errors.Is(err, errMarketplaceInstallOtherApp):
		return stderr.ErrConflict{Err: err, Description: "this AWS Marketplace agreement is already set up by another app"}
	}
	return err
}

var errMarketplaceInstallOtherApp = errors.New("the agreement's install belongs to another app")

// resolveMarketplaceSubscription trusts nothing in the request beyond the
// registration token: the token names the buyer account, and the seller's
// Agreement API confirms that account holds an active agreement for the product.
// An agreement that has ended returns the subscription together with ErrAgreementEnded.
func (s *service) resolveMarketplaceSubscription(ctx context.Context, candidates []*app.AppAWSMarketplaceConfig, token, agreementID, productID string) (*marketplaceSubscription, error) {
	if token == "" || agreementID == "" || productID == "" {
		return nil, stderr.ErrUser{
			Err:         fmt.Errorf("registration token, agreement ID, and product ID are required"),
			Description: "AWS Marketplace did not send a registration token, agreement ID, and product ID",
		}
	}
	var lastErr error = awsmarketplace.ErrRegistrationToken
	for _, cfg := range candidates {
		if cfg.SaaSProductID != productID {
			continue
		}
		seller, err := s.marketplaceSeller(ctx, cfg.OrgID, cfg.SellerCloudConnectionID)
		if err != nil {
			lastErr = err
			continue
		}
		customer, err := seller.ResolveCustomer(ctx, token)
		if err != nil {
			lastErr = err
			continue
		}
		agreement, err := seller.DescribeAgreement(ctx, agreementID)
		if err != nil {
			return nil, err
		}
		sub := &marketplaceSubscription{
			cfg:         cfg,
			seller:      seller,
			accountID:   customer.AccountID,
			licenseARN:  customer.LicenseArn,
			agreementID: agreementID,
			productID:   productID,
		}
		if err := awsmarketplace.VerifySubscription(agreement, customer.AccountID, productID); err != nil {
			if errors.Is(err, awsmarketplace.ErrAgreementEnded) {
				return sub, err
			}
			return nil, err
		}
		return sub, nil
	}
	return nil, lastErr
}

func (s *service) marketplaceAddonSubscribed(ctx context.Context, sub *marketplaceSubscription) (bool, error) {
	if sub.cfg.ContainerProductID == "" {
		return true, nil
	}
	ids, err := sub.seller.ActiveAgreementIDs(ctx, sub.cfg.ContainerProductID, sub.accountID)
	if err != nil {
		return false, err
	}
	return len(ids) > 0, nil
}

func (s *service) existingMarketplaceInstall(ctx context.Context, sub *marketplaceSubscription) (*app.Install, error) {
	install, err := s.helpers.MarketplaceInstallByAgreement(ctx, sub.cfg.OrgID, sub.agreementID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("unable to look up install for agreement: %w", err)
	}
	if install.Labels[app.InstallLabelBuyerAccountID] != sub.accountID {
		return nil, fmt.Errorf("%w: agreement %s is mapped to another account", awsmarketplace.ErrAgreementRejected, sub.agreementID)
	}
	return install, nil
}

func (s *service) marketplaceAppInputs(ctx context.Context, appConfigID string) ([]app.AppInput, error) {
	var inputCfg app.AppInputConfig
	err := s.db.WithContext(ctx).
		Where(app.AppInputConfig{AppConfigID: appConfigID}).
		Preload("AppInputs").
		Order("created_at DESC").
		First(&inputCfg).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return inputCfg.AppInputs, nil
}

type marketplaceInputsRequiredError struct {
	names []string
}

func (e marketplaceInputsRequiredError) Error() string {
	return "Enter a value for " + strings.Join(e.names, ", ") + "."
}

func checkMarketplaceEnrollment(cfg *app.AppAWSMarketplaceConfig, appInputs []app.AppInput, region string, inputs map[string]*string) error {
	if !isMarketplaceRegion(region) {
		err := fmt.Errorf("region %q is not supported for AWS Marketplace installs", region)
		return stderr.ErrUser{Err: err, Description: err.Error() + ", use one of the regions returned while status is region_required"}
	}
	var unknown []string
	for name := range inputs {
		if !slices.ContainsFunc(appInputs, func(in app.AppInput) bool { return in.Name == name && isMarketplaceBuyerInput(cfg, in) }) {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	slices.Sort(unknown)
	err := fmt.Errorf("inputs not collected at AWS Marketplace setup: %s", strings.Join(unknown, ", "))
	return stderr.ErrUser{Err: err, Description: err.Error() + ". Send only non-sensitive inputs listed in buyer_inputs"}
}

func isMarketplaceBuyerInput(cfg *app.AppAWSMarketplaceConfig, in app.AppInput) bool {
	return !in.Sensitive && slices.Contains(cfg.BuyerInputs, in.Name)
}

func marketplaceMissingBuyerInputs(cfg *app.AppAWSMarketplaceConfig, appInputs []app.AppInput, values map[string]*string) error {
	var missing []string
	for _, in := range appInputs {
		if !in.Required || in.Sensitive || in.Source == app.AppInputSourceCustomer || !slices.Contains(cfg.BuyerInputs, in.Name) {
			continue
		}
		if v := values[in.Name]; v == nil || *v == "" {
			missing = append(missing, marketplaceInputLabel(in))
		}
	}
	if len(missing) == 0 {
		return nil
	}
	err := marketplaceInputsRequiredError{names: missing}
	return stderr.ErrUser{Err: err, Description: err.Error()}
}

func marketplaceInputLabel(in app.AppInput) string {
	if in.DisplayName != "" {
		return in.DisplayName
	}
	return in.Name
}

func (s *service) createMarketplaceInstall(ctx *gin.Context, sub *marketplaceSubscription, region string, inputs map[string]*string) (*app.Install, error) {
	appInputs, err := s.marketplaceAppInputs(ctx, sub.cfg.AppConfigID)
	if err != nil {
		return nil, fmt.Errorf("unable to load app inputs: %w", err)
	}
	if err := checkMarketplaceEnrollment(sub.cfg, appInputs, region, inputs); err != nil {
		return nil, err
	}
	merged := make(map[string]*string, len(inputs)+1)
	for k, v := range inputs {
		merged[k] = v
	}
	for _, in := range appInputs {
		if in.Name == marketplaceStackNameInput {
			stackName := awsmarketplace.StackName(sub.agreementID)
			merged[marketplaceStackNameInput] = &stackName
		}
	}
	for _, in := range appInputs {
		if in.Required && in.Source != app.AppInputSourceCustomer && in.Default != "" {
			if v, ok := merged[in.Name]; !ok || v == nil || *v == "" {
				def := in.Default
				merged[in.Name] = &def
			}
		}
	}
	if err := marketplaceMissingBuyerInputs(sub.cfg, appInputs, merged); err != nil {
		return nil, err
	}

	if err := s.checkMarketplaceInstallInputs(ctx, sub.cfg, merged); err != nil {
		return nil, err
	}

	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		return nil, err
	}
	var cfg app.AppConfig
	if err := s.db.WithContext(ctx).Select("id", "app_branch_id").Where(app.AppConfig{ID: sub.cfg.AppConfigID}).First(&cfg).Error; err != nil {
		return nil, fmt.Errorf("unable to load the app config of the aws marketplace config: %w", err)
	}
	params := &helpers.CreateInstallParams{
		AppBranchID: cfg.AppBranchID.ValueString(),
		Name:        awsmarketplace.InstallName(sub.accountID, sub.agreementID),
		AWSAccount: &helpers.CreateInstallAWSAccountParams{
			Region:    region,
			AccountID: sub.accountID,
		},
		Inputs: merged,
		InstallConfig: &helpers.CreateInstallConfigParams{
			ApprovalOption: app.InstallApprovalOptionApproveAll,
		},
		Labels:      helpers.MarketplaceInstallLabels(sub.agreementID, sub.accountID, awsmarketplace.AgreementStatusActive),
		SandboxMode: org.SandboxMode,

		AWSMarketplaceLicenseARN: sub.licenseARN,
	}
	install, err := s.helpers.CreateInstall(ctx, sub.cfg.AppID, params)
	if isUniqueViolation(err) {
		return s.existingMarketplaceInstall(ctx, sub)
	}
	if err != nil {
		return nil, fmt.Errorf("unable to create install: %w", err)
	}
	return install, nil
}

func (s *service) checkMarketplaceInstallInputs(ctx context.Context, mp *app.AppAWSMarketplaceConfig, inputs map[string]*string) error {
	return s.checkMarketplaceInstallInputsForConfig(ctx, mp.OrgID, mp.AppID, mp.AppConfigID, inputs)
}

func (s *service) checkMarketplaceInstallInputsForConfig(ctx context.Context, orgID, appID, appConfigID string, inputs map[string]*string) error {
	cfg, err := s.appsHelpers.GetAppBundleAppConfig(ctx, orgID, appID, appConfigID)
	if err != nil {
		return fmt.Errorf("unable to load app config: %w", err)
	}
	policyInputs, err := appbundles.PolicyReferencedInputs(ctx, s.db, cfg)
	if err != nil {
		return fmt.Errorf("unable to find inputs used in policies: %w", err)
	}
	values := make(map[string]string, len(inputs))
	for name, v := range inputs {
		if v != nil {
			values[name] = *v
		}
	}
	return checkMarketplacePolicyInputs(policyInputs, values)
}

// ensureMarketplaceProvisioned starts provisioning for an install whose first
// enrollment created it but failed before provisioning began.
func (s *service) ensureMarketplaceProvisioned(ctx context.Context, install *app.Install, stackOnly bool) error {
	var count int64
	if err := s.db.WithContext(ctx).
		Model(&app.Workflow{}).
		Where(app.Workflow{OwnerID: install.ID, OwnerType: "installs", Type: app.WorkflowTypeProvision}).
		Count(&count).Error; err != nil {
		return fmt.Errorf("unable to look up install provision: %w", err)
	}
	if count > 0 {
		return nil
	}
	if _, err := s.provisionNewInstall(ctx, install.ID, stackOnly, nil); err != nil {
		return fmt.Errorf("unable to provision install: %w", err)
	}
	return nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.Is(err, gorm.ErrDuplicatedKey) || errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// enrollMarketplaceSubscription maps an agreement to its install, creating it
// on first use, then shares the launch values with AWS Marketplace. It is safe
// to call repeatedly for the same agreement.
func (s *service) enrollMarketplaceSubscription(ctx *gin.Context, sub *marketplaceSubscription, region string, inputs map[string]*string) (*AWSMarketplaceEnrollment, error) {
	install, err := s.existingMarketplaceInstall(ctx, sub)
	if err != nil {
		return nil, err
	}
	if install == nil {
		ok, err := s.marketplaceAddonSubscribed(ctx, sub)
		if err != nil {
			return nil, fmt.Errorf("unable to check the container add-on subscription: %w", err)
		}
		if !ok {
			return sub.enrollment(AWSMarketplaceEnrollmentStatusAddonRequired), nil
		}
		if region == "" {
			return sub.enrollment(AWSMarketplaceEnrollmentStatusRegionRequired), nil
		}
		created, err := s.createMarketplaceInstall(ctx, sub, region, inputs)
		if err != nil {
			return nil, err
		}
		if created == nil {
			return nil, fmt.Errorf("install for agreement %s was not found after a concurrent create", sub.agreementID)
		}
		install, err = s.helpers.MarketplaceInstallByAgreement(ctx, sub.cfg.OrgID, sub.agreementID)
		if err != nil {
			return nil, fmt.Errorf("unable to reload install: %w", err)
		}
	}
	if install.AppID != sub.cfg.AppID {
		return nil, errMarketplaceInstallOtherApp
	}
	if err := s.ensureMarketplaceProvisioned(ctx, install, len(sub.cfg.LaunchInputs) > 0); err != nil {
		return nil, err
	}
	return s.shareMarketplaceParameters(ctx, sub, install)
}

func (s *service) shareMarketplaceParameters(ctx *gin.Context, sub *marketplaceSubscription, install *app.Install) (*AWSMarketplaceEnrollment, error) {
	out := sub.enrollment(AWSMarketplaceEnrollmentStatusPending)
	out.InstallID = install.ID
	if install.AWSAccount != nil {
		out.Region = install.AWSAccount.Region
	}
	if err := s.helpers.EnsureMarketplaceAgreementCheck(ctx, install.ID); err != nil {
		return nil, err
	}
	if err := s.helpers.RecordMarketplaceLicenseARN(ctx, install, sub.licenseARN); err != nil {
		return nil, err
	}

	params, err := s.buildMarketplaceDeploymentParameters(ctx, install, sub.agreementID)
	if err != nil {
		var userErr stderr.ErrUser
		if errors.As(err, &userErr) {
			return out, nil
		}
		return nil, err
	}
	secret, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	err = sub.seller.PutDeploymentParameter(ctx, sub.productID, sub.agreementID, string(secret), awsmarketplace.DeploymentParameterExpiry)
	if errors.Is(err, awsmarketplace.ErrSetupIncomplete) {
		out.Status = AWSMarketplaceEnrollmentStatusSetupIncomplete
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if helpers.MarketplaceAgreementEnded(install) {
		if err := s.helpers.ReactivateMarketplaceInstall(ctx, install, sub.agreementID, awsmarketplace.AgreementStatusActive); err != nil {
			return nil, err
		}
	} else if !strings.EqualFold(install.Labels[app.InstallLabelAgreementStatus], awsmarketplace.AgreementStatusActive) {
		if err := s.helpers.SetMarketplaceAgreementStatus(ctx, install, awsmarketplace.AgreementStatusActive); err != nil {
			return nil, err
		}
	}
	out.Status = AWSMarketplaceEnrollmentStatusReady
	return out, nil
}
