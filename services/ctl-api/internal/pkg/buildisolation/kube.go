package buildisolation

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/nuonco/nuon/pkg/generics"
	runnercontrolplane "github.com/nuonco/nuon/pkg/runner/controlplane"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

const (
	StartupGrace         = 5 * time.Minute
	kubePollInterval     = 2 * time.Second
	kubeFinishedTTL      = int32(3600)
	kubeExecutorUID      = int64(65532)
	kubeImageFailureWait = 2 * time.Minute
	kubeGetAttempts      = 15
	kubeLeftoverWait     = 2 * time.Minute
	labelJobID           = "nuon.co/runner-job-id"
	labelExecutionID     = "nuon.co/runner-job-execution-id"
	labelComponent       = "app.kubernetes.io/component"
)

type Request struct {
	OrgID       string
	JobID       string
	ExecutionID string
	Token       string
	Timeout     time.Duration
	Revoke      func()
}

var isolatedJobTypes = map[app.RunnerJobType]struct{}{
	app.RunnerJobTypeTerraformModuleBuild:    {},
	app.RunnerJobTypeHelmChartBuild:          {},
	app.RunnerJobTypeKubernetesManifestBuild: {},
	app.RunnerJobTypePulumiBuild:             {},
	app.RunnerJobTypeSandboxBuild:            {},
}

func MayApply(cfg *internal.Config, jobType app.RunnerJobType) bool {
	if cfg == nil || cfg.ControlPlaneBuildIsolation != internal.BuildIsolationPod || cfg.IsGCP() {
		return false
	}
	_, ok := isolatedJobTypes[jobType]
	return ok
}

func Applies(cfg *internal.Config, org *app.Org, jobType app.RunnerJobType) bool {
	return MayApply(cfg, jobType) && org != nil && !org.SandboxMode
}

func resourceName(executionID string) string {
	return "nuon-build-" + strings.ToLower(executionID)
}

type Dispatcher struct {
	cfg          *internal.Config
	client       kubernetes.Interface
	resources    corev1.ResourceRequirements
	nodeSelector map[string]string
	tolerations  []corev1.Toleration
}

func New(cfg *internal.Config) (*Dispatcher, error) {
	if cfg.ControlPlaneBuildIsolation != internal.BuildIsolationPod {
		return nil, nil
	}
	restCfg, err := rest.InClusterConfig()
	if err != nil {
		return nil, fmt.Errorf("unable to load in-cluster kubernetes config: %w", err)
	}
	client, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		return nil, fmt.Errorf("unable to create kubernetes client: %w", err)
	}
	return newWithClient(cfg, client)
}

func newWithClient(cfg *internal.Config, client kubernetes.Interface) (*Dispatcher, error) {
	requests := corev1.ResourceList{}
	limits := corev1.ResourceList{}
	for name, value := range map[corev1.ResourceName]string{
		corev1.ResourceCPU:              cfg.ControlPlaneBuildCPU,
		corev1.ResourceMemory:           cfg.ControlPlaneBuildMemory,
		corev1.ResourceEphemeralStorage: cfg.ControlPlaneBuildEphemeralStorage,
	} {
		quantity, err := resource.ParseQuantity(value)
		if err != nil {
			return nil, fmt.Errorf("invalid control-plane build %s %q: %w", name, value, err)
		}
		requests[name] = quantity
		if name != corev1.ResourceCPU {
			limits[name] = quantity
		}
	}
	nodeSelector, err := parseNodeSelector(cfg.ControlPlaneBuildNodeSelector)
	if err != nil {
		return nil, err
	}
	tolerations, err := parseTolerations(cfg.ControlPlaneBuildTolerations)
	if err != nil {
		return nil, err
	}
	return &Dispatcher{
		cfg:          cfg,
		client:       client,
		resources:    corev1.ResourceRequirements{Requests: requests, Limits: limits},
		nodeSelector: nodeSelector,
		tolerations:  tolerations,
	}, nil
}

func (k *Dispatcher) Run(ctx context.Context, req Request) (runErr error) {
	name := resourceName(req.ExecutionID)
	ns := k.cfg.ControlPlaneBuildNamespace
	labels := map[string]string{
		labelComponent:   "build-executor",
		labelJobID:       strings.ToLower(req.JobID),
		labelExecutionID: strings.ToLower(req.ExecutionID),
	}

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, Labels: labels},
		Type:       corev1.SecretTypeOpaque,
		Data:       map[string][]byte{filepath.Base(runnercontrolplane.DefaultJobTokenFile): []byte(req.Token)},
	}
	_, err := k.client.CoreV1().Secrets(ns).Create(ctx, secret, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		if err = k.removeLeftovers(ctx, name); err == nil {
			_, err = k.client.CoreV1().Secrets(ns).Create(ctx, secret, metav1.CreateOptions{})
		}
	}
	if err != nil {
		return fmt.Errorf("unable to create job token secret: %w", err)
	}

	defer func() {
		if runErr == nil {
			k.deleteSecret(name)
			return
		}
		k.stop(name, req)
	}()

	spec := k.jobSpec(name, labels, req)
	job, err := k.client.BatchV1().Jobs(ns).Create(ctx, spec, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		if err = k.removeLeftoverJob(ctx, name); err == nil {
			job, err = k.client.BatchV1().Jobs(ns).Create(ctx, spec, metav1.CreateOptions{})
		}
	}
	if err != nil {
		return fmt.Errorf("unable to create build executor job: %w", err)
	}
	secret.OwnerReferences = []metav1.OwnerReference{{
		APIVersion: "batch/v1",
		Kind:       "Job",
		Name:       job.Name,
		UID:        job.UID,
	}}
	if _, err := k.client.CoreV1().Secrets(ns).Update(ctx, secret, metav1.UpdateOptions{}); err != nil {
		return fmt.Errorf("unable to attach job token secret to its job: %w", err)
	}

	if done, err := k.jobOutcome(ctx, name, job); done {
		return err
	}
	return k.waitForJob(ctx, ns, name, job.ResourceVersion)
}

func (k *Dispatcher) Delete(ctx context.Context, executionID string) error {
	name := resourceName(executionID)
	ns := k.cfg.ControlPlaneBuildNamespace
	propagation := metav1.DeletePropagationForeground
	if err := k.client.BatchV1().Jobs(ns).Delete(ctx, name, metav1.DeleteOptions{PropagationPolicy: &propagation}); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("unable to delete build executor job %s: %w", name, err)
	}
	if err := k.client.CoreV1().Secrets(ns).Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("unable to delete build executor secret %s: %w", name, err)
	}
	return nil
}

func (k *Dispatcher) waitForJob(ctx context.Context, ns, name, rv string) error {
	watchSupported := true
	var watcher watch.Interface
	defer func() {
		if watcher != nil {
			watcher.Stop()
		}
	}()

	openWatch := func() {
		if !watchSupported || watcher != nil {
			return
		}
		w, err := k.client.BatchV1().Jobs(ns).Watch(ctx, metav1.ListOptions{
			FieldSelector:   "metadata.name=" + name,
			ResourceVersion: rv,
		})
		if err == nil {
			watcher = w
			return
		}
		if apierrors.IsForbidden(err) || apierrors.IsMethodNotSupported(err) {
			watchSupported = false
		}
	}

	openWatch()

	ticker := time.NewTicker(kubePollInterval)
	defer ticker.Stop()

	podRunning := false
	var imageFailureSince, unschedulableSince time.Time
	getFailures := 0

	pollJob := func() (bool, error) {
		job, err := k.client.BatchV1().Jobs(ns).Get(ctx, name, metav1.GetOptions{})
		switch {
		case err == nil:
			getFailures = 0
			rv = job.ResourceVersion
			return k.jobOutcome(ctx, name, job)
		case ctx.Err() != nil:
			return true, ctx.Err()
		case apierrors.IsNotFound(err):
			return true, fmt.Errorf("build executor job %s was deleted before it finished", name)
		default:
			getFailures++
			if getFailures >= kubeGetAttempts {
				return true, fmt.Errorf("unable to get build executor job: %w", err)
			}
			return false, nil
		}
	}

	for {
		var watchCh <-chan watch.Event
		if watcher != nil {
			watchCh = watcher.ResultChan()
		}

		select {
		case <-ctx.Done():
			return ctx.Err()

		case ev, ok := <-watchCh:
			if !ok {
				watcher.Stop()
				watcher = nil
				if done, err := pollJob(); done {
					return err
				}
				continue
			}

			switch ev.Type {
			case watch.Deleted:
				return fmt.Errorf("build executor job %s was deleted before it finished", name)
			case watch.Error:
				watcher.Stop()
				watcher = nil
				rv = ""
			case watch.Added, watch.Modified:
				if job, ok := ev.Object.(*batchv1.Job); ok {
					rv = job.ResourceVersion
					if done, err := k.jobOutcome(ctx, name, job); done {
						return err
					}
				}
			}

		case <-ticker.C:
			if watcher == nil {
				if done, err := pollJob(); done {
					return err
				}
				if getFailures == 0 {
					openWatch()
				}
			}

			if !podRunning {
				running, imgFail, unsched := k.startupStatus(ctx, name)
				podRunning = running
				switch {
				case imgFail == "":
					imageFailureSince = time.Time{}
				case imageFailureSince.IsZero():
					imageFailureSince = time.Now()
				case time.Since(imageFailureSince) > kubeImageFailureWait:
					return errors.New("build executor could not start: " + imgFail)
				}
				switch {
				case unsched == "":
					unschedulableSince = time.Time{}
				case unschedulableSince.IsZero():
					unschedulableSince = time.Now()
				case time.Since(unschedulableSince) > StartupGrace:
					return errors.New("build executor pod unschedulable: " + unsched)
				}
			}
		}
	}
}

func (k *Dispatcher) jobOutcome(ctx context.Context, name string, job *batchv1.Job) (bool, error) {
	for _, cond := range job.Status.Conditions {
		if cond.Status != corev1.ConditionTrue {
			continue
		}
		switch cond.Type {
		case batchv1.JobComplete:
			return true, nil
		case batchv1.JobFailed:
			return true, errors.New(k.failureReason(ctx, name, cond))
		}
	}
	return false, nil
}

func (k *Dispatcher) stop(name string, req Request) {
	if req.Revoke != nil {
		req.Revoke()
	}
	k.deleteJob(name)
	k.deleteSecret(name)
}

func (k *Dispatcher) jobSpec(name string, labels map[string]string, req Request) *batchv1.Job {
	env := []corev1.EnvVar{
		{Name: "HOME", Value: "/tmp"},
		{Name: runnercontrolplane.EnvJobExecutionID, Value: req.ExecutionID},
		{Name: runnercontrolplane.EnvJobID, Value: req.JobID},
		{Name: runnercontrolplane.EnvJobTokenFile, Value: runnercontrolplane.DefaultJobTokenFile},
		{Name: runnercontrolplane.EnvOrgID, Value: req.OrgID},
		{Name: runnercontrolplane.EnvRunnerAPIURL, Value: k.cfg.BuildExecutorRunnerAPIURL()},
	}
	if host := k.cfg.ManagedRegistryDialHost(); host != "" {
		env = append(env, corev1.EnvVar{Name: runnercontrolplane.EnvManagedRegistryHost, Value: host})
	}

	var runtimeClass *string
	if k.cfg.ControlPlaneBuildRuntimeClass != "" {
		runtimeClass = generics.ToPtr(k.cfg.ControlPlaneBuildRuntimeClass)
	}
	workspace := k.resources.Limits[corev1.ResourceEphemeralStorage]

	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: k.cfg.ControlPlaneBuildNamespace, Labels: labels},
		Spec: batchv1.JobSpec{
			BackoffLimit:            generics.ToPtr(int32(0)),
			ActiveDeadlineSeconds:   generics.ToPtr(int64((req.Timeout + StartupGrace).Seconds())),
			TTLSecondsAfterFinished: generics.ToPtr(kubeFinishedTTL),
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels:      labels,
					Annotations: map[string]string{"karpenter.sh/do-not-disrupt": "true"},
				},
				Spec: corev1.PodSpec{
					RestartPolicy:                corev1.RestartPolicyNever,
					ServiceAccountName:           k.cfg.ControlPlaneBuildServiceAccount,
					AutomountServiceAccountToken: generics.ToPtr(false),
					EnableServiceLinks:           generics.ToPtr(false),
					RuntimeClassName:             runtimeClass,
					NodeSelector:                 k.nodeSelector,
					Tolerations:                  k.tolerations,
					SecurityContext: &corev1.PodSecurityContext{
						RunAsNonRoot:   generics.ToPtr(true),
						RunAsUser:      generics.ToPtr(kubeExecutorUID),
						RunAsGroup:     generics.ToPtr(kubeExecutorUID),
						FSGroup:        generics.ToPtr(kubeExecutorUID),
						SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
					},
					Containers: []corev1.Container{{
						Name:                     "executor",
						Image:                    k.cfg.ControlPlaneBuildImage,
						ImagePullPolicy:          corev1.PullIfNotPresent,
						Args:                     []string{"build-executor"},
						Env:                      env,
						Resources:                k.resources,
						TerminationMessagePolicy: corev1.TerminationMessageFallbackToLogsOnError,
						SecurityContext: &corev1.SecurityContext{
							AllowPrivilegeEscalation: generics.ToPtr(false),
							ReadOnlyRootFilesystem:   generics.ToPtr(true),
							RunAsNonRoot:             generics.ToPtr(true),
							Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
						},
						VolumeMounts: []corev1.VolumeMount{
							{Name: "job-token", MountPath: filepath.Dir(runnercontrolplane.DefaultJobTokenFile), ReadOnly: true},
							{Name: "tmp", MountPath: "/tmp"},
						},
					}},
					Volumes: []corev1.Volume{
						{Name: "job-token", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{
							SecretName:  name,
							DefaultMode: generics.ToPtr(int32(0o440)),
						}}},
						{Name: "tmp", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{
							SizeLimit: &workspace,
						}}},
					},
				},
			},
		},
	}
}

func (k *Dispatcher) executorPod(ctx context.Context, name string) *corev1.Pod {
	pods, err := k.client.CoreV1().Pods(k.cfg.ControlPlaneBuildNamespace).List(ctx, metav1.ListOptions{
		LabelSelector: "job-name=" + name,
	})
	if err != nil || len(pods.Items) == 0 {
		return nil
	}
	return &pods.Items[0]
}

func (k *Dispatcher) startupStatus(ctx context.Context, name string) (bool, string, string) {
	pod := k.executorPod(ctx, name)
	if pod == nil {
		return false, "", ""
	}
	if pod.Status.Phase == corev1.PodRunning || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
		return true, "", ""
	}
	for _, status := range pod.Status.ContainerStatuses {
		if status.State.Waiting == nil {
			continue
		}
		switch status.State.Waiting.Reason {
		case "ErrImagePull", "ImagePullBackOff", "InvalidImageName", "CreateContainerConfigError", "CreateContainerError":
			return false, status.State.Waiting.Reason, ""
		}
	}
	for _, cond := range pod.Status.Conditions {
		if cond.Type == corev1.PodScheduled && cond.Status == corev1.ConditionFalse && cond.Reason == corev1.PodReasonUnschedulable {
			msg := strings.TrimSpace(cond.Message)
			if msg == "" {
				msg = cond.Reason
			}
			return false, "", msg
		}
	}
	return false, "", ""
}

func (k *Dispatcher) failureReason(ctx context.Context, name string, cond batchv1.JobCondition) string {
	if pod := k.executorPod(ctx, name); pod != nil {
		for _, status := range pod.Status.ContainerStatuses {
			if term := status.State.Terminated; term != nil {
				reason := fmt.Sprintf("build executor exited with code %d (%s)", term.ExitCode, term.Reason)
				if term.Reason == "OOMKilled" {
					reason = "build executor was killed for exceeding its memory limit"
				}
				if msg := strings.TrimSpace(term.Message); msg != "" {
					reason += ": " + msg
				}
				return reason
			}
		}
	}
	if cond.Reason == batchv1.JobReasonDeadlineExceeded {
		return "build executor exceeded its execution timeout"
	}
	return fmt.Sprintf("build executor failed: %s %s", cond.Reason, cond.Message)
}

func (k *Dispatcher) deleteJob(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	propagation := metav1.DeletePropagationForeground
	_ = k.client.BatchV1().Jobs(k.cfg.ControlPlaneBuildNamespace).Delete(ctx, name, metav1.DeleteOptions{PropagationPolicy: &propagation})
}

func (k *Dispatcher) removeLeftovers(ctx context.Context, name string) error {
	if err := k.removeLeftoverJob(ctx, name); err != nil {
		return err
	}
	secrets := k.client.CoreV1().Secrets(k.cfg.ControlPlaneBuildNamespace)
	if err := secrets.Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("unable to delete leftover job token secret %s: %w", name, err)
	}
	return k.waitGone(ctx, "job token secret "+name, func(ctx context.Context) error {
		_, err := secrets.Get(ctx, name, metav1.GetOptions{})
		return err
	})
}

func (k *Dispatcher) removeLeftoverJob(ctx context.Context, name string) error {
	jobs := k.client.BatchV1().Jobs(k.cfg.ControlPlaneBuildNamespace)
	propagation := metav1.DeletePropagationForeground
	if err := jobs.Delete(ctx, name, metav1.DeleteOptions{PropagationPolicy: &propagation}); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("unable to delete leftover build executor job %s: %w", name, err)
	}
	return k.waitGone(ctx, "build executor job "+name, func(ctx context.Context) error {
		_, err := jobs.Get(ctx, name, metav1.GetOptions{})
		return err
	})
}

func (k *Dispatcher) waitGone(ctx context.Context, what string, get func(context.Context) error) error {
	deadline := time.Now().Add(kubeLeftoverWait)
	for {
		if err := get(ctx); apierrors.IsNotFound(err) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s from an earlier attempt is still being deleted", what)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(kubePollInterval):
		}
	}
}

func (k *Dispatcher) deleteSecret(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = k.client.CoreV1().Secrets(k.cfg.ControlPlaneBuildNamespace).Delete(ctx, name, metav1.DeleteOptions{})
}

func parseNodeSelector(raw string) (map[string]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	out := map[string]string{}
	for _, pair := range strings.Split(raw, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if !ok || key == "" {
			return nil, fmt.Errorf("invalid control_plane_build_node_selector entry %q, want key=value", pair)
		}
		out[key] = value
	}
	return out, nil
}

func parseTolerations(raw string) ([]corev1.Toleration, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var out []corev1.Toleration
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		selector, effect, ok := strings.Cut(entry, ":")
		if !ok || selector == "" {
			return nil, fmt.Errorf("invalid control_plane_build_tolerations entry %q, want key[=value]:effect", entry)
		}
		toleration := corev1.Toleration{Effect: corev1.TaintEffect(effect), Operator: corev1.TolerationOpExists}
		if key, value, hasValue := strings.Cut(selector, "="); hasValue {
			toleration.Key, toleration.Value, toleration.Operator = key, value, corev1.TolerationOpEqual
		} else {
			toleration.Key = selector
		}
		out = append(out, toleration)
	}
	return out, nil
}
