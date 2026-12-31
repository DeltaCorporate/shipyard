package k8s

import (
	"context"
	"fmt"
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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/runtime/serializer/yaml"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/util/retry"
	metricsv1beta1 "k8s.io/metrics/pkg/apis/metrics/v1beta1"
	metricsclientset "k8s.io/metrics/pkg/client/clientset/versioned"
)

// Client wraps Kubernetes client functionality
type Client struct {
	clientset     kubernetes.Interface
	dynamicClient dynamic.Interface
	metricsClient metricsclientset.Interface
	config        *rest.Config
	namespace     string
	expectedImage string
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

// NewClient creates a new Kubernetes client
func NewClient() (*Client, error) {
	// Try to load kubeconfig
	config, err := loadKubeConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load kubeconfig: %w", err)
	}

	// Create clientset
	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create clientset: %w", err)
	}

	// Create dynamic client
	dynamicClient, err := dynamic.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create dynamic client: %w", err)
	}

	// Create metrics client
	metricsClient, err := metricsclientset.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create metrics client: %w", err)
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
// name of its resources, appName the one in paas.yaml.
func (c *Client) ApplyManifests(appName, name, namespace string) error {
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
	// Copy registry secrets from default before the pods need them
	if err := c.CopyRegistrySecretsFromDefault(namespace); err != nil {
		fmt.Printf("⚠️  Warning: failed to copy registry secrets: %v\n", err)
	}

	appDir := filepath.Join(appsDir, appName)
	if err := c.applyManifestsFromDir(appDir); err != nil {
		return fmt.Errorf("failed to apply app manifests: %w", err)
	}

	fmt.Printf("⏳ Waiting for deployment %s to be ready...\n", name)
	if err := c.waitForRollout(name, namespace, 5*time.Minute); err != nil {
		return fmt.Errorf("deployment failed to become ready: %w", err)
	}
	return c.InNamespace(namespace).applyRoutes(appName, name, appDir)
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

// applyManifest applies a single YAML manifest file
func (c *Client) applyManifest(filename string) error {
	data, err := ioutil.ReadFile(filename)
	if err != nil {
		return fmt.Errorf("failed to read manifest file: %w", err)
	}

	// Handle multiple documents in one file
	documents := strings.Split(string(data), "---")

	for _, doc := range documents {
		doc = strings.TrimSpace(doc)
		if doc == "" {
			continue
		}

		if err := c.applyYAMLDocument([]byte(doc)); err != nil {
			return fmt.Errorf("failed to apply document: %w", err)
		}
	}

	return nil
}

// applyYAMLDocument applies a single YAML document
func (c *Client) applyYAMLDocument(data []byte) error {
	// Decode YAML to unstructured object
	decoder := yaml.NewDecodingSerializer(unstructured.UnstructuredJSONScheme)
	obj := &unstructured.Unstructured{}

	if _, _, err := decoder.Decode(data, nil, obj); err != nil {
		return fmt.Errorf("failed to decode YAML: %w", err)
	}

	// Set namespace if not specified (except for cluster-scoped resources like Namespace)
	if obj.GetNamespace() == "" && obj.GetKind() != "Namespace" {
		obj.SetNamespace(c.namespace)
	}

	// Use kubectl-like apply logic: create or update
	gvr, err := c.getGVRForObject(obj)
	if err != nil {
		return fmt.Errorf("failed to get GVR: %w", err)
	}

	// Determine if resource is cluster-scoped or namespaced
	var resourceClient dynamic.ResourceInterface
	if obj.GetKind() == "Namespace" {
		// Cluster-scoped resource
		resourceClient = c.dynamicClient.Resource(gvr)
	} else {
		// Namespaced resource
		resourceClient = c.dynamicClient.Resource(gvr).Namespace(obj.GetNamespace())
	}

	// Create or update. The cluster can change the resource between our read and our write,
	// for example during a rollout: read it again and retry then.
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		existing, err := resourceClient.Get(context.TODO(), obj.GetName(), metav1.GetOptions{})
		if k8serrors.IsNotFound(err) {
			_, err = resourceClient.Create(context.TODO(), obj, metav1.CreateOptions{})
			return err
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
		obj.SetResourceVersion(existing.GetResourceVersion())
		_, err = resourceClient.Update(context.TODO(), obj, metav1.UpdateOptions{})
		return err
	})
}

// loadKubeConfig loads the Kubernetes configuration
func loadKubeConfig() (*rest.Config, error) {
	// Try in-cluster config first
	if config, err := rest.InClusterConfig(); err == nil {
		return config, nil
	}

	// Try kubeconfig file
	kubeconfig := os.Getenv("KUBECONFIG")
	if kubeconfig == "" {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("failed to get home directory: %w", err)
		}
		kubeconfig = filepath.Join(homeDir, ".kube", "config")
	}

	return clientcmd.BuildConfigFromFlags("", kubeconfig)
}

// getGVRForObject determines the GroupVersionResource for a Kubernetes object
func (c *Client) getGVRForObject(obj *unstructured.Unstructured) (schema.GroupVersionResource, error) {
	gvk := obj.GroupVersionKind()

	// Map common resources - in a real implementation, you'd use discovery client
	resourceMap := map[string]string{
		"Deployment":              "deployments",
		"Service":                 "services",
		"Secret":                  "secrets",
		"ConfigMap":               "configmaps",
		"Ingress":                 "ingresses",
		"HorizontalPodAutoscaler": "horizontalpodautoscalers",
		"Namespace":               "namespaces",
	}

	resource, ok := resourceMap[gvk.Kind]
	if !ok {
		return schema.GroupVersionResource{}, fmt.Errorf("unsupported resource kind: %s", gvk.Kind)
	}

	// Handle different API groups
	var group string
	switch gvk.Kind {
	case "Deployment":
		group = "apps"
	case "Service", "Secret", "ConfigMap", "Namespace":
		group = ""
	case "Ingress":
		group = "networking.k8s.io"
	case "HorizontalPodAutoscaler":
		group = "autoscaling"
	}

	return schema.GroupVersionResource{
		Group:    group,
		Version:  gvk.Version,
		Resource: resource,
	}, nil
}

// Monitoring and Metrics Methods

// GetPods returns pods for a given app
func (c *Client) GetPods(appName string) ([]corev1.Pod, error) {
	pods, err := c.clientset.CoreV1().Pods(c.namespace).List(
		context.TODO(), metav1.ListOptions{
			LabelSelector: fmt.Sprintf("app=%s", appName),
		})
	if err != nil {
		return nil, err
	}
	return pods.Items, nil
}

// GetPodMetrics returns metrics for pods of a given app
func (c *Client) GetPodMetrics(appName string) ([]metricsv1beta1.PodMetrics, error) {
	podMetrics, err := c.metricsClient.MetricsV1beta1().PodMetricses(c.namespace).List(
		context.TODO(), metav1.ListOptions{
			LabelSelector: fmt.Sprintf("app=%s", appName),
		})
	if err != nil {
		return nil, err
	}
	return podMetrics.Items, nil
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

// CopyRegistrySecretsFromDefault copies the registry secrets that users created in the default
// namespace to the target namespace. Those of Shipyard belong to a single app.
func (c *Client) CopyRegistrySecretsFromDefault(targetNamespace string) error {
	// Get all docker registry secrets from default namespace
	secrets, err := c.clientset.CoreV1().Secrets("default").List(context.TODO(), metav1.ListOptions{
		FieldSelector: "type=kubernetes.io/dockerconfigjson",
	})
	if err != nil {
		return fmt.Errorf("failed to list secrets in default namespace: %w", err)
	}

	for _, secret := range secrets.Items {
		if secret.Labels["managed-by"] == "shipyard" {
			continue
		}

		// Create a copy in the target namespace
		newSecret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:        secret.Name,
				Namespace:   targetNamespace,
				Labels:      secret.Labels,
				Annotations: map[string]string{copiedFromAnnotation: secret.Namespace},
			},
			Type: secret.Type,
			Data: secret.Data,
		}

		// Try to create the secret, ignore if it already exists
		_, err := c.clientset.CoreV1().Secrets(targetNamespace).Create(context.TODO(), newSecret, metav1.CreateOptions{})
		if err != nil && !k8serrors.IsAlreadyExists(err) {
			return fmt.Errorf("failed to copy secret %s to namespace %s: %w", secret.Name, targetNamespace, err)
		}

		if err == nil {
			fmt.Printf("📋 Copied registry secret %s to namespace %s\n", secret.Name, targetNamespace)
		}
	}

	return nil
}
