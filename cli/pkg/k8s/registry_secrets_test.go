package k8s

import (
	"context"
	"reflect"
	"sort"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func pullSecret(namespace, name, content string, labels map[string]string, copied bool, age time.Duration) *corev1.Secret {
	s := secret(namespace, name, corev1.SecretTypeDockerConfigJson, labels)
	s.Data = map[string][]byte{corev1.DockerConfigJsonKey: []byte(content)}
	s.CreationTimestamp = metav1.NewTime(time.Now().Add(-age))
	if copied {
		s.Annotations = map[string]string{copiedFromAnnotation: "default"}
	}
	return s
}

func pulls(names ...string) (references []corev1.LocalObjectReference) {
	for _, name := range names {
		references = append(references, corev1.LocalObjectReference{Name: name})
	}
	return references
}

func appWith(namespace, name string, secrets ...string) *appsv1.Deployment {
	return &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name},
		Spec: appsv1.DeploymentSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{ImagePullSecrets: pulls(secrets...)}}}}
}

func TestUpdateCopiedSecrets(t *testing.T) {
	c := &Client{clientset: fake.NewSimpleClientset(
		appWith("blog", "blog", "missing", "stale", "own"),
		&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Namespace: "blog", Name: "default"}, ImagePullSecrets: pulls("account")},
		pullSecret("default", "missing", "new", nil, false, 0),
		pullSecret("default", "stale", "new", nil, false, 0),
		pullSecret("default", "own", "new", nil, false, 0),
		pullSecret("default", "account", "new", nil, false, 0),
		pullSecret("default", "of-someone-else", "new", nil, false, 0),
		pullSecret("blog", "stale", "old", nil, true, 0),
		pullSecret("blog", "own", "old", nil, false, 0),
	)}
	if err := c.updateCopiedSecrets("blog", "blog"); err != nil {
		t.Fatal(err)
	}
	list, err := c.clientset.CoreV1().Secrets("blog").List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, s := range list.Items {
		got[s.Name] = string(s.Data[corev1.DockerConfigJsonKey])
	}
	want := map[string]string{"missing": "new", "stale": "new", "own": "old", "account": "new"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestCleanRegistrySecrets(t *testing.T) {
	const old = 2 * time.Hour
	objects := func(namespace string) *Client {
		return &Client{namespace: namespace, clientset: fake.NewSimpleClientset(
			appWith(namespace, "blog", "blog-registry-secret"),
			&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "default"}, ImagePullSecrets: pulls("copy-of-the-account")},
			pullSecret(namespace, "blog-registry-secret", "", managedBy("blog"), false, 0),
			pullSecret(namespace, "blog-registry-secret-2", "", managedBy("blog"), false, 0),
			pullSecret(namespace, "shop-registry-secret", "", managedBy("shop"), false, old),
			pullSecret(namespace, "new-registry-secret", "", managedBy("new"), false, time.Minute),
			pullSecret(namespace, "copy", "", nil, true, old),
			pullSecret(namespace, "copy-of-the-account", "", nil, true, old),
			pullSecret(namespace, "of-the-user", "", nil, false, old),
		)}
	}
	all := []string{"blog-registry-secret", "blog-registry-secret-2", "copy", "copy-of-the-account", "new-registry-secret", "of-the-user", "shop-registry-secret"}
	for namespace, want := range map[string][]string{
		"blog":    {"blog-registry-secret", "copy-of-the-account", "new-registry-secret", "of-the-user"},
		"default": all,
	} {
		c := objects(namespace)
		if err := c.cleanRegistrySecrets("blog"); err != nil {
			t.Fatal(err)
		}
		list, err := c.clientset.CoreV1().Secrets(namespace).List(context.TODO(), metav1.ListOptions{})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range list.Items {
			got = append(got, s.Name)
		}
		sort.Strings(got)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v are left, want %v", namespace, got, want)
		}
	}
}
