package service

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	pkgappbundle "github.com/nuonco/nuon/pkg/appbundle"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	appbundles "github.com/nuonco/nuon/services/ctl-api/internal/app/appbundles"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks/cloudformation"
)

// marketplacePhoneHomeTokenTimeout matches the regular phone-home token: a deployed
// stack can be updated or deleted years after it was launched.
const marketplacePhoneHomeTokenTimeout = time.Hour * 24 * 365 * 10

type CreateInstallAWSMarketplaceDeploymentParametersRequest struct {
	AgreementID string `json:"agreement_id,omitempty"`
}

// AWSMarketplaceDeploymentParameters is the secret AWS Marketplace stores in the buyer
// account and passes to the install stack as NuonInstallSecretArn.
type AWSMarketplaceDeploymentParameters struct {
	InstallID      string            `json:"install_id"`
	RunnerID       string            `json:"runner_id"`
	PhoneHomeID    string            `json:"phone_home_id"`
	Region         string            `json:"region"`
	PhoneHomeToken string            `json:"phone_home_token"`
	AgreementID    string            `json:"agreement_id,omitempty"`
	StackInputs    map[string]string `json:"stack_inputs,omitempty"`
}

func (p AWSMarketplaceDeploymentParameters) MarshalJSON() ([]byte, error) {
	m := map[string]any{
		"install_id":       p.InstallID,
		"runner_id":        p.RunnerID,
		"phone_home_id":    p.PhoneHomeID,
		"region":           p.Region,
		"phone_home_token": p.PhoneHomeToken,
	}
	if p.AgreementID != "" {
		m["agreement_id"] = p.AgreementID
	}
	if len(p.StackInputs) > 0 {
		m["stack_inputs"] = p.StackInputs
		for name, val := range p.StackInputs {
			m[cloudformation.MarketplaceInputSecretKey(name)] = val
		}
	}
	return json.Marshal(m)
}

// @ID						CreateInstallAWSMarketplaceDeploymentParameters
// @Summary				create the AWS Marketplace deployment parameters for an install
// @Description			Returns the values AWS Marketplace stores in the buyer's deployment parameter secret, including a phone home token for the install's latest stack version. Calling it again returns the same token while it is valid.
// @Param					install_id	path	string	true	"install ID"
// @Tags					installs
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				201	{object}	AWSMarketplaceDeploymentParameters
// @Router					/v1/installs/{install_id}/aws-marketplace-deployment-parameters [post]
func (s *service) CreateInstallAWSMarketplaceDeploymentParameters(ctx *gin.Context) {
	var req CreateInstallAWSMarketplaceDeploymentParametersRequest
	if ctx.Request != nil && ctx.Request.ContentLength > 0 {
		if err := ctx.ShouldBindJSON(&req); err != nil {
			ctx.Error(stderr.NewInvalidRequest(err))
			return
		}
	}

	install, err := s.getInstall(ctx, ctx.Param("install_id"))
	if err != nil {
		ctx.Error(err)
		return
	}
	if err := s.helpers.RequireAWSMarketplace(ctx, install.OrgID); err != nil {
		ctx.Error(err)
		return
	}
	params, err := s.buildMarketplaceDeploymentParameters(ctx, install, req.AgreementID)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusCreated, params)
}

func (s *service) buildMarketplaceDeploymentParameters(ctx *gin.Context, install *app.Install, agreementID string) (*AWSMarketplaceDeploymentParameters, error) {
	if install.AWSAccount == nil || install.AWSAccount.Region == "" {
		return nil, stderr.ErrUser{
			Err:         fmt.Errorf("install %s has no AWS region", install.ID),
			Description: "AWS Marketplace installs need the region they were registered for",
		}
	}

	var runners []app.Runner
	if err := s.db.WithContext(ctx).
		Joins("JOIN runner_groups ON runner_groups.id = runners.runner_group_id").
		Where("runner_groups.owner_id = ? AND runner_groups.owner_type = ? AND runner_groups.deleted_at = 0", install.ID, "installs").
		Where("runners.org_id = ?", install.OrgID).
		Order("runners.created_at desc").
		Limit(1).
		Find(&runners).Error; err != nil {
		return nil, fmt.Errorf("unable to get install runner: %w", err)
	}
	if len(runners) == 0 {
		return nil, stderr.ErrUser{
			Err:         fmt.Errorf("install %s has no runner", install.ID),
			Description: "install has no runner yet",
		}
	}

	var versions []app.InstallStackVersion
	if err := s.db.WithContext(ctx).
		Where(app.InstallStackVersion{InstallID: install.ID}).
		Order("created_at desc").
		Limit(1).
		Find(&versions).Error; err != nil {
		return nil, fmt.Errorf("unable to get install stack version: %w", err)
	}
	if len(versions) == 0 || versions[0].PhoneHomeID == "" {
		return nil, stderr.ErrUser{
			Err:         fmt.Errorf("install %s has no stack version", install.ID),
			Description: "install has no stack version yet",
		}
	}
	version := versions[0]

	token, err := s.acctClient.IssuePhoneHomeToken(ctx, version.ID, marketplacePhoneHomeTokenTimeout)
	if err != nil {
		return nil, fmt.Errorf("unable to issue phone home token: %w", err)
	}

	stackInputs, err := s.loadMarketplaceStackInputs(ctx, install, version.AppConfigID)
	if err != nil {
		return nil, fmt.Errorf("unable to resolve marketplace stack inputs: %w", err)
	}

	agreementID = strings.TrimSpace(agreementID)
	if agreementID == "" && install.Labels != nil {
		if v := install.Labels[app.InstallLabelAgreementID]; v != "" {
			agreementID = v
		} else if v := install.Labels[app.InstallLabelLegacyAgreementKey]; v != "" {
			agreementID = v
		}
	}

	return &AWSMarketplaceDeploymentParameters{
		InstallID:      install.ID,
		RunnerID:       runners[0].ID,
		PhoneHomeID:    version.PhoneHomeID,
		Region:         install.AWSAccount.Region,
		PhoneHomeToken: token.Token,
		AgreementID:    agreementID,
		StackInputs:    stackInputs,
	}, nil
}

func (s *service) loadMarketplaceStackInputs(ctx *gin.Context, install *app.Install, versionAppConfigID string) (map[string]string, error) {
	appConfigID := versionAppConfigID
	if appConfigID == "" {
		appConfigID = install.AppConfigID
	}
	if appConfigID == "" {
		return nil, nil
	}

	cfg, err := s.appsHelpers.GetAppBundleAppConfig(ctx, install.OrgID, install.AppID, appConfigID)
	if err != nil {
		return nil, err
	}
	referenced, err := appbundles.StackReferencedInputs(ctx, s.db, cfg)
	if err != nil || len(referenced) == 0 {
		return nil, err
	}

	var currentValues map[string]*string
	installInputs, err := s.getInstallInputs(ctx, install.ID)
	if err != nil {
		return nil, err
	}
	if len(installInputs) > 0 {
		currentValues = installInputs[0].Values
	}

	var mp app.AppAWSMarketplaceConfig
	if err := s.db.WithContext(ctx).
		Where(app.AppAWSMarketplaceConfig{AppConfigID: appConfigID}).
		Limit(1).
		Find(&mp).Error; err != nil {
		return nil, fmt.Errorf("unable to load aws marketplace config: %w", err)
	}
	out, err := marketplaceStackInputValues(referenced, currentValues, mp.StackInputDefaults, install.ID)
	if err != nil {
		return nil, err
	}
	policyInputs, err := appbundles.PolicyReferencedInputs(ctx, s.db, cfg)
	if err != nil {
		return nil, err
	}
	if err := checkMarketplacePolicyInputs(policyInputs, out); err != nil {
		return nil, err
	}
	return out, nil
}

func marketplaceStackInputValues(referenced []pkgappbundle.InputSpec, values map[string]*string, defaults map[string]string, installID string) (map[string]string, error) {
	out := make(map[string]string, len(referenced))
	for _, spec := range referenced {
		val := spec.Default
		if v, ok := values[spec.Name]; ok && v != nil {
			val = *v
		}
		if def, ok := defaults[spec.Name]; ok && val == "" {
			rendered, err := appbundles.RenderStackInputDefault(def, installID)
			if err != nil {
				return nil, fmt.Errorf("unable to render stack input default %s: %w", spec.Name, err)
			}
			val = rendered
		}
		out[spec.Name] = val
	}
	return out, nil
}

// checkMarketplacePolicyInputs refuses characters that would widen an IAM policy the value
// is written into, such as a * that matches every name.
func checkMarketplacePolicyInputs(policyInputs []pkgappbundle.InputSpec, values map[string]string) error {
	for _, in := range policyInputs {
		if strings.ContainsAny(values[in.Name], "*?${}\"\\") {
			err := marketplacePolicyInputError{name: in.Name}
			return stderr.ErrUser{Err: err, Description: err.Error()}
		}
	}
	return nil
}

type marketplacePolicyInputError struct{ name string }

func (e marketplacePolicyInputError) Error() string {
	return fmt.Sprintf("%s cannot contain *, ?, $, {, }, quotes or backslashes.", e.name)
}
