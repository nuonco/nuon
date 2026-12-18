package plan

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/workflow"
	"go.uber.org/zap"

	awscredentials "github.com/nuonco/nuon/pkg/aws/credentials"
	"github.com/nuonco/nuon/pkg/labels"
	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/pkg/plugins/configs"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func TestMarketplaceSyncPlan(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	image := &state.OCIArtifactOutputs{Repository: app.AWSMarketplaceECRDomain + "/acme/addon/published", Digest: digest}
	for name, tc := range map[string]struct {
		marketplace bool
		component   app.ComponentType
		source      *state.OCIArtifactOutputs
		copyImage   bool
	}{
		"published image":   {true, app.ComponentTypeExternalImage, image, true},
		"unpublished image": {true, app.ComponentTypeExternalImage, nil, false},
		"ordinary install":  {false, app.ComponentTypeExternalImage, image, false},
		"published chart":   {true, app.ComponentTypeHelmChart, image, true},
		"unpublished chart": {true, app.ComponentTypeHelmChart, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			install := &app.Install{}
			if tc.marketplace {
				install.Labels = labels.Labels{app.InstallLabelAWSMarketplace: "true"}
			}
			org := &configs.OCIRegistryRepository{Plugin: "oci", Repository: "registry.example.com/acme"}
			dst := &configs.OCIRegistryRepository{
				Plugin: "oci", RegistryType: configs.OCIRegistryTypeECR, Region: "eu-west-1",
				Repository: "123456789012.dkr.ecr.eu-west-1.amazonaws.com/install",
				ECRAuth:    &awscredentials.Config{Region: "eu-west-1", AssumeRole: &awscredentials.AssumeRoleConfig{RoleARN: "arn:aws:iam::123456789012:role/deploy"}},
			}
			in := &RenderSyncOCIPlanInput{
				Deploy:    &app.InstallDeploy{ComponentBuildID: "build", ComponentName: "api"},
				CompBuild: &app.ComponentBuild{SourceDigest: digest, ResolvedTag: "v1", ComponentConfigConnection: app.ComponentConfigConnection{Type: tc.component}},
				Install:   install, SrcCfg: org, DstCfg: dst, MarketplaceSource: tc.source,
			}
			want := &plantypes.SyncOCIPlan{Src: org, SrcTag: digest, Dst: dst, DstTag: "api-v1"}
			if tc.copyImage {
				in.SrcCfg = nil
				want.Src = &configs.OCIRegistryRepository{
					Plugin: "oci", RegistryType: configs.OCIRegistryTypeECR, Region: "us-east-1",
					LoginServer: app.AWSMarketplaceECRDomain, Repository: image.Repository,
					ECRAuth: &awscredentials.Config{Region: "us-east-1", AssumeRole: dst.ECRAuth.AssumeRole},
				}
			}
			got, err := (&Planner{}).RenderSyncOCIPlan(zap.NewNop(), in)
			require.NoError(t, err)
			require.Equal(t, want, got)
			require.Equal(t, "eu-west-1", dst.ECRAuth.Region)
		})
	}
}

func TestMarketplaceSyncPlanArtifactWithoutSourceDigest(t *testing.T) {
	digest := "sha256:" + strings.Repeat("b", 64)
	dst := &configs.OCIRegistryRepository{
		Plugin: "oci", RegistryType: configs.OCIRegistryTypeECR, Region: "us-east-1",
		Repository: "123456789012.dkr.ecr.us-east-1.amazonaws.com/install",
		ECRAuth:    &awscredentials.Config{Region: "us-east-1", AssumeRole: &awscredentials.AssumeRoleConfig{RoleARN: "arn:aws:iam::123456789012:role/deploy"}},
	}
	in := &RenderSyncOCIPlanInput{
		Deploy:            &app.InstallDeploy{ComponentBuildID: "bld1", ComponentName: "infra"},
		CompBuild:         &app.ComponentBuild{ComponentConfigConnection: app.ComponentConfigConnection{Type: app.ComponentTypeTerraformModule}},
		Install:           &app.Install{Labels: labels.Labels{app.InstallLabelAWSMarketplace: "true"}},
		DstCfg:            dst,
		MarketplaceSource: &state.OCIArtifactOutputs{Repository: app.AWSMarketplaceECRDomain + "/acme/infra", Digest: digest},
	}
	got, err := (&Planner{}).RenderSyncOCIPlan(zap.NewNop(), in)
	require.NoError(t, err)
	require.Equal(t, digest, got.SrcTag)
	require.Equal(t, app.AWSMarketplaceECRDomain+"/acme/infra", got.Src.Repository)
	require.Equal(t, "us-east-1", got.Src.ECRAuth.Region)

	in.CompBuild.SourceDigest = "sha256:" + strings.Repeat("c", 64)
	_, err = (&Planner{}).RenderSyncOCIPlan(zap.NewNop(), in)
	require.ErrorContains(t, err, "does not match")
}

func TestSyncsFromMarketplace(t *testing.T) {
	for name, tc := range map[string]struct {
		version   workflow.Version
		component app.ComponentType
		deploy    app.InstallDeployType
		want      bool
	}{
		"before marketplace sources": {workflow.DefaultVersion, app.ComponentTypeExternalImage, app.InstallDeployTypeApply, false},
		"in-flight image":            {2, app.ComponentTypeExternalImage, app.InstallDeployTypeApply, true},
		"in-flight terraform":        {2, app.ComponentTypeTerraformModule, app.InstallDeployTypeApply, false},
		"terraform":                  {3, app.ComponentTypeTerraformModule, app.InstallDeployTypeApply, true},
		"image teardown":             {3, app.ComponentTypeExternalImage, app.InstallDeployTypeTeardown, false},
		"terraform teardown":         {3, app.ComponentTypeTerraformModule, app.InstallDeployTypeTeardown, false},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, syncsFromMarketplace(tc.version, tc.component, tc.deploy))
		})
	}
}

func TestAuthorizeMarketplaceSource(t *testing.T) {
	role := &awscredentials.Config{Region: "eu-west-1", AssumeRole: &awscredentials.AssumeRoleConfig{RoleARN: "arn:aws:iam::123456789012:role/provision"}}
	source := marketplaceSandboxSource(state.OCIArtifactOutputs{Repository: app.AWSMarketplaceECRDomain + "/acme/nuon-sandbox", Digest: "sha256:abc"})
	require.NoError(t, authorizeMarketplaceSource(source, &CloudAuth{AWS: role}))
	require.Equal(t, "sha256:abc", source.Tag)
	require.Equal(t, "us-east-1", source.Registry.ECRAuth.Region)
	require.Equal(t, role.AssumeRole, source.Registry.ECRAuth.AssumeRole)
	require.Equal(t, "eu-west-1", role.Region)
	require.Error(t, authorizeMarketplaceSource(source, &CloudAuth{}))

	org := &plantypes.OCISource{Registry: &configs.OCIRegistryRepository{Repository: "registry.example.com/acme"}}
	require.NoError(t, authorizeMarketplaceSource(org, nil))
	require.Nil(t, org.Registry.ECRAuth)
	require.NoError(t, authorizeMarketplaceSource(nil, nil))
}
