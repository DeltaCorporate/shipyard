package k8s

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	rolloutInterval = 2 * time.Second

	// A pod can recover from a first error, for example when the registry does not answer once.
	podErrorGrace  = time.Minute
	podMaxRestarts = 3

	revisionAnnotation = "deployment.kubernetes.io/revision"
	podErrorLogLines   = 15
)

// podErrors are the reasons for which a container cannot start until something is fixed.
var podErrors = map[string]bool{
	"ErrImagePull":               true,
	"ImagePullBackOff":           true,
	"ErrImageNeverPull":          true,
	"InvalidImageName":           true,
	"CreateContainerConfigError": true,
	"CreateContainerError":       true,
	"RunContainerError":          true,
}

// waitForRollout waits until every replica runs the new version, like "kubectl rollout
// status". It fails early when a pod of the new version cannot start.
func (c *Client) waitForRollout(name, namespace string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	failingSince := map[string]time.Time{}
	restarted := false
	restarts := map[string]int32{} // before this deploy, for the pods that could not be deleted
	last := map[string]string{}
	report := func(subject, message string) {
		if message != last[subject] {
			fmt.Printf("🔄 %s\n", message)
			last[subject] = message
		}
	}

	for ; ; time.Sleep(rolloutInterval) {
		deployment, err := c.clientset.AppsV1().Deployments(namespace).Get(context.TODO(), name, metav1.GetOptions{})
		if k8serrors.IsNotFound(err) {
			return err
		}
		if err != nil {
			// The API server can be away for a moment, for example on a small server under load
			if time.Now().After(deadline) {
				return err
			}
			report("", fmt.Sprintf("Cannot read the deployment, trying again: %v", err))
			continue
		}

		done, message := rolloutStatus(deployment)
		if done {
			fmt.Printf("✅ Deployment %s is ready!\n", name)
			return nil
		}
		report("", message)

		pods, podsErr := c.newPods(deployment)
		if podsErr != nil && time.Now().Before(deadline) {
			continue // same reason: try again
		}
		// Those already failing now come from an earlier deploy of the same version. What they
		// needed may be fixed, but Kubernetes waits up to 5 minutes before it tries again.
		if len(pods) > 0 && !restarted {
			restarted = true
			if c.restartFailing(pods) {
				continue
			}
			for _, pod := range pods {
				restarts[pod.Name] = podRestarts(&pod)
			}
		}
		for _, pod := range pods {
			reason, crashing := podProblem(&pod, restarts[pod.Name])
			if reason == "" {
				delete(failingSince, pod.Name)
				continue
			}
			report(pod.Name, fmt.Sprintf("Pod %s: %s", pod.Name, reason))
			if failingSince[pod.Name].IsZero() {
				failingSince[pod.Name] = time.Now()
			}
			if crashing || time.Since(failingSince[pod.Name]) >= podErrorGrace {
				return c.rolloutError(deployment, pods, &pod, reason)
			}
		}

		if time.Now().After(deadline) {
			reason := fmt.Sprintf("not ready after %s: %s", timeout, message)
			for _, pod := range pods {
				if !podReady(&pod) {
					return c.rolloutError(deployment, pods, &pod, reason)
				}
			}
			return errors.New(reason)
		}
	}
}

// rolloutStatus tells whether the new version runs everywhere, or what is missing.
func rolloutStatus(deployment *appsv1.Deployment) (done bool, message string) {
	// Until then, the status is the one of the previous version
	if deployment.Status.ObservedGeneration < deployment.Generation {
		return false, "Waiting for the cluster to notice the new version"
	}

	wanted := int32(1)
	if deployment.Spec.Replicas != nil {
		wanted = *deployment.Spec.Replicas
	}
	status := deployment.Status
	switch {
	case status.UpdatedReplicas < wanted:
		message = fmt.Sprintf("%d/%d replicas updated", status.UpdatedReplicas, wanted)
	case status.AvailableReplicas < status.UpdatedReplicas:
		message = fmt.Sprintf("%d/%d updated replicas ready", status.AvailableReplicas, status.UpdatedReplicas)
	case status.Replicas > status.UpdatedReplicas:
		message = fmt.Sprintf("%d old replicas still running", status.Replicas-status.UpdatedReplicas)
	default:
		return true, ""
	}

	for _, condition := range status.Conditions {
		// For example a quota: there is no pod to explain it
		if condition.Type == appsv1.DeploymentReplicaFailure && condition.Status == corev1.ConditionTrue {
			message += ": " + condition.Message
		}
	}
	return false, message
}

// restartFailing deletes the pods that cannot start, so that Kubernetes creates new ones.
func (c *Client) restartFailing(pods []corev1.Pod) bool {
	deleted := false
	for _, pod := range pods {
		failing := false
		for _, container := range pod.Status.ContainerStatuses {
			waiting := container.State.Waiting
			failing = failing || (!container.Ready && container.RestartCount > 0) || (waiting != nil && podErrors[waiting.Reason])
		}
		if !failing {
			continue
		}
		// Without the right to do it, the pod starts again by itself, later
		if err := c.clientset.CoreV1().Pods(pod.Namespace).Delete(context.TODO(), pod.Name, metav1.DeleteOptions{}); err != nil {
			fmt.Printf("⚠️  Pod %s was already failing and could not be restarted: %v\n", pod.Name, err)
		} else {
			fmt.Printf("🔄 Restarting pod %s, which was failing\n", pod.Name)
			deleted = true
		}
	}
	return deleted
}

// newPods returns the pods of the current version of a deployment. Those of the previous one
// can fail while they stop, which says nothing about the new version.
func (c *Client) newPods(deployment *appsv1.Deployment) ([]corev1.Pod, error) {
	if deployment.Status.ObservedGeneration < deployment.Generation {
		return nil, nil
	}
	options := metav1.ListOptions{LabelSelector: metav1.FormatLabelSelector(deployment.Spec.Selector)}
	replicaSets, err := c.clientset.AppsV1().ReplicaSets(deployment.Namespace).List(context.TODO(), options)
	if err != nil {
		return nil, err
	}
	for _, replicaSet := range replicaSets.Items {
		if !metav1.IsControlledBy(&replicaSet, deployment) ||
			replicaSet.Annotations[revisionAnnotation] != deployment.Annotations[revisionAnnotation] {
			continue
		}
		pods, err := c.clientset.CoreV1().Pods(deployment.Namespace).List(context.TODO(), options)
		if err != nil {
			return nil, err
		}
		var current []corev1.Pod
		for _, pod := range pods.Items {
			if metav1.IsControlledBy(&pod, &replicaSet) && pod.DeletionTimestamp == nil {
				current = append(current, pod)
			}
		}
		return current, nil
	}
	return nil, nil
}

func podRestarts(pod *corev1.Pod) int32 {
	total := int32(0)
	for _, container := range pod.Status.ContainerStatuses {
		total += container.RestartCount
	}
	return total
}

// podProblem returns why a pod cannot start, or "". crashing means that it had enough chances
// since the given number of restarts.
func podProblem(pod *corev1.Pod, before int32) (reason string, crashing bool) {
	for _, container := range pod.Status.ContainerStatuses {
		if container.RestartCount > 0 && !container.Ready {
			reason = fmt.Sprintf("the app stopped %d times", container.RestartCount)
			if end := container.LastTerminationState.Terminated; end != nil {
				reason += fmt.Sprintf(" (%s, exit code %d)", end.Reason, end.ExitCode)
			}
			// Only a pod that keeps stopping fails: the grace period does not apply to it
			if container.RestartCount-before >= podMaxRestarts {
				return reason, true
			}
			return "", false
		}
		if waiting := container.State.Waiting; waiting != nil && podErrors[waiting.Reason] {
			return strings.TrimSuffix(fmt.Sprintf("%s: %s", waiting.Reason, waiting.Message), ": "), false
		}
	}
	return "", false
}

func podReady(pod *corev1.Pod) bool {
	for _, condition := range pod.Status.Conditions {
		if condition.Type == corev1.PodReady {
			return condition.Status == corev1.ConditionTrue
		}
	}
	return false
}

// rolloutError explains a failure with what the cluster says about a pod, and its last logs.
func (c *Client) rolloutError(deployment *appsv1.Deployment, pods []corev1.Pod, pod *corev1.Pod, reason string) error {
	var text strings.Builder
	fmt.Fprintf(&text, "%s\n   Pod: %s", reason, pod.Name)
	for _, condition := range pod.Status.Conditions {
		if condition.Type == corev1.PodScheduled && condition.Status == corev1.ConditionFalse {
			fmt.Fprintf(&text, "\n   No server can run it: %s", condition.Message)
		}
	}

	for _, container := range pod.Status.ContainerStatuses {
		if container.RestartCount == 0 && container.State.Running == nil {
			continue // it never ran: no logs
		}
		if container.State.Running != nil && container.RestartCount == 0 {
			text.WriteString("\n   The app runs, but its readiness check fails: check health.readiness and app.port in paas.yaml")
		}
		if logs := c.lastLogs(pod, &container); logs != "" {
			fmt.Fprintf(&text, "\n   Last logs:\n      %s", strings.ReplaceAll(logs, "\n", "\n      "))
		}
	}

	previous := deployment.Status.AvailableReplicas
	for i := range pods {
		if podReady(&pods[i]) {
			previous--
		}
	}
	if previous > 0 {
		text.WriteString("\n   The previous version still answers. To cancel this one, run: shipyard rollback --previous")
	}
	return fmt.Errorf("%s", text.String())
}

// lastLogs returns the last logs of a container that failed. Once it stopped, Kubernetes gives
// them as the current ones. Those of the previous run only matter when it started again.
func (c *Client) lastLogs(pod *corev1.Pod, container *corev1.ContainerStatus) string {
	if container.State.Running != nil && container.RestartCount > 0 {
		if logs := c.podLogs(pod, container.Name, true); logs != "" {
			return logs
		}
	}
	return c.podLogs(pod, container.Name, false)
}

func (c *Client) podLogs(pod *corev1.Pod, container string, previous bool) string {
	lines, bytes := int64(podErrorLogLines), int64(8<<10)
	stream, err := c.clientset.CoreV1().Pods(pod.Namespace).GetLogs(pod.Name, &corev1.PodLogOptions{
		Container:  container,
		TailLines:  &lines,
		LimitBytes: &bytes,
		Previous:   previous,
	}).Stream(context.TODO())
	if err != nil {
		return ""
	}
	defer stream.Close()
	data, _ := io.ReadAll(stream)
	logs := strings.TrimSpace(string(data))
	// Kubernetes sends this error as if it were logs
	if strings.HasPrefix(logs, "unable to retrieve container logs for") {
		return ""
	}
	return logs
}
