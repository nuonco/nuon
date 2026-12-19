package marketplacecheck

import (
	"errors"
	"fmt"
	"io"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/yaml"
)

const (
	serviceTagsAnnotation = "service.beta.kubernetes.io/aws-load-balancer-additional-resource-tags"
	ingressPrefix         = "alb.ingress.kubernetes.io/"
	ingressTagsAnnotation = ingressPrefix + "tags"
)

type manifest struct {
	source string
	obj    unstructured.Unstructured
}

// CheckManifests checks rendered Kubernetes manifests, such as `helm template` output, for
// resources that make a controller create AWS resources. All sources are checked together,
// because a controller in one chart can tag what another chart creates.
func CheckManifests(sources map[string]io.Reader, order []string, opts Options) (*Report, error) {
	var manifests []manifest
	for _, source := range order {
		dec := yaml.NewYAMLOrJSONDecoder(sources[source], 4096)
		for {
			var obj map[string]any
			err := dec.Decode(&obj)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("%s is not valid Kubernetes YAML: %w", source, err)
			}
			if len(obj) == 0 {
				continue
			}
			u := unstructured.Unstructured{Object: obj}
			if items, ok, _ := unstructured.NestedSlice(obj, "items"); ok && strings.HasSuffix(u.GetKind(), "List") {
				for _, item := range items {
					if m, ok := item.(map[string]any); ok {
						manifests = append(manifests, manifest{source, unstructured.Unstructured{Object: m}})
					}
				}
				continue
			}
			manifests = append(manifests, manifest{source, u})
		}
	}

	loadBalancersTagged := controllerTags(manifests, "--default-tags=", opts)
	volumesTagged := controllerTags(manifests, "--extra-tags=", opts)

	report := &Report{}
	for _, m := range manifests {
		fix, tagged := "", false
		switch {
		case createsNetworkLoadBalancer(m.obj):
			fix = "annotation " + serviceTagsAnnotation
			tagged = loadBalancersTagged || opts.hasTagPair(m.obj.GetAnnotations()[serviceTagsAnnotation])
		case createsApplicationLoadBalancer(m.obj):
			fix = "annotation " + ingressTagsAnnotation
			tagged = loadBalancersTagged || opts.hasTagPair(m.obj.GetAnnotations()[ingressTagsAnnotation])
		case isEBSStorageClass(m.obj):
			fix = "a tagSpecification_1 parameter"
			tagged = volumesTagged || storageClassTagged(m.obj, opts)
		case m.obj.GetKind() == "EC2NodeClass" && strings.HasPrefix(m.obj.GetAPIVersion(), "karpenter.k8s.aws/"):
			fix = "spec.tags"
			tags, _, _ := unstructured.NestedStringMap(m.obj.Object, "spec", "tags")
			tagged = tags[opts.tagKey()] == opts.InstallID
		default:
			continue
		}
		report.Checked++
		if !tagged {
			report.add(SeverityError, RuleTag, m.source, m.obj.GetKind()+"/"+m.obj.GetName(),
				"the AWS resources it creates don't get tag %s=%s; set it in %s", opts.tagKey(), opts.InstallID, fix)
		}
	}
	return report, nil
}

func createsNetworkLoadBalancer(u unstructured.Unstructured) bool {
	if u.GetKind() != "Service" || u.GetAPIVersion() != "v1" {
		return false
	}
	kind, _, _ := unstructured.NestedString(u.Object, "spec", "type")
	class, _, _ := unstructured.NestedString(u.Object, "spec", "loadBalancerClass")
	return kind == string(corev1.ServiceTypeLoadBalancer) &&
		(class == "" || strings.HasPrefix(class, "service.k8s.aws/") || strings.HasPrefix(class, "eks.amazonaws.com/"))
}

func createsApplicationLoadBalancer(u unstructured.Unstructured) bool {
	if u.GetKind() != "Ingress" {
		return false
	}
	class, _, _ := unstructured.NestedString(u.Object, "spec", "ingressClassName")
	annotations := u.GetAnnotations()
	if class == "alb" || annotations["kubernetes.io/ingress.class"] == "alb" {
		return true
	}
	for key := range annotations {
		if strings.HasPrefix(key, ingressPrefix) {
			return true
		}
	}
	return false
}

func isEBSStorageClass(u unstructured.Unstructured) bool {
	provisioner, _, _ := unstructured.NestedString(u.Object, "provisioner")
	return u.GetKind() == "StorageClass" && (provisioner == "ebs.csi.aws.com" || provisioner == "ebs.csi.eks.amazonaws.com")
}

func storageClassTagged(u unstructured.Unstructured, opts Options) bool {
	params, _, _ := unstructured.NestedStringMap(u.Object, "parameters")
	for key, value := range params {
		if strings.HasPrefix(key, "tagSpecification") && opts.hasTagPair(value) {
			return true
		}
	}
	return false
}

// controllerTags reports whether a container in the manifests passes the install tag in flag,
// which the AWS Load Balancer Controller and the EBS CSI driver put on everything they create.
func controllerTags(manifests []manifest, flag string, opts Options) bool {
	for _, m := range manifests {
		containers, _, _ := unstructured.NestedSlice(m.obj.Object, "spec", "template", "spec", "containers")
		for _, c := range containers {
			container, _ := c.(map[string]any)
			args, _, _ := unstructured.NestedStringSlice(container, "args")
			for _, arg := range args {
				if value, ok := strings.CutPrefix(arg, flag); ok && opts.hasTagPair(value) {
					return true
				}
			}
		}
	}
	return false
}
