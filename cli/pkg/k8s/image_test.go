package k8s

import (
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/kubernetes/scheme"
)

func imageDeployment(image, revision string, available int32) *appsv1.Deployment {
	return &appsv1.Deployment{
		TypeMeta: metav1.TypeMeta{APIVersion: "apps/v1", Kind: "Deployment"},
		ObjectMeta: metav1.ObjectMeta{Name: "blog", Namespace: "blog",
			Annotations: map[string]string{"deployment.kubernetes.io/revision": revision}},
		Spec: appsv1.DeploymentSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
			Containers: []corev1.Container{{Name: "blog", Image: image}},
		}}},
		Status: appsv1.DeploymentStatus{AvailableReplicas: available},
	}
}

// The pipeline changes the image between our read and our write.
func TestApplyDoesNotUndoThePipeline(t *testing.T) {
	manifest := "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: blog\n  namespace: blog\n" +
		"spec:\n  template:\n    spec:\n      containers:\n      - name: blog\n        image: blog:1\n"
	for running, wantError := range map[string]bool{"blog:1": false, "blog:2": true} {
		c := &Client{dynamicClient: dynamicfake.NewSimpleDynamicClient(scheme.Scheme, imageDeployment(running, "2", 1))}
		c.ExpectImage("blog:1")
		err := c.applyYAMLDocument([]byte(manifest))
		if (err != nil) != wantError || (wantError && !strings.Contains(err.Error(), "blog:2")) {
			t.Errorf("%s running: %v", running, err)
		}
	}
}

func TestGetDeployedImage(t *testing.T) {
	for _, tc := range []struct {
		name, revision string
		available      int32
		want           string
	}{
		{"works", "1", 1, "blog:1"},
		{"never worked", "1", 0, ""},
		{"down after an update", "2", 0, "blog:1"},
	} {
		c := &Client{clientset: fake.NewSimpleClientset(imageDeployment("blog:1", tc.revision, tc.available))}
		got, err := c.GetDeployedImage("blog", "blog")
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q, %v, want %q", tc.name, got, err, tc.want)
		}
	}
}
