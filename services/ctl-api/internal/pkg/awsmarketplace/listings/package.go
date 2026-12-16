package listings

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
)

const (
	RootTemplateKey = "template.json"

	packageRoot       = "pkg/"
	latestPackageKey  = "pkg/latest.json"
	hashPrefixLen     = 16
	latestPackageSize = 64 << 10
)

type PackageFile struct {
	Key  string
	Data []byte
}

// Bucket is the seller's package bucket. Get returns nil when the key does not
// exist.
type Bucket interface {
	Get(ctx context.Context, key string, limit int64) ([]byte, error)
	Put(ctx context.Context, key string, data []byte) error
}

type StageRequest struct {
	Submit bool
	// Force submits even when the package is already the newest template.
	Force             bool
	AgreementCheckURL string
	// RetireUnused makes room at the Quick Launch template limit by retiring,
	// in the same change set, the oldest listed templates no install reports
	// running.
	RetireUnused bool
}

type StagedPackage struct {
	Changed          bool   `json:"changed"`
	Hash             string `json:"hash"`
	PreviousHash     string `json:"previous_hash,omitempty"`
	Bucket           string `json:"bucket"`
	BucketRegion     string `json:"bucket_region"`
	KeyPrefix        string `json:"key_prefix"`
	TemplateURL      string `json:"template_url"`
	ChangeSetID      string `json:"change_set_id,omitempty"`
	DeliveryOptionID string `json:"delivery_option_id,omitempty"`
}

type LatestPackage struct {
	Hash               string `json:"hash"`
	AppConfigID        string `json:"app_config_id"`
	TemplateURL        string `json:"template_url"`
	SubmittedHash      string `json:"submitted_hash,omitempty"`
	SubmittedProductID string `json:"submitted_product_id,omitempty"`
	ChangeSetID        string `json:"change_set_id,omitempty"`
	AgreementCheckURL  string `json:"agreement_check_url,omitempty"`
}

func (m *LatestPackage) submittedTo(hash, productID string) bool {
	return m != nil && m.Hash == hash && m.SubmittedHash == hash && m.SubmittedProductID == productID
}

// ResolveSubmission checks the submission the marker records against the
// change sets Nuon recorded. AWS can reject the submitted change set after it
// starts, which leaves the package unsubmitted. The listing create change set
// submits the package it was staged with, but never writes the marker, so a
// succeeded create with the marker's template counts as its submission.
func ResolveSubmission(ctx context.Context, db *gorm.DB, appID, productID string, m *LatestPackage) error {
	if m == nil {
		return nil
	}
	if err := requireIDs(map[string]string{"app ID": appID}); err != nil {
		return err
	}
	if m.SubmittedHash != "" {
		rejected, err := changeSetRejected(ctx, db, appID, m.ChangeSetID)
		if err != nil {
			return err
		}
		if rejected {
			m.SubmittedHash, m.SubmittedProductID, m.ChangeSetID = "", "", ""
		}
	}
	if productID == "" || m.TemplateURL == "" || m.submittedTo(m.Hash, productID) {
		return nil
	}
	var create app.AppAWSMarketplaceChangeSet
	res := db.WithContext(ctx).
		Select("change_set_id").
		Where(app.AppAWSMarketplaceChangeSet{
			AppID:       appID,
			EntityID:    productID,
			Kind:        app.AWSMarketplaceChangeSetKindListingCreate,
			Status:      app.AWSMarketplaceChangeSetStatusSucceeded,
			TemplateURL: m.TemplateURL,
		}).
		Order("created_at DESC, id DESC").
		Limit(1).
		Find(&create)
	if res.Error != nil {
		return fmt.Errorf("unable to get listing create change set: %w", res.Error)
	}
	if res.RowsAffected > 0 {
		m.SubmittedHash, m.SubmittedProductID, m.ChangeSetID = m.Hash, productID, create.ChangeSetID
	}
	return nil
}

func changeSetRejected(ctx context.Context, db *gorm.DB, appID, changeSetID string) (bool, error) {
	if changeSetID == "" {
		return false, nil
	}
	var count int64
	if err := db.WithContext(ctx).
		Model(&app.AppAWSMarketplaceChangeSet{}).
		Where(app.AppAWSMarketplaceChangeSet{AppID: appID, ChangeSetID: changeSetID}).
		Where("status IN ?", []app.AWSMarketplaceChangeSetStatus{app.AWSMarketplaceChangeSetStatusFailed, app.AWSMarketplaceChangeSetStatusCancelled}).
		Count(&count).Error; err != nil {
		return false, fmt.Errorf("unable to get change set %s: %w", changeSetID, err)
	}
	return count > 0, nil
}

type StageDeps struct {
	DB   *gorm.DB
	L    *zap.Logger
	URLs awsmarketplace.DeliveryURLs
	// CreatedByID owns the change sets Stage records when the context carries
	// no account.
	CreatedByID string
	// Compile renders the package with its nested templates loaded from keyPrefix.
	Compile func(ctx context.Context, keyPrefix, agreementCheckURL string) ([]PackageFile, error)
	Seller  func(ctx context.Context) (Bucket, awsmarketplace.CatalogClient, error)
	// KeepAgreementCheckURL compiles with the agreement check URL of the last
	// staged package when the request sets none, so a package staged with a
	// custom URL is not resubmitted with the default one.
	KeepAgreementCheckURL bool
}

func PackageBucketRegion(mp *app.AppAWSMarketplaceConfig) string {
	if mp.PackageBucketRegion != "" {
		return mp.PackageBucketRegion
	}
	return awsmarketplace.Region
}

// Stage uploads the Quick Launch package to the seller's bucket when the
// compiled stack differs from the last staged one. With Submit, it also starts
// the change set that points Quick Launch at the package, unless that package
// was already submitted to the product.
func Stage(ctx context.Context, d StageDeps, mp *app.AppAWSMarketplaceConfig, req StageRequest) (*StagedPackage, error) {
	region := PackageBucketRegion(mp)

	bucket, catalog, err := d.Seller(ctx)
	if err != nil {
		return nil, err
	}
	latest, err := ReadLatestPackage(ctx, bucket)
	if err != nil {
		return nil, err
	}

	agreementCheckURL := req.AgreementCheckURL
	if agreementCheckURL == "" && d.KeepAgreementCheckURL && latest != nil {
		agreementCheckURL = latest.AgreementCheckURL
	}
	compile := func(prefix string) ([]PackageFile, error) {
		files, err := d.Compile(ctx, prefix, agreementCheckURL)
		if err != nil {
			return nil, stderr.ErrUser{Err: err, Description: err.Error()}
		}
		return files, nil
	}

	files, err := compile(packageRoot)
	if err != nil {
		return nil, err
	}
	hash := packageHash(files, mp.AppConfigID)
	prefix := packageRoot + hash[:hashPrefixLen] + "/"
	out := &StagedPackage{
		Hash:         hash,
		Bucket:       mp.PackageBucketName,
		BucketRegion: region,
		KeyPrefix:    prefix,
		TemplateURL:  objectURL(mp.PackageBucketName, region, prefix+RootTemplateKey),
	}
	if latest != nil {
		out.PreviousHash = latest.Hash
	}

	marker := LatestPackage{Hash: hash, AppConfigID: mp.AppConfigID, TemplateURL: out.TemplateURL, AgreementCheckURL: agreementCheckURL}
	if latest.submittedTo(hash, mp.SaaSProductID) {
		marker.SubmittedHash, marker.SubmittedProductID, marker.ChangeSetID = latest.SubmittedHash, latest.SubmittedProductID, latest.ChangeSetID
	}
	if req.Submit {
		if err := refreshTemplateChangeSets(ctx, d, catalog, mp); err != nil {
			return nil, err
		}
		if err := ResolveSubmission(ctx, d.DB, mp.AppID, mp.SaaSProductID, &marker); err != nil {
			return nil, err
		}
	}

	out.Changed = latest == nil || latest.Hash != hash
	if out.Changed || req.Force {
		files, err := compile(prefix)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			if err := bucket.Put(ctx, prefix+f.Key, f.Data); err != nil {
				return nil, err
			}
		}
		if err := writeLatestPackage(ctx, bucket, marker); err != nil {
			return nil, err
		}
	}

	urls := d.URLs
	submit := req.Submit && (marker.SubmittedHash != hash || req.Force)
	var entity map[string]any
	var revision string
	var add *awsmarketplace.DeploymentTemplate
	var reuse *app.AppAWSMarketplaceTemplateRevision
	var retire []*app.AppAWSMarketplaceTemplateRevision
	if req.Submit {
		entity, revision, err = catalog.DescribeEntityRevision(ctx, mp.SaaSProductID)
		if err != nil {
			return nil, err
		}
		if revision, err = RetryRevision(ctx, d.DB, mp.AppID, mp.SaaSProductID, revision); err != nil {
			return nil, err
		}
		match, err := awsmarketplace.QuickLaunchURLsMatch(entity, mp.DeliveryOptionID, urls)
		if err != nil {
			return nil, stderr.ErrUser{Err: err, Description: err.Error()}
		}
		revs, live, err := SyncRevisions(ctx, d.DB, RevisionScope{
			OrgID:            mp.OrgID,
			AppID:            mp.AppID,
			CreatedByID:      d.CreatedByID,
			ProductID:        mp.SaaSProductID,
			DeliveryOptionID: mp.DeliveryOptionID,
		}, entity)
		if err != nil {
			return nil, err
		}
		active := activeRevision(revs, mp.SaaSProductID, hash)
		// A live revision of this package that is no longer the newest is a
		// rollback: it is published again so buyers launch it, and the newer
		// template can then be retired.
		current := active != nil && (active.Newest || active.Status == app.AWSMarketplaceTemplateRevisionStatusPending)
		if active != nil && !current {
			submit = true
		}
		switch {
		case submit && current && !req.Force:
			if match {
				submit = false
				marker.SubmittedHash, marker.SubmittedProductID, marker.ChangeSetID = hash, mp.SaaSProductID, active.ChangeSetID
				if err := writeLatestPackage(context.WithoutCancel(ctx), bucket, marker); err != nil {
					return nil, err
				}
			}
		case submit:
			add = &awsmarketplace.DeploymentTemplate{TemplateURL: out.TemplateURL}
			if current && active.Status == app.AWSMarketplaceTemplateRevisionStatusPending {
				// AWS returns the existing change set for a repeated request
				// token, so a forced retry of a stale change set needs its own.
				reuse = active
				revision += "\x00" + active.ChangeSetID
			} else {
				reuse = failedRevision(revs, mp.SaaSProductID, hash)
			}
			if reuse != nil {
				add.Title = reuse.Title
			} else {
				base, err := AppTemplateTitleBase(ctx, d.DB, mp.AppID)
				if err != nil {
					return nil, err
				}
				add.Title = NextTemplateTitle(base, time.Now(), live, revs)
			}
			if over := len(live) + 1 - awsmarketplace.MaxQuickLaunchTemplates; req.RetireUnused && over > 0 {
				if err := CountInstalls(ctx, d.DB, mp.OrgID, mp.AppID, revs); err != nil {
					return nil, err
				}
				if unused := unusedRevisions(revs, mp.SaaSProductID, over); len(unused) == over {
					retire = unused
				}
			}
		}
		submit = submit || !match
	}

	if submit {
		retireTitles := make([]string, 0, len(retire))
		for _, r := range retire {
			retireTitles = append(retireTitles, r.Title)
		}
		change, deliveryOptionID, err := awsmarketplace.QuickLaunchTemplateChangeRetiring(mp.SaaSProductID, mp.DeliveryOptionID, add, retireTitles, urls, entity)
		var limit *awsmarketplace.TemplateLimitError
		if errors.As(err, &limit) {
			desc := fmt.Sprintf("the Quick Launch delivery option already lists %d templates, the AWS Marketplace limit: retire an old revision with `nuon marketplace templates retire <revision-id>` (list them with `nuon marketplace templates list`), then publish again",
				limit.Count)
			if req.RetireUnused {
				desc = fmt.Sprintf("the Quick Launch delivery option already lists %d templates, the AWS Marketplace limit, and installs still run every older template, so none was retired automatically: retire one with `nuon marketplace templates retire <revision-id>` (list them with `nuon marketplace templates list`), then publish again",
					limit.Count)
			}
			return nil, stderr.ErrUser{Err: err, Description: desc}
		}
		if err != nil {
			return nil, stderr.ErrUser{Err: err, Description: err.Error()}
		}
		id, err := catalog.StartChangeSet(ctx, "nuon-quick-launch-"+hash[:hashPrefixLen], awsmarketplace.ChangeRequestToken("nuon-tpl-", revision, change), []awsmarketplace.Change{change})
		if err != nil {
			return nil, err
		}
		doneCtx := context.WithoutCancel(ctx)
		out.ChangeSetID = id
		out.DeliveryOptionID = deliveryOptionID
		RecordChangeSet(doneCtx, d.DB, d.L, &app.AppAWSMarketplaceChangeSet{
			CreatedByID:    d.CreatedByID,
			OrgID:          mp.OrgID,
			AppID:          mp.AppID,
			AppConfigID:    mp.AppConfigID,
			ChangeSetID:    id,
			Name:           "nuon-quick-launch-" + hash[:hashPrefixLen],
			EntityID:       mp.SaaSProductID,
			Kind:           app.AWSMarketplaceChangeSetKindQuickLaunchTemplate,
			PackageHash:    hash,
			TemplateURL:    out.TemplateURL,
			FulfillmentURL: urls.FulfillmentURL,
			LaunchURL:      urls.LaunchURL,
		})
		if add != nil {
			recordRevision(doneCtx, d, mp, reuse, &app.AppAWSMarketplaceTemplateRevision{
				CreatedByID:      d.CreatedByID,
				OrgID:            mp.OrgID,
				AppID:            mp.AppID,
				AppConfigID:      mp.AppConfigID,
				SaaSProductID:    mp.SaaSProductID,
				DeliveryOptionID: deliveryOptionID,
				Title:            add.Title,
				PackageHash:      hash,
				KeyPrefix:        prefix,
				TemplateURL:      out.TemplateURL,
				ChangeSetID:      id,
			})
		}
		for _, r := range retire {
			if err := d.DB.WithContext(doneCtx).Model(r).Update("retire_change_set_id", id).Error; err != nil {
				d.L.Warn("unable to record aws marketplace template retirement",
					zap.String("app_id", mp.AppID),
					zap.String("revision_id", r.ID),
					zap.String("change_set_id", id),
					zap.Error(err))
			}
		}
		marker.SubmittedHash, marker.SubmittedProductID, marker.ChangeSetID = hash, mp.SaaSProductID, id
		if err := writeLatestPackage(doneCtx, bucket, marker); err != nil {
			return nil, err
		}
	} else if change, ok := awsmarketplace.FulfillmentURLChange(mp.SaaSProductID, entity, urls); req.Submit && ok {
		name := "nuon-fulfillment-" + hash[:hashPrefixLen]
		id, err := catalog.StartChangeSet(ctx, name, awsmarketplace.ChangeRequestToken("nuon-ful-", revision, change), []awsmarketplace.Change{change})
		if err != nil {
			return nil, err
		}
		out.ChangeSetID = id
		RecordChangeSet(context.WithoutCancel(ctx), d.DB, d.L, &app.AppAWSMarketplaceChangeSet{
			CreatedByID:    d.CreatedByID,
			OrgID:          mp.OrgID,
			AppID:          mp.AppID,
			AppConfigID:    mp.AppConfigID,
			ChangeSetID:    id,
			Name:           name,
			EntityID:       mp.SaaSProductID,
			Kind:           app.AWSMarketplaceChangeSetKindFulfillmentURL,
			PackageHash:    hash,
			FulfillmentURL: urls.FulfillmentURL,
		})
	} else if marker.SubmittedHash == hash {
		out.ChangeSetID = marker.ChangeSetID
	}
	if req.Submit {
		if err := ClearAutoPublishFailures(context.WithoutCancel(ctx), d.DB, mp.AppID); err != nil {
			d.L.Warn("unable to clear aws marketplace auto publish failures", zap.String("app_id", mp.AppID), zap.Error(err))
		}
	}
	return out, nil
}

var refreshedChangeSetKinds = []app.AWSMarketplaceChangeSetKind{
	app.AWSMarketplaceChangeSetKindQuickLaunchTemplate,
	app.AWSMarketplaceChangeSetKindQuickLaunchRetire,
}

const maxRefreshedChangeSets = 20

// refreshTemplateChangeSets reads from AWS the template change sets of the
// product that are still running in the database. Nothing follows a change set
// started over the API to its end, so without this a change set AWS rejected
// would keep its revision pending and its package marked submitted, and the
// next publish would not retry it. A change set that cannot be read keeps its
// stored status.
func refreshTemplateChangeSets(ctx context.Context, d StageDeps, catalog awsmarketplace.CatalogClient, mp *app.AppAWSMarketplaceConfig) error {
	if err := requireIDs(map[string]string{"app ID": mp.AppID, "product ID": mp.SaaSProductID}); err != nil {
		return err
	}
	var sets []app.AppAWSMarketplaceChangeSet
	if err := d.DB.WithContext(ctx).
		Where(app.AppAWSMarketplaceChangeSet{AppID: mp.AppID, EntityID: mp.SaaSProductID}).
		Where("kind IN ?", refreshedChangeSetKinds).
		Where("status NOT IN ?", terminalChangeSetStatuses).
		Order("created_at DESC, id DESC").
		Limit(maxRefreshedChangeSets).
		Find(&sets).Error; err != nil {
		return fmt.Errorf("unable to get running template change sets: %w", err)
	}
	for i := range sets {
		if _, err := RefreshChangeSet(ctx, d.DB, d.L, catalog, &sets[i], 0); err != nil {
			d.L.Warn("unable to refresh aws marketplace change set",
				zap.String("app_id", mp.AppID),
				zap.String("change_set_id", sets[i].ChangeSetID),
				zap.Error(err))
		}
	}
	return nil
}

func recordRevision(ctx context.Context, d StageDeps, mp *app.AppAWSMarketplaceConfig, reuse, rev *app.AppAWSMarketplaceTemplateRevision) {
	var err error
	if reuse != nil {
		err = d.DB.WithContext(ctx).Model(reuse).
			Select("app_config_id", "delivery_option_id", "key_prefix", "template_url", "change_set_id").
			Updates(rev).Error
	} else {
		err = d.DB.WithContext(ctx).Create(rev).Error
	}
	if err != nil {
		d.L.Warn("unable to record aws marketplace template revision",
			zap.String("app_id", mp.AppID),
			zap.String("change_set_id", rev.ChangeSetID),
			zap.Error(err))
	}
}

// packageHash ignores the app config ID so a new config with the same stack
// hashes the same and does not trigger a new Marketplace submission.
func packageHash(files []PackageFile, appConfigID string) string {
	sorted := append([]PackageFile(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Key < sorted[j].Key })
	h := sha256.New()
	for _, f := range sorted {
		data := f.Data
		if appConfigID != "" {
			data = bytes.ReplaceAll(data, []byte(appConfigID), []byte("__NUON_APP_CONFIG_ID__"))
		}
		fmt.Fprintf(h, "%s\x00%d\x00", f.Key, len(data))
		h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func objectURL(bucket, region, key string) string {
	return fmt.Sprintf("https://%s.s3.%s.amazonaws.com/%s", bucket, region, key)
}

func ReadLatestPackage(ctx context.Context, bucket Bucket) (*LatestPackage, error) {
	data, err := bucket.Get(ctx, latestPackageKey, latestPackageSize+1)
	if err != nil || data == nil {
		return nil, err
	}
	if len(data) > latestPackageSize {
		return nil, stderr.ErrUser{
			Err:         fmt.Errorf("%s is over %d bytes", latestPackageKey, latestPackageSize),
			Description: fmt.Sprintf("the package bucket's %s is over %d bytes and was not written by Nuon: delete it and stage again", latestPackageKey, latestPackageSize),
		}
	}
	var latest LatestPackage
	if err := json.Unmarshal(data, &latest); err != nil {
		return nil, nil
	}
	return &latest, nil
}

func writeLatestPackage(ctx context.Context, bucket Bucket, latest LatestPackage) error {
	data, err := json.Marshal(latest)
	if err != nil {
		return err
	}
	return bucket.Put(ctx, latestPackageKey, data)
}

type s3Bucket struct {
	client *s3.Client
	name   string
}

func NewS3Bucket(sellerCfg aws.Config, name, region string) Bucket {
	cfg := sellerCfg.Copy()
	cfg.Region = region
	return &s3Bucket{client: s3.NewFromConfig(cfg), name: name}
}

func (b *s3Bucket) Get(ctx context.Context, key string, limit int64) ([]byte, error) {
	obj, err := b.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(b.name), Key: aws.String(key)})
	if err != nil {
		var noKey *s3types.NoSuchKey
		if errors.As(err, &noKey) {
			return nil, nil
		}
		return nil, fmt.Errorf("unable to read %s from %s: %w", key, b.name, err)
	}
	defer obj.Body.Close()
	data, err := io.ReadAll(io.LimitReader(obj.Body, limit))
	if err != nil {
		return nil, fmt.Errorf("unable to read %s from %s: %w", key, b.name, err)
	}
	return data, nil
}

func (b *s3Bucket) Put(ctx context.Context, key string, data []byte) error {
	contentType := "application/x-yaml"
	if ext := path.Ext(key); ext == ".json" || ext == ".template" {
		contentType = "application/json"
	}
	if _, err := b.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(b.name),
		Key:         aws.String(key),
		Body:        bytes.NewReader(data),
		ContentType: aws.String(contentType),
	}); err != nil {
		return fmt.Errorf("unable to upload %s to %s: %w", key, b.name, err)
	}
	return nil
}
