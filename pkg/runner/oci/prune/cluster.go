package prune

import (
	"context"
	"fmt"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/nuonco/nuon/pkg/kube"
	"github.com/nuonco/nuon/pkg/kube/clientcfg"
)

const listPageSize = 500

type InUse struct {
	Tags    []string
	Digests []string
}

func ScanCluster(ctx context.Context, ci *kube.ClusterInfo, repositoryURLs []string) (map[string]*InUse, error) {
	restCfg, err := clientcfg.ConfigForCluster(ctx, ci)
	if err != nil {
		return nil, fmt.Errorf("unable to build kube config: %w", err)
	}
	client, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		return nil, fmt.Errorf("unable to create kube client: %w", err)
	}

	c := newCollector(repositoryURLs)

	if err := paginate(ctx, func(opts metav1.ListOptions) (string, error) {
		list, err := client.CoreV1().Pods("").List(ctx, opts)
		if err != nil {
			return "", fmt.Errorf("list pods: %w", err)
		}
		for _, p := range list.Items {
			c.addPodSpec(p.Spec)
			for _, statuses := range [][]corev1.ContainerStatus{p.Status.ContainerStatuses, p.Status.InitContainerStatuses, p.Status.EphemeralContainerStatuses} {
				for _, s := range statuses {
					c.add(s.Image)
					c.add(s.ImageID)
				}
			}
		}
		return list.Continue, nil
	}); err != nil {
		return nil, err
	}

	for _, w := range workloadListers(client) {
		if err := paginate(ctx, func(opts metav1.ListOptions) (string, error) {
			specs, next, err := w.list(ctx, opts)
			if err != nil {
				return "", fmt.Errorf("list %s: %w", w.name, err)
			}
			for _, spec := range specs {
				c.addPodSpec(spec)
			}
			return next, nil
		}); err != nil {
			return nil, err
		}
	}

	return c.result(), nil
}

type workloadLister struct {
	name string
	list func(ctx context.Context, opts metav1.ListOptions) ([]corev1.PodSpec, string, error)
}

func workloadListers(client kubernetes.Interface) []workloadLister {
	return []workloadLister{
		{"deployments", func(ctx context.Context, opts metav1.ListOptions) ([]corev1.PodSpec, string, error) {
			list, err := client.AppsV1().Deployments("").List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return podSpecs(list.Items, func(o appsv1.Deployment) corev1.PodSpec { return o.Spec.Template.Spec }), list.Continue, nil
		}},
		{"replicasets", func(ctx context.Context, opts metav1.ListOptions) ([]corev1.PodSpec, string, error) {
			list, err := client.AppsV1().ReplicaSets("").List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return podSpecs(list.Items, func(o appsv1.ReplicaSet) corev1.PodSpec { return o.Spec.Template.Spec }), list.Continue, nil
		}},
		{"statefulsets", func(ctx context.Context, opts metav1.ListOptions) ([]corev1.PodSpec, string, error) {
			list, err := client.AppsV1().StatefulSets("").List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return podSpecs(list.Items, func(o appsv1.StatefulSet) corev1.PodSpec { return o.Spec.Template.Spec }), list.Continue, nil
		}},
		{"daemonsets", func(ctx context.Context, opts metav1.ListOptions) ([]corev1.PodSpec, string, error) {
			list, err := client.AppsV1().DaemonSets("").List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return podSpecs(list.Items, func(o appsv1.DaemonSet) corev1.PodSpec { return o.Spec.Template.Spec }), list.Continue, nil
		}},
		{"jobs", func(ctx context.Context, opts metav1.ListOptions) ([]corev1.PodSpec, string, error) {
			list, err := client.BatchV1().Jobs("").List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return podSpecs(list.Items, func(o batchv1.Job) corev1.PodSpec { return o.Spec.Template.Spec }), list.Continue, nil
		}},
		{"cronjobs", func(ctx context.Context, opts metav1.ListOptions) ([]corev1.PodSpec, string, error) {
			list, err := client.BatchV1().CronJobs("").List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return podSpecs(list.Items, func(o batchv1.CronJob) corev1.PodSpec { return o.Spec.JobTemplate.Spec.Template.Spec }), list.Continue, nil
		}},
	}
}

func podSpecs[T any](items []T, spec func(T) corev1.PodSpec) []corev1.PodSpec {
	out := make([]corev1.PodSpec, 0, len(items))
	for _, o := range items {
		out = append(out, spec(o))
	}
	return out
}

func paginate(ctx context.Context, fn func(metav1.ListOptions) (string, error)) error {
	opts := metav1.ListOptions{Limit: listPageSize}
	for {
		next, err := fn(opts)
		if err != nil {
			return err
		}
		if next == "" {
			return nil
		}
		opts.Continue = next
	}
}

type collector struct {
	repos   []string
	tags    map[string]map[string]bool
	digests map[string]map[string]bool
}

func newCollector(repos []string) *collector {
	c := &collector{repos: repos, tags: map[string]map[string]bool{}, digests: map[string]map[string]bool{}}
	for _, r := range repos {
		c.tags[r] = map[string]bool{}
		c.digests[r] = map[string]bool{}
	}
	return c
}

func (c *collector) addPodSpec(spec corev1.PodSpec) {
	for _, ctr := range spec.Containers {
		c.add(ctr.Image)
	}
	for _, ctr := range spec.InitContainers {
		c.add(ctr.Image)
	}
	for _, ctr := range spec.EphemeralContainers {
		c.add(ctr.Image)
	}
}

func (c *collector) add(ref string) {
	for _, repo := range c.repos {
		tag, digest, ok := parseImageRef(repo, ref)
		if !ok {
			continue
		}
		if tag != "" {
			c.tags[repo][tag] = true
		}
		if digest != "" {
			c.digests[repo][digest] = true
		}
	}
}

func (c *collector) result() map[string]*InUse {
	out := make(map[string]*InUse, len(c.repos))
	for _, repo := range c.repos {
		in := &InUse{}
		for t := range c.tags[repo] {
			in.Tags = append(in.Tags, t)
		}
		for d := range c.digests[repo] {
			in.Digests = append(in.Digests, d)
		}
		out[repo] = in
	}
	return out
}

func parseImageRef(repo, ref string) (string, string, bool) {
	ref = strings.TrimPrefix(ref, "docker-pullable://")
	ref = strings.TrimPrefix(ref, "docker://")
	rest, ok := strings.CutPrefix(ref, repo)
	if !ok || rest == "" {
		return "", "", false
	}

	var tag, digest string
	if before, after, found := strings.Cut(rest, "@"); found {
		digest = after
		rest = before
	}
	if rest != "" {
		if !strings.HasPrefix(rest, ":") {
			return "", "", false
		}
		tag = rest[1:]
	}
	if tag == "" && digest == "" {
		return "", "", false
	}
	return tag, digest, true
}
