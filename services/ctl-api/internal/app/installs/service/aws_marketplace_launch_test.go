package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

const (
	launchTestAccount   = "111122223333"
	launchTestAgreement = "agmt-acme"
	launchTestToken     = "registration-token-acme"
)

type fakeMarketplaceSeller struct {
	product string
	addOns  []string
	status  string
}

func (f *fakeMarketplaceSeller) ResolveCustomer(_ context.Context, token string) (*awsmarketplace.Customer, error) {
	if token != launchTestToken {
		return nil, awsmarketplace.ErrRegistrationToken
	}
	return &awsmarketplace.Customer{AccountID: launchTestAccount}, nil
}

func (f *fakeMarketplaceSeller) DescribeAgreement(_ context.Context, id string) (*awsmarketplace.Agreement, error) {
	status := f.status
	if status == "" {
		status = awsmarketplace.AgreementStatusActive
	}
	return &awsmarketplace.Agreement{
		ID: id, Status: status, AcceptorAccountID: launchTestAccount, ResourceIDs: []string{f.product},
	}, nil
}

func (f *fakeMarketplaceSeller) ActiveAgreementIDs(context.Context, string, string) ([]string, error) {
	return f.addOns, nil
}

func (f *fakeMarketplaceSeller) PutDeploymentParameter(context.Context, string, string, string, time.Time) error {
	return nil
}

// launchProduct is per org, because the pages look a product up across orgs.
func (s *InstallsServiceTestSuite) launchProduct() string { return "prod-" + s.testOrg.ID }

func (s *InstallsServiceTestSuite) fakeSeller(seller *fakeMarketplaceSeller) {
	seller.product = s.launchProduct()
	prev := s.installsService.marketplaceSeller
	s.installsService.marketplaceSeller = func(context.Context, string, string) (awsmarketplace.Seller, error) { return seller, nil }
	s.T().Cleanup(func() { s.installsService.marketplaceSeller = prev })
}

func (s *InstallsServiceTestSuite) sellApp(appID, appConfigID string, mutate func(*app.AppAWSMarketplaceConfig)) {
	mp := &app.AppAWSMarketplaceConfig{
		OrgID: s.testOrg.ID, AppID: appID, AppConfigID: appConfigID,
		SaaSProductID: s.launchProduct(), SellerCloudConnectionID: "cc-acme",
	}
	if mutate != nil {
		mutate(mp)
	}
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(mp).Error)
}

// marketplaceInstall seeds an install for the test agreement that asks for a secret and a plain launch input.
func (s *InstallsServiceTestSuite) marketplaceInstall() *app.Install {
	s.expectQueueCreation()
	install := s.createTestInstallWithActiveRunner()
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.Install{ID: install.ID}).
		Updates(app.Install{Labels: helpers.MarketplaceInstallLabels(launchTestAgreement, launchTestAccount, awsmarketplace.AgreementStatusActive)}).Error)
	install, err := s.installsService.getInstall(s.ctx, install.ID)
	require.NoError(s.T(), err)

	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.AppConfig{}).
		Where(app.AppConfig{ID: install.AppConfigID}).Update("state", "{}").Error)

	inputCfg, err := s.installsService.helpers.GetPinnedAppInputConfig(s.ctx, install.AppID, install.AppConfigID)
	require.NoError(s.T(), err)
	var group app.AppInputGroup
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Where(app.AppInputGroup{AppInputConfigID: inputCfg.ID}).First(&group).Error)
	for _, in := range []app.AppInput{
		{Name: "setup_token", DisplayName: "Setup token", Description: "One-time token", Sensitive: true, Default: "default-secret"},
		{Name: "client_id", DisplayName: "Client ID", Default: "acme"},
	} {
		in.AppInputConfigID, in.AppInputGroupID = inputCfg.ID, group.ID
		require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&in).Error)
	}
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&app.InstallInputs{
		InstallID: install.ID, AppInputConfigID: inputCfg.ID, Values: map[string]*string{},
	}).Error)
	stackOnly := "true"
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&app.Workflow{
		OwnerID: install.ID, OwnerType: "installs", Type: app.WorkflowTypeProvision,
		Metadata: map[string]*string{app.WorkflowMetadataKeyStackOnly: &stackOnly},
	}).Error)
	return install
}

func (s *InstallsServiceTestSuite) launch(appID string, inputs map[string]string) (*httptest.ResponseRecorder, AWSMarketplaceLaunch) {
	rr := s.makeRequest(http.MethodPost, "/v1/apps/"+appID+"/aws-marketplace/launch", LaunchAWSMarketplaceSubscriptionRequest{
		RegistrationToken: launchTestToken, AgreementID: launchTestAgreement, Inputs: inputs,
	})
	var out AWSMarketplaceLaunch
	if rr.Code == http.StatusOK {
		require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &out))
	}
	return rr, out
}

func (s *InstallsServiceTestSuite) countReprovisions(installID string) int64 {
	var n int64
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.Workflow{}).
		Where(app.Workflow{OwnerID: installID, Type: app.WorkflowTypeReprovision}).Count(&n).Error)
	return n
}

func (s *InstallsServiceTestSuite) TestLaunchAWSMarketplaceSubscription() {
	s.fakeSeller(&fakeMarketplaceSeller{})
	s.sellApp(s.testApp.ID, s.testAppConfig.ID, func(mp *app.AppAWSMarketplaceConfig) {
		mp.LaunchInputs = []string{"setup_token", "client_id"}
	})

	rr, out := s.launch(s.testApp.ID, nil)
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(s.T(), AWSMarketplaceLaunchStatusInstallNotFound, out.Status)
	require.Equal(s.T(), launchTestAccount, out.AccountID)

	install := s.marketplaceInstall()

	rr, out = s.launch(s.testApp.ID, nil)
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(s.T(), AWSMarketplaceLaunchStatusInputsRequired, out.Status)
	require.Equal(s.T(), install.ID, out.InstallID)
	require.ElementsMatch(s.T(), []AWSMarketplaceInput{
		{Name: "setup_token", Label: "Setup token", Description: "One-time token", Required: true, Sensitive: true},
		{Name: "client_id", Label: "Client ID", Required: true, Default: "acme"},
	}, out.Inputs)
	require.NotContains(s.T(), rr.Body.String(), "default-secret")
	require.EqualValues(s.T(), 0, s.countReprovisions(install.ID), "asking starts nothing")

	rr, _ = s.launch(s.testApp.ID, map[string]string{"setup_token": "s3cret-value"})
	require.Equal(s.T(), http.StatusBadRequest, rr.Code)
	require.Contains(s.T(), rr.Body.String(), "Client ID")
	require.NotContains(s.T(), rr.Body.String(), "s3cret-value")
	require.EqualValues(s.T(), 0, s.countReprovisions(install.ID))

	rr, out = s.launch(s.testApp.ID, map[string]string{"setup_token": "s3cret-value", "client_id": "acme-prod"})
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(s.T(), AWSMarketplaceLaunchStatusDeploying, out.Status)
	require.Len(s.T(), out.Steps, 3)
	require.Empty(s.T(), out.Inputs)
	require.NotContains(s.T(), rr.Body.String(), "s3cret-value")
	require.EqualValues(s.T(), 1, s.countReprovisions(install.ID))

	rr, out = s.launch(s.testApp.ID, map[string]string{"setup_token": "other", "client_id": "other"})
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(s.T(), AWSMarketplaceLaunchStatusDeploying, out.Status)
	require.EqualValues(s.T(), 1, s.countReprovisions(install.ID), "submitting again starts no second deploy")
	saved, err := s.installsService.getLatestInstallInputs(s.ctx, install.ID)
	require.NoError(s.T(), err)
	require.Equal(s.T(), "s3cret-value", *saved.Values["setup_token"], "a repeat does not overwrite the inputs")

	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.Workflow{}).
		Where(app.Workflow{OwnerID: install.ID, Type: app.WorkflowTypeReprovision}).
		Select("status").Updates(app.Workflow{Status: app.NewCompositeStatus(s.ctx, app.StatusError)}).Error)
	rr, out = s.launch(s.testApp.ID, nil)
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(s.T(), AWSMarketplaceLaunchStatusInputsRequired, out.Status, "a failed deploy asks again")
	require.EqualValues(s.T(), 1, s.countReprovisions(install.ID), "polling does not retry")

	rr, out = s.launch(s.testApp.ID, map[string]string{"setup_token": "fresh-secret", "client_id": "acme"})
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(s.T(), AWSMarketplaceLaunchStatusDeploying, out.Status)
	require.EqualValues(s.T(), 2, s.countReprovisions(install.ID))
}

func (s *InstallsServiceTestSuite) TestLaunchAWSMarketplaceSubscriptionRunnerDown() {
	s.fakeSeller(&fakeMarketplaceSeller{})
	s.sellApp(s.testApp.ID, s.testAppConfig.ID, func(mp *app.AppAWSMarketplaceConfig) {
		mp.LaunchInputs = []string{"setup_token"}
	})
	install := s.marketplaceInstall()
	setRunner := func(status app.RunnerStatus) {
		require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Exec(
			"UPDATE runners SET status = ? WHERE runner_group_id IN (SELECT id FROM runner_groups WHERE owner_id = ?)", status, install.ID).Error)
	}

	setRunner(app.RunnerStatusPending)
	rr, out := s.launch(s.testApp.ID, map[string]string{"setup_token": "early"})
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(s.T(), AWSMarketplaceLaunchStatusStackPending, out.Status)
	require.Len(s.T(), out.Steps, 3)
	require.EqualValues(s.T(), 0, s.countReprovisions(install.ID))

	setRunner(app.RunnerStatusError)
	rr, out = s.launch(s.testApp.ID, nil)
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(s.T(), AWSMarketplaceLaunchStatusFailed, out.Status)
	require.Equal(s.T(), AWSMarketplaceLaunchStepStatusFailed, out.Steps[0].Status)
}

func (s *InstallsServiceTestSuite) TestLaunchAWSMarketplaceSubscriptionRejects() {
	s.fakeSeller(&fakeMarketplaceSeller{})
	s.sellApp(s.testApp.ID, s.testAppConfig.ID, nil)
	install := s.marketplaceInstall()

	rr := s.makeRequest(http.MethodPost, "/v1/apps/"+s.testApp.ID+"/aws-marketplace/launch", LaunchAWSMarketplaceSubscriptionRequest{
		RegistrationToken: "forged", AgreementID: launchTestAgreement,
	})
	require.Equal(s.T(), http.StatusBadRequest, rr.Code)
	rr = s.makeRequest(http.MethodPost, "/v1/apps/"+s.testApp.ID+"/aws-marketplace/launch", LaunchAWSMarketplaceSubscriptionRequest{AgreementID: launchTestAgreement})
	require.Equal(s.T(), http.StatusBadRequest, rr.Code)

	sibling := s.deps.Seeder.CreateApp(s.ctx, s.T())
	siblingCfg := s.deps.Seeder.CreateAppConfig(s.ctx, s.T(), sibling.ID)
	s.sellApp(sibling.ID, siblingCfg.ID, nil)
	rr, out := s.launch(sibling.ID, nil)
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(s.T(), AWSMarketplaceLaunchStatusInstallNotFound, out.Status, "another app's install stays hidden")
	require.Empty(s.T(), out.InstallID)

	rr = s.makeRequest(http.MethodPost, "/v1/apps/"+sibling.ID+"/aws-marketplace/enroll", EnrollAWSMarketplaceSubscriptionRequest{
		RegistrationToken: launchTestToken, AgreementID: launchTestAgreement, Region: "us-east-1",
	})
	require.Equal(s.T(), http.StatusConflict, rr.Code, rr.Body.String())
	require.NotContains(s.T(), rr.Body.String(), install.ID, "enroll does not reveal another app's install")
	var installs int64
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.Install{}).Where(app.Install{AppID: sibling.ID}).Count(&installs).Error)
	require.Zero(s.T(), installs, "enroll creates no second install for the agreement")

	otherCtx := cctx.SetAccountContext(context.Background(), s.testAcc)
	otherOrg := s.deps.Seeder.CreateOrg(otherCtx, s.T())
	otherCtx = cctx.SetOrgContext(otherCtx, otherOrg)
	foreign := s.deps.Seeder.CreateApp(otherCtx, s.T())
	require.Equal(s.T(), otherOrg.ID, foreign.OrgID)
	rr, _ = s.launch(foreign.ID, nil)
	require.Contains(s.T(), []int{http.StatusForbidden, http.StatusNotFound}, rr.Code, rr.Body.String())
}

func (s *InstallsServiceTestSuite) TestEnrollAWSMarketplaceSubscriptionTellsWhatToAsk() {
	seller := &fakeMarketplaceSeller{}
	s.fakeSeller(seller)
	s.sellApp(s.testApp.ID, s.testAppConfig.ID, func(mp *app.AppAWSMarketplaceConfig) {
		mp.ContainerProductID = "prod-addon"
		mp.BuyerInputs = []string{"tenant", "hidden"}
	})
	var inputCfg app.AppInputConfig
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Where(app.AppInputConfig{AppConfigID: s.testAppConfig.ID}).First(&inputCfg).Error)
	var group app.AppInputGroup
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Where(app.AppInputGroup{AppInputConfigID: inputCfg.ID}).First(&group).Error)
	for _, in := range []app.AppInput{{Name: "tenant", DisplayName: "Tenant", Required: true}, {Name: "hidden", Sensitive: true, Default: "default-secret"}} {
		in.AppInputConfigID, in.AppInputGroupID = inputCfg.ID, group.ID
		require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&in).Error)
	}
	enroll := func() AWSMarketplaceEnrollment {
		rr := s.makeRequest(http.MethodPost, "/v1/apps/"+s.testApp.ID+"/aws-marketplace/enroll", EnrollAWSMarketplaceSubscriptionRequest{
			RegistrationToken: launchTestToken, AgreementID: launchTestAgreement,
		})
		require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
		require.NotContains(s.T(), rr.Body.String(), "default-secret")
		var out AWSMarketplaceEnrollment
		require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &out))
		return out
	}

	out := enroll()
	require.Equal(s.T(), AWSMarketplaceEnrollmentStatusAddonRequired, out.Status)
	require.Equal(s.T(), awsmarketplace.SubscribeURL("prod-addon"), out.AddOnURL)
	require.Empty(s.T(), out.Inputs)

	seller.addOns = []string{"agmt-addon"}
	out = enroll()
	require.Equal(s.T(), AWSMarketplaceEnrollmentStatusRegionRequired, out.Status)
	require.Empty(s.T(), out.AddOnURL)
	require.Equal(s.T(), []AWSMarketplaceInput{{Name: "tenant", Label: "Tenant", Required: true}}, out.Inputs)
	require.Len(s.T(), out.Regions, len(marketplaceRegions))
	require.Contains(s.T(), out.Regions, AWSMarketplaceRegion{Code: "us-west-2", Name: "US West (Oregon)"})
}

func (s *InstallsServiceTestSuite) TestEnrollAWSMarketplaceSubscriptionChecksChoices() {
	s.expectQueueCreation()
	s.fakeSeller(&fakeMarketplaceSeller{})
	s.sellApp(s.testApp.ID, s.testAppConfig.ID, func(mp *app.AppAWSMarketplaceConfig) {
		mp.BuyerInputs = []string{"tenant", "secret", marketplaceStackNameInput}
	})
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.AppConfig{}).
		Where(app.AppConfig{ID: s.testAppConfig.ID}).Update("state", "{}").Error)
	var inputCfg app.AppInputConfig
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Where(app.AppInputConfig{AppConfigID: s.testAppConfig.ID}).First(&inputCfg).Error)
	var group app.AppInputGroup
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Where(app.AppInputGroup{AppInputConfigID: inputCfg.ID}).First(&group).Error)
	for _, in := range []app.AppInput{{Name: "tenant"}, {Name: "internal"}, {Name: "secret", Sensitive: true}, {Name: marketplaceStackNameInput}} {
		in.AppInputConfigID, in.AppInputGroupID = inputCfg.ID, group.ID
		require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&in).Error)
	}
	enroll := func(region string, inputs map[string]string) *httptest.ResponseRecorder {
		req := EnrollAWSMarketplaceSubscriptionRequest{
			RegistrationToken: launchTestToken, AgreementID: launchTestAgreement, Region: region, Inputs: map[string]*string{},
		}
		for k, v := range inputs {
			req.Inputs[k] = &v
		}
		return s.makeRequest(http.MethodPost, "/v1/apps/"+s.testApp.ID+"/aws-marketplace/enroll", req)
	}

	for name, rr := range map[string]*httptest.ResponseRecorder{
		"af-south-1": enroll("af-south-1", nil),
		"internal":   enroll("us-west-2", map[string]string{"tenant": "acme", "internal": "x"}),
		"secret":     enroll("us-west-2", map[string]string{"secret": "x"}),
	} {
		require.Equal(s.T(), http.StatusBadRequest, rr.Code, rr.Body.String())
		require.Contains(s.T(), rr.Body.String(), name)
	}
	_, err := s.installsService.helpers.MarketplaceInstallByAgreement(s.ctx, s.testOrg.ID, launchTestAgreement)
	require.Error(s.T(), err, "a rejected choice creates no install")

	rr := enroll("us-west-2", map[string]string{"tenant": "acme", marketplaceStackNameInput: "chosen-by-caller"})
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
	install, err := s.installsService.helpers.MarketplaceInstallByAgreement(s.ctx, s.testOrg.ID, launchTestAgreement)
	require.NoError(s.T(), err)
	saved, err := s.installsService.getLatestInstallInputs(s.ctx, install.ID)
	require.NoError(s.T(), err)
	require.Equal(s.T(), "acme", *saved.Values["tenant"])
	require.Equal(s.T(), awsmarketplace.StackName(launchTestAgreement), *saved.Values[marketplaceStackNameInput])
}

func (s *InstallsServiceTestSuite) TestAWSMarketplaceLaunchPage() {
	s.fakeSeller(&fakeMarketplaceSeller{})
	s.sellApp(s.testApp.ID, s.testAppConfig.ID, func(mp *app.AppAWSMarketplaceConfig) {
		mp.LaunchInputs = []string{"setup_token", "client_id"}
	})
	install := s.marketplaceInstall()
	post := func(extra url.Values) (int, string) {
		form := url.Values{marketplaceFormToken: {launchTestToken}, marketplaceFormAgreement: {launchTestAgreement}, marketplaceFormProduct: {s.launchProduct()}}
		for k, v := range extra {
			form[k] = v
		}
		req := httptest.NewRequest(http.MethodPost, "/v1/aws-marketplace/launch", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		s.router.ServeHTTP(rr, req)
		return rr.Code, rr.Body.String()
	}

	code, body := post(nil)
	require.Equal(s.T(), http.StatusOK, code)
	require.Contains(s.T(), body, "Finish setting up your app")
	require.Contains(s.T(), body, `type="password" id="input-setup_token"`)

	code, body = post(url.Values{"step": {"deploy"}, "input.setup_token": {"s3cret-value"}, "input.client_id": {""}})
	require.Equal(s.T(), http.StatusBadRequest, code)
	require.Contains(s.T(), body, "Enter a value for Client ID.")
	require.NotContains(s.T(), body, "s3cret-value")

	code, body = post(url.Values{"step": {"deploy"}, "input.setup_token": {"s3cret-value"}, "input.client_id": {"acme"}})
	require.Equal(s.T(), http.StatusOK, code)
	require.Contains(s.T(), body, "setting up your software")
	require.Contains(s.T(), body, `id="recheck"`)
	require.EqualValues(s.T(), 1, s.countReprovisions(install.ID))
}

func (s *InstallsServiceTestSuite) TestAWSMarketplaceEndedPage() {
	s.fakeSeller(&fakeMarketplaceSeller{status: "CANCELLED"})
	s.sellApp(s.testApp.ID, s.testAppConfig.ID, nil)
	post := func(path string) string {
		form := url.Values{marketplaceFormToken: {launchTestToken}, marketplaceFormAgreement: {launchTestAgreement}, marketplaceFormProduct: {s.launchProduct()}}
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		s.router.ServeHTTP(rr, req)
		require.Equal(s.T(), http.StatusForbidden, rr.Code)
		require.Contains(s.T(), rr.Body.String(), "Your subscription has ended")
		return rr.Body.String()
	}

	require.Contains(s.T(), post("/v1/aws-marketplace/launch"), "Subscribe again in AWS Marketplace")

	install := s.marketplaceInstall()
	stack := awsmarketplace.StackName(launchTestAgreement)
	for _, path := range []string{"/v1/aws-marketplace/launch", "/v1/aws-marketplace/fulfillment"} {
		body := post(path)
		require.Contains(s.T(), body, install.ID)
		require.Contains(s.T(), body, stack)
		require.Contains(s.T(), body, "filteringText="+stack)
		require.Contains(s.T(), body, "Delete this CloudFormation stack")
	}

	rr, launched := s.launch(s.testApp.ID, nil)
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(s.T(), AWSMarketplaceLaunchStatusEnded, launched.Status)
	require.Equal(s.T(), install.ID, launched.InstallID)
	require.Equal(s.T(), stack, launched.StackName)
	require.Contains(s.T(), launched.StackURL, "filteringText="+stack)

	enroll := func(appID string) AWSMarketplaceEnrollment {
		rr := s.makeRequest(http.MethodPost, "/v1/apps/"+appID+"/aws-marketplace/enroll", EnrollAWSMarketplaceSubscriptionRequest{
			RegistrationToken: launchTestToken, AgreementID: launchTestAgreement, Region: "us-east-1",
		})
		require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
		var out AWSMarketplaceEnrollment
		require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &out))
		require.Equal(s.T(), AWSMarketplaceEnrollmentStatusEnded, out.Status)
		return out
	}
	ended := enroll(s.testApp.ID)
	require.Equal(s.T(), install.ID, ended.InstallID)
	require.Equal(s.T(), stack, ended.StackName)
	require.Contains(s.T(), ended.StackURL, "filteringText="+stack)

	sibling := s.deps.Seeder.CreateApp(s.ctx, s.T())
	s.sellApp(sibling.ID, s.deps.Seeder.CreateAppConfig(s.ctx, s.T(), sibling.ID).ID, nil)
	hidden := enroll(sibling.ID)
	require.Empty(s.T(), hidden.InstallID, "another app's install stays hidden")
	require.Empty(s.T(), hidden.StackName)
	require.Empty(s.T(), hidden.StackURL)
}

func (s *InstallsServiceTestSuite) TestAWSMarketplacePagesFindTheAgreementsApp() {
	s.fakeSeller(&fakeMarketplaceSeller{})
	s.sellApp(s.testApp.ID, s.testAppConfig.ID, nil)
	install := s.marketplaceInstall()
	for range 3 {
		sibling := s.deps.Seeder.CreateApp(s.ctx, s.T())
		s.sellApp(sibling.ID, s.deps.Seeder.CreateAppConfig(s.ctx, s.T(), sibling.ID).ID, nil)
	}

	for _, path := range []string{"/v1/aws-marketplace/launch", "/v1/aws-marketplace/fulfillment"} {
		form := url.Values{marketplaceFormToken: {launchTestToken}, marketplaceFormAgreement: {launchTestAgreement}, marketplaceFormProduct: {s.launchProduct()}}
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		s.router.ServeHTTP(rr, req)
		require.Equal(s.T(), http.StatusOK, rr.Code, path)
		require.Contains(s.T(), rr.Body.String(), install.ID, path)
	}
}

func (s *InstallsServiceTestSuite) TestAWSMarketplacePagesKeepTryingWhenAWSFails() {
	s.sellApp(s.testApp.ID, s.testAppConfig.ID, nil)
	prev := s.installsService.marketplaceSeller
	s.T().Cleanup(func() { s.installsService.marketplaceSeller = prev })
	failure := errors.New("unable to assume seller role: InvalidIdentityToken")
	s.installsService.marketplaceSeller = func(context.Context, string, string) (awsmarketplace.Seller, error) { return nil, failure }

	for _, path := range []string{"/v1/aws-marketplace/launch", "/v1/aws-marketplace/fulfillment"} {
		form := url.Values{marketplaceFormToken: {launchTestToken}, marketplaceFormAgreement: {launchTestAgreement}, marketplaceFormProduct: {s.launchProduct()}}
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		s.router.ServeHTTP(rr, req)
		require.Equal(s.T(), http.StatusInternalServerError, rr.Code, path)
		require.Contains(s.T(), rr.Body.String(), `id="recheck"`, path)
		require.Contains(s.T(), rr.Body.String(), `value="`+launchTestToken+`"`, path)
		require.NotContains(s.T(), rr.Body.String(), "InvalidIdentityToken", path)
	}

	failure = awsmarketplace.ErrRegistrationToken
	form := url.Values{marketplaceFormToken: {"expired"}, marketplaceFormAgreement: {launchTestAgreement}, marketplaceFormProduct: {s.launchProduct()}}
	req := httptest.NewRequest(http.MethodPost, "/v1/aws-marketplace/launch", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)
	require.Equal(s.T(), http.StatusBadRequest, rr.Code)
	require.NotContains(s.T(), rr.Body.String(), `id="recheck"`, "an expired link does not retry")
}

func TestMarketplaceLaunchRendersTheSameOnPageAndAPI(t *testing.T) {
	sub := &marketplaceSubscription{accountID: launchTestAccount, agreementID: launchTestAgreement, productID: "prod-acme"}
	steps := []marketplaceStep{{Label: "Connect", Class: "done"}, {Label: "Network", Class: "failed"}, {Label: "Deploy", Class: "wait"}}
	for _, tc := range []struct {
		status AWSMarketplaceLaunchStatus
		title  string
	}{
		{AWSMarketplaceLaunchStatusStackPending, "setting up your software"},
		{AWSMarketplaceLaunchStatusDeploying, "setting up your software"},
		{AWSMarketplaceLaunchStatusFailed, "Setup needs attention"},
		{AWSMarketplaceLaunchStatusReady, "Your software is ready"},
	} {
		t.Run(string(tc.status), func(t *testing.T) {
			launch := &marketplaceLaunch{status: tc.status, steps: steps}
			if tc.status == AWSMarketplaceLaunchStatusReady {
				launch.appURL = "https://app.acme.example.com"
			}
			out := launch.response(sub, &app.Install{ID: "inst123"})
			require.Equal(t, tc.status, out.Status)
			require.Equal(t, launch.appURL, out.AppURL)
			require.Equal(t, []AWSMarketplaceLaunchStepStatus{
				AWSMarketplaceLaunchStepStatusDone, AWSMarketplaceLaunchStepStatusFailed, AWSMarketplaceLaunchStepStatusPending,
			}, []AWSMarketplaceLaunchStepStatus{out.Steps[0].Status, out.Steps[1].Status, out.Steps[2].Status})

			page := &marketplacePage{}
			page.showLaunch(launch)
			var buf bytes.Buffer
			require.NoError(t, marketplacePageTemplate.Execute(&buf, page))
			require.Contains(t, buf.String(), tc.title)
			require.Equal(t, tc.status == AWSMarketplaceLaunchStatusReady, strings.Contains(buf.String(), "Open your app"))
		})
	}
}
