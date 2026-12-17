package cloudformation

import (
	"fmt"

	"github.com/awslabs/goformation/v7/cloudformation/tags"

	"github.com/nuonco/nuon/pkg/config"
	pkggenerics "github.com/nuonco/nuon/pkg/generics"
)

// TagKeyRunnerAssumable marks an IAM role that the runner is permitted to assume when the
// resource tag domain is nuon.co. The runner instance role's identity policy scopes
// sts:AssumeRole with an iam:ResourceTag condition on this key, so it is a cross-repo
// contract with nuonco/aws-cloudformation-templates: renaming it here without releasing a
// matching runner template revokes the runner's access. Custom domains use
// RunnerAssumableTagKey instead.
const TagKeyRunnerAssumable = "runner.nuon.co/assumable"

func NormalizeResourceTagDomain(domain string) string {
	if domain == "" {
		return config.DefaultAWSMarketplaceResourceTagDomain
	}
	return domain
}

func InstallTagKey(domain string) string {
	return "install." + NormalizeResourceTagDomain(domain) + "/id"
}

func OrgTagKey(domain string) string {
	return "org." + NormalizeResourceTagDomain(domain) + "/id"
}

func AppTagKey(domain string) string {
	return "app." + NormalizeResourceTagDomain(domain) + "/id"
}

func RunnerIDTagKey(domain string) string {
	return "runner." + NormalizeResourceTagDomain(domain) + "/id"
}

func RunnerAssumableTagKey(domain string) string {
	return "runner." + NormalizeResourceTagDomain(domain) + "/assumable"
}

type tagBuilder struct {
	installID         string
	orgID             string
	appID             string
	resourceTagDomain string
	additional        map[string]string
}

func (t tagBuilder) domain() string {
	return NormalizeResourceTagDomain(t.resourceTagDomain)
}

func (t tagBuilder) apply(existing []tags.Tag, name string) []tags.Tag {
	existingMap := make(map[string]string)
	for _, tag := range existing {
		existingMap[tag.Key] = tag.Value
	}

	domain := t.domain()
	existingMap[InstallTagKey(domain)] = t.installID
	// Legacy snake_case and *.nuon.co keys stay only for the default domain so buyers
	// that already match on them keep working. A custom domain must not emit them.
	if domain == config.DefaultAWSMarketplaceResourceTagDomain {
		existingMap["nuon_install_id"] = t.installID
	}

	// Org and app ids are emitted only in the domain-qualified form. The snake_case keys
	// above are legacy duplicates kept for the consumers that already read them; nothing
	// reads a snake_case org or app id off an AWS resource. Skipped when empty so a caller
	// without org/app context emits no tag rather than a blank one, which would silently
	// fail any iam:ResourceTag condition matching on it.
	if t.orgID != "" {
		existingMap[OrgTagKey(domain)] = t.orgID
	}
	if t.appID != "" {
		existingMap[AppTagKey(domain)] = t.appID
	}
	if _, has := existingMap[name]; !has {
		if name != "" {
			existingMap["Name"] = fmt.Sprintf("%s-%s", t.installID, name)
		} else {
			existingMap["Name"] = t.installID
		}
	}
	for k, v := range t.additional {
		if _, has := existingMap[k]; !has {
			existingMap[k] = v
		}
	}

	ret := []tags.Tag{}
	for _, k := range pkggenerics.SortedMapToKeys(existingMap) {
		ret = append(ret, tags.Tag{
			Key:   k,
			Value: existingMap[k],
		})
	}

	return ret
}
