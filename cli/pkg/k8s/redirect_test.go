package k8s

import (
	"context"
	"testing"

	networkingv1 "k8s.io/api/networking/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8stesting "k8s.io/client-go/testing"

	dynamicfake "k8s.io/client-go/dynamic/fake"
)

const redirectIngress = `apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: blog
  namespace: blog
  labels: {app: blog, managed-by: shipyard}
spec:
  tls:
  - hosts: [blog.a.test]
    secretName: blog-tls
  rules:
  - host: blog.a.test
  - host: plain.a.test
`

func TestApplyRedirect(t *testing.T) {
	ingresses := func(c *Client) map[string]metav1.Object {
		t.Helper()
		list, err := c.dynamicClient.Resource(ingressResource).Namespace("blog").List(context.TODO(), metav1.ListOptions{})
		if err != nil {
			t.Fatal(err)
		}
		found := map[string]metav1.Object{}
		for i := range list.Items {
			found[list.Items[i].GetName()] = &list.Items[i]
		}
		return found
	}
	dir := appDirWith(t, "ingress.yaml", redirectIngress)

	c := deleteClient("blog")
	for i := 0; i < 2; i++ { // the second deploy updates them
		if err := c.applyRoutes("blog", "blog", dir); err != nil {
			t.Fatal(err)
		}
	}
	found := ingresses(c)
	redirect := found["blog.https-redirect"]
	if len(found) != 2 || redirect == nil {
		t.Fatalf("got %v", found)
	}
	rules, _, _ := unstructured.NestedSlice(redirect.(*unstructured.Unstructured).Object, "spec", "rules")
	if len(rules) != 1 || rules[0].(map[string]interface{})["host"] != "blog.a.test" {
		t.Errorf("only the domain with a certificate redirects: %v", rules)
	}
	if owners := redirect.GetOwnerReferences(); len(owners) != 1 || owners[0].Name != "blog" {
		t.Errorf("the redirect would outlive the ingress of the app: %v", owners)
	}
	if got := redirect.GetAnnotations()["traefik.ingress.kubernetes.io/router.middlewares"]; got != "blog-blog-https-redirect@kubernetescrd" {
		t.Error(got)
	}
	if _, err := c.dynamicClient.Resource(middlewareResource).Namespace("blog").Get(
		context.TODO(), "blog.https-redirect", metav1.GetOptions{}); err != nil {
		t.Error(err)
	}

	// Neither a cluster without Traefik nor a user without rights on it stops the deploy.
	for _, failure := range []error{
		k8serrors.NewNotFound(schema.GroupResource{}, ""),
		k8serrors.NewForbidden(schema.GroupResource{}, "", nil),
	} {
		c := deleteClient("blog")
		c.dynamicClient.(*dynamicfake.FakeDynamicClient).PrependReactor("*", "middlewares",
			func(k8stesting.Action) (bool, runtime.Object, error) { return true, nil, failure })
		if err := c.applyRoutes("blog", "blog", dir); err != nil {
			t.Error(err)
		}
		if found := ingresses(c); len(found) != 1 || found["blog"] == nil {
			t.Errorf("after %v: got %v", failure, found)
		}
	}
}

func TestApplyRedirectFollowsTheIngressClass(t *testing.T) {
	dir := appDirWith(t, "ingress.yaml", redirectIngress)
	for _, tc := range []struct {
		class, controller string // no controller: the user cannot read the classes
		want              bool
	}{{"web", "traefik.io/ingress-controller", true}, {"traefik", "", true}, {"web", "k8s.io/ingress-nginx", false}, {"nginx", "", false}} {
		existing := appIngress("blog", "blog", "blog.a.test")
		existing.Spec.IngressClassName = &tc.class
		objects := []runtime.Object{existing}
		if tc.controller != "" {
			objects = append(objects, &networkingv1.IngressClass{
				ObjectMeta: metav1.ObjectMeta{Name: tc.class}, Spec: networkingv1.IngressClassSpec{Controller: tc.controller}})
		}
		c := deleteClient("blog", objects...)
		if err := c.applyRoutes("blog", "blog", dir); err != nil {
			t.Fatal(err)
		}
		get := func(name string) (string, error) {
			ingress, err := c.dynamicClient.Resource(ingressResource).Namespace("blog").Get(context.TODO(), name, metav1.GetOptions{})
			if err != nil {
				return "", err
			}
			class, _, _ := unstructured.NestedString(ingress.Object, "spec", "ingressClassName")
			return class, nil
		}
		if class, err := get("blog"); class != tc.class || err != nil {
			t.Errorf("%+v: the deploy changed the class to %q, %v", tc, class, err)
		}
		if class, err := get("blog.https-redirect"); (err == nil) != tc.want || (tc.want && class != tc.class) {
			t.Errorf("%+v: class %q, %v", tc, class, err)
		}
	}
}

// An admin deployed first: the domains still change for a user without rights on middlewares.
func TestApplyRedirectWithoutRightsOnMiddlewares(t *testing.T) {
	existing := appIngress("blog", "blog.https-redirect", "old.a.test")
	c := deleteClient("blog", existing)
	c.dynamicClient.(*dynamicfake.FakeDynamicClient).PrependReactor("*", "middlewares",
		func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, k8serrors.NewForbidden(schema.GroupResource{}, "", nil)
		})
	if err := c.applyRoutes("blog", "blog", appDirWith(t, "ingress.yaml", redirectIngress)); err != nil {
		t.Fatal(err)
	}
	got, err := c.dynamicClient.Resource(ingressResource).Namespace("blog").Get(context.TODO(), "blog.https-redirect", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	rules, _, _ := unstructured.NestedSlice(got.Object, "spec", "rules")
	if len(rules) != 1 || rules[0].(map[string]interface{})["host"] != "blog.a.test" {
		t.Errorf("got %v", rules)
	}
}
