package k8s

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/shipyard/cli/pkg/config"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	utilversion "k8s.io/apimachinery/pkg/util/version"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/util/retry"
	metricsv1beta1 "k8s.io/metrics/pkg/apis/metrics/v1beta1"
	metricsclientset "k8s.io/metrics/pkg/client/clientset/versioned"
)

// stopDelayVersion is the first version of Kubernetes that can wait before it stops a container.
var stopDelayVersion = utilversion.MajorMinor(1, 30)

// Client wraps Kubernetes client functionality
type Client struct {
	clientset     kubernetes.Interface
	dynamicClient dynamic.Interface
	metricsClient metricsclientset.Interface
	config        *rest.Config
	namespace     string
	expectedImage string
	pullSecrets   []string
	preview       *preview // not nil: only look at what an apply would change
}

// UsePullSecret tells the next apply that the app is going to use a registry secret.
func (c *Client) UsePullSecret(name string) {
	c.pullSecrets = append(c.pullSecrets, name)
}

// RunningVersion returns the version of Shipyard that the Deployment of an app comes from, or "".
func (c *Client) RunningVersion(name, namespace string) (string, error) {
	deployment, err := c.clientset.AppsV1().Deployments(namespace).Get(context.TODO(), name, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to get deployment %s: %w", name, err)
	}
	return deployment.Annotations["shipyard.version"], nil
}

// ExpectImage makes the next apply fail if the Deployment no longer asks for this image: the
// pipeline changed it since we read it, and applying would silently undo that.
func (c *Client) ExpectImage(image string) {
	c.expectedImage = image
}

// checkExpectedImage compares the image of a Deployment with the expected one.
func (c *Client) checkExpectedImage(existing *unstructured.Unstructured) error {
	if c.expectedImage == "" || existing.GetKind() != "Deployment" {
		return nil
	}
	containers, _, err := unstructured.NestedSlice(existing.Object, "spec", "template", "spec", "containers")
	if err != nil {
		return err
	}
	for _, item := range containers {
		container, ok := item.(map[string]interface{})
		if ok && container["name"] == existing.GetName() && container["image"] != c.expectedImage {
			return fmt.Errorf("the image changed from %s to %v during the deploy, probably by your pipeline: run the deploy again",
				c.expectedImage, container["image"])
		}
	}
	return nil
}

// NewClientFor creates a client from existing connections. Tests use it with fake ones.
func NewClientFor(clientset kubernetes.Interface, dynamicClient dynamic.Interface) *Client {
	return &Client{clientset: clientset, dynamicClient: dynamicClient, namespace: metav1.NamespaceDefault}
}

// ConnectionError means that this machine does not know how to reach a cluster.
type ConnectionError struct{ error }

func (e *ConnectionError) Unwrap() error { return e.error }

// NewClient creates a new Kubernetes client
func NewClient() (*Client, error) {
	// Try to load kubeconfig
	config, err := loadKubeConfig()
	if err != nil {
		return nil, &ConnectionError{fmt.Errorf("failed to load kubeconfig: %w", err)}
	}

	// Create clientset
	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, &ConnectionError{fmt.Errorf("failed to create clientset: %w", err)}
	}

	// Create dynamic client
	dynamicClient, err := dynamic.NewForConfig(config)
	if err != nil {
		return nil, &ConnectionError{fmt.Errorf("failed to create dynamic client: %w", err)}
	}

	// Create metrics client
	metricsClient, err := metricsclientset.NewForConfig(config)
	if err != nil {
		return nil, &ConnectionError{fmt.Errorf("failed to create metrics client: %w", err)}
	}

	// Use default namespace or from context
	namespace := "default"
	if ns := os.Getenv("SHIPYARD_NAMESPACE"); ns != "" {
		namespace = ns
	}

	return &Client{
		clientset:     clientset,
		dynamicClient: dynamicClient,
		metricsClient: metricsClient,
		config:        config,
		namespace:     namespace,
	}, nil
}

// ApplyManifests applies the manifests of an app and waits for its deployment. name is the
// name of its resources, appName the one in paas.yaml. secrets are manifests that must not be
// saved on this machine.
func (c *Client) ApplyManifests(appName, name, namespace string, secrets []byte) error {
	appsDir, err := config.GetAppsDir()
	if err != nil {
		return fmt.Errorf("failed to get apps directory: %w", err)
	}
	sharedDir, err := config.GetSharedDir()
	if err != nil {
		return fmt.Errorf("failed to get shared directory: %w", err)
	}

	// The namespace first. It has no file when it is the default one.
	namespaceFile := filepath.Join(sharedDir, "namespace-"+namespace+".yaml")
	if _, err := os.Stat(namespaceFile); err == nil {
		if err := c.applyManifest(namespaceFile); err != nil {
			return fmt.Errorf("failed to apply %s: %w", namespaceFile, err)
		}
	}
	if err := c.updateCopiedSecrets(name, namespace); err != nil {
		fmt.Printf("⚠️  Warning: failed to copy registry secrets: %v\n", err)
	}

	if err := c.applyYAML(secrets); err != nil {
		return fmt.Errorf("failed to apply secrets: %w", err)
	}
	appDir := filepath.Join(appsDir, appName)
	if err := c.applyManifestsFromDir(appDir); err != nil {
		return fmt.Errorf("failed to apply app manifests: %w", err)
	}

	fmt.Printf("⏳ Waiting for deployment %s to be ready...\n", name)
	if err := c.waitForRollout(name, namespace, 5*time.Minute); err != nil {
		return fmt.Errorf("deployment failed to become ready: %w", err)
	}
	if err := c.InNamespace(namespace).applyRoutes(appName, name, appDir); err != nil {
		return err
	}
	if err := c.InNamespace(namespace).cleanRegistrySecrets(name); err != nil {
		fmt.Printf("⚠️  Warning: failed to remove old registry secrets: %v\n", err)
	}
	return nil
}

// applyManifestsFromDir applies all YAML files in a directory, except the ingress: see applyRoutes
func (c *Client) applyManifestsFromDir(dir string) error {
	files, err := ioutil.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // Directory doesn't exist, skip
		}
		return fmt.Errorf("failed to read directory %s: %w", dir, err)
	}

	// The deployment last: its pods need the secrets
	sort.SliceStable(files, func(i, j int) bool {
		return files[i].Name() != "deployment.yaml" && files[j].Name() == "deployment.yaml"
	})
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".yaml") && !strings.HasSuffix(file.Name(), ".yml") || file.Name() == "ingress.yaml" {
			continue
		}

		filePath := filepath.Join(dir, file.Name())
		if err := c.applyManifest(filePath); err != nil {
			return fmt.Errorf("failed to apply %s: %w", filePath, err)
		}

		fmt.Printf("✅ Applied: %s\n", filePath)
	}

	return nil
}

// applyManifest applies the objects of a YAML file
func (c *Client) applyManifest(filename string) error {
	data, err := ioutil.ReadFile(filename)
	if err != nil {
		return fmt.Errorf("failed to read manifest file: %w", err)
	}
	return c.applyYAML(data)
}

func (c *Client) applyYAML(data []byte) error {
	objects, autoscaler, err := decodeYAML(data)
	if err != nil {
		return err
	}
	for _, object := range objects {
		if err := c.applyObject(object, autoscaler); err != nil {
			return fmt.Errorf("failed to apply %s %s: %w", object.GetKind(), object.GetName(), err)
		}
		if object.GetKind() == "Deployment" && autoscaler == nil {
			if err := c.InNamespace(object.GetNamespace()).stopScaling(object.GetName()); err != nil {
				return err
			}
		}
	}
	return nil
}

// decodeYAML reads the objects of a manifest. It also returns the autoscaler apart, or nil.
func decodeYAML(data []byte) (objects []*unstructured.Unstructured, autoscaler *unstructured.Unstructured, err error) {
	documents := yaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(data)))
	for {
		document, err := documents.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("failed to read YAML: %w", err)
		}
		content, err := yaml.ToJSON(document)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to decode YAML: %w", err)
		}
		if string(content) == "null" {
			continue // nothing, or only comments
		}
		object := &unstructured.Unstructured{}
		if err := object.UnmarshalJSON(content); err != nil {
			return nil, nil, fmt.Errorf("failed to decode YAML: %w", err)
		}
		if object.GetKind() == "HorizontalPodAutoscaler" {
			autoscaler = object
		}
		objects = append(objects, object)
	}
	return objects, autoscaler, nil
}

// stopScaling removes the autoscaler of an earlier deploy: it would go on changing the number of
// replicas. Without the label of Shipyard, someone else may have created it.
func (c *Client) stopScaling(name string) error {
	autoscaler, err := c.dynamicClient.Resource(hpaResource).Namespace(c.namespace).Get(
		context.TODO(), name+"-hpa", metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return nil
	}
	if err == nil && autoscaler.GetLabels()["managed-by"] != "shipyard" {
		fmt.Printf("⚠️  Autoscaler %s-hpa stays, because it has no Shipyard label. If you do not want it: kubectl delete hpa %s-hpa -n %s\n",
			name, name, c.namespace)
		return nil
	}
	if err == nil && c.preview != nil {
		return c.preview.add(autoscaler, nil)
	}
	if err == nil {
		err = c.deleteAutoscaler(name)
	}
	if k8serrors.IsForbidden(err) {
		fmt.Printf("⚠️  Cannot check that the autoscaler of an earlier deploy is gone: %v\n", err)
		return nil
	}
	return err
}

// applyObject creates an object, or replaces it. autoscaler is the one of a Deployment, or nil.
func (c *Client) applyObject(obj, autoscaler *unstructured.Unstructured) error {
	gvr, _ := meta.UnsafeGuessKindToResource(obj.GroupVersionKind())
	var resourceClient dynamic.ResourceInterface = c.dynamicClient.Resource(gvr)
	if obj.GetKind() != "Namespace" {
		if obj.GetNamespace() == "" {
			obj.SetNamespace(c.namespace)
		}
		resourceClient = c.dynamicClient.Resource(gvr).Namespace(obj.GetNamespace())
	}

	if obj.GetKind() == "Deployment" {
		if err := c.removeStopDelay(obj); err != nil {
			return err
		}
	}

	// The cluster can change the resource between our read and our write, for example during a
	// rollout: read it again and retry then.
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		existing, err := resourceClient.Get(context.TODO(), obj.GetName(), metav1.GetOptions{})
		if k8serrors.IsNotFound(err) {
			created, err := resourceClient.Create(context.TODO(), obj, metav1.CreateOptions{DryRun: c.dryRun()})
			if c.preview != nil && k8serrors.IsNotFound(err) {
				created, err = obj, nil // the namespace is new too
			}
			if err != nil || c.preview == nil {
				return err
			}
			return c.preview.add(nil, created)
		}
		if err != nil {
			return err
		}
		if obj.GetKind() == "Namespace" {
			return nil // it may belong to someone else: leave its labels alone
		}
		if err := c.checkExpectedImage(existing); err != nil {
			return err
		}
		if obj.GetKind() == "Deployment" && autoscaler != nil {
			if err := keepReplicas(obj, existing, autoscaler); err != nil {
				return err
			}
		}
		if obj.GetKind() == "Ingress" {
			// Kubernetes only writes the default class when it creates the ingress. Without it,
			// controllers such as nginx stop serving the domains.
			class, found, _ := unstructured.NestedString(existing.Object, "spec", "ingressClassName")
			if _, chosen, _ := unstructured.NestedString(obj.Object, "spec", "ingressClassName"); found && !chosen {
				if err := unstructured.SetNestedField(obj.Object, class, "spec", "ingressClassName"); err != nil {
					return err
				}
			}
		}
		obj.SetResourceVersion(existing.GetResourceVersion())
		updated, err := resourceClient.Update(context.TODO(), obj, metav1.UpdateOptions{DryRun: c.dryRun()})
		if err != nil || c.preview == nil {
			return err
		}
		return c.preview.add(existing, updated)
	})
}

// removeStopDelay removes the delay of deployment.yaml before pods stop, when the cluster is too
// old to know it: it would refuse the deployment.
func (c *Client) removeStopDelay(deployment *unstructured.Unstructured) error {
	containers, found, err := unstructured.NestedSlice(deployment.Object, "spec", "template", "spec", "containers")
	if err != nil || !found {
		return err
	}
	removed := false
	for _, item := range containers {
		container, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		if _, delayed, _ := unstructured.NestedMap(container, "lifecycle", "preStop", "sleep"); delayed {
			delete(container, "lifecycle")
			removed = true
		}
	}
	if !removed {
		return nil
	}
	running := "a version that could not be read"
	server, err := c.clientset.Discovery().ServerVersion()
	switch {
	case err == nil:
		running = server.GitVersion
		if version, err := utilversion.ParseGeneric(running); err == nil && version.AtLeast(stopDelayVersion) {
			return nil
		}
	case k8serrors.IsForbidden(err), k8serrors.IsUnauthorized(err), k8serrors.IsNotFound(err):
		// Every account can read it by default, but a cluster or a proxy can refuse
	default:
		// The next deploy would have the delay again, and restart the app for it
		return fmt.Errorf("failed to read the version of the cluster: %w", err)
	}
	fmt.Printf("⚠️  This deploy can lose a few requests. The old pods can only wait for the new ones to get the traffic from Kubernetes %s on, and the cluster has %s\n",
		stopDelayVersion, running)
	return unstructured.SetNestedSlice(deployment.Object, containers, "spec", "template", "spec", "containers")
}

// keepReplicas keeps the number of replicas that the autoscaler chose, within its new limits: a
// deploy during a peak must not bring the app back to its minimum.
func keepReplicas(obj, existing, autoscaler *unstructured.Unstructured) error {
	replicas, _, err := unstructured.NestedInt64(existing.Object, "spec", "replicas")
	if err != nil {
		return err
	}
	min, _, err := unstructured.NestedInt64(autoscaler.Object, "spec", "minReplicas")
	if err != nil {
		return err
	}
	max, _, err := unstructured.NestedInt64(autoscaler.Object, "spec", "maxReplicas")
	if err != nil {
		return err
	}
	if replicas < min {
		replicas = min
	}
	if replicas > max {
		replicas = max
	}
	return unstructured.SetNestedField(obj.Object, replicas, "spec", "replicas")
}

// loadKubeConfig loads the Kubernetes configuration
func loadKubeConfig() (*rest.Config, error) {
	// KUBECONFIG is a choice: it wins over the cluster where a pipeline runs
	kubeconfig := os.Getenv("KUBECONFIG")
	if kubeconfig == "" {
		if config, err := rest.InClusterConfig(); err == nil {
			return config, nil
		}
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("failed to get home directory: %w", err)
		}
		kubeconfig = filepath.Join(homeDir, ".kube", "config")
	}

	return clientcmd.BuildConfigFromFlags("", kubeconfig)
}

// Monitoring and Metrics Methods

// GetPods returns pods for a given app, without those that stop: after a deploy, the old ones stay
// for a moment.
func (c *Client) GetPods(appName string) ([]corev1.Pod, error) {
	pods, err := c.clientset.CoreV1().Pods(c.namespace).List(
		context.TODO(), metav1.ListOptions{
			LabelSelector: fmt.Sprintf("app=%s", appName),
		})
	if err != nil {
		return nil, err
	}
	var running []corev1.Pod
	for _, pod := range pods.Items {
		if pod.DeletionTimestamp == nil {
			running = append(running, pod)
		}
	}
	return running, nil
}

// GetPodMetrics returns the metrics of these pods of a given app
func (c *Client) GetPodMetrics(appName string, pods []corev1.Pod) ([]metricsv1beta1.PodMetrics, error) {
	podMetrics, err := c.metricsClient.MetricsV1beta1().PodMetricses(c.namespace).List(
		context.TODO(), metav1.ListOptions{
			LabelSelector: fmt.Sprintf("app=%s", appName),
		})
	if err != nil {
		return nil, err
	}
	wanted := map[string]bool{}
	for _, pod := range pods {
		wanted[pod.Name] = true
	}
	var found []metricsv1beta1.PodMetrics
	for _, item := range podMetrics.Items {
		if wanted[item.Name] {
			found = append(found, item)
		}
	}
	return found, nil
}

// PodUsage adds up the CPU, in millicores, and the memory, in bytes, of the containers of a pod.
func PodUsage(pod metricsv1beta1.PodMetrics) (millicores, bytes int64) {
	for _, container := range pod.Containers {
		millicores += container.Usage.Cpu().MilliValue()
		bytes += container.Usage.Memory().Value()
	}
	return millicores, bytes
}

// GetDeployment returns a specific deployment
func (c *Client) GetDeployment(appName string) (*appsv1.Deployment, error) {
	deployment, err := c.clientset.AppsV1().Deployments(c.namespace).Get(
		context.TODO(), appName, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return deployment, nil
}

// GetDeployedImage returns the image an app's Deployment asks for. It returns "" if there is no
// Deployment, or if its first and only version does not work: that one came from paas.yaml.
func (c *Client) GetDeployedImage(name, namespace string) (string, error) {
	deployment, err := c.clientset.AppsV1().Deployments(namespace).Get(
		context.TODO(), name, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to get deployment %s: %w", name, err)
	}
	if deployment.Annotations["deployment.kubernetes.io/revision"] == "1" && deployment.Status.AvailableReplicas == 0 {
		return "", nil
	}
	for _, container := range deployment.Spec.Template.Spec.Containers {
		if container.Name == name {
			return container.Image, nil
		}
	}
	return "", nil
}

// GetImagePullSecrets returns the names of the registry secrets that an app uses.
func (c *Client) GetImagePullSecrets(name, namespace string) ([]string, error) {
	deployment, err := c.clientset.AppsV1().Deployments(namespace).Get(
		context.TODO(), name, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get deployment %s: %w", name, err)
	}
	var names []string
	for _, secret := range deployment.Spec.Template.Spec.ImagePullSecrets {
		names = append(names, secret.Name)
	}
	return names, nil
}

// PulledWithoutSecret returns the image of an app that runs without any registry secret, or "".
func (c *Client) PulledWithoutSecret(name, namespace string) (string, error) {
	deployment, err := c.clientset.AppsV1().Deployments(namespace).Get(context.TODO(), name, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to get deployment %s: %w", name, err)
	}
	status := deployment.Status
	if len(deployment.Spec.Template.Spec.ImagePullSecrets) > 0 || status.ObservedGeneration != deployment.Generation ||
		status.AvailableReplicas == 0 || status.UpdatedReplicas != status.Replicas || status.UnavailableReplicas > 0 {
		return "", nil
	}
	for _, container := range deployment.Spec.Template.Spec.Containers {
		if container.Name == name {
			return container.Image, nil
		}
	}
	return "", nil
}

// NamespacePullSecrets returns the registry secrets that the pods of a namespace get when they
// name none: naming one takes these away.
func (c *Client) NamespacePullSecrets(namespace string) ([]string, error) {
	account, err := c.clientset.CoreV1().ServiceAccounts(namespace).Get(context.TODO(), "default", metav1.GetOptions{})
	if k8serrors.IsNotFound(err) || k8serrors.IsForbidden(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get the service account of namespace %s: %w", namespace, err)
	}
	var names []string
	for _, secret := range account.ImagePullSecrets {
		names = append(names, secret.Name)
	}
	return names, nil
}

// GetService returns a specific service
func (c *Client) GetService(appName string) (*corev1.Service, error) {
	service, err := c.clientset.CoreV1().Services(c.namespace).Get(
		context.TODO(), appName, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return service, nil
}

// GetEvents returns Kubernetes events for an app or cluster-wide
func (c *Client) GetEvents(appName string) ([]corev1.Event, error) {
	var labelSelector string
	if appName != "" {
		labelSelector = fmt.Sprintf("involvedObject.name=%s", appName)
	}

	events, err := c.clientset.CoreV1().Events(c.namespace).List(
		context.TODO(), metav1.ListOptions{
			LabelSelector: labelSelector,
		})
	if err != nil {
		return nil, err
	}
	return events.Items, nil
}

// GetNodesMetrics returns node metrics for cluster health
func (c *Client) GetNodesMetrics() ([]metricsv1beta1.NodeMetrics, error) {
	nodeMetrics, err := c.metricsClient.MetricsV1beta1().NodeMetricses().List(
		context.TODO(), metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	return nodeMetrics.Items, nil
}

// GetClusterInfo returns basic cluster information
func (c *Client) GetClusterInfo() (map[string]interface{}, error) {
	info := make(map[string]interface{})

	// Get nodes
	nodes, err := c.clientset.CoreV1().Nodes().List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		return nil, err
	}

	readyNodes := 0
	for _, node := range nodes.Items {
		for _, condition := range node.Status.Conditions {
			if condition.Type == corev1.NodeReady && condition.Status == corev1.ConditionTrue {
				readyNodes++
				break
			}
		}
	}

	info["nodes_total"] = len(nodes.Items)
	info["nodes_ready"] = readyNodes

	// Get all pods
	pods, err := c.clientset.CoreV1().Pods("").List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	info["pods_total"] = len(pods.Items)

	return info, nil
}

// IsMetricsServerAvailable checks if metrics-server is available
func (c *Client) IsMetricsServerAvailable() bool {
	_, err := c.metricsClient.MetricsV1beta1().NodeMetricses().List(
		context.TODO(), metav1.ListOptions{Limit: 1})
	return err == nil
}

// GetServiceClusterIP returns the ClusterIP of a service
func (c *Client) GetServiceClusterIP(serviceName, namespace string) (string, error) {
	service, err := c.clientset.CoreV1().Services(namespace).Get(context.TODO(), serviceName, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("failed to get service %s in namespace %s: %w", serviceName, namespace, err)
	}

	if service.Spec.ClusterIP == "" || service.Spec.ClusterIP == "None" {
		return "", fmt.Errorf("service %s has no ClusterIP", serviceName)
	}

	return service.Spec.ClusterIP, nil
}

// UpdateEndpointsIP updates the IP address in an endpoints object
func (c *Client) UpdateEndpointsIP(endpointsName, namespace, ip string, port int) error {
	endpoints, err := c.clientset.CoreV1().Endpoints(namespace).Get(context.TODO(), endpointsName, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("failed to get endpoints %s: %w", endpointsName, err)
	}

	// Update the IP address
	if len(endpoints.Subsets) > 0 && len(endpoints.Subsets[0].Addresses) > 0 {
		endpoints.Subsets[0].Addresses[0].IP = ip
	} else {
		// Create new subset if none exists
		endpoints.Subsets = []corev1.EndpointSubset{
			{
				Addresses: []corev1.EndpointAddress{
					{IP: ip},
				},
				Ports: []corev1.EndpointPort{
					{Port: int32(port)},
				},
			},
		}
	}

	_, err = c.clientset.CoreV1().Endpoints(namespace).Update(context.TODO(), endpoints, metav1.UpdateOptions{})
	if err != nil {
		return fmt.Errorf("failed to update endpoints %s: %w", endpointsName, err)
	}

	return nil
}
