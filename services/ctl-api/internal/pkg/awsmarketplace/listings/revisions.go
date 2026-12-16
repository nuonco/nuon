package listings

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
)

const templateTitleBaseMax = 48

// requireIDs guards struct-based queries, where GORM drops a zero-value field
// from the WHERE clause and an empty ID would match every row.
func requireIDs(ids map[string]string) error {
	for name, id := range ids {
		if id == "" {
			return fmt.Errorf("%s is required", name)
		}
	}
	return nil
}

type RevisionScope struct {
	OrgID            string
	AppID            string
	CreatedByID      string
	ProductID        string
	DeliveryOptionID string
}

func TemplateTitleBase(appName string) string {
	base := strings.Join(strings.Fields(appName), " ")
	if utf8.RuneCountInString(base) > templateTitleBaseMax {
		base = strings.TrimSpace(string([]rune(base)[:templateTitleBaseMax]))
	}
	if base == "" {
		base = "Install"
	}
	return base
}

func TemplateTitle(base string, day time.Time, taken map[string]bool) string {
	title := base + " " + day.UTC().Format(time.DateOnly)
	if !taken[title] {
		return title
	}
	for n := 2; ; n++ {
		if candidate := title + "." + strconv.Itoa(n); !taken[candidate] {
			return candidate
		}
	}
}

func AppTemplateTitleBase(ctx context.Context, db *gorm.DB, appID string) (string, error) {
	if err := requireIDs(map[string]string{"app ID": appID}); err != nil {
		return "", err
	}
	var a app.App
	res := db.WithContext(ctx).Select("name").Where(app.App{ID: appID}).Limit(1).Find(&a)
	if res.Error != nil {
		return "", fmt.Errorf("unable to get app %s: %w", appID, res.Error)
	}
	return TemplateTitleBase(a.Name), nil
}

func NextTemplateTitle(base string, day time.Time, live []awsmarketplace.DeploymentTemplate, revs []app.AppAWSMarketplaceTemplateRevision) string {
	taken := map[string]bool{}
	for _, t := range live {
		taken[t.Title] = true
	}
	for _, r := range revs {
		taken[r.Title] = true
	}
	return TemplateTitle(base, day, taken)
}

func Revisions(ctx context.Context, db *gorm.DB, appID string) ([]app.AppAWSMarketplaceTemplateRevision, error) {
	if err := requireIDs(map[string]string{"app ID": appID}); err != nil {
		return nil, err
	}
	var revs []app.AppAWSMarketplaceTemplateRevision
	if err := db.WithContext(ctx).
		Where(app.AppAWSMarketplaceTemplateRevision{AppID: appID}).
		Order("created_at DESC, id DESC").
		Find(&revs).Error; err != nil {
		return nil, fmt.Errorf("unable to get aws marketplace template revisions: %w", err)
	}

	var ids []string
	for _, r := range revs {
		for _, id := range []string{r.ChangeSetID, r.RetireChangeSetID} {
			if id != "" {
				ids = append(ids, id)
			}
		}
	}
	statuses := map[string]app.AWSMarketplaceChangeSetStatus{}
	if len(ids) > 0 {
		var changeSets []app.AppAWSMarketplaceChangeSet
		if err := db.WithContext(ctx).
			Select("change_set_id", "status").
			Where(app.AppAWSMarketplaceChangeSet{AppID: appID}).
			Where("change_set_id IN ?", ids).
			Find(&changeSets).Error; err != nil {
			return nil, fmt.Errorf("unable to get aws marketplace change sets: %w", err)
		}
		for _, cs := range changeSets {
			statuses[cs.ChangeSetID] = cs.Status
		}
	}

	newest := false
	for i := range revs {
		revs[i].Status = revisionStatus(&revs[i], statuses)
		if !newest && (revs[i].Status == app.AWSMarketplaceTemplateRevisionStatusLive || revs[i].Status == app.AWSMarketplaceTemplateRevisionStatusRetiring) {
			revs[i].Newest, newest = true, true
		}
	}
	return revs, nil
}

func revisionStatus(r *app.AppAWSMarketplaceTemplateRevision, statuses map[string]app.AWSMarketplaceChangeSetStatus) app.AWSMarketplaceTemplateRevisionStatus {
	if r.RetiredAt != nil {
		return app.AWSMarketplaceTemplateRevisionStatusRetired
	}
	if r.RetireChangeSetID != "" {
		switch statuses[r.RetireChangeSetID] {
		case app.AWSMarketplaceChangeSetStatusSucceeded:
			return app.AWSMarketplaceTemplateRevisionStatusRetired
		case app.AWSMarketplaceChangeSetStatusFailed, app.AWSMarketplaceChangeSetStatusCancelled:
		default:
			return app.AWSMarketplaceTemplateRevisionStatusRetiring
		}
	}
	if r.MarketplaceTemplateURL != "" || r.ChangeSetID == "" {
		return app.AWSMarketplaceTemplateRevisionStatusLive
	}
	switch statuses[r.ChangeSetID] {
	case app.AWSMarketplaceChangeSetStatusSucceeded:
		return app.AWSMarketplaceTemplateRevisionStatusLive
	case app.AWSMarketplaceChangeSetStatusFailed, app.AWSMarketplaceChangeSetStatusCancelled:
		return app.AWSMarketplaceTemplateRevisionStatusFailed
	default:
		return app.AWSMarketplaceTemplateRevisionStatusPending
	}
}

// SyncRevisions records the templates AWS lists as revisions. Callers outside
// the listing queue can race with it, so adopting a template that another
// caller adopted first is a no-op.
func SyncRevisions(ctx context.Context, db *gorm.DB, scope RevisionScope, entity map[string]any) ([]app.AppAWSMarketplaceTemplateRevision, []awsmarketplace.DeploymentTemplate, error) {
	if err := requireIDs(map[string]string{"org ID": scope.OrgID, "app ID": scope.AppID, "product ID": scope.ProductID}); err != nil {
		return nil, nil, err
	}
	deliveryOptionID, live, err := awsmarketplace.QuickLaunchTemplates(entity, scope.DeliveryOptionID)
	if err != nil {
		return nil, nil, err
	}
	revs, err := Revisions(ctx, db, scope.AppID)
	if err != nil {
		return nil, nil, err
	}

	now := time.Now()
	listed := map[string]bool{}
	for i, tpl := range live {
		if tpl.Title == "" {
			continue
		}
		listed[tpl.Title] = true
		rev := revisionTitled(revs, tpl.Title)
		if rev == nil {
			adopted := app.AppAWSMarketplaceTemplateRevision{
				CreatedByID:            scope.CreatedByID,
				OrgID:                  scope.OrgID,
				AppID:                  scope.AppID,
				CreatedAt:              now.Add(-time.Duration(i) * time.Millisecond),
				SaaSProductID:          scope.ProductID,
				DeliveryOptionID:       deliveryOptionID,
				Title:                  tpl.Title,
				MarketplaceTemplateURL: tpl.TemplateURL,
			}
			if err := db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&adopted).Error; err != nil {
				return nil, nil, fmt.Errorf("unable to record aws marketplace template %q: %w", tpl.Title, err)
			}
			continue
		}
		if rev.MarketplaceTemplateURL == tpl.TemplateURL && rev.RetiredAt == nil && rev.SaaSProductID == scope.ProductID && rev.DeliveryOptionID == deliveryOptionID {
			continue
		}
		if err := db.WithContext(ctx).Model(rev).Select("marketplace_template_url", "retired_at", "saas_product_id", "delivery_option_id").
			Updates(app.AppAWSMarketplaceTemplateRevision{
				MarketplaceTemplateURL: tpl.TemplateURL,
				SaaSProductID:          scope.ProductID,
				DeliveryOptionID:       deliveryOptionID,
			}).Error; err != nil {
			return nil, nil, fmt.Errorf("unable to update aws marketplace template revision %s: %w", rev.ID, err)
		}
	}

	for i := range revs {
		r := &revs[i]
		if listed[r.Title] || r.RetiredAt != nil || r.MarketplaceTemplateURL == "" || r.SaaSProductID != scope.ProductID {
			continue
		}
		if err := db.WithContext(ctx).Model(r).Update("retired_at", now).Error; err != nil {
			return nil, nil, fmt.Errorf("unable to retire aws marketplace template revision %s: %w", r.ID, err)
		}
	}

	revs, err = Revisions(ctx, db, scope.AppID)
	if err != nil {
		return nil, nil, err
	}
	return revs, live, nil
}

func revisionTitled(revs []app.AppAWSMarketplaceTemplateRevision, title string) *app.AppAWSMarketplaceTemplateRevision {
	var fallback *app.AppAWSMarketplaceTemplateRevision
	for i := range revs {
		if revs[i].Title != title {
			continue
		}
		if revs[i].Status != app.AWSMarketplaceTemplateRevisionStatusFailed {
			return &revs[i]
		}
		if fallback == nil {
			fallback = &revs[i]
		}
	}
	return fallback
}

func activeRevision(revs []app.AppAWSMarketplaceTemplateRevision, productID, hash string) *app.AppAWSMarketplaceTemplateRevision {
	for i := range revs {
		r := &revs[i]
		if r.PackageHash != hash || r.SaaSProductID != productID {
			continue
		}
		switch r.Status {
		case app.AWSMarketplaceTemplateRevisionStatusLive, app.AWSMarketplaceTemplateRevisionStatusPending, app.AWSMarketplaceTemplateRevisionStatusRetiring:
			return r
		}
	}
	return nil
}

func failedRevision(revs []app.AppAWSMarketplaceTemplateRevision, productID, hash string) *app.AppAWSMarketplaceTemplateRevision {
	for i := range revs {
		if r := &revs[i]; r.PackageHash == hash && r.SaaSProductID == productID && r.Status == app.AWSMarketplaceTemplateRevisionStatusFailed {
			return r
		}
	}
	return nil
}

func MatchRevision(revs []app.AppAWSMarketplaceTemplateRevision, keyPrefix string) *app.AppAWSMarketplaceTemplateRevision {
	if keyPrefix == "" {
		return nil
	}
	matches := func(r *app.AppAWSMarketplaceTemplateRevision) bool {
		if r.KeyPrefix == keyPrefix {
			return true
		}
		loc, ok := awsmarketplace.ParseTemplateURL(r.MarketplaceTemplateURL)
		return ok && loc.KeyPrefix == keyPrefix
	}
	var fallback *app.AppAWSMarketplaceTemplateRevision
	for i := range revs {
		if !matches(&revs[i]) {
			continue
		}
		if revs[i].Status != app.AWSMarketplaceTemplateRevisionStatusFailed {
			return &revs[i]
		}
		if fallback == nil {
			fallback = &revs[i]
		}
	}
	return fallback
}

func NewestRevision(revs []app.AppAWSMarketplaceTemplateRevision) *app.AppAWSMarketplaceTemplateRevision {
	for i := range revs {
		if revs[i].Newest {
			return &revs[i]
		}
	}
	return nil
}

// CountInstalls sets InstallCount on each revision from the template the
// app's installs last reported at phone home. Installs that never reported one
// are not counted.
func CountInstalls(ctx context.Context, db *gorm.DB, orgID, appID string, revs []app.AppAWSMarketplaceTemplateRevision) error {
	if err := requireIDs(map[string]string{"org ID": orgID, "app ID": appID}); err != nil {
		return err
	}
	var reported []struct {
		RevisionID string
		KeyPrefix  string
		Count      int
	}
	if err := db.WithContext(ctx).
		Model(&app.Install{}).
		Select("aws_marketplace_template->>'revision_id' AS revision_id, aws_marketplace_template->>'key_prefix' AS key_prefix, count(*) AS count").
		Where(app.Install{OrgID: orgID, AppID: appID}).
		Where("aws_marketplace_template IS NOT NULL").
		Group("1, 2").
		Scan(&reported).Error; err != nil {
		return fmt.Errorf("unable to count installs per aws marketplace template revision: %w", err)
	}
	for i := range revs {
		revs[i].InstallCount = 0
	}
	for _, r := range reported {
		resolved := ResolveInstallTemplate(revs, &app.InstallAWSMarketplaceTemplate{RevisionID: r.RevisionID, KeyPrefix: r.KeyPrefix})
		if resolved.Current == nil {
			continue
		}
		for i := range revs {
			if revs[i].ID == resolved.Current.ID {
				revs[i].InstallCount += r.Count
			}
		}
	}
	return nil
}

// unusedRevisions returns up to n listed revisions of the product that no
// install reports running, oldest first. The newest revision is never
// returned. revs must be newest first with InstallCount set.
func unusedRevisions(revs []app.AppAWSMarketplaceTemplateRevision, productID string, n int) []*app.AppAWSMarketplaceTemplateRevision {
	var out []*app.AppAWSMarketplaceTemplateRevision
	for i := len(revs) - 1; i >= 0 && len(out) < n; i-- {
		r := &revs[i]
		if r.Newest || r.Status != app.AWSMarketplaceTemplateRevisionStatusLive || r.InstallCount > 0 || r.SaaSProductID != productID || r.MarketplaceTemplateURL == "" {
			continue
		}
		out = append(out, r)
	}
	return out
}

type InstallTemplate struct {
	Current   *app.AppAWSMarketplaceTemplateRevision
	Latest    *app.AppAWSMarketplaceTemplateRevision
	UpToDate  bool
	UpdateURL string
}

func ResolveInstallTemplate(revs []app.AppAWSMarketplaceTemplateRevision, reported *app.InstallAWSMarketplaceTemplate) InstallTemplate {
	out := InstallTemplate{Latest: NewestRevision(revs)}
	if reported == nil {
		return out
	}
	for i := range revs {
		if reported.RevisionID != "" && revs[i].ID == reported.RevisionID {
			out.Current = &revs[i]
			break
		}
	}
	if out.Current == nil {
		out.Current = MatchRevision(revs, reported.KeyPrefix)
	}
	if out.Latest == nil {
		return out
	}
	out.UpToDate = out.Current != nil && out.Current.ID == out.Latest.ID
	if out.UpToDate || out.Latest.MarketplaceTemplateURL == "" {
		return out
	}
	stack, ok := awsmarketplace.ParseStackARN(reported.StackID)
	if !ok {
		return out
	}
	region := reported.Region
	if region == "" {
		region = stack.Region
	}
	if u, err := awsmarketplace.StackUpdateURL(region, reported.StackID, out.Latest.MarketplaceTemplateURL); err == nil {
		out.UpdateURL = u
	}
	return out
}
