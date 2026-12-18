package apps

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/marketplacecatalog"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/oci/marketplacecopy"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

// MarketplaceRunnerRelease controls runner and app image copies for `nuon marketplace release`.
type MarketplaceRunnerRelease struct {
	AppImages  bool
	Copy       bool
	Tag        string
	Source     string
	Repository string
	AWSProfile string
	DryRun     bool
	RecordOnly bool
}

// Copies reports whether the release copies and records the runner image.
// Naming a runner tag, source or repository asks for the copy.
func (r *MarketplaceRunnerRelease) Copies() bool {
	return r.Copy || r.Tag != "" || r.Source != "" || r.Repository != ""
}

// marketplaceReleaseOutput keeps the change set fields at the top level, where
// the command printed them before it could copy the runner.
type marketplaceReleaseOutput struct {
	*models.AwsmarketplaceChangeSet
	AppImages   []*marketplacecopy.Result                        `json:"app_images,omitempty"`
	Runner      *marketplacecopy.Result                          `json:"runner,omitempty"`
	RunnerImage *models.ServiceAWSMarketplaceRunnerImageRecorded `json:"runner_image,omitempty"`
	Images      []string                                         `json:"images,omitempty"`
	DryRun      bool                                             `json:"dry_run,omitempty"`
}

const marketplaceCatalog = "AWSMarketplace"

var (
	marketplaceReleasePollInterval = marketplaceChangeSetPollInterval

	releaseDestinationAuth  = marketplaceDestinationAuth
	releaseCopyAppImage     = marketplacecopy.CopyAppImage
	releaseCopy             = marketplacecopy.Copy
	releaseImageDigest      = marketplaceDestinationDigest
	releaseContainerProduct = marketplaceContainerProduct
)

func marketplaceAWSConfig(ctx context.Context, profile string) (aws.Config, error) {
	opts := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(marketplacecopy.RegistryRegion)}
	if profile != "" {
		opts = append(opts, awsconfig.WithSharedConfigProfile(profile))
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return aws.Config{}, fmt.Errorf("unable to load AWS credentials: %w", err)
	}
	return cfg, nil
}

func marketplaceDestinationAuth(ctx context.Context, profile string) (authn.Authenticator, error) {
	cfg, err := marketplaceAWSConfig(ctx, profile)
	if err != nil {
		return nil, err
	}
	return marketplacecopy.ECRAuthenticator(ctx, cfg)
}

func marketplaceDestinationDigest(ctx context.Context, dst name.Tag, profile string) (string, error) {
	auth, err := releaseDestinationAuth(ctx, profile)
	if err != nil {
		return "", err
	}
	desc, err := remote.Head(dst, remote.WithContext(ctx), remote.WithAuth(auth))
	if marketplacecopy.IsNotFound(err) {
		return "", &ui.CLIUserError{Msg: fmt.Sprintf("%s is not in the AWS Marketplace registry; run nuon marketplace release --runner to copy it", dst)}
	}
	if err != nil {
		return "", fmt.Errorf("unable to read %s: %w", dst, err)
	}
	return desc.Digest.String(), nil
}

// marketplaceContainerProduct returns the container product entity details,
// which list the images of every version.
func marketplaceContainerProduct(ctx context.Context, productID, profile string) (map[string]any, error) {
	cfg, err := marketplaceAWSConfig(ctx, profile)
	if err != nil {
		return nil, err
	}
	out, err := marketplacecatalog.NewFromConfig(cfg).DescribeEntity(ctx, &marketplacecatalog.DescribeEntityInput{
		Catalog:  aws.String(marketplaceCatalog),
		EntityId: aws.String(productID),
	})
	if err != nil {
		return nil, fmt.Errorf("unable to describe container product %s; the AWS credentials need aws-marketplace:DescribeEntity: %w", productID, err)
	}
	var details map[string]any
	if err := json.Unmarshal([]byte(aws.ToString(out.Details)), &details); err != nil {
		return nil, fmt.Errorf("unable to decode container product %s: %w", productID, err)
	}
	return details, nil
}

// containerProductPublishes reports whether any version of a container product
// entity lists the image, by tag or by digest.
func containerProductPublishes(details map[string]any, img *marketplacecopy.Result) bool {
	want := map[string]bool{img.Image(): true}
	if img.Digest != "" {
		want[img.Repository+"@"+img.Digest] = true
	}
	return containsAnyString(details["Versions"], want)
}

func containsAnyString(v any, want map[string]bool) bool {
	switch v := v.(type) {
	case string:
		return want[v]
	case []any:
		return slices.ContainsFunc(v, func(e any) bool { return containsAnyString(e, want) })
	case map[string]any:
		for _, e := range v {
			if containsAnyString(e, want) {
				return true
			}
		}
	}
	return false
}

func verifyMarketplacePublished(ctx context.Context, productID string, img *marketplacecopy.Result, profile string) error {
	if productID == "" {
		return &ui.CLIUserError{Msg: "the app's aws_marketplace config has no container_product_id, so there is no container version to check the runner image against"}
	}
	details, err := releaseContainerProduct(ctx, productID, profile)
	if err != nil {
		return err
	}
	if !containerProductPublishes(details, img) {
		return &ui.CLIUserError{Msg: fmt.Sprintf("%s is not in any version of container product %s, so runners could not pull it. Publish it with nuon marketplace release --runner, or wait for that release's change set to succeed, then record it", img.Image(), productID)}
	}
	return nil
}

// verifyMarketplaceDigest makes sure the tag runners pull still resolves to the
// digest being recorded, because runners pull by tag.
func verifyMarketplaceDigest(ctx context.Context, img *marketplacecopy.Result, profile string) error {
	dst, err := name.NewTag(img.Image())
	if err != nil {
		return fmt.Errorf("invalid runner image %q: %w", img.Image(), err)
	}
	digest, err := releaseImageDigest(ctx, dst, profile)
	if err != nil {
		return err
	}
	if digest != img.Digest {
		return fmt.Errorf("%s resolves to %s, not the copied %s; release the runner under a new tag", img.Image(), digest, img.Digest)
	}
	return nil
}

func (s *Service) MarketplaceRelease(ctx context.Context, appID string, req *models.ServiceCreateAWSMarketplaceContainerVersionRequest, runner *MarketplaceRunnerRelease, wait bool, timeout time.Duration, asJSON bool) error {
	appID, err := s.bundleAppID(ctx, appID)
	if err != nil {
		return ui.PrintError(err)
	}
	if runner.RecordOnly {
		return s.marketplaceRecordOnly(ctx, appID, req, runner, asJSON)
	}
	if req.Version == "" {
		return ui.PrintError(&ui.CLIUserError{Msg: "--version is required"})
	}
	copies := runner.Copies() || runner.AppImages
	if !copies && len(req.Images) == 0 {
		return ui.PrintError(&ui.CLIUserError{Msg: "nothing to release: pass --image, --app-images, or --runner"})
	}
	wait = wait || copies
	if wait && timeout <= 0 {
		return ui.PrintError(&ui.CLIUserError{Msg: "--timeout must be positive"})
	}

	out := marketplaceReleaseOutput{DryRun: runner.DryRun}
	if runner.AppImages {
		out.AppImages, err = s.copyMarketplaceAppImages(ctx, appID, runner)
		if err != nil {
			return ui.PrintError(err)
		}
		for _, img := range out.AppImages {
			req.AppBuildIds = append(req.AppBuildIds, img.Tag)
			if !slices.Contains(req.Images, img.Image()) {
				req.Images = append(req.Images, img.Image())
			}
			if !asJSON {
				ui.Printf("%s -> %s (%s)\n", img.Source, img.Image(), img.Action)
			}
		}
	}
	var copied *marketplacecopy.Result
	if runner.Copies() {
		copied, err = s.copyMarketplaceRunner(ctx, appID, runner)
		if err != nil {
			return ui.PrintError(err)
		}
		out.Runner = copied
		if !slices.Contains(req.Images, copied.Image()) {
			req.Images = append([]string{copied.Image()}, req.Images...)
		}
	}
	out.Images = req.Images

	if !asJSON && copied != nil {
		renderRunnerCopy(&out)
	}
	if runner.DryRun {
		if asJSON {
			ui.PrintJSON(out)
			return nil
		}
		ui.Printf("\nDry run: nothing was copied, recorded, or published. Version %s would include:\n  %s\n", req.Version, strings.Join(req.Images, "\n  "))
		return nil
	}

	cs, err := s.api.CreateAppAWSMarketplaceContainerVersion(ctx, appID, req)
	if err != nil {
		if copied != nil {
			err = fmt.Errorf("copied %s but could not publish the version: %w", copied.Image(), err)
		}
		return ui.PrintError(err)
	}

	if wait {
		final, err := s.pollMarketplaceChangeSet(ctx, appID, cs.ID, timeout, marketplaceReleasePollInterval, asJSON)
		if err != nil {
			if final != nil && !asJSON {
				_ = renderChangeSet(final, false)
			}
			if copied != nil {
				err = unrecordedRunnerError(err, final != nil, appID, cs.ID, copied, runner)
			}
			return ui.PrintError(err)
		}
		cs = final
	}

	if copied != nil {
		if err := verifyMarketplaceDigest(ctx, copied, runner.AWSProfile); err != nil {
			return ui.PrintError(fmt.Errorf("version %s is published but the runner image was not recorded, so runners keep their current image: %w", req.Version, err))
		}
		out.RunnerImage, err = s.recordMarketplaceRunner(ctx, appID, copied)
		if err != nil {
			return ui.PrintError(fmt.Errorf("version %s is published but recording %s failed: %w\nRecord it with: %s", req.Version, copied.Image(), err, recordOnlyCommand(appID, copied, runner)))
		}
	}

	if asJSON {
		if !copies {
			ui.PrintJSON(cs)
			return nil
		}
		out.AwsmarketplaceChangeSet = cs
		ui.PrintJSON(out)
		return nil
	}
	if err := renderChangeSet(cs, false); err != nil {
		return err
	}
	if out.RunnerImage != nil {
		ui.Printf("\nRecorded %s. %d runner group(s) of the app's Marketplace installs will pull it the next time their container restarts.\n", copied.Image(), out.RunnerImage.UpdatedRunnerGroups)
	}
	if !wait {
		ui.Printf("\nAWS Marketplace scans the images before the version is available.\nStatus: nuon marketplace change-set %s --app-id %s --wait\n", cs.ID, appID)
	}
	return nil
}

func (s *Service) marketplaceRecordOnly(ctx context.Context, appID string, req *models.ServiceCreateAWSMarketplaceContainerVersionRequest, runner *MarketplaceRunnerRelease, asJSON bool) error {
	if len(req.Images) > 0 || runner.AppImages {
		return ui.PrintError(&ui.CLIUserError{Msg: "--record-only records an already published runner image; it cannot be combined with --image or --app-images"})
	}
	target, err := s.api.GetAppAWSMarketplaceRunnerImage(ctx, appID)
	if err != nil {
		return ui.PrintError(err)
	}
	dst, err := marketplaceRunnerDestination(target, runner)
	if err != nil {
		return ui.PrintError(err)
	}
	digest, err := releaseImageDigest(ctx, dst, runner.AWSProfile)
	if err != nil {
		return ui.PrintError(err)
	}
	image := &marketplacecopy.Result{Repository: dst.Context().Name(), Tag: dst.TagStr(), Digest: digest, DryRun: runner.DryRun}
	if err := verifyMarketplacePublished(ctx, target.ContainerProductID, image, runner.AWSProfile); err != nil {
		return ui.PrintError(err)
	}
	out := marketplaceReleaseOutput{Runner: image, Images: []string{image.Image()}, DryRun: runner.DryRun}
	if runner.DryRun {
		if asJSON {
			ui.PrintJSON(out)
			return nil
		}
		ui.Printf("Dry run: nothing was recorded. Would record %s at %s.\n", image.Image(), digest)
		return nil
	}

	out.RunnerImage, err = s.recordMarketplaceRunner(ctx, appID, image)
	if err != nil {
		return ui.PrintError(err)
	}
	if asJSON {
		ui.PrintJSON(out)
		return nil
	}
	ui.Printf("Recorded %s at %s. %d runner group(s) of the app's Marketplace installs will pull it the next time their container restarts.\n", image.Image(), digest, out.RunnerImage.UpdatedRunnerGroups)
	return nil
}

func (s *Service) recordMarketplaceRunner(ctx context.Context, appID string, copied *marketplacecopy.Result) (*models.ServiceAWSMarketplaceRunnerImageRecorded, error) {
	return s.api.CreateAppAWSMarketplaceRunnerImage(ctx, appID, &models.ServiceCreateAWSMarketplaceRunnerImageRequest{
		Repository:   copied.Repository,
		Tag:          copied.Tag,
		Digest:       copied.Digest,
		SourceImage:  copied.Source,
		SourceDigest: copied.SourceDigest,
	})
}

func recordOnlyCommand(appID string, copied *marketplacecopy.Result, runner *MarketplaceRunnerRelease) string {
	cmd := fmt.Sprintf("nuon marketplace release --record-only --app-id %s --runner-tag %s --runner-repository %s", appID, copied.Tag, copied.Repository)
	if runner.AWSProfile != "" {
		cmd += " --aws-profile " + runner.AWSProfile
	}
	return cmd
}

func unrecordedRunnerError(waitErr error, changeSetEnded bool, appID, changeSetID string, copied *marketplacecopy.Result, runner *MarketplaceRunnerRelease) error {
	if changeSetEnded {
		return fmt.Errorf("%w\n%s was copied but not recorded, so runners keep their current image. Fix the problem and run the same release command again; images that are already copied are skipped.", waitErr, copied.Image())
	}
	return fmt.Errorf("%w\n%s was copied but not recorded, so runners keep their current image. Once the version is published (check with: nuon marketplace change-set %s --app-id %s --wait), record it with:\n  %s", waitErr, copied.Image(), changeSetID, appID, recordOnlyCommand(appID, copied, runner))
}

func (s *Service) copyMarketplaceAppImages(ctx context.Context, appID string, opts *MarketplaceRunnerRelease) ([]*marketplacecopy.Result, error) {
	targets, err := s.api.GetAppAWSMarketplaceImages(ctx, appID)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, &ui.CLIUserError{Msg: "--app-images: no images in the current Marketplace app config"}
	}
	seller, err := releaseDestinationAuth(ctx, opts.AWSProfile)
	if err != nil {
		return nil, err
	}
	images := make([]*marketplacecopy.Result, 0, len(targets))
	for _, target := range targets {
		if target == nil || target.BuildID == "" {
			return nil, fmt.Errorf("missing build ID for Marketplace app image")
		}
		src, err := name.NewDigest(target.Source, name.StrictValidation)
		if err != nil {
			return nil, fmt.Errorf("invalid app image source for build %s: %w", target.BuildID, err)
		}
		dst, err := name.NewTag(target.Destination, name.StrictValidation)
		if err != nil || dst.Context().RegistryStr() != marketplacecopy.Registry || dst.TagStr() != target.BuildID {
			return nil, fmt.Errorf("invalid AWS Marketplace destination %q for build %s", target.Destination, target.BuildID)
		}
		if target.Kind == "artifact" {
			img, err := s.copyMarketplaceArtifact(ctx, appID, target, dst, opts.DryRun)
			if err != nil {
				return nil, err
			}
			images = append(images, img)
			continue
		}
		img, err := releaseCopyAppImage(ctx, marketplacecopy.Request{
			Source:                  src,
			Destination:             dst,
			SourceKeychain:          authn.DefaultKeychain,
			AnonymousSourceFallback: true,
			DestinationAuth:         seller,
			DryRun:                  opts.DryRun,
		})
		if err != nil {
			return nil, fmt.Errorf("unable to copy %s to %s: %w", src, dst, err)
		}
		images = append(images, img)
	}
	return images, nil
}

func (s *Service) copyMarketplaceRunner(ctx context.Context, appID string, opts *MarketplaceRunnerRelease) (*marketplacecopy.Result, error) {
	target, err := s.api.GetAppAWSMarketplaceRunnerImage(ctx, appID)
	if err != nil {
		return nil, err
	}
	src, dst, err := marketplaceRunnerRefs(target, opts)
	if err != nil {
		return nil, err
	}
	auth, err := releaseDestinationAuth(ctx, opts.AWSProfile)
	if err != nil {
		return nil, err
	}
	return releaseCopy(ctx, marketplacecopy.Request{
		Source:                  src,
		Destination:             dst,
		SourceKeychain:          authn.DefaultKeychain,
		DestinationOptions:      []remote.Option{remote.WithAuth(auth)},
		DryRun:                  opts.DryRun,
		AnonymousSourceFallback: true,
	})
}

func marketplaceRunnerDestination(target *models.ServiceAWSMarketplaceRunnerImageTarget, opts *MarketplaceRunnerRelease) (name.Tag, error) {
	tag := generics.FirstNonEmptyString(opts.Tag, target.SourceTag)
	if tag == "" || tag == "latest" {
		return name.Tag{}, &ui.CLIUserError{Msg: "pass --runner-tag with a runner version; AWS Marketplace images need a fixed tag, not latest"}
	}

	repository := generics.FirstNonEmptyString(opts.Repository, target.Repository)
	if repository == "" {
		return name.Tag{}, &ui.CLIUserError{Msg: "the app's aws_marketplace config has no repository_prefix; set it, or pass --runner-repository"}
	}
	if host, _, ok := strings.Cut(repository, "/"); !ok || !strings.ContainsAny(host, ".:") {
		repository = marketplacecopy.Registry + "/" + strings.TrimPrefix(repository, "/")
	} else if host != marketplacecopy.Registry {
		return name.Tag{}, &ui.CLIUserError{Msg: fmt.Sprintf("--runner-repository must be in the AWS Marketplace registry %s", marketplacecopy.Registry)}
	}

	dstRepo, err := name.NewRepository(repository)
	if err != nil {
		return name.Tag{}, &ui.CLIUserError{Msg: fmt.Sprintf("invalid runner repository %q: %s", repository, err)}
	}
	dst, err := name.NewTag(dstRepo.Name() + ":" + tag)
	if err != nil {
		return name.Tag{}, &ui.CLIUserError{Msg: fmt.Sprintf("invalid runner tag %q: %s", tag, err)}
	}
	return dst, nil
}

func marketplaceRunnerRefs(target *models.ServiceAWSMarketplaceRunnerImageTarget, opts *MarketplaceRunnerRelease) (name.Reference, name.Tag, error) {
	source := generics.FirstNonEmptyString(opts.Source, target.SourceRepository)
	if source == "" {
		return nil, name.Tag{}, &ui.CLIUserError{Msg: "the control plane reports no runner image; pass --runner-source"}
	}
	dst, err := marketplaceRunnerDestination(target, opts)
	if err != nil {
		return nil, name.Tag{}, err
	}

	srcRepo, err := name.NewRepository(source)
	if err != nil {
		return nil, name.Tag{}, &ui.CLIUserError{Msg: fmt.Sprintf("invalid runner source %q, expected a repository without a tag: %s", source, err)}
	}
	src, err := name.NewTag(srcRepo.Name() + ":" + dst.TagStr())
	if err != nil {
		return nil, name.Tag{}, &ui.CLIUserError{Msg: fmt.Sprintf("invalid runner tag %q: %s", dst.TagStr(), err)}
	}
	return src, dst, nil
}

func renderRunnerCopy(out *marketplaceReleaseOutput) {
	r := out.Runner
	rows := [][]string{
		{"runner source", r.Source},
		{"source digest", r.SourceDigest},
		{"runner image", r.Image()},
		{"digest", r.Digest},
		{"platforms", strings.Join(r.Platforms, ", ")},
		{"image", string(r.Action)},
	}
	for _, m := range r.Removed {
		rows = append(rows, []string{"dropped", m.Digest + " (" + m.Reason + ")"})
	}
	for _, sig := range r.Signatures {
		rows = append(rows, []string{"signature", sig.Tag + " (" + string(sig.Action) + ")"})
	}
	ui.NewGetView().Render(rows)
	if len(r.Signatures) == 0 {
		ui.PrintWarning("the runner image has no cosign signatures to copy")
	}
	if r.IndexSignatureDropped {
		ui.PrintWarning("the runner image index has a different digest than the source index, so the source index signature does not cover it; each platform's signature was copied")
	}
}

func (s *Service) copyMarketplaceArtifact(ctx context.Context, appID string, target *models.ServiceAWSMarketplaceImageTarget, dst name.Tag, dryRun bool) (*marketplacecopy.Result, error) {
	res := &marketplacecopy.Result{
		Source: target.Source, SourceDigest: target.Digest, Digest: target.Digest,
		Repository: dst.Context().Name(), Tag: dst.TagStr(), Action: marketplacecopy.ActionCopied, DryRun: dryRun,
	}
	if dryRun {
		return res, nil
	}
	copied, err := s.api.CopyAppAWSMarketplaceArtifact(ctx, appID, target.BuildID)
	if err != nil {
		return nil, fmt.Errorf("unable to copy artifact %s to %s: %w", target.Source, target.Destination, err)
	}
	if copied.Digest != target.Digest {
		return nil, fmt.Errorf("artifact %s was copied as %s, not %s", target.BuildID, copied.Digest, target.Digest)
	}
	res.Action = marketplacecopy.Action(copied.Action)
	return res, nil
}
