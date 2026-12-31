package k8s

import (
	"context"
	"fmt"

	networkingv1 "k8s.io/api/networking/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/yaml"
)

// redirectLabel marks the ingress that only sends HTTP to HTTPS.
const redirectLabel = "https-redirect"

var middlewareResource = schema.GroupVersionResource{Group: "traefik.io", Version: "v1alpha1", Resource: "middlewares"}

// applyRedirect sends the HTTP requests of an app to HTTPS. Traefik needs a second ingress for
// that, with a middleware; the other controllers do it alone. Both belong to the ingress of the
// app, so Kubernetes deletes them with it.
func (c *Client) applyRedirect(name string, manifest []byte) error {
	var ingress networkingv1.Ingress
	if err := yaml.Unmarshal(manifest, &ingress); err != nil {
		return err
	}
	secure := map[string]bool{}
	for _, entry := range ingress.Spec.TLS {
		for _, host := range entry.Hosts {
			secure[host] = true
		}
	}
	var rules []networkingv1.IngressRule
	for _, rule := range ingress.Spec.Rules {
		if secure[rule.Host] {
			rules = append(rules, rule)
		}
	}
	// The name of an app has no dot: this one cannot be the ingress of another app
	redirectName := name + ".https-redirect"
	if len(rules) == 0 {
		return c.deleteResource(ingressResource, c.namespace, redirectName)
	}

	owner, err := c.dynamicClient.Resource(ingressResource).Namespace(c.namespace).Get(
		context.TODO(), ingress.Name, metav1.GetOptions{})
	if err != nil {
		return err
	}
	metadata := metav1.ObjectMeta{
		Name: redirectName, Namespace: c.namespace,
		Labels: map[string]string{"managed-by": "shipyard", "app": name, redirectLabel: "true"},
		OwnerReferences: []metav1.OwnerReference{{
			APIVersion: "networking.k8s.io/v1", Kind: "Ingress", Name: owner.GetName(), UID: owner.GetUID(),
		}},
	}

	middleware, err := toUnstructured(&metav1.PartialObjectMetadata{
		TypeMeta:   metav1.TypeMeta{APIVersion: middlewareResource.GroupVersion().String(), Kind: "Middleware"},
		ObjectMeta: metadata,
	})
	if err != nil {
		return err
	}
	middleware.Object["spec"] = map[string]interface{}{
		"redirectScheme": map[string]interface{}{"scheme": "https", "permanent": true},
	}
	err = c.applyObject(middleware, nil)
	if k8serrors.IsNotFound(err) {
		return nil // no Traefik here
	}
	if err != nil {
		return fmt.Errorf("failed to apply middleware %s: %w", redirectName, err)
	}

	metadata.Annotations = map[string]string{
		"traefik.ingress.kubernetes.io/router.entrypoints": "web",
		// Traefik replaces the dot of the name
		"traefik.ingress.kubernetes.io/router.middlewares": c.namespace + "-" + name + "-https-redirect@kubernetescrd",
		// Last: the challenges of Let's Encrypt must get their answer over HTTP
		"traefik.ingress.kubernetes.io/router.priority": "1",
	}
	redirect, err := toUnstructured(&networkingv1.Ingress{
		TypeMeta:   metav1.TypeMeta{APIVersion: "networking.k8s.io/v1", Kind: "Ingress"},
		ObjectMeta: metadata,
		Spec:       networkingv1.IngressSpec{IngressClassName: ingress.Spec.IngressClassName, Rules: rules},
	})
	if err != nil {
		return err
	}
	if err := c.applyObject(redirect, nil); err != nil {
		return fmt.Errorf("failed to apply ingress %s: %w", redirectName, err)
	}
	return nil
}

func toUnstructured(object interface{}) (*unstructured.Unstructured, error) {
	content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(object)
	return &unstructured.Unstructured{Object: content}, err
}
