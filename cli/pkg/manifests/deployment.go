package manifests

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// stopDelay is how long, in seconds, a pod goes on answering once Kubernetes wants it to stop. The
// ingress controller hears of it at the same moment, but needs a few seconds (2 for Traefik) to
// stop sending it requests: without a delay, each deploy loses them.
const stopDelay = 10

// secretsChecksum changes with the secrets. It is short on purpose: many values share it, so it
// does not help to guess them.
func secretsChecksum(secrets map[string]string) string {
	if len(secrets) == 0 {
		return ""
	}
	data, _ := json.Marshal(secrets) // sorted by key, and strings cannot fail
	return fmt.Sprintf("%x", sha256.Sum256(data))[:8]
}

// generateDeployment writes the Deployment of the app, and its autoscaler if it can scale
func (g *Generator) generateDeployment(appDir string) error {
	deployment, err := g.deployment()
	if err != nil {
		return err
	}
	objects := []runtime.Object{deployment}
	if g.config.Scaling.Max > g.config.Scaling.Min {
		objects = append(objects, g.autoscaler())
	}
	return writeManifest(filepath.Join(appDir, "deployment.yaml"), objects...)
}

func (g *Generator) deployment() (*appsv1.Deployment, error) {
	name := g.config.App.GetDNSName()
	container, err := g.container()
	if err != nil {
		return nil, err
	}
	pod := corev1.PodTemplateSpec{
		ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": name}},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{*container}},
	}
	// The app keeps the 30 seconds that Kubernetes gives by default, after the delay
	gracePeriod := int64(stopDelay + corev1.DefaultTerminationGracePeriodSeconds)
	pod.Spec.TerminationGracePeriodSeconds = &gracePeriod
	// Pods only read secrets when they start: this restarts them after a change
	if checksum := secretsChecksum(g.config.Secrets); checksum != "" {
		pod.Annotations = map[string]string{"shipyard.secrets-checksum": checksum}
	}
	for _, secret := range g.imagePullSecrets {
		pod.Spec.ImagePullSecrets = append(pod.Spec.ImagePullSecrets, corev1.LocalObjectReference{Name: secret})
	}

	replicas := int32(g.config.Scaling.Min)
	deployment := &appsv1.Deployment{
		TypeMeta:   metav1.TypeMeta{APIVersion: "apps/v1", Kind: "Deployment"},
		ObjectMeta: g.meta(name),
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": name}},
			Template: pod,
		},
	}
	if g.version != nil {
		// Annotations, not labels: labels refuse characters found in dates and image references
		deployment.Annotations = map[string]string{
			"shipyard.version":     g.version.Version,
			"shipyard.image-tag":   g.version.ImageTag,
			"shipyard.deployed-at": g.version.Timestamp.UTC().Format(time.RFC3339),
		}
		if g.version.ImageHash != "" {
			deployment.Annotations["shipyard.image-hash"] = g.version.ImageHash
		}
		if g.version.RollbackTo != "" {
			deployment.Annotations["shipyard.rollback-from"] = g.version.RollbackTo
		}
	}
	return deployment, nil
}

func (g *Generator) container() (*corev1.Container, error) {
	app := g.config.App
	resources := corev1.ResourceList{}
	for kind, value := range map[corev1.ResourceName]string{
		corev1.ResourceCPU: g.config.Resources.CPU, corev1.ResourceMemory: g.config.Resources.Memory,
	} {
		quantity, err := resource.ParseQuantity(value)
		if err != nil {
			return nil, fmt.Errorf("resources.%s: %q is not a quantity such as 250m or 256Mi", kind, value)
		}
		resources[kind] = quantity
	}
	container := &corev1.Container{
		Name:           app.GetDNSName(),
		Image:          app.Image,
		Ports:          []corev1.ContainerPort{{ContainerPort: int32(app.Port)}},
		Resources:      corev1.ResourceRequirements{Requests: resources, Limits: resources},
		LivenessProbe:  probe(g.config.Health.Liveness, app.Port, 30, 10),
		ReadinessProbe: probe(g.config.Health.Readiness, app.Port, 5, 5),
		// Kubernetes waits by itself: the image may not have a "sleep" command
		Lifecycle: &corev1.Lifecycle{PreStop: &corev1.LifecycleHandler{Sleep: &corev1.SleepAction{Seconds: stopDelay}}},
	}
	for key, value := range g.config.Env {
		container.Env = append(container.Env, corev1.EnvVar{Name: key, Value: value})
	}
	// Always the same order, or each deploy would restart the app
	sort.Slice(container.Env, func(i, j int) bool { return container.Env[i].Name < container.Env[j].Name })
	if len(g.config.Secrets) > 0 {
		container.EnvFrom = []corev1.EnvFromSource{{SecretRef: &corev1.SecretEnvSource{
			LocalObjectReference: corev1.LocalObjectReference{Name: app.GetDNSName() + "-secrets"},
		}}}
	}
	return container, nil
}

// probe only checks that the port is open without a path: an API can answer 404 on /.
func probe(config ProbeConfig, port, delay, period int) *corev1.Probe {
	or := func(value, fallback int) int32 {
		if value != 0 {
			return int32(value)
		}
		return int32(fallback)
	}
	target := intstr.FromInt(int(or(config.Port, port)))
	result := &corev1.Probe{
		InitialDelaySeconds: or(config.InitialDelaySeconds, delay),
		PeriodSeconds:       or(config.PeriodSeconds, period),
	}
	if config.Path == "" {
		result.TCPSocket = &corev1.TCPSocketAction{Port: target}
	} else {
		result.HTTPGet = &corev1.HTTPGetAction{Path: config.Path, Port: target}
	}
	return result
}

func (g *Generator) autoscaler() *autoscalingv2.HorizontalPodAutoscaler {
	name := g.config.App.GetDNSName()
	min, target := int32(g.config.Scaling.Min), int32(g.config.Scaling.TargetCPU)
	return &autoscalingv2.HorizontalPodAutoscaler{
		TypeMeta:   metav1.TypeMeta{APIVersion: "autoscaling/v2", Kind: "HorizontalPodAutoscaler"},
		ObjectMeta: g.meta(name + "-hpa"),
		Spec: autoscalingv2.HorizontalPodAutoscalerSpec{
			ScaleTargetRef: autoscalingv2.CrossVersionObjectReference{APIVersion: "apps/v1", Kind: "Deployment", Name: name},
			MinReplicas:    &min,
			MaxReplicas:    int32(g.config.Scaling.Max),
			Metrics: []autoscalingv2.MetricSpec{{
				Type: autoscalingv2.ResourceMetricSourceType,
				Resource: &autoscalingv2.ResourceMetricSource{
					Name: corev1.ResourceCPU,
					Target: autoscalingv2.MetricTarget{
						Type: autoscalingv2.UtilizationMetricType, AverageUtilization: &target,
					},
				},
			}},
		},
	}
}
