package k8s

import (
	"context"
	"reflect"
	"sort"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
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
	blog := appWith("blog", "blog", "blog-registry-secret")
	blog.Labels = managedBy("blog")
	build := &batchv1.CronJob{ObjectMeta: metav1.ObjectMeta{Namespace: "blog", Name: "build"}}
	build.Spec.JobTemplate.Spec.Template.Spec.Volumes = []corev1.Volume{{Name: "auth",
		VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: "blog-registry-secret-2"}}}}
	stopping := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "blog", Name: "old", Labels: map[string]string{"app": "blog"},
		DeletionTimestamp: &metav1.Time{Time: time.Now()}, Finalizers: []string{"test"}},
		Spec: corev1.PodSpec{ImagePullSecrets: pulls("blog-registry-secret-2")}}
	shop := deployment("blog", "shop", true)

	for _, tc := range []struct {
		name  string
		extra []runtime.Object
		want  []string
	}{
		{"only the app", nil, []string{"blog-registry-secret", "copy-of-the-account", "recent-copy"}},
		{"a job mounts a secret", []runtime.Object{build},
			[]string{"blog-registry-secret", "blog-registry-secret-2", "copy", "copy-of-the-account", "copy-of-v0.0.57", "recent-copy"}},
		{"another app", []runtime.Object{shop},
			[]string{"blog-registry-secret", "copy", "copy-of-the-account", "copy-of-v0.0.57", "recent-copy"}},
		{"a secret of the user", []runtime.Object{pullSecret("blog", "of-the-user", "", nil, false, old)},
			[]string{"blog-registry-secret", "copy", "copy-of-the-account", "copy-of-v0.0.57", "of-the-user", "recent-copy"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := deleteClient("blog", append([]runtime.Object{blog, stopping,
				&corev1.ServiceAccount{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "ServiceAccount"},
					ObjectMeta: metav1.ObjectMeta{Namespace: "blog", Name: "default"}, ImagePullSecrets: pulls("copy-of-the-account")},
				pullSecret("default", "copy-of-v0.0.57", "same", nil, false, old),
				pullSecret("blog", "copy-of-v0.0.57", "same", nil, false, old),
				pullSecret("blog", "blog-registry-secret", "", managedBy("blog"), false, 0),
				pullSecret("blog", "blog-registry-secret-2", "", managedBy("blog"), false, 0),
				pullSecret("blog", "copy", "", nil, true, old),
				pullSecret("blog", "recent-copy", "", nil, true, time.Minute),
				pullSecret("blog", "copy-of-the-account", "", nil, true, old),
			}, tc.extra...)...)
			if err := c.cleanRegistrySecrets("blog"); err != nil {
				t.Fatal(err)
			}
			list, err := c.clientset.CoreV1().Secrets("blog").List(context.TODO(), metav1.ListOptions{})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, s := range list.Items {
				got = append(got, s.Name)
			}
			sort.Strings(got)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%v are left, want %v", got, tc.want)
			}
		})
	}

	c := deleteClient("default", pullSecret("default", "copy", "", nil, true, old))
	if err := c.cleanRegistrySecrets("blog"); err != nil || !c.hasSecret(t, "default", "copy") {
		t.Errorf("a secret of the default namespace is gone, %v", err)
	}
}
