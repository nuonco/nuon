package service

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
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

func isMarketplaceRegion(code string) bool {
	return slices.ContainsFunc(marketplaceRegions, func(r struct{ Code, Name string }) bool { return r.Code == code })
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
{{- define "cleanup"}}{{with .Enrollment}}<p class="muted">If you cancel this subscription later, also delete the CloudFormation stack <code>{{.StackName}}</code>. It stays in your AWS account and keeps costing money until you delete it.</p>{{end}}{{end}}
{{- define "summary"}}{{with .Enrollment}}<dl><dt>Install</dt><dd><code>{{.InstallID}}</code></dd><dt>AWS account</dt><dd><code>{{.AccountID}}</code></dd>{{if .Region}}<dt>Region</dt><dd><code>{{.Region}}</code></dd>{{end}}</dl>{{end}}{{end}}
{{- if eq .View "message"}}<p>{{.Message}}</p>{{if .LaunchURL}}<a class="btn" href="{{.LaunchURL}}">Back to AWS Marketplace</a>{{end}}
{{- else if eq .View "ended"}}
{{if .Enrollment}}{{template "summary" .}}<dl><dt>Stack name</dt><dd><code>{{.Enrollment.StackName}}</code></dd></dl>
<p>Delete this CloudFormation stack to stop paying for it. It stays in your AWS account after a cancellation, and its instance, NAT gateway and IP addresses keep costing money until you delete it.</p>
<p class="muted">If your app has not been removed yet, deleting the stack removes it right away.</p>
{{if .Enrollment.StackURL}}<a class="btn" href="{{.Enrollment.StackURL}}" target="_blank" rel="noopener">Open CloudFormation</a>{{end}}
{{else}}<p>Subscribe again in AWS Marketplace to set up a new install. If you launched a CloudFormation stack for this subscription, delete it to stop paying for it.</p>{{end}}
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
<a class="btn" href="{{.LaunchURL}}">Back to AWS Marketplace</a>{{end}}{{template "cleanup" .}}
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
{{else}}<p class="muted">Your app is running. It does not expose a public URL.</p>{{end}}{{if not (or .Failed .Recheck)}}{{template "cleanup" .}}{{end}}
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
	case errors.Is(err, errMarketplaceInstallOtherApp):
		return &marketplacePage{
			Status: http.StatusConflict, View: "message", Title: "This subscription is set up elsewhere",
			Message: "Your subscription is already linked to another app from this seller. Contact the seller's support with your AWS account ID.",
		}
	}
	return &marketplacePage{
		Status: http.StatusInternalServerError, View: "message", Title: "We could not set up your install",
		Message: "Try again from AWS Marketplace in a few minutes. If it keeps failing, contact support with your AWS account ID.",
	}
}

func (s *service) marketplaceEndedPage(ctx context.Context, sub *marketplaceSubscription) *marketplacePage {
	page := &marketplacePage{
		Status: http.StatusForbidden, View: "ended", Title: "Your subscription has ended",
		Product: s.marketplaceProductName(ctx, sub.cfg.AppID),
	}
	ended, err := s.endedMarketplaceEnrollment(ctx, sub)
	if err != nil {
		s.l.Error("unable to look up the install of an ended aws marketplace agreement", zap.String("agreement_id", sub.agreementID), zap.Error(err))
		return page
	}
	if ended.InstallID != "" {
		page.Enrollment = ended
	}
	return page
}

func marketplaceMissingDetailsPage() *marketplacePage {
	return &marketplacePage{
		Status: http.StatusBadRequest, View: "message", Title: "Your account needs Quick Launch access",
		Message: "AWS Marketplace did not send your subscription details, which usually means Quick Launch is not turned on for your AWS account. Ask the seller to add your AWS account ID to the Quick Launch allowlist for this product, then choose Set up your account again. You do not need to subscribe again.",
	}
}

// marketplacePageSubscription resolves the buyer from the form AWS Marketplace
// posts, then acts as the org's AWS Marketplace account for the rest of the request.
func (s *service) marketplacePageSubscription(ctx *gin.Context) (*marketplaceSubscription, *marketplacePage) {
	token := ctx.PostForm(marketplaceFormToken)
	agreementID := ctx.PostForm(marketplaceFormAgreement)
	productID := ctx.PostForm(marketplaceFormProduct)

	// AWS sends only the token to accounts outside the Quick Launch allowlist.
	if agreementID == "" || productID == "" {
		s.l.Warn("aws marketplace registration without subscription details", zap.String("agreement_id", agreementID), zap.String("product_id", productID))
		return nil, marketplaceMissingDetailsPage()
	}

	candidates, err := s.helpers.MarketplaceConfigsForProduct(ctx, productID)
	if err != nil {
		return nil, marketplaceErrorPage(err)
	}
	if len(candidates) == 0 {
		s.l.Warn("aws marketplace registration for an unknown product", zap.String("agreement_id", agreementID), zap.String("product_id", productID))
		return nil, marketplaceErrorPage(awsmarketplace.ErrAgreementRejected)
	}
	candidates = s.marketplaceCandidatesForAgreement(ctx, candidates, agreementID)
	sub, err := s.resolveMarketplaceSubscription(ctx, candidates, token, agreementID, productID)
	if err != nil {
		s.l.Warn("aws marketplace registration rejected", zap.String("agreement_id", agreementID), zap.String("product_id", productID), zap.Error(err))
		if sub != nil && errors.Is(err, awsmarketplace.ErrAgreementEnded) {
			return nil, s.marketplaceEndedPage(ctx, sub)
		}
		page := marketplaceErrorPage(err)
		page.LaunchURL = awsmarketplace.LaunchURL(productID, agreementID)
		if page.Status == http.StatusInternalServerError {
			page.Token, page.AgreementID, page.ProductID = token, agreementID, productID
			page.Title, page.Recheck = "We can't check your subscription right now", true
			page.Message = "AWS Marketplace is not answering. Keep this page open; it tries again on its own."
		}
		return nil, page
	}
	if err := s.actAsMarketplaceAccount(ctx, sub.cfg.OrgID); err != nil {
		s.l.Error("unable to act as the aws marketplace account", zap.String("org_id", sub.cfg.OrgID), zap.Error(err))
		return nil, marketplaceErrorPage(err)
	}
	return sub, nil
}

// marketplaceCandidatesForAgreement narrows to the app that already holds the
// agreement's install, because several apps can sell the same product.
func (s *service) marketplaceCandidatesForAgreement(ctx context.Context, candidates []*app.AppAWSMarketplaceConfig, agreementID string) []*app.AppAWSMarketplaceConfig {
	for _, cfg := range candidates {
		install, err := s.helpers.MarketplaceInstallByAgreement(ctx, cfg.OrgID, agreementID)
		if err == nil && install.AppID == cfg.AppID {
			return []*app.AppAWSMarketplaceConfig{cfg}
		}
	}
	return candidates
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
		s.l.Error("unable to load aws marketplace buyer inputs", zap.String("app_config_id", cfg.AppConfigID), zap.Error(err))
		return nil
	}
	var out []app.AppInput
	for _, in := range inputs {
		if isMarketplaceBuyerInput(cfg, in) {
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
		if !isMarketplaceRegion(region) {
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
	if err == nil && install != nil && install.AppID != sub.cfg.AppID {
		err = errMarketplaceInstallOtherApp
	}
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
	launch, err := s.marketplaceLaunch(ctx, sub.cfg, install, postedLaunchInputs(ctx))
	if err != nil {
		s.l.Error("aws marketplace launch failed", zap.String("install_id", install.ID), zap.Error(err))
		s.renderMarketplacePage(ctx, marketplaceErrorPage(err))
		return
	}
	page.showLaunch(launch)
	s.renderMarketplacePage(ctx, page)
}

func postedLaunchInputs(ctx *gin.Context) func(string) string {
	if ctx.PostForm(marketplaceFormStep) != marketplaceStepDeploy {
		return nil
	}
	return ctx.PostForm
}

func (p *marketplacePage) showLaunch(launch *marketplaceLaunch) {
	p.View, p.Title = "launch", "Your software is ready"
	p.Steps, p.AppURL = launch.steps, launch.appURL
	switch launch.status {
	case AWSMarketplaceLaunchStatusInputsRequired:
		p.View, p.Title, p.Inputs = "inputs", "Finish setting up your app", launch.inputs
		if launch.inputsErr != nil {
			p.Status, p.Message = http.StatusBadRequest, launch.inputsErr.Description
		}
	case AWSMarketplaceLaunchStatusFailed:
		p.Title, p.Failed = "Setup needs attention", true
	case AWSMarketplaceLaunchStatusStackPending, AWSMarketplaceLaunchStatusDeploying:
		p.Title, p.Recheck = "We're setting up your software", true
	}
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

func marketplacePublicURLs(obj any, key string, hostMissing func(string) bool) []string {
	var found []string
	switch v := obj.(type) {
	case map[string]any:
		for k, child := range v {
			found = append(found, marketplacePublicURLs(child, k, hostMissing)...)
		}
	case []any:
		for _, child := range v {
			found = append(found, marketplacePublicURLs(child, key, hostMissing)...)
		}
	case string:
		lk := strings.ToLower(key)
		if !slices.ContainsFunc(marketplaceURLKeys, func(w string) bool { return strings.Contains(lk, w) }) {
			return nil
		}
		if strings.Contains(v, ".dkr.ecr.") || strings.Contains(v, "$") || strings.Contains(lk, "_target_") || strings.HasPrefix(lk, "target_") {
			return nil
		}
		candidate := v
		switch {
		case strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://"):
		case strings.Contains(v, ".") && !strings.ContainsAny(v, " /"):
			candidate = "https://" + v
			// a domain output can be only the parent of the app's real hosts, with no record of its own
			if u, err := url.Parse(candidate); err != nil || hostMissing(u.Hostname()) {
				return nil
			}
		default:
			return nil
		}
		if !marketplaceAWSServiceHost(candidate) {
			found = append(found, candidate)
		}
	}
	return found
}

func marketplaceAWSServiceHost(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if !strings.HasSuffix(host, ".amazonaws.com") && !strings.HasSuffix(host, ".amazonaws.com.cn") {
		return false
	}
	labels := strings.Split(host, ".")
	return !slices.Contains(labels, "elb") && !slices.Contains(labels, "execute-api")
}

// marketplaceHostMissing reports whether DNS says host has no address. A lookup that fails any other way does not count.
func marketplaceHostMissing(ctx context.Context, lookup func(context.Context, string) ([]string, error)) func(string) bool {
	return func(host string) bool {
		_, err := lookup(ctx, strings.TrimSuffix(host, ".")+".")
		var dnsErr *net.DNSError
		return errors.As(err, &dnsErr) && dnsErr.IsNotFound
	}
}

func marketplaceAppURLs(state map[string]any, hostMissing func(string) bool) []string {
	var urls []string
	components, _ := state["components"].(map[string]any)
	for _, c := range components {
		m, _ := c.(map[string]any)
		urls = append(urls, marketplacePublicURLs(m["outputs"], "", hostMissing)...)
	}
	if sandbox, ok := state["sandbox"].(map[string]any); ok {
		urls = append(urls, marketplacePublicURLs(sandbox["outputs"], "", hostMissing)...)
	}
	slices.SortFunc(urls, func(a, b string) int {
		return cmp.Or(cmp.Compare(marketplaceAWSHostRank(a), marketplaceAWSHostRank(b)), strings.Compare(a, b))
	})
	return slices.Compact(urls)
}

func marketplaceAWSHostRank(raw string) int {
	u, err := url.Parse(raw)
	if err != nil || !strings.Contains(strings.ToLower(u.Hostname()), ".amazonaws.com") {
		return 0
	}
	return 1
}
