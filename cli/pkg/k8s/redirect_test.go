package k8s

import (
	"context"
	"testing"

	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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
