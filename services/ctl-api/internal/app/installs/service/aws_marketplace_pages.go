package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

const (
	marketplaceFormToken     = "x-amzn-marketplace-token"
	marketplaceFormAgreement = "x-amzn-marketplace-agreement-id"
	marketplaceFormProduct   = "x-amzn-marketplace-product-id"
	marketplaceFormStep      = "step"
	marketplaceFormRegion    = "region"
	marketplaceInputPrefix   = "input."
	marketplaceStepCreate    = "create"
	marketplaceStepDeploy    = "deploy"
)

// Regions enabled by default in every AWS account. Opt-in regions are left out
// because Quick Launch fails in a region the buyer has not enabled.
var marketplaceRegions = []struct{ Code, Name string }{
	{"us-east-1", "US East (N. Virginia)"},
	{"us-east-2", "US East (Ohio)"},
	{"us-west-1", "US West (N. California)"},
	{"us-west-2", "US West (Oregon)"},
	{"ca-central-1", "Canada (Central)"},
	{"sa-east-1", "South America (São Paulo)"},
	{"eu-west-1", "Europe (Ireland)"},
	{"eu-west-2", "Europe (London)"},
	{"eu-west-3", "Europe (Paris)"},
	{"eu-central-1", "Europe (Frankfurt)"},
	{"eu-north-1", "Europe (Stockholm)"},
	{"ap-south-1", "Asia Pacific (Mumbai)"},
	{"ap-southeast-1", "Asia Pacific (Singapore)"},
	{"ap-southeast-2", "Asia Pacific (Sydney)"},
	{"ap-northeast-1", "Asia Pacific (Tokyo)"},
	{"ap-northeast-2", "Asia Pacific (Seoul)"},
	{"ap-northeast-3", "Asia Pacific (Osaka)"},
}

var marketplaceURLKeys = []string{"url", "endpoint", "invoke", "hostname", "domain"}

type marketplacePage struct {
	Status  int
	Title   string
	Product string
	View    string

	Token       string
	AgreementID string
	ProductID   string
	AccountID   string
	Message     string
	LaunchURL   string
	AddOnURL    string

	Enrollment *AWSMarketplaceEnrollment
	Region     string
	Regions    []struct{ Code, Name string }
	Inputs     []app.AppInput
	// AsksLaunchInputs tells the buyer that the launch page needs values once the stack is up.
	AsksLaunchInputs bool
	Steps            []marketplaceStep
	AppURL           string
	Recheck          bool
	Failed           bool
}

type marketplaceStep struct {
	Label string
	Class string
}

var marketplacePageTemplate = template.Must(template.New("page").Parse(`<!doctype html>
<html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Title}}</title><style>
*{box-sizing:border-box}
body{font-family:system-ui,-apple-system,sans-serif;margin:0;background:#f6f6f7;color:#111;line-height:1.5}
.card{max-width:640px;margin:48px auto;background:#fff;border:1px solid #e4e4e7;border-radius:10px;padding:28px}
.brand{font-weight:600;font-size:14px;color:#555;margin-bottom:16px}
h1{font-size:24px;margin:0 0 8px}h2{font-size:15px;margin:20px 0 6px}p{margin:8px 0}
code{background:#f1f1f3;padding:1px 5px;border-radius:4px;font-size:13px}
label{display:block;font-weight:600;font-size:14px;margin:20px 0 6px}
select,input[type=text],input[type=password]{width:100%;padding:10px;border:1px solid #d4d4d8;border-radius:6px;font-size:15px;background:#fff}
button,.btn{display:inline-block;margin-top:20px;padding:10px 18px;border:0;border-radius:6px;background:#111;color:#fff;font-size:15px;cursor:pointer;text-decoration:none}
button[disabled]{opacity:.6;cursor:wait}
.muted{color:#666;font-size:14px}
.error{color:#b91c1c;background:#fef2f2;border:1px solid #fecaca;border-radius:6px;padding:10px 12px;font-size:14px}
dl{display:grid;grid-template-columns:max-content 1fr;gap:6px 14px;margin:16px 0}dt{color:#666;font-size:14px}dd{margin:0}
ol{padding-left:20px}li{margin:6px 0}
ul.steps{list-style:none;padding:0;margin:16px 0}
ul.steps li{padding:6px 0 6px 28px;position:relative}
ul.steps li:before{position:absolute;left:0;top:6px;width:18px;text-align:center;font-weight:700}
ul.steps li.done:before{content:"\2713";color:#15803d}
ul.steps li.wait{color:#555}
ul.steps li.wait:before{content:"";width:14px;height:14px;top:9px;left:2px;border:2px solid #e4e4e7;border-top-color:#a16207;border-radius:50%;animation:spin .8s linear infinite}
ul.steps li.failed{color:#b91c1c}ul.steps li.failed:before{content:"\2715"}
@keyframes spin{to{transform:rotate(360deg)}}
.working{display:flex;align-items:center;gap:12px;margin-top:20px;padding:12px 14px;background:#f6f6f7;border-radius:8px;font-size:14px;color:#444}
.spinner{flex:none;width:18px;height:18px;border:3px solid #e4e4e7;border-top-color:#111;border-radius:50%;animation:spin .8s linear infinite}
@media(prefers-reduced-motion:reduce){.spinner,ul.steps li.wait:before{animation-duration:2.4s}}
</style></head><body><main class="card">
<div class="brand">{{if .Product}}{{.Product}} on {{end}}AWS Marketplace</div>
<h1>{{.Title}}</h1>
{{- define "hidden"}}<input type="hidden" name="x-amzn-marketplace-token" value="{{.Token}}"><input type="hidden" name="x-amzn-marketplace-agreement-id" value="{{.AgreementID}}"><input type="hidden" name="x-amzn-marketplace-product-id" value="{{.ProductID}}">{{end}}
{{- define "summary"}}{{with .Enrollment}}<dl><dt>Install</dt><dd><code>{{.InstallID}}</code></dd><dt>AWS account</dt><dd><code>{{.AccountID}}</code></dd>{{if .Region}}<dt>Region</dt><dd><code>{{.Region}}</code></dd>{{end}}</dl>{{end}}{{end}}
{{- if eq .View "message"}}<p>{{.Message}}</p>{{if .LaunchURL}}<a class="btn" href="{{.LaunchURL}}">Back to AWS Marketplace</a>{{end}}
{{- else if eq .View "region"}}
<p>Your subscription is active. Pick the AWS region to run the install in, and we will prepare the launch template for AWS account <code>{{.AccountID}}</code>.</p>
{{if .Message}}<p class="error" role="alert">{{.Message}}</p>{{end}}
<form method="post" onsubmit="var b=this.querySelector('button');b.disabled=true;b.textContent='Creating your install...';document.getElementById('busy').style.display='flex'">
{{template "hidden" .}}<input type="hidden" name="step" value="create">
<label for="region">Region</label><select id="region" name="region">{{range .Regions}}<option value="{{.Code}}"{{if eq .Code $.Region}} selected{{end}}>{{.Name}} ({{.Code}})</option>{{end}}</select>
<p class="muted">You launch the template in this same region. The install cannot move regions later.</p>
{{range .Inputs}}<label for="input-{{.Name}}">{{if .DisplayName}}{{.DisplayName}}{{else}}{{.Name}}{{end}}</label>
<input type="text" id="input-{{.Name}}" name="input.{{.Name}}" value="{{.Default}}"{{if .Required}} required{{end}}>{{if .Description}}<p class="muted">{{.Description}}</p>{{end}}
{{end}}<button type="submit">Create install</button></form>
<div id="busy" class="working" role="status" aria-live="polite" style="display:none"><span class="spinner"></span><span>Creating your install. This takes about 30 seconds. Please do not close or reload this page.</span></div>
{{- else if eq .View "addon"}}
<p>The stack pulls its images from AWS Marketplace, so your account also needs the free container add-on before we create your install.</p>
<ol><li>Open the <a href="{{.AddOnURL}}" target="_blank" rel="noopener">add-on in AWS Marketplace</a>, subscribe, and accept the terms.</li><li>Come back here. This page checks again every 20 seconds.</li></ol>
{{- else if eq .View "setup"}}
{{template "summary" .}}
<p>Your install is created. Before we can share the launch settings, AWS Marketplace needs permission to deploy into your account.</p>
<ol><li>Open the <a href="{{.LaunchURL}}" target="_blank" rel="noopener">Quick Launch page for this product</a>.</li>
<li>Complete the first step, which grants AWS Marketplace the permissions it needs (it creates the <code>AWSServiceRoleForMarketplaceDeployment</code> role).</li>
<li>Come back here. This page checks again every 20 seconds.</li></ol>
{{- else if eq .View "pending"}}
{{template "summary" .}}<p>Your install is being prepared. This page continues on its own in a few seconds.</p>
{{- else if eq .View "ready"}}
{{template "summary" .}}{{with .Enrollment}}<dl><dt>Stack name</dt><dd><code>{{.StackName}}</code></dd></dl>
<h2>Next, in AWS Marketplace</h2><ol>
<li>Go back to the Configure and launch tab and refresh it.</li>
<li>Choose <b>Launch template</b> and select <code>{{.Region}}</code> as the region.{{if ne .Region "us-east-1"}} AWS offers to copy the launch values to that region when you select it. Accept.{{end}}</li>
<li>Set the stack name to <code>{{.StackName}}</code>.</li>
{{if $.AsksLaunchInputs}}<li>When the stack is complete, choose <b>Launch your software</b> and enter the details it asks for. Your app deploys after that.</li>{{end}}</ol>
<p class="muted">AWS Marketplace pre-fills the same stack name for every subscription to this product, and a CloudFormation stack name must be unique in an account and region. The name above ends with this subscription's ID, so it never collides.</p>
<a class="btn" href="{{.LaunchURL}}">Back to AWS Marketplace</a>{{end}}
{{- else if eq .View "inputs"}}
{{template "summary" .}}<p>Your CloudFormation stack is done. Enter these details to deploy the app into your account.</p>
{{if .Message}}<p class="error" role="alert">{{.Message}}</p>{{end}}
<form method="post" autocomplete="off" onsubmit="var b=this.querySelector('button');b.disabled=true;b.textContent='Starting...'">
{{template "hidden" .}}<input type="hidden" name="step" value="deploy">
{{range .Inputs}}<label for="input-{{.Name}}">{{if .DisplayName}}{{.DisplayName}}{{else}}{{.Name}}{{end}}</label>
<input type="{{if .Sensitive}}password{{else}}text{{end}}" id="input-{{.Name}}" name="input.{{.Name}}"{{if not .Sensitive}} value="{{.Default}}"{{end}} required>{{if .Description}}<p class="muted">{{.Description}}</p>{{end}}
{{end}}<button type="submit">Deploy</button></form>
{{- else if eq .View "launch"}}
{{template "summary" .}}<ul class="steps">{{range .Steps}}<li class="{{.Class}}">{{.Label}}</li>{{end}}</ul>
{{if .Failed}}<p>Part of the setup failed. Contact support with your install ID.</p>
{{else if .Recheck}}<p>Your CloudFormation stack is done. The app is now deploying into your account.</p>
{{else if .AppURL}}<p><a class="btn" href="{{.AppURL}}" target="_blank" rel="noopener">Open your app</a><br><span class="muted"><code>{{.AppURL}}</code></span></p>
{{else}}<p class="muted">Your app is running. It does not expose a public URL.</p>{{end}}
{{- end}}
{{if .Recheck}}<div class="working" role="status" aria-live="polite"><span class="spinner"></span><span>{{if .Message}}{{.Message}}{{else}}Working on it. Keep this page open; it refreshes on its own.{{end}}</span></div>
<form id="recheck" method="post">{{template "hidden" .}}</form>
<script>setTimeout(function(){document.getElementById('recheck').submit()},{{if eq .View "pending"}}5000{{else}}20000{{end}})</script>{{end}}
</main></body></html>`))

func (s *service) renderMarketplacePage(ctx *gin.Context, page *marketplacePage) {
	if page.Status == 0 {
		page.Status = http.StatusOK
	}
	var buf bytes.Buffer
	if err := marketplacePageTemplate.Execute(&buf, page); err != nil {
		s.l.Error("unable to render aws marketplace page", zap.Error(err))
		ctx.String(http.StatusInternalServerError, "unable to render page")
		return
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.Header("Referrer-Policy", "no-referrer")
	ctx.Data(page.Status, "text/html; charset=utf-8", buf.Bytes())
}

func marketplaceErrorPage(err error) *marketplacePage {
	switch {
	case errors.Is(err, awsmarketplace.ErrRegistrationToken):
		return &marketplacePage{
			Status: http.StatusBadRequest, View: "message", Title: "This sign-in link has expired",
			Message: "Go back to AWS Marketplace, refresh the Configure and launch page, and choose Set up your account again.",
		}
	case errors.Is(err, awsmarketplace.ErrAgreementRejected):
		return &marketplacePage{
			Status: http.StatusForbidden, View: "message", Title: "This link does not match your subscription",
			Message: "Go back to AWS Marketplace, open your subscription, and choose Set up your account again.",
		}
	}
	return &marketplacePage{
		Status: http.StatusInternalServerError, View: "message", Title: "We could not set up your install",
		Message: "Try again from AWS Marketplace in a few minutes. If it keeps failing, contact support with your AWS account ID.",
	}
}

// marketplacePageSubscription resolves the buyer from the form AWS Marketplace
// posts, then acts as the org's AWS Marketplace account for the rest of the request.
func (s *service) marketplacePageSubscription(ctx *gin.Context) (*marketplaceSubscription, *marketplacePage) {
	token := ctx.PostForm(marketplaceFormToken)
	agreementID := ctx.PostForm(marketplaceFormAgreement)
	productID := ctx.PostForm(marketplaceFormProduct)

	candidates, err := s.helpers.MarketplaceConfigsForProduct(ctx, productID)
	if err != nil {
		return nil, marketplaceErrorPage(err)
	}
	if len(candidates) == 0 {
		s.l.Warn("aws marketplace registration for an unknown product", zap.String("agreement_id", agreementID), zap.String("product_id", productID))
		return nil, marketplaceErrorPage(awsmarketplace.ErrAgreementRejected)
	}
	sub, err := s.resolveMarketplaceSubscription(ctx, candidates, token, agreementID, productID)
	if err != nil {
		s.l.Warn("aws marketplace registration rejected", zap.String("agreement_id", agreementID), zap.String("product_id", productID), zap.Error(err))
		page := marketplaceErrorPage(err)
		page.LaunchURL = awsmarketplace.LaunchURL(productID, agreementID)
		return nil, page
	}
	if err := s.actAsMarketplaceAccount(ctx, sub.cfg.OrgID); err != nil {
		s.l.Error("unable to act as the aws marketplace account", zap.String("org_id", sub.cfg.OrgID), zap.Error(err))
		return nil, marketplaceErrorPage(err)
	}
	return sub, nil
}

func (s *service) actAsMarketplaceAccount(ctx *gin.Context, orgID string) error {
	var org app.Org
	if err := s.db.WithContext(ctx).Where(app.Org{ID: orgID}).First(&org).Error; err != nil {
		return err
	}
	account, err := s.acctClient.EnsureAWSMarketplace(ctx, org.ID)
	if err != nil {
		return err
	}
	cctx.SetOrgGinContext(ctx, &org)
	cctx.SetOrgIDGinContext(ctx, org.ID)
	cctx.SetAccountGinContext(ctx, account)
	cctx.SetAccountIDGinContext(ctx, account.ID)
	return nil
}

func (s *service) marketplaceProductName(ctx context.Context, appID string) string {
	var a app.App
	if err := s.db.WithContext(ctx).Select("id", "name", "display_name").Where(app.App{ID: appID}).First(&a).Error; err != nil {
		return ""
	}
	if !a.DisplayName.Empty() {
		return a.DisplayName.String
	}
	return a.Name
}

func (s *service) marketplaceBuyerInputs(ctx context.Context, cfg *app.AppAWSMarketplaceConfig) []app.AppInput {
	if len(cfg.BuyerInputs) == 0 {
		return nil
	}
	inputs, err := s.marketplaceAppInputs(ctx, cfg.AppConfigID)
	if err != nil {
		return nil
	}
	var out []app.AppInput
	for _, in := range inputs {
		if slices.Contains(cfg.BuyerInputs, in.Name) && !in.Sensitive {
			out = append(out, in)
		}
	}
	return out
}

func (s *service) marketplaceRegionForm(ctx context.Context, page *marketplacePage, cfg *app.AppAWSMarketplaceConfig, region string, submitted map[string]*string) {
	page.View, page.Title = "region", "Set up your install"
	page.Regions, page.Region = marketplaceRegions, region
	page.Inputs = s.marketplaceBuyerInputs(ctx, cfg)
	for i, in := range page.Inputs {
		if v, ok := submitted[in.Name]; ok && v != nil {
			page.Inputs[i].Default = *v
		}
	}
}

// AWSMarketplaceFulfillment is the fulfillment URL for Marketplace SaaS
// listings sold through Nuon. AWS Marketplace posts the buyer here after they
// subscribe.
func (s *service) AWSMarketplaceFulfillment(ctx *gin.Context) {
	if ctx.Request.Method != http.MethodPost || ctx.PostForm(marketplaceFormToken) == "" {
		s.renderMarketplacePage(ctx, &marketplacePage{
			View: "message", Title: "Set up your install",
			Message: "Subscribe to this product in AWS Marketplace, then choose Set up your account. AWS Marketplace sends you back here to finish setup.",
		})
		return
	}
	sub, errPage := s.marketplacePageSubscription(ctx)
	if errPage != nil {
		s.renderMarketplacePage(ctx, errPage)
		return
	}
	page := &marketplacePage{
		Product:     s.marketplaceProductName(ctx, sub.cfg.AppID),
		Token:       ctx.PostForm(marketplaceFormToken),
		AgreementID: sub.agreementID,
		ProductID:   sub.productID,
		AccountID:   sub.accountID,
		LaunchURL:   awsmarketplace.LaunchURL(sub.productID, sub.agreementID),
	}

	region := ""
	var inputs map[string]*string
	if ctx.PostForm(marketplaceFormStep) == marketplaceStepCreate {
		region = ctx.PostForm(marketplaceFormRegion)
		if !slices.ContainsFunc(marketplaceRegions, func(r struct{ Code, Name string }) bool { return r.Code == region }) {
			region = ""
		}
		inputs = map[string]*string{}
		for _, in := range s.marketplaceBuyerInputs(ctx, sub.cfg) {
			v := strings.TrimSpace(ctx.PostForm(marketplaceInputPrefix + in.Name))
			inputs[in.Name] = &v
		}
	}

	out, err := s.enrollMarketplaceSubscription(ctx, sub, region, inputs)
	var inputsErr marketplaceInputsRequiredError
	var policyInputErr marketplacePolicyInputError
	if errors.As(err, &inputsErr) || errors.As(err, &policyInputErr) {
		message := inputsErr.Error()
		if policyInputErr.name != "" {
			message = policyInputErr.Error()
		}
		s.marketplaceRegionForm(ctx, page, sub.cfg, region, inputs)
		page.Status, page.Message = http.StatusBadRequest, message
		s.renderMarketplacePage(ctx, page)
		return
	}
	if err != nil {
		s.l.Error("aws marketplace fulfillment failed", zap.String("agreement_id", sub.agreementID), zap.Error(err))
		s.renderMarketplacePage(ctx, marketplaceErrorPage(err))
		return
	}
	page.Enrollment = out
	switch out.Status {
	case AWSMarketplaceEnrollmentStatusRegionRequired:
		s.marketplaceRegionForm(ctx, page, sub.cfg, "", nil)
	case AWSMarketplaceEnrollmentStatusAddonRequired:
		page.View, page.Title, page.Recheck = "addon", "Subscribe to the container add-on", true
		page.AddOnURL = awsmarketplace.SubscribeURL(sub.cfg.ContainerProductID)
		page.Message = "Waiting for the add-on subscription. This page continues on its own once it is active."
	case AWSMarketplaceEnrollmentStatusSetupIncomplete:
		page.View, page.Title, page.Recheck = "setup", "Finish the AWS Marketplace permissions step", true
		page.Message = "Waiting for the AWS Marketplace permissions step. This page continues on its own once it is done."
	case AWSMarketplaceEnrollmentStatusPending:
		page.View, page.Title, page.Recheck = "pending", "Preparing your install", true
	default:
		page.View, page.Title = "ready", "Your install is ready to launch"
		page.AsksLaunchInputs = len(sub.cfg.LaunchInputs) > 0
	}
	s.renderMarketplacePage(ctx, page)
}

// AWSMarketplaceLaunch is the listing's Launch URL. It shows setup progress
// after the stack completes, then links to the app once it is up.
func (s *service) AWSMarketplaceLaunch(ctx *gin.Context) {
	if ctx.Request.Method != http.MethodPost || ctx.PostForm(marketplaceFormToken) == "" {
		s.renderMarketplacePage(ctx, &marketplacePage{
			View: "message", Title: "Launch your software",
			Message: "Open this from AWS Marketplace with Launch software on your subscription page.",
		})
		return
	}
	sub, errPage := s.marketplacePageSubscription(ctx)
	if errPage != nil {
		s.renderMarketplacePage(ctx, errPage)
		return
	}
	page := &marketplacePage{
		Product:     s.marketplaceProductName(ctx, sub.cfg.AppID),
		Token:       ctx.PostForm(marketplaceFormToken),
		AgreementID: sub.agreementID,
		ProductID:   sub.productID,
		AccountID:   sub.accountID,
		LaunchURL:   awsmarketplace.LaunchURL(sub.productID, sub.agreementID),
	}
	install, err := s.existingMarketplaceInstall(ctx, sub)
	if err != nil {
		s.renderMarketplacePage(ctx, marketplaceErrorPage(err))
		return
	}
	if install == nil {
		page.View, page.Title = "message", "Finish setup first"
		page.Message = "There is no install for this subscription yet."
		s.renderMarketplacePage(ctx, page)
		return
	}
	enrollment := sub.enrollment(AWSMarketplaceEnrollmentStatusReady)
	enrollment.InstallID = install.ID
	if install.AWSAccount != nil {
		enrollment.Region = install.AWSAccount.Region
	}
	page.Enrollment = enrollment
	page.View, page.Title = "launch", "Your software is ready"

	st, err := s.helpers.GetInstallState(ctx, install.ID, true, true)
	if err != nil {
		page.Title, page.Recheck = "We're setting up your software", true
		s.renderMarketplacePage(ctx, page)
		return
	}
	var state map[string]any
	if raw, err := json.Marshal(st); err == nil {
		_ = json.Unmarshal(raw, &state)
	}
	if marketplaceStatus(state["runner"]) == "active" {
		asked, err := s.marketplaceLaunchInputs(ctx, page, sub.cfg, install)
		if err != nil {
			s.l.Error("aws marketplace launch inputs failed", zap.String("install_id", install.ID), zap.Error(err))
			s.renderMarketplacePage(ctx, marketplaceErrorPage(err))
			return
		}
		if asked {
			s.renderMarketplacePage(ctx, page)
			return
		}
	}
	steps, ready, failed := marketplaceLaunchSteps(state)
	page.Steps, page.Failed = steps, failed
	switch {
	case failed:
		page.Title = "Setup needs attention"
	case !ready:
		page.Title, page.Recheck = "We're setting up your software", true
	default:
		if urls := marketplaceAppURLs(state); len(urls) > 0 {
			page.AppURL = urls[0]
		}
	}
	s.renderMarketplacePage(ctx, page)
}

// marketplaceLaunchInputs asks the buyer for launch_inputs until a deploy past the stack
// succeeds or is running, and starts that deploy once they are submitted. It reports whether
// page asks for them.
func (s *service) marketplaceLaunchInputs(ctx *gin.Context, page *marketplacePage, cfg *app.AppAWSMarketplaceConfig, install *app.Install) (bool, error) {
	if len(cfg.LaunchInputs) == 0 {
		return false, nil
	}
	deploy, err := s.marketplaceDeployState(ctx, install.ID)
	if err != nil || deploy.started {
		return false, err
	}
	appInputs, err := s.marketplaceAppInputs(ctx, install.AppConfigID)
	if err != nil {
		return false, err
	}
	page.View, page.Title = "inputs", "Finish setting up your app"
	for _, in := range appInputs {
		if slices.Contains(cfg.LaunchInputs, in.Name) && in.Source != app.AppInputSourceCustomer {
			page.Inputs = append(page.Inputs, in)
		}
	}
	if len(page.Inputs) == 0 {
		return false, fmt.Errorf("none of the launch inputs exist in app config %s", install.AppConfigID)
	}
	if ctx.PostForm(marketplaceFormStep) != marketplaceStepDeploy {
		return true, nil
	}

	values := make(map[string]*string, len(page.Inputs))
	if missing := marketplaceSubmittedInputs(page.Inputs, ctx.PostForm, values); len(missing) > 0 {
		page.Status, page.Message = http.StatusBadRequest, marketplaceInputsRequiredError{names: missing}.Error()
		return true, nil
	}
	if err := s.checkMarketplaceInstallInputsForConfig(ctx, install.OrgID, install.AppID, install.AppConfigID, values); err != nil {
		var userErr stderr.ErrUser
		if errors.As(err, &userErr) {
			page.Status, page.Message = http.StatusBadRequest, userErr.Description
			return true, nil
		}
		return false, fmt.Errorf("unable to validate launch inputs: %w", err)
	}
	if _, err := s.applyInstallInputsUpdate(ctx, install, values, "", false, true, false, app.WorkflowTypeInputUpdate, nil); err != nil {
		var userErr stderr.ErrUser
		if errors.As(err, &userErr) {
			page.Status, page.Message = http.StatusBadRequest, userErr.Description
			return true, nil
		}
		return false, fmt.Errorf("unable to save launch inputs: %w", err)
	}
	// A deploy parked on a failed step holds the install's queue until it is cancelled.
	for _, id := range deploy.parked {
		if err := s.cancelSingleWorkflow(ctx, install.OrgID, id); err != nil {
			return false, fmt.Errorf("unable to cancel the failed deploy %s: %w", id, err)
		}
	}
	requestID := "aws-marketplace-launch"
	if deploy.failed > 0 {
		requestID = fmt.Sprintf("aws-marketplace-launch-%d", deploy.failed)
	}
	if _, _, err := s.helpers.RunIdempotentInstallWorkflow(ctx, helpers.IdempotentInstallWorkflowRequest{
		InstallID:    install.ID,
		WorkflowType: app.WorkflowTypeReprovision,
		Metadata:     map[string]string{},
		RequestID:    requestID,
		RequestHash:  install.ID,
		Operation:    "reprovision",
		QueueName:    helpers.InstallWorkflowsQueueName,
	}, nil); err != nil {
		return false, fmt.Errorf("unable to start the deploy: %w", err)
	}
	page.Inputs = nil
	page.View, page.Title = "launch", "Your software is ready"
	return false, nil
}

// marketplaceSubmittedInputs reads the form into values and returns the labels of empty
// fields. It keeps what the buyer typed on inputs, except secrets.
func marketplaceSubmittedInputs(inputs []app.AppInput, form func(string) string, values map[string]*string) []string {
	var missing []string
	for i, in := range inputs {
		v := strings.TrimSpace(form(marketplaceInputPrefix + in.Name))
		if v == "" {
			missing = append(missing, marketplaceInputLabel(in))
			continue
		}
		values[in.Name] = &v
		if !in.Sensitive {
			inputs[i].Default = v
		}
	}
	return missing
}

type marketplaceDeploy struct {
	// started means a deploy past the stack is running or succeeded.
	started bool
	// failed counts the deploys past the stack that did not finish, parked ones included.
	failed int
	// parked are the failed deploys still waiting for a retry.
	parked []string
}

func (s *service) marketplaceDeployState(ctx context.Context, installID string) (marketplaceDeploy, error) {
	var workflows []app.Workflow
	if err := s.db.WithContext(ctx).
		Select("id", "metadata", "status").
		Where(app.Workflow{OwnerID: installID, OwnerType: "installs"}).
		Where("type IN ?", []app.WorkflowType{app.WorkflowTypeProvision, app.WorkflowTypeReprovision}).
		Find(&workflows).Error; err != nil {
		return marketplaceDeploy{}, fmt.Errorf("unable to look up install workflows: %w", err)
	}
	var deploy marketplaceDeploy
	for _, w := range workflows {
		if w.IsStackOnly() {
			continue
		}
		switch w.Status.Status {
		case app.StatusFailedPendingRetry:
			deploy.parked = append(deploy.parked, w.ID)
			deploy.failed++
		case app.StatusError, app.StatusCancelled, app.StatusNotAttempted:
			deploy.failed++
		default:
			deploy.started = true
		}
	}
	return deploy, nil
}

func marketplaceStatus(obj any) string {
	m, _ := obj.(map[string]any)
	v, _ := m["status"].(string)
	return v
}

func marketplaceFailedStatus(status string) bool {
	return status != "" && (strings.Contains(status, "error") || strings.Contains(status, "fail"))
}

func marketplaceLaunchSteps(state map[string]any) ([]marketplaceStep, bool, bool) {
	runner := marketplaceStatus(state["runner"])
	sandbox := marketplaceStatus(state["sandbox"])
	components, _ := state["components"].(map[string]any)
	statuses := make([]string, 0, len(components))
	deployed := 0
	for _, c := range components {
		st := marketplaceStatus(c)
		statuses = append(statuses, st)
		if st == "active" {
			deployed++
		}
	}
	componentsDone := len(statuses) > 0 && deployed == len(statuses)
	componentStatus := ""
	if componentsDone {
		componentStatus = "active"
	}
	raw := []struct {
		label  string
		status string
		done   bool
	}{
		{"Connect to your AWS account", runner, runner == "active"},
		{"Set up networking and DNS", sandbox, sandbox == "active"},
		{"Deploy your app (" + strconv.Itoa(deployed) + " of " + strconv.Itoa(len(statuses)) + " parts)", componentStatus, componentsDone},
	}
	failed := marketplaceFailedStatus(runner) || marketplaceFailedStatus(sandbox) || slices.ContainsFunc(statuses, marketplaceFailedStatus)
	ready := true
	steps := make([]marketplaceStep, 0, len(raw))
	for _, r := range raw {
		class := "wait"
		switch {
		case r.done:
			class = "done"
		case marketplaceFailedStatus(r.status):
			class = "failed"
		}
		ready = ready && r.done
		steps = append(steps, marketplaceStep{Label: r.label, Class: class})
	}
	return steps, ready, failed
}

func marketplacePublicURLs(obj any, key string) []string {
	var found []string
	switch v := obj.(type) {
	case map[string]any:
		for k, child := range v {
			found = append(found, marketplacePublicURLs(child, k)...)
		}
	case []any:
		for _, child := range v {
			found = append(found, marketplacePublicURLs(child, key)...)
		}
	case string:
		lk := strings.ToLower(key)
		if !slices.ContainsFunc(marketplaceURLKeys, func(w string) bool { return strings.Contains(lk, w) }) {
			return nil
		}
		if strings.Contains(v, ".dkr.ecr.") || strings.Contains(v, "$") || strings.Contains(lk, "_target_") || strings.HasPrefix(lk, "target_") {
			return nil
		}
		switch {
		case strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://"):
			found = append(found, v)
		case strings.Contains(v, ".") && !strings.ContainsAny(v, " /"):
			found = append(found, "https://"+v)
		}
	}
	return found
}

func marketplaceAppURLs(state map[string]any) []string {
	var urls []string
	components, _ := state["components"].(map[string]any)
	for _, c := range components {
		m, _ := c.(map[string]any)
		urls = append(urls, marketplacePublicURLs(m["outputs"], "")...)
	}
	if sandbox, ok := state["sandbox"].(map[string]any); ok {
		urls = append(urls, marketplacePublicURLs(sandbox["outputs"], "")...)
	}
	slices.Sort(urls)
	return slices.Compact(urls)
}
