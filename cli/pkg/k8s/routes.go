package k8s

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/yaml"
)

// RemovedIngressFile replaces ingress.yaml when the user removed the last domain of an app.
// Without any of them, this machine knows nothing about the domains: another one may have added
// some, so those in the cluster stay.
const RemovedIngressFile = "ingress.removed"

// applyRoutes publishes the domains of an app. It runs once the app answers: until then, and if
// the deploy fails, the domains lead where they did before.
func (c *Client) applyRoutes(appName, name, appDir string) error {
	ingressFile := filepath.Join(appDir, "ingress.yaml")
	data, err := os.ReadFile(ingressFile)
	if err == nil {
		if err := c.keepCertificates(name, data); err != nil {
			fmt.Printf("⚠️  Warning: failed to copy the current certificate, HTTPS may fail until a new one is ready: %v\n", err)
		}
		if err := c.applyManifest(ingressFile); err != nil {
			return fmt.Errorf("failed to apply %s: %w", ingressFile, err)
		}
		fmt.Printf("✅ Applied: %s\n", ingressFile)
		if err := c.applyRedirect(name, data); err != nil {
			fmt.Printf("⚠️  Warning: http:// addresses do not redirect to https://: %v\n", err)
		}
		return c.cleanRoutes(appName, name)
	}
	if !os.IsNotExist(err) {
		return err
	}

	removedFile := filepath.Join(appDir, RemovedIngressFile)
	if _, err := os.Stat(removedFile); os.IsNotExist(err) {
		return nil
	}
	if err := c.deleteLabelled(ingressResource, name); err != nil {
		return err
	}
	if err := c.DeleteSharedRoutes(appName, name); err != nil {
		return err
	}
	return os.Remove(removedFile)
}

// keepCertificates copies the certificates that the domains use today, in the ingress that older
// versions shared or in the previous namespace of the app. cert-manager can then replace them
// without any interruption.
func (c *Client) keepCertificates(name string, manifest []byte) error {
	var ingress networkingv1.Ingress
	if err := yaml.Unmarshal(manifest, &ingress); err != nil {
		return err
	}
	if len(ingress.Spec.TLS) == 0 {
		return nil
	}
	others, err := c.clientset.NetworkingV1().Ingresses(metav1.NamespaceAll).List(
		context.TODO(), metav1.ListOptions{LabelSelector: managedBySelector})
	if k8serrors.IsForbidden(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range ingress.Spec.TLS {
		if err := c.keepCertificate(name, entry, others.Items); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) keepCertificate(name string, target networkingv1.IngressTLS, others []networkingv1.Ingress) error {
	secrets := c.clientset.CoreV1().Secrets
	_, err := secrets(c.namespace).Get(context.TODO(), target.SecretName, metav1.GetOptions{})
	if err == nil || !k8serrors.IsNotFound(err) {
		return err
	}
	hosts := map[string]bool{}
	for _, host := range target.Hosts {
		hosts[host] = true
	}
	for _, other := range others {
		if other.Labels["base-domain"] == "" && other.Labels["app"] != name {
			continue
		}
		for _, entry := range other.Spec.TLS {
			if !containsAny(entry.Hosts, hosts) {
				continue
			}
			current, err := secrets(other.Namespace).Get(context.TODO(), entry.SecretName, metav1.GetOptions{})
			if k8serrors.IsNotFound(err) || k8serrors.IsForbidden(err) {
				continue
			}
			if err != nil {
				return err
			}
			_, err = secrets(c.namespace).Create(context.TODO(), &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{Name: target.SecretName, Namespace: c.namespace,
					Labels: map[string]string{"managed-by": "shipyard", "app": name}},
				Type: current.Type,
				Data: current.Data,
			}, metav1.CreateOptions{})
			return err
		}
	}
	return nil
}

func containsAny(values []string, wanted map[string]bool) bool {
	for _, value := range values {
		if wanted[value] {
			return true
		}
	}
	return false
}

// cleanRoutes removes the routes that the new ingress replaces: those that older versions
// shared between apps, and those that the app left in another namespace.
func (c *Client) cleanRoutes(appName, name string) error {
	ingresses := c.clientset.NetworkingV1().Ingresses
	if err := c.DeleteSharedRoutes(appName, name); err != nil {
		return err
	}

	current, err := ingresses(c.namespace).Get(context.TODO(), name, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to read ingress %s: %w", name, err)
	}
	hosts := map[string]bool{}
	for _, rule := range current.Spec.Rules {
		hosts[rule.Host] = true
	}
	// An app that moved leaves its old routes behind: these domains are now here
	err = c.deleteFromShared(metav1.NamespaceDefault, func(host, service string) bool {
		return hosts[host] && service == appName+"-proxy"
	})
	if err != nil && !k8serrors.IsForbidden(err) {
		return err
	}
	others, err := ingresses(metav1.NamespaceAll).List(context.TODO(), metav1.ListOptions{LabelSelector: managedBySelector + ",app"})
	if k8serrors.IsForbidden(err) {
		return nil // limited to some namespaces: no way to look for conflicts
	}
	if err != nil {
		return fmt.Errorf("failed to list ingresses: %w", err)
	}
	for _, other := range others.Items {
		if other.Namespace == c.namespace && other.Name == name {
			continue
		}
		if other.Labels[redirectLabel] != "" {
			continue // it goes away with the ingress of its app
		}
		for _, rule := range other.Spec.Rules {
			if !hosts[rule.Host] {
				continue
			}
			if other.Labels["app"] != name {
				fmt.Printf("⚠️  %s is also a domain of app %s in namespace %s: remove it from one of them\n",
					rule.Host, other.Labels["app"], other.Namespace)
				continue
			}
			err := c.deleteRoutes(other.Namespace, other.Name, func(host, _ string) bool { return host == rule.Host })
			if k8serrors.IsForbidden(err) {
				fmt.Printf("⚠️  %s still leads to namespace %s, which you cannot change: remove it there\n", rule.Host, other.Namespace)
				continue
			}
			if err != nil {
				return fmt.Errorf("failed to move %s from namespace %s: %w", rule.Host, other.Namespace, err)
			}
			fmt.Printf("🌐 Moved %s from namespace %s\n", rule.Host, other.Namespace)
		}
	}
	return nil
}

// DeleteSharedRoutes removes an app from the ingresses that older versions shared between the
// apps of a base domain.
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

	if err := c.deleteFromShared(namespace, func(_, service string) bool { return service == proxy }); err != nil {
		return err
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

// deleteFromShared removes the matching routes from the ingresses that older versions shared.
func (c *Client) deleteFromShared(namespace string, match func(host, service string) bool) error {
	ingresses, err := c.clientset.NetworkingV1().Ingresses(namespace).List(
		context.TODO(), metav1.ListOptions{LabelSelector: managedBySelector + ",base-domain"})
	if err != nil {
		return fmt.Errorf("failed to list ingresses in namespace %s: %w", namespace, err)
	}
	for _, ingress := range ingresses.Items {
		if err := c.deleteRoutes(namespace, ingress.Name, match); err != nil {
			return fmt.Errorf("failed to remove routes from ingress %s: %w", ingress.Name, err)
		}
	}
	return nil
}

// deleteRoutes removes the matching routes of an ingress, and the ingress once it is empty.
func (c *Client) deleteRoutes(namespace, ingressName string, match func(host, service string) bool) error {
	ingresses := c.clientset.NetworkingV1().Ingresses(namespace)
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		ingress, err := ingresses.Get(context.TODO(), ingressName, metav1.GetOptions{})
		if k8serrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !removeRoutes(ingress, match) {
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

// removeRoutes removes the matching routes, and the TLS hosts left without any
// rule. It reports whether something changed.
func removeRoutes(ingress *networkingv1.Ingress, match func(host, service string) bool) bool {
	changed := false
	hosts := map[string]bool{}
	var rules []networkingv1.IngressRule
	for _, rule := range ingress.Spec.Rules {
		if rule.HTTP != nil {
			var paths []networkingv1.HTTPIngressPath
			for _, path := range rule.HTTP.Paths {
				if path.Backend.Service != nil && match(rule.Host, path.Backend.Service.Name) {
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

// PublishedDomains returns the domains that the cluster serves for an app. It is nil when they are
// not known: the app still has routes in an ingress that older versions shared, or may have some.
func (c *Client) PublishedDomains(appName, name, namespace string) ([]string, error) {
	hosts := []string{}
	ingress, err := c.clientset.NetworkingV1().Ingresses(namespace).Get(context.TODO(), name, metav1.GetOptions{})
	if err == nil {
		for _, rule := range ingress.Spec.Rules {
			if rule.Host != "" {
				hosts = append(hosts, rule.Host)
			}
		}
		return hosts, nil
	}
	if !k8serrors.IsNotFound(err) {
		return nil, fmt.Errorf("failed to get ingress %s: %w", name, err)
	}
	for _, shared := range []string{metav1.NamespaceDefault, namespace} {
		ingresses, err := c.clientset.NetworkingV1().Ingresses(shared).List(context.TODO(), metav1.ListOptions{LabelSelector: managedBySelector})
		if k8serrors.IsForbidden(err) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("failed to list ingresses: %w", err)
		}
		for _, ingress := range ingresses.Items {
			for _, rule := range ingress.Spec.Rules {
				if ingress.Labels["base-domain"] == "" || rule.HTTP == nil {
					continue
				}
				for _, path := range rule.HTTP.Paths {
					if service := path.Backend.Service; service != nil && (service.Name == appName+"-proxy" || service.Name == name) {
						return nil, nil
					}
				}
			}
		}
	}
	return hosts, nil
}
