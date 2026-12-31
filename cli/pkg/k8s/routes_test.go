package k8s

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
)

const blogIngress = `apiVersion: networking.k8s.io/v1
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
`

func appIngress(namespace, app, host string) *networkingv1.Ingress {
	return &networkingv1.Ingress{
		TypeMeta:   metav1.TypeMeta{APIVersion: "networking.k8s.io/v1", Kind: "Ingress"},
		ObjectMeta: metav1.ObjectMeta{Name: app, Namespace: namespace, Labels: managedBy(app)},
		Spec: networkingv1.IngressSpec{
			TLS: []networkingv1.IngressTLS{{Hosts: []string{host}, SecretName: app + "-tls"}},
			Rules: []networkingv1.IngressRule{{Host: host, IngressRuleValue: networkingv1.IngressRuleValue{
				HTTP: &networkingv1.HTTPIngressRuleValue{Paths: []networkingv1.HTTPIngressPath{{
					Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{Name: app}},
				}}},
			}}},
		},
	}
}

func appDirWith(t *testing.T, file, content string) string {
	t.Helper()
	dir := t.TempDir()
	if file != "" {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// The domains can come from another machine: only a removal made here removes them.
func TestApplyRoutesWithoutLocalDomains(t *testing.T) {
	for file, wantKept := range map[string]bool{"": true, RemovedIngressFile: false} {
		c := deleteClient("blog", appIngress("blog", "blog", "blog.a.test"))
		dir := appDirWith(t, file, "")
		if err := c.applyRoutes("blog", "blog", dir); err != nil {
			t.Fatal(err)
		}
		_, err := c.dynamicClient.Resource(ingressResource).Namespace("blog").Get(context.TODO(), "blog", metav1.GetOptions{})
		if k8serrors.IsNotFound(err) == wantKept {
			t.Errorf("with file %q: %v", file, err)
		}
		if _, err := os.Stat(filepath.Join(dir, RemovedIngressFile)); err == nil {
			t.Error("the next deploy would remove the ingress again")
		}
	}
}

// Users limited to the namespace of their app can deploy.
func TestApplyRoutesWithRightsOnOneNamespaceOnly(t *testing.T) {
	forbidden := k8serrors.NewForbidden(schema.GroupResource{}, "", nil)
	c := deleteClient("blog")
	clientset := c.clientset.(*fake.Clientset)
	for _, namespace := range []string{"", "default"} {
		for _, resource := range []string{"services", "ingresses", "secrets", "deployments"} {
			for _, verb := range []string{"get", "list"} {
				clientset.PrependReactor(verb, resource, failOn(verb, resource, namespace, forbidden))
			}
		}
	}
	if err := c.applyRoutes("blog", "blog", appDirWith(t, "ingress.yaml", blogIngress)); err != nil {
		t.Error(err)
	}
}

func TestApplyRoutesKeepsTheCertificate(t *testing.T) {
	shared := appIngress("default", "a.test", "blog.a.test")
	shared.Labels = map[string]string{"managed-by": "shipyard", "base-domain": "a.test"}
	shared.Spec.Rules[0].HTTP.Paths[0].Backend.Service.Name = "blog-proxy"
	moved := appIngress("old", "blog", "blog.a.test")
	other := appIngress("shop", "shop", "shop.a.test")
	for _, tc := range []struct {
		name    string
		ingress *networkingv1.Ingress
		want    bool
	}{{"shared by older versions", shared, true}, {"previous namespace", moved, true}, {"another app", other, false}} {
		c := deleteClient("blog", tc.ingress,
			secret(tc.ingress.Namespace, tc.ingress.Spec.TLS[0].SecretName, corev1.SecretTypeTLS, nil))
		if err := c.applyRoutes("blog", "blog", appDirWith(t, "ingress.yaml", blogIngress)); err != nil {
			t.Fatal(err)
		}
		if tc.ingress == shared {
			_, err := c.clientset.NetworkingV1().Ingresses("default").Get(context.TODO(), "a.test", metav1.GetOptions{})
			if !k8serrors.IsNotFound(err) {
				t.Errorf("the shared ingress still leads to the app: %v", err)
			}
		}
		if got := c.hasSecret(t, "blog", "blog-tls"); got != tc.want {
			t.Errorf("%s: certificate copied: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The app moved from the old layout to another namespace, and still runs in the first one.
func TestCleanRoutesOfAnAppThatMoved(t *testing.T) {
	shared := appIngress("default", "a.test", "blog.a.test")
	shared.Labels = map[string]string{"managed-by": "shipyard", "base-domain": "a.test"}
	shared.Spec.Rules[0].HTTP.Paths[0].Backend.Service.Name = "blog-proxy"
	c := deleteClient("team", shared, appIngress("team", "blog", "blog.a.test"),
		deployment("blog", "blog", true), oldProxy("blog", "blog.blog.svc.cluster.local"))
	if err := c.cleanRoutes("blog", "blog"); err != nil {
		t.Fatal(err)
	}
	_, err := c.clientset.NetworkingV1().Ingresses("default").Get(context.TODO(), "a.test", metav1.GetOptions{})
	if !k8serrors.IsNotFound(err) {
		t.Errorf("two ingresses lead %s to different places: %v", "blog.a.test", err)
	}
}

func TestPublishedDomains(t *testing.T) {
	shared := appIngress("default", "a.test", "blog.a.test")
	shared.Labels = map[string]string{"managed-by": "shipyard", "base-domain": "a.test"}
	shared.Spec.Rules[0].HTTP.Paths[0].Backend.Service.Name = "blog-proxy"
	own := appIngress("blog", "blog", "blog.b.test")
	for name, tc := range map[string]struct {
		app     string
		objects []runtime.Object
		want    []string
	}{
		"own ingress":                {"blog", []runtime.Object{own, shared}, []string{"blog.b.test"}},
		"none":                       {"blog", nil, []string{}},
		"shared by older versions":   {"blog", []runtime.Object{shared}, nil},
		"another app has the shared": {"shop", []runtime.Object{shared}, []string{}},
	} {
		c := &Client{clientset: fake.NewSimpleClientset(tc.objects...)}
		got, err := c.PublishedDomains(tc.app, tc.app, tc.app)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %#v, %v, want %#v", name, got, err, tc.want)
		}
	}
}
