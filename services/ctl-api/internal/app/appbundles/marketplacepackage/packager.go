package marketplacepackage

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks/cloudformation"
)

type SellerAWSConfig func(ctx context.Context, orgID, connectionID string) (aws.Config, error)

// Packager compiles an app config's AWS Marketplace package and stages it in
// the seller's bucket.
type Packager struct {
	db     *gorm.DB
	cfg    *internal.Config
	l      *zap.Logger
	seller SellerAWSConfig
}

func New(db *gorm.DB, cfg *internal.Config, l *zap.Logger, seller SellerAWSConfig) *Packager {
	return &Packager{db: db, cfg: cfg, l: l, seller: seller}
}

// Package compiles cfg into the files of its Marketplace package.
func (p *Packager) Package(ctx context.Context, cfg *app.AppConfig, pkg *cloudformation.MarketplacePackage) ([]listings.PackageFile, error) {
	root, nested, err := p.Template(ctx, cfg, pkg)
	if err != nil {
		return nil, err
	}
	return Files(root, nested)
}

// StageDeps returns what listings.Stage needs to stage cfg's package.
func (p *Packager) StageDeps(cfg *app.AppConfig, mp *app.AppAWSMarketplaceConfig) listings.StageDeps {
	region := listings.PackageBucketRegion(mp)
	return listings.StageDeps{
		DB:   p.db,
		L:    p.l,
		URLs: listings.DeliveryURLs(awsmarketplace.PlaneDeliveryURLs(p.cfg.MarketplacePublicBaseURL()), mp),
		Compile: func(ctx context.Context, keyPrefix, agreementCheckURL string) ([]listings.PackageFile, error) {
			return p.Package(ctx, cfg, &cloudformation.MarketplacePackage{
				S3BucketName:      mp.PackageBucketName,
				S3BucketRegion:    region,
				S3KeyPrefix:       keyPrefix,
				AgreementCheckURL: agreementCheckURL,
			})
		},
		Seller: func(ctx context.Context) (listings.Bucket, awsmarketplace.CatalogClient, error) {
			sellerCfg, err := p.seller(ctx, cfg.OrgID, mp.SellerCloudConnectionID)
			if err != nil {
				return nil, nil, err
			}
			return listings.NewS3Bucket(sellerCfg, mp.PackageBucketName, region), awsmarketplace.NewCatalog(sellerCfg), nil
		},
	}
}

func Files(root []byte, nested []NestedTemplate) ([]listings.PackageFile, error) {
	files := []listings.PackageFile{{Key: listings.RootTemplateKey, Data: root}}
	for _, n := range nested {
		if n.data == nil {
			return nil, fmt.Errorf("nested template %s was not checked when the template was compiled", n.key)
		}
		files = append(files, listings.PackageFile{Key: n.key, Data: n.data})
	}
	return files, nil
}
