package k8s

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/util/retry"
)

const (
	namespaceDeletionTimeout = 2 * time.Minute

	// copiedFromAnnotation marks the copies of registry secrets
	copiedFromAnnotation = "shipyard.copied-from"
)

var (
	hpaResource        = schema.GroupVersionResource{Group: "autoscaling", Version: "v2", Resource: "horizontalpodautoscalers"}
	deploymentResource = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
	namespaceResource  = schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}

	// appResources are the kinds that Shipyard creates for an app.
	appResources = []schema.GroupVersionResource{
		hpaResource,
		{Group: "networking.k8s.io", Version: "v1", Resource: "ingresses"},
		deploymentResource,
		{Version: "v1", Resource: "services"},
		{Version: "v1", Resource: "secrets"},
		{Version: "v1", Resource: "configmaps"},
	}

	// dataResources never come from Shipyard: finding one means that the namespace holds the
	// data or the work of someone.
	dataResources = []schema.GroupVersionResource{
		{Version: "v1", Resource: "persistentvolumeclaims"},
		{Group: "apps", Version: "v1", Resource: "statefulsets"},
		{Group: "apps", Version: "v1", Resource: "daemonsets"},
		{Group: "batch", Version: "v1", Resource: "cronjobs"},
		{Group: "batch", Version: "v1", Resource: "jobs"},
		{Group: "rbac.authorization.k8s.io", Version: "v1", Resource: "roles"},
		{Group: "rbac.authorization.k8s.io", Version: "v1", Resource: "rolebindings"},
		{Group: "networking.k8s.io", Version: "v1", Resource: "networkpolicies"},
	}
)

// DeleteApp deletes what Shipyard created for an app in the namespace of this client, and its
// routes. name is the name of its resources, appName the one in paas.yaml. It goes on after
// an error and returns them all, so that it can run again. The deployment goes last: as long
// as it exists, the next run finds the app.
func (c *Client) DeleteApp(appName, name string) error {
	var failed []error
	try := func(err error) {
		if err != nil {
			failed = append(failed, err)
		}
	}
	try(c.DeleteSharedRoutes(appName, name))
	try(c.deleteOldRegistrySecrets(appName, name))
	try(c.deleteOldAutoscaler(name))
	for _, resource := range appResources {
		if resource != deploymentResource {
			try(c.deleteLabelled(resource, name))
		}
	}
	if len(failed) == 0 {
		try(c.deleteLabelled(deploymentResource, name))
	}
	return errors.Join(failed...)
}

func (c *Client) deleteLabelled(resource schema.GroupVersionResource, name string) error {
	items, err := c.listApp(resource, name)
	if err != nil {
		return err
	}
	for _, item := range items {
		if err := c.deleteResource(resource, c.namespace, item.GetName()); err != nil {
			return err
		}
	}
	return nil
}

// listApp lists what Shipyard created for an app. In the default namespace, older versions also
// put the routes and registry secrets of apps that run elsewhere: those have their own cleanup.
func (c *Client) listApp(resource schema.GroupVersionResource, name string) ([]unstructured.Unstructured, error) {
	items, err := c.list(resource, managedBySelector+","+appSelector(name))
	if err != nil {
		return nil, err
	}
	var own []unstructured.Unstructured
	for _, item := range items {
		secretType, _, _ := unstructured.NestedString(item.Object, "type")
		if item.GetLabels()["proxy-for"] != "" ||
			(c.namespace == metav1.NamespaceDefault && secretType == string(corev1.SecretTypeDockerConfigJson)) {
			continue
		}
		own = append(own, item)
	}
	return own, nil
}

func (c *Client) deleteResource(resource schema.GroupVersionResource, namespace, name string) error {
	// Background: the pods of a deployment go with it.
	propagation := metav1.DeletePropagationBackground
	err := c.dynamicClient.Resource(resource).Namespace(namespace).Delete(
		context.TODO(), name, metav1.DeleteOptions{PropagationPolicy: &propagation})
	if k8serrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete %s %s/%s: %w", resource.Resource, namespace, name, err)
	}
	fmt.Printf("🗑️  Deleted %s %s/%s\n", resource.Resource, namespace, name)
	return nil
}

// deleteOldAutoscaler removes the autoscaler that older versions created without labels.
func (c *Client) deleteOldAutoscaler(name string) error {
	autoscaler, err := c.dynamicClient.Resource(hpaResource).Namespace(c.namespace).Get(
		context.TODO(), name+"-hpa", metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to read autoscaler %s-hpa: %w", name, err)
	}
	target, _, _ := unstructured.NestedStringMap(autoscaler.Object, "spec", "scaleTargetRef")
	if target["kind"] != "Deployment" || target["name"] != name {
		return nil
	}
	return c.deleteResource(hpaResource, c.namespace, name+"-hpa")
}

// runsElsewhere tells whether another namespace has an app with this name. What older versions
// put in the default namespace says nothing about its owner, so it stays in that case.
func (c *Client) runsElsewhere(name string) (bool, error) {
	namespaces, err := c.FindApp(name)
	if k8serrors.IsForbidden(err) {
		return true, nil // we cannot know
	}
	if err != nil {
		return false, err
	}
	for _, namespace := range namespaces {
		if namespace != c.namespace {
			return true, nil
		}
	}
	return false, nil
}

// deleteOldRegistrySecrets removes the registry secrets that older versions put in default.
func (c *Client) deleteOldRegistrySecrets(appName, name string) error {
	if elsewhere, err := c.runsElsewhere(name); err != nil || elsewhere {
		return err
	}
	secrets, err := c.clientset.CoreV1().Secrets(metav1.NamespaceDefault).List(
		context.TODO(), metav1.ListOptions{LabelSelector: managedBySelector})
	if k8serrors.IsForbidden(err) {
		return nil // DeleteSharedRoutes says it
	}
	if err != nil {
		return fmt.Errorf("failed to list registry secrets: %w", err)
	}
	for _, secret := range secrets.Items {
		app := secret.Labels["app"]
		if secret.Type != corev1.SecretTypeDockerConfigJson || (app != appName && app != name) {
			continue
		}
		err := c.clientset.CoreV1().Secrets(secret.Namespace).Delete(context.TODO(), secret.Name, metav1.DeleteOptions{})
		if k8serrors.IsForbidden(err) {
			fmt.Printf("⚠️  You cannot delete secret %s/%s: it stays\n", secret.Namespace, secret.Name)
			continue
		}
		if err != nil && !k8serrors.IsNotFound(err) {
			return fmt.Errorf("failed to delete registry secret %s: %w", secret.Name, err)
		}
	}
	return nil
}

// DeleteSharedRoutes removes an app from the ingresses that the apps of a base domain share.
// The routes of the other apps stay, and so do those of an app with the same name elsewhere.
func (c *Client) DeleteSharedRoutes(appName, name string) error {
	elsewhere, err := c.runsElsewhere(name)
	if err != nil {
		return err
	}
	namespaces := []string{metav1.NamespaceDefault}
	if c.namespace != metav1.NamespaceDefault {
		namespaces = append(namespaces, c.namespace)
	}

	for _, namespace := range namespaces {
		err := c.deleteSharedRoutesIn(namespace, appName, name, elsewhere)
		if k8serrors.IsForbidden(err) && namespace != c.namespace {
			fmt.Printf("⚠️  You cannot access namespace %s: what older versions of Shipyard put there for %s stays\n", namespace, appName)
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) deleteSharedRoutesIn(namespace, appName, name string, elsewhere bool) error {
	proxy := appName + "-proxy"
	services := c.clientset.CoreV1().Services(namespace)
	service, err := services.Get(context.TODO(), proxy, metav1.GetOptions{})
	found := err == nil && service.Labels["managed-by"] == "shipyard" && service.Labels["proxy-for"] == appName
	if err != nil && !k8serrors.IsNotFound(err) {
		return fmt.Errorf("failed to read service %s: %w", proxy, err)
	}
	// externalName is <app>.<namespace>.svc.cluster.local
	if elsewhere && !(found && strings.HasPrefix(service.Spec.ExternalName, name+"."+c.namespace+".")) {
		return nil
	}

	ingresses, err := c.clientset.NetworkingV1().Ingresses(namespace).List(
		context.TODO(), metav1.ListOptions{LabelSelector: managedBySelector + ",base-domain"})
	if err != nil {
		return fmt.Errorf("failed to list ingresses in namespace %s: %w", namespace, err)
	}
	for _, ingress := range ingresses.Items {
		if err := c.deleteRoutes(namespace, ingress.Name, proxy); err != nil {
			return fmt.Errorf("failed to remove the routes of %s from ingress %s: %w", appName, ingress.Name, err)
		}
	}

	if !found {
		return nil
	}
	err = services.Delete(context.TODO(), proxy, metav1.DeleteOptions{})
	if err != nil && !k8serrors.IsNotFound(err) {
		return fmt.Errorf("failed to delete service %s: %w", proxy, err)
	}
	return nil
}

func (c *Client) deleteRoutes(namespace, ingressName, proxy string) error {
	ingresses := c.clientset.NetworkingV1().Ingresses(namespace)
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		ingress, err := ingresses.Get(context.TODO(), ingressName, metav1.GetOptions{})
		if k8serrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !removeBackend(ingress, proxy) {
			return nil
		}
		if len(ingress.Spec.Rules) == 0 {
			err = ingresses.Delete(context.TODO(), ingressName, metav1.DeleteOptions{})
			if k8serrors.IsNotFound(err) {
				return nil
			}
			return err
		}
		_, err = ingresses.Update(context.TODO(), ingress, metav1.UpdateOptions{})
		return err
	})
}

// removeBackend removes the rules that lead to a service, and the TLS hosts left without any
// rule. It reports whether something changed.
func removeBackend(ingress *networkingv1.Ingress, service string) bool {
	changed := false
	hosts := map[string]bool{}
	var rules []networkingv1.IngressRule
	for _, rule := range ingress.Spec.Rules {
		if rule.HTTP != nil {
			var paths []networkingv1.HTTPIngressPath
			for _, path := range rule.HTTP.Paths {
				if path.Backend.Service != nil && path.Backend.Service.Name == service {
					changed = true
					continue
				}
				paths = append(paths, path)
			}
			if len(paths) == 0 {
				continue
			}
			rule.HTTP.Paths = paths
		}
		hosts[rule.Host] = true
		rules = append(rules, rule)
	}
	if !changed {
		return false
	}
	ingress.Spec.Rules = rules

	var tls []networkingv1.IngressTLS
	for _, entry := range ingress.Spec.TLS {
		var kept []string
		for _, host := range entry.Hosts {
			if hosts[host] {
				kept = append(kept, host)
			}
		}
		if len(kept) > 0 {
			entry.Hosts = kept
			tls = append(tls, entry)
		}
	}
	ingress.Spec.TLS = tls
	return true
}

// DeleteAppNamespace deletes the namespace of this client when Shipyard created it for this
// app alone, and waits until it is gone. It reports whether the namespace is gone.
func (c *Client) DeleteAppNamespace(name string) (bool, error) {
	// A namespace with another name was chosen in paas.yaml, and can hold anything.
	if c.namespace != name || c.namespace == metav1.NamespaceDefault {
		return false, nil
	}
	namespaces := c.dynamicClient.Resource(namespaceResource)
	namespace, err := namespaces.Get(context.TODO(), name, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return true, nil
	}
	if k8serrors.IsForbidden(err) {
		return c.keepNamespace("you cannot manage namespaces")
	}
	if err != nil {
		return false, fmt.Errorf("failed to read namespace %s: %w", name, err)
	}
	if namespace.GetLabels()["managed-by"] != "shipyard" {
		return false, nil
	}

	if namespace.GetDeletionTimestamp() == nil {
		foreign, err := c.findForeignResource(name)
		if k8serrors.IsForbidden(err) {
			return c.keepNamespace("you cannot see all it contains")
		}
		if err != nil {
			return false, err
		}
		if foreign != "" {
			return c.keepNamespace("it also contains " + foreign)
		}
		err = namespaces.Delete(context.TODO(), name, metav1.DeleteOptions{})
		if k8serrors.IsForbidden(err) {
			return c.keepNamespace("you cannot delete namespaces")
		}
		if err != nil && !k8serrors.IsNotFound(err) {
			return false, fmt.Errorf("failed to delete namespace %s: %w", name, err)
		}
	}

	fmt.Printf("⏳ Waiting for namespace %s to be deleted...\n", name)
	for deadline := time.Now().Add(namespaceDeletionTimeout); ; time.Sleep(time.Second) {
		_, err := namespaces.Get(context.TODO(), name, metav1.GetOptions{})
		if k8serrors.IsNotFound(err) {
			return true, nil
		}
		if time.Now().After(deadline) {
			return false, fmt.Errorf("namespace %s is still being deleted after %s", name, namespaceDeletionTimeout)
		}
	}
}

func (c *Client) keepNamespace(reason string) (bool, error) {
	fmt.Printf("ℹ️  Keeping namespace %s: %s\n", c.namespace, reason)
	return false, nil
}

// findForeignResource returns something in the namespace that Shipyard did not create for this
// app, or "". The name of an app says nothing: people also label their own resources with it.
func (c *Client) findForeignResource(name string) (string, error) {
	for _, resource := range dataResources {
		items, err := c.list(resource, "")
		if err != nil {
			return "", err
		}
		if len(items) > 0 {
			return resource.Resource + "/" + items[0].GetName(), nil
		}
	}
	for _, resource := range appResources {
		items, err := c.list(resource, "")
		if err != nil {
			return "", err
		}
		for _, item := range items {
			labels := item.GetLabels()
			if labels["managed-by"] == "shipyard" && labels["app"] == name {
				continue
			}
			generated, err := c.isGenerated(&item)
			if err != nil {
				return "", err
			}
			if !generated {
				return resource.Resource + "/" + item.GetName(), nil
			}
		}
	}
	accounts, err := c.list(schema.GroupVersionResource{Version: "v1", Resource: "serviceaccounts"}, "")
	if err != nil {
		return "", err
	}
	for _, account := range accounts {
		if account.GetName() != "default" {
			return "serviceaccounts/" + account.GetName(), nil
		}
	}
	// Pods of the app only have its name
	pods, err := c.list(schema.GroupVersionResource{Version: "v1", Resource: "pods"}, "app!="+name)
	if err != nil || len(pods) == 0 {
		return "", err
	}
	return "pods/" + pods[0].GetName(), nil
}

func (c *Client) list(resource schema.GroupVersionResource, selector string) ([]unstructured.Unstructured, error) {
	list, err := c.dynamicClient.Resource(resource).Namespace(c.namespace).List(
		context.TODO(), metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return nil, fmt.Errorf("failed to list %s in namespace %s: %w", resource.Resource, c.namespace, err)
	}
	return list.Items, nil
}

// isGenerated tells whether a ConfigMap or a Secret comes from Kubernetes, from cert-manager,
// or is a copy of a registry secret of the default namespace.
func (c *Client) isGenerated(item *unstructured.Unstructured) (bool, error) {
	if item.GetKind() == "ConfigMap" {
		return item.GetName() == "kube-root-ca.crt", nil
	}
	if item.GetKind() != "Secret" {
		return false, nil
	}
	secretType, _, _ := unstructured.NestedString(item.Object, "type")
	if secretType == string(corev1.SecretTypeServiceAccountToken) {
		return item.GetAnnotations()[corev1.ServiceAccountNameKey] == "default", nil
	}
	if item.GetAnnotations()["cert-manager.io/certificate-name"] != "" {
		return true, nil
	}
	if secretType != string(corev1.SecretTypeDockerConfigJson) {
		return false, nil
	}
	if item.GetLabels()["managed-by"] == "shipyard" {
		return true, nil // older versions copied those of every app
	}
	if item.GetAnnotations()[copiedFromAnnotation] != "" {
		return true, nil
	}
	copied, err := c.clientset.CoreV1().Secrets(c.namespace).Get(context.TODO(), item.GetName(), metav1.GetOptions{})
	if err != nil {
		return false, err
	}
	original, err := c.clientset.CoreV1().Secrets(metav1.NamespaceDefault).Get(context.TODO(), item.GetName(), metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return false, nil
	}
	return err == nil && reflect.DeepEqual(original.Data, copied.Data), err
}

// HasLeftovers tells whether the namespace still has something that Shipyard created for an app.
func (c *Client) HasLeftovers(name string) (bool, error) {
	for _, resource := range appResources {
		items, err := c.listApp(resource, name)
		if err != nil || len(items) > 0 {
			return len(items) > 0, err
		}
	}
	if c.namespace != name {
		return false, nil
	}
	namespace, err := c.dynamicClient.Resource(namespaceResource).Get(context.TODO(), name, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) || k8serrors.IsForbidden(err) {
		return false, nil
	}
	return err == nil && namespace.GetLabels()["managed-by"] == "shipyard", err
}

// Server is the address of the cluster.
func (c *Client) Server() string {
	if c.config == nil {
		return ""
	}
	return c.config.Host
}
