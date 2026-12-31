package k8s

import (
	"context"
	"errors"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/kubernetes/scheme"
	k8stesting "k8s.io/client-go/testing"
)

func deleteClient(namespace string, objects ...runtime.Object) *Client {
	return &Client{
		clientset:     fake.NewSimpleClientset(objects...),
		dynamicClient: dynamicfake.NewSimpleDynamicClient(scheme.Scheme, objects...),
		namespace:     namespace,
	}
}

func namespace(name string, managed bool) *corev1.Namespace {
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}}
	if managed {
		ns.Labels = map[string]string{"managed-by": "shipyard"}
	}
	return ns
}

func (c *Client) hasDeployment(t *testing.T, namespace, name string) bool {
	t.Helper()
	_, err := c.dynamicClient.Resource(appResources[2]).Namespace(namespace).Get(context.TODO(), name, metav1.GetOptions{})
	if err != nil && !k8serrors.IsNotFound(err) {
		t.Fatal(err)
	}
	return err == nil
}

func TestDeleteAppOnlyTouchesItsOwnResources(t *testing.T) {
	c := deleteClient("team",
		deployment("team", "blog", true),
		deployment("team", "shop", true),
		deployment("other", "blog", true),
	)
	if err := c.DeleteApp("blog", "blog"); err != nil {
		t.Fatal(err)
	}
	if c.hasDeployment(t, "team", "blog") {
		t.Error("the app is still there")
	}
	if !c.hasDeployment(t, "team", "shop") || !c.hasDeployment(t, "other", "blog") {
		t.Error("another app was deleted")
	}
	if err := c.DeleteApp("blog", "blog"); err != nil {
		t.Errorf("a second delete fails: %v", err)
	}
}

func managedBy(app string) map[string]string {
	return map[string]string{"managed-by": "shipyard", "app": app}
}

// The dynamic fake needs the kind.
func secret(namespace, name string, secretType corev1.SecretType, labels map[string]string) *corev1.Secret {
	return &corev1.Secret{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name, Labels: labels},
		Type:       secretType,
		Data:       map[string][]byte{"key": []byte("value")},
	}
}

func (c *Client) hasSecret(t *testing.T, namespace, name string) bool {
	t.Helper()
	_, err := c.clientset.CoreV1().Secrets(namespace).Get(context.TODO(), name, metav1.GetOptions{})
	if err != nil && !k8serrors.IsNotFound(err) {
		t.Fatal(err)
	}
	return err == nil
}

func autoscaler(target string) *autoscalingv2.HorizontalPodAutoscaler {
	return &autoscalingv2.HorizontalPodAutoscaler{
		ObjectMeta: metav1.ObjectMeta{Name: "blog-hpa", Namespace: "blog"},
		Spec: autoscalingv2.HorizontalPodAutoscalerSpec{
			ScaleTargetRef: autoscalingv2.CrossVersionObjectReference{Kind: "Deployment", Name: target}},
	}
}

func TestDeleteAppKeepsWhatShipyardDidNotCreate(t *testing.T) {
	c := deleteClient("blog", deployment("blog", "blog", false))
	if err := c.DeleteApp("blog", "blog"); err != nil {
		t.Fatal(err)
	}
	if !c.hasDeployment(t, "blog", "blog") {
		t.Error("a deployment without the label of Shipyard was deleted")
	}
}

func TestDeleteAppCleansUpAfterOlderVersions(t *testing.T) {
	for target, wantGone := range map[string]bool{"blog": true, "other": false} {
		c := deleteClient("blog", autoscaler(target))
		if err := c.DeleteApp("blog", "blog"); err != nil {
			t.Fatal(err)
		}
		_, err := c.dynamicClient.Resource(hpaResource).Namespace("blog").Get(context.TODO(), "blog-hpa", metav1.GetOptions{})
		if k8serrors.IsNotFound(err) != wantGone {
			t.Errorf("autoscaler of %s: %v", target, err)
		}
	}

	c := deleteClient("blog",
		secret("default", "my_blog-registry-secret", corev1.SecretTypeDockerConfigJson, managedBy("my_blog")),
		secret("default", "shop-registry-secret", corev1.SecretTypeDockerConfigJson, managedBy("shop")),
		secret("default", "mine", corev1.SecretTypeDockerConfigJson, nil))
	if err := c.DeleteApp("my_blog", "my-blog"); err != nil {
		t.Fatal(err)
	}
	if c.hasSecret(t, "default", "my_blog-registry-secret") {
		t.Error("the registry secret of the app is still there")
	}
	if !c.hasSecret(t, "default", "shop-registry-secret") || !c.hasSecret(t, "default", "mine") {
		t.Error("the registry secret of someone else was deleted")
	}
}

// oldProxy is a service that older versions put in the default namespace.
func oldProxy(app, target string) *corev1.Service {
	labels := managedBy(app)
	labels["proxy-for"] = app
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: app + "-proxy", Namespace: "default", Labels: labels},
		Spec:       corev1.ServiceSpec{Type: corev1.ServiceTypeExternalName, ExternalName: target},
	}
}

func (c *Client) hasService(t *testing.T, namespace, name string) bool {
	t.Helper()
	_, err := c.clientset.CoreV1().Services(namespace).Get(context.TODO(), name, metav1.GetOptions{})
	if err != nil && !k8serrors.IsNotFound(err) {
		t.Fatal(err)
	}
	_, dynamicErr := c.dynamicClient.Resource(corev1.SchemeGroupVersion.WithResource("services")).Namespace(namespace).Get(
		context.TODO(), name, metav1.GetOptions{})
	return err == nil && dynamicErr == nil
}

// An app can be called blog-proxy, which is also the name of the old service of blog.
func TestDeleteAppKeepsAnAppNamedLikeItsProxy(t *testing.T) {
	c := deleteClient("team", deployment("team", "blog", true), &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "blog-proxy", Namespace: "team", Labels: managedBy("blog-proxy")}})
	if err := c.DeleteApp("blog", "blog"); err != nil {
		t.Fatal(err)
	}
	if !c.hasService(t, "team", "blog-proxy") {
		t.Error("the service of another app was deleted")
	}
}

// My app runs in the default namespace, where older versions also put things for others.
func TestDeleteAppInDefaultKeepsItsNamesake(t *testing.T) {
	c := deleteClient("default", deployment("default", "blog", true), deployment("blog", "blog", true),
		oldProxy("blog", "blog.blog.svc.cluster.local"),
		secret("default", "blog-registry-secret", corev1.SecretTypeDockerConfigJson, managedBy("blog")))
	if err := c.DeleteApp("blog", "blog"); err != nil {
		t.Fatal(err)
	}
	if c.hasDeployment(t, "default", "blog") || !c.hasDeployment(t, "blog", "blog") {
		t.Error("the wrong deployment was deleted")
	}
	if !c.hasService(t, "default", "blog-proxy") {
		t.Error("the route of the other app was deleted")
	}
	_, err := c.dynamicClient.Resource(corev1.SchemeGroupVersion.WithResource("secrets")).Namespace("default").Get(
		context.TODO(), "blog-registry-secret", metav1.GetOptions{})
	if err != nil {
		t.Errorf("the registry secret of the other app: %v", err)
	}
}

func failOn(verb, resource, namespace string, err error) func(k8stesting.Action) (bool, runtime.Object, error) {
	return func(action k8stesting.Action) (bool, runtime.Object, error) {
		if action.Matches(verb, resource) && action.GetNamespace() == namespace {
			return true, nil, err
		}
		return false, nil, nil
	}
}

// The deployment shows the next run where to resume.
func TestDeleteAppRemovesTheDeploymentLast(t *testing.T) {
	c := deleteClient("team", deployment("team", "blog", true), oldProxy("blog", "blog.team.svc.cluster.local"))
	clientset := c.clientset.(*fake.Clientset)
	clientset.PrependReactor("delete", "services", failOn("delete", "services", "default", errors.New("connection lost")))
	if err := c.DeleteApp("blog", "blog"); err == nil {
		t.Fatal("the error is hidden")
	}
	if !c.hasDeployment(t, "team", "blog") {
		t.Error("nothing shows that the delete is unfinished")
	}
}

func TestDeleteWithRightsOnOneNamespaceOnly(t *testing.T) {
	forbidden := k8serrors.NewForbidden(schema.GroupResource{}, "", nil)
	c := deleteClient("blog", namespace("blog", true), deployment("blog", "blog", true))
	clientset := c.clientset.(*fake.Clientset)
	clientset.PrependReactor("list", "deployments", failOn("list", "deployments", "", forbidden))
	for _, verb := range []string{"get", "list"} {
		for _, resource := range []string{"services", "ingresses", "secrets"} {
			clientset.PrependReactor(verb, resource, failOn(verb, resource, "default", forbidden))
		}
	}
	c.dynamicClient.(*dynamicfake.FakeDynamicClient).PrependReactor("delete", "namespaces", failOn("delete", "namespaces", "", forbidden))

	if err := c.DeleteApp("blog", "blog"); err != nil {
		t.Fatal(err)
	}
	if c.hasDeployment(t, "blog", "blog") {
		t.Error("the app still runs")
	}
	if gone, err := c.DeleteAppNamespace("blog"); err != nil || gone {
		t.Errorf("namespace: %v, %v", gone, err)
	}
}

// Two people have an app with the same name. Older versions put the routes and the registry
// secrets of both in the default namespace.
func TestDeleteAppKeepsTheRoutesOfItsNamesake(t *testing.T) {
	proxy := oldProxy("blog", "blog.blog.svc.cluster.local")
	for namespace, wantKept := range map[string]bool{"team": true, "blog": false} {
		c := deleteClient(namespace, deployment("blog", "blog", true), deployment("team", "blog", true), proxy,
			secret("default", "blog-registry-secret", corev1.SecretTypeDockerConfigJson, managedBy("blog")))
		if err := c.DeleteApp("blog", "blog"); err != nil {
			t.Fatal(err)
		}
		_, err := c.clientset.CoreV1().Services("default").Get(context.TODO(), "blog-proxy", metav1.GetOptions{})
		if k8serrors.IsNotFound(err) == wantKept {
			t.Errorf("deleting the app of %s: service of the other one: %v", namespace, err)
		}
		if !c.hasSecret(t, "default", "blog-registry-secret") {
			t.Errorf("deleting the app of %s: the shared registry secret is gone", namespace)
		}
	}
}

func TestDeleteAppNamespace(t *testing.T) {
	for _, tc := range []struct {
		name      string
		namespace string
		objects   []runtime.Object
		gone      bool
	}{
		{"own", "blog", []runtime.Object{namespace("blog", true), deployment("blog", "blog", true)}, true},
		{"already gone", "blog", nil, true},
		{"chosen in paas.yaml", "team", []runtime.Object{namespace("team", true)}, false},
		{"not created by Shipyard", "blog", []runtime.Object{namespace("blog", false)}, false},
		{"used by another app", "blog", []runtime.Object{namespace("blog", true), deployment("blog", "shop", true)}, false},
		{"holds a database labelled with the app", "blog", []runtime.Object{namespace("blog", true),
			&corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "data", Namespace: "blog", Labels: map[string]string{"app": "blog"}}}}, false},
		{"holds a deployment labelled with the app by hand", "blog", []runtime.Object{namespace("blog", true),
			&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "postgres", Namespace: "blog", Labels: map[string]string{"app": "blog"}}}}, false},
		{"holds a secret made by hand", "blog", []runtime.Object{namespace("blog", true),
			secret("blog", "tokens", corev1.SecretTypeOpaque, nil)}, false},
		{"holds the account of a pipeline", "blog", []runtime.Object{namespace("blog", true),
			&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "ci", Namespace: "blog"}}}, false},
		{"holds a network policy", "blog", []runtime.Object{namespace("blog", true),
			&networkingv1.NetworkPolicy{ObjectMeta: metav1.ObjectMeta{Name: "deny", Namespace: "blog"}}}, false},
		{"holds generated objects only", "blog", []runtime.Object{namespace("blog", true),
			&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "default", Namespace: "blog"}},
			&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "kube-root-ca.crt", Namespace: "blog"}},
			secret("default", "registry", corev1.SecretTypeDockerConfigJson, nil),
			secret("blog", "registry", corev1.SecretTypeDockerConfigJson, nil),
			secret("blog", "shop-registry-secret", corev1.SecretTypeDockerConfigJson, managedBy("shop"))}, true},
		{"holds an unlabelled pod", "blog", []runtime.Object{namespace("blog", true),
			&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "debug", Namespace: "blog"}}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := deleteClient(tc.namespace, tc.objects...)
			gone, err := c.DeleteAppNamespace("blog")
			if err != nil || gone != tc.gone {
				t.Fatalf("got %v, %v, want %v", gone, err, tc.gone)
			}
			_, err = c.dynamicClient.Resource(namespaceResource).Get(context.TODO(), tc.namespace, metav1.GetOptions{})
			if k8serrors.IsNotFound(err) != tc.gone {
				t.Errorf("namespace in the cluster: %v", err)
			}
		})
	}
}

func TestDeleteSharedRoutesKeepsOtherApps(t *testing.T) {
	rule := func(host, service string) networkingv1.IngressRule {
		return networkingv1.IngressRule{Host: host, IngressRuleValue: networkingv1.IngressRuleValue{
			HTTP: &networkingv1.HTTPIngressRuleValue{Paths: []networkingv1.HTTPIngressPath{{
				Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{Name: service}},
			}}},
		}}
	}
	shared := &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: "a.test-ingress", Namespace: "default",
			Labels: map[string]string{"managed-by": "shipyard", "base-domain": "a.test"}},
		Spec: networkingv1.IngressSpec{
			Rules: []networkingv1.IngressRule{rule("blog.a.test", "blog-proxy"), rule("shop.a.test", "shop-proxy")},
			TLS:   []networkingv1.IngressTLS{{Hosts: []string{"blog.a.test", "shop.a.test"}, SecretName: "a.test-tls"}},
		},
	}
	c := deleteClient("blog", shared)

	if err := c.DeleteSharedRoutes("blog", "blog"); err != nil {
		t.Fatal(err)
	}
	got, err := c.clientset.NetworkingV1().Ingresses("default").Get(context.TODO(), "a.test-ingress", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Spec.Rules) != 1 || got.Spec.Rules[0].Host != "shop.a.test" {
		t.Errorf("rules: %+v", got.Spec.Rules)
	}
	if len(got.Spec.TLS) != 1 || strings.Join(got.Spec.TLS[0].Hosts, ",") != "shop.a.test" {
		t.Errorf("tls: %+v", got.Spec.TLS)
	}

	if err := c.DeleteSharedRoutes("shop", "shop"); err != nil {
		t.Fatal(err)
	}
	_, err = c.clientset.NetworkingV1().Ingresses("default").Get(context.TODO(), "a.test-ingress", metav1.GetOptions{})
	if !k8serrors.IsNotFound(err) {
		t.Errorf("the empty ingress is still there: %v", err)
	}
}

func TestApplyDoesNotChangeAnExistingNamespace(t *testing.T) {
	existing := namespace("team", false)
	existing.Labels = map[string]string{"owner": "ops"}
	c := deleteClient("default", existing)
	manifest := "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: team\n  labels:\n    managed-by: shipyard\n"
	if err := c.applyYAMLDocument([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	got, err := c.dynamicClient.Resource(namespaceResource).Get(context.TODO(), "team", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got.GetLabels()["owner"] != "ops" || got.GetLabels()["managed-by"] != "" {
		t.Errorf("labels changed: %v", got.GetLabels())
	}
}
