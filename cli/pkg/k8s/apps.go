package k8s

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// managedBySelector matches what Shipyard deployed.
const managedBySelector = "managed-by=shipyard"

const podRetryInterval = 2 * time.Second

// ErrAppNotFound means that no Deployment managed by Shipyard has this name.
var ErrAppNotFound = errors.New("app not found in the cluster")

// LogsOptions configures log retrieval
type LogsOptions struct {
	Follow bool
	Since  time.Duration // 0 means no limit
	Tail   int64         // lines per container, 0 means all
}

func appSelector(name string) string {
	return fmt.Sprintf("app=%s", name)
}

// InNamespace returns the same client working in another namespace.
func (c *Client) InNamespace(namespace string) *Client {
	scoped := *c
	scoped.namespace = namespace
	return &scoped
}

// Namespace is the namespace this client works in.
func (c *Client) Namespace() string {
	return c.namespace
}

// FindAppHere is FindApp for the namespace of this client only.
func (c *Client) FindAppHere(name string) ([]string, error) {
	return c.findApp(name, c.namespace)
}

// FindApp returns the namespaces where Shipyard deployed an app with this name.
func (c *Client) FindApp(name string) ([]string, error) {
	return c.findApp(name, metav1.NamespaceAll)
}

func (c *Client) findApp(name, namespace string) ([]string, error) {
	deployments, err := c.clientset.AppsV1().Deployments(namespace).List(
		context.TODO(), metav1.ListOptions{LabelSelector: managedBySelector + "," + appSelector(name)})
	if err != nil {
		return nil, fmt.Errorf("failed to look for app %s: %w", name, namespaceHint(err))
	}
	var namespaces []string
	for _, deployment := range deployments.Items {
		namespaces = append(namespaces, deployment.Namespace)
	}
	return namespaces, nil
}

// LocateApp returns a client working in the namespace where the app runs. The name is the
// one of its Deployment. SHIPYARD_NAMESPACE wins when it is set. The preferred namespace is
// the one of the last deployment, if known: an app of this name elsewhere may be another one.
func (c *Client) LocateApp(name, preferred string) (*Client, error) {
	if namespace := os.Getenv("SHIPYARD_NAMESPACE"); namespace != "" {
		return c.InNamespace(namespace), nil
	}

	// The usual case, and the only one allowed to users limited to some namespaces.
	if preferred != "" {
		deployment, err := c.clientset.AppsV1().Deployments(preferred).Get(context.TODO(), name, metav1.GetOptions{})
		if err == nil && deployment.Labels["managed-by"] == "shipyard" {
			return c.InNamespace(preferred), nil
		}
		if err != nil && !k8serrors.IsNotFound(err) {
			return nil, fmt.Errorf("failed to look for app %s in namespace %s: %w", name, preferred, err)
		}
	}

	namespaces, err := c.FindApp(name)
	if err != nil {
		return nil, err
	}
	if preferred != "" && len(namespaces) > 0 {
		return nil, fmt.Errorf("app %s was last deployed to namespace %s, but runs in %s, maybe for someone else: choose one with SHIPYARD_NAMESPACE",
			name, preferred, strings.Join(namespaces, ", "))
	}
	switch len(namespaces) {
	case 0:
		return nil, fmt.Errorf("%w: %s", ErrAppNotFound, name)
	case 1:
		return c.InNamespace(namespaces[0]), nil
	default:
		return nil, fmt.Errorf("app %s runs in several namespaces (%s): choose one with SHIPYARD_NAMESPACE",
			name, strings.Join(namespaces, ", "))
	}
}

// namespaceHint tells users limited to some namespaces what to do.
func namespaceHint(err error) error {
	if k8serrors.IsForbidden(err) {
		return fmt.Errorf("%w\nSet SHIPYARD_NAMESPACE to a namespace that you can read", err)
	}
	return err
}

// ShowStatus displays the applications of every namespace, or of SHIPYARD_NAMESPACE only.
func (c *Client) ShowStatus(out io.Writer) error {
	deployments, err := c.clientset.AppsV1().Deployments(os.Getenv("SHIPYARD_NAMESPACE")).List(
		context.TODO(), metav1.ListOptions{LabelSelector: managedBySelector})
	if err != nil {
		return fmt.Errorf("failed to list deployments: %w", namespaceHint(err))
	}

	if len(deployments.Items) == 0 {
		fmt.Fprintln(out, "No applications deployed")
		return nil
	}

	items := deployments.Items
	sort.Slice(items, func(i, j int) bool {
		if items[i].Name != items[j].Name {
			return items[i].Name < items[j].Name
		}
		return items[i].Namespace < items[j].Namespace
	})

	fmt.Fprintf(out, "%-24s %-24s %-10s %-10s %s\n", "APP", "NAMESPACE", "STATUS", "REPLICAS", "AGE")
	for _, deployment := range items {
		desired := int32(1)
		if deployment.Spec.Replicas != nil {
			desired = *deployment.Spec.Replicas
		}
		status := "Running"
		switch {
		case desired == 0:
			status = "Stopped"
		case deployment.Status.ReadyReplicas == 0:
			status = "Down"
		case deployment.Status.ReadyReplicas < desired || deployment.Status.UpdatedReplicas < desired ||
			deployment.Status.Replicas > deployment.Status.UpdatedReplicas || deployment.Status.UnavailableReplicas > 0 ||
			deployment.Status.ObservedGeneration < deployment.Generation:
			status = "Updating"
		}
		age := time.Since(deployment.CreationTimestamp.Time).Truncate(time.Minute)
		fmt.Fprintf(out, "%-24s %-24s %-10s %-10s %s\n", deployment.Name, deployment.Namespace, status,
			fmt.Sprintf("%d/%d", deployment.Status.ReadyReplicas, desired), age)
	}
	return nil
}

// GetLogs writes the logs of every pod of an app. With several pods, each line starts with
// the name of its pod.
func (c *Client) GetLogs(name string, options LogsOptions, out io.Writer) error {
	pods, err := c.GetPods(name)
	if err != nil {
		return fmt.Errorf("failed to list pods: %w", err)
	}
	if len(pods) == 0 {
		return fmt.Errorf("no pods found for app %s in namespace %s", name, c.namespace)
	}

	var (
		wg     sync.WaitGroup
		lock   sync.Mutex
		failed []error
	)
	for _, pod := range pods {
		prefix := ""
		if len(pods) > 1 {
			prefix = pod.Name + " | "
		}
		read := func(podName string) {
			err := c.copyPodLogs(podName, prefix, options, &lock, out)
			if err != nil && options.Follow {
				fmt.Fprintf(os.Stderr, "⏳ Pod %s has no logs yet: %v\n", podName, err)
				for err != nil && c.podIsStarting(podName) {
					time.Sleep(podRetryInterval)
					err = c.copyPodLogs(podName, prefix, options, &lock, out)
				}
			}
			if err != nil {
				lock.Lock()
				defer lock.Unlock()
				failed = append(failed, fmt.Errorf("pod %s: %w", podName, err))
			}
		}
		if !options.Follow {
			read(pod.Name) // one after the other, so that pods do not mix
			continue
		}
		wg.Add(1)
		go func(podName string) {
			defer wg.Done()
			read(podName)
		}(pod.Name)
	}
	wg.Wait()

	// A pod that is still starting has no logs yet: only fail when nothing could be read.
	if len(failed) == len(pods) {
		return fmt.Errorf("failed to read logs: %w", errors.Join(failed...))
	}
	for _, err := range failed {
		fmt.Fprintf(os.Stderr, "⚠️  %v\n", err)
	}
	return nil
}

// podIsStarting tells whether a pod can still have logs later.
func (c *Client) podIsStarting(name string) bool {
	pod, err := c.clientset.CoreV1().Pods(c.namespace).Get(context.TODO(), name, metav1.GetOptions{})
	return err == nil && pod.DeletionTimestamp == nil && pod.Status.Phase == corev1.PodPending
}

func (c *Client) copyPodLogs(podName, prefix string, options LogsOptions, lock *sync.Mutex, out io.Writer) error {
	logOptions := &corev1.PodLogOptions{Follow: options.Follow}
	if options.Since > 0 {
		seconds := int64(options.Since.Seconds())
		if seconds < 1 {
			seconds = 1 // Kubernetes refuses 0
		}
		logOptions.SinceSeconds = &seconds
	}
	if options.Tail > 0 {
		logOptions.TailLines = &options.Tail
	}

	stream, err := c.clientset.CoreV1().Pods(c.namespace).GetLogs(podName, logOptions).Stream(context.TODO())
	if err != nil {
		return err
	}
	defer stream.Close()

	reader := bufio.NewReader(stream) // not a Scanner: a log line can have any length
	for {
		line, err := reader.ReadString('\n')
		if line != "" {
			lock.Lock()
			_, writeErr := fmt.Fprintf(out, "%s%s\n", prefix, strings.TrimSuffix(line, "\n"))
			lock.Unlock()
			if writeErr != nil {
				return writeErr
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
