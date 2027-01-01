package k8s

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// A variable that becomes a secret was in clear in the cluster: the preview must not print it.
func TestPreviewHidesMovedVariables(t *testing.T) {
	running := deployment("blog", "blog", true)
	running.Spec.Template.Annotations = map[string]string{"shipyard.secrets-checksum": "0ldc4ec5"}
	running.Spec.Template.Spec.Containers = []corev1.Container{{Name: "blog", Env: []corev1.EnvVar{
		{Name: "TOKEN", Value: "moved-value"}, {Name: "MODE", Value: "old-mode"}}}}
	c := deleteClient("blog", running)
	c.preview = &preview{secretKeys: map[string]bool{}}
	if err := c.applyYAML([]byte(`apiVersion: v1
kind: Secret
metadata: {name: blog-secrets, namespace: blog}
data: {TOKEN: bW92ZWQtdmFsdWU=}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: blog, namespace: blog}
spec:
  template:
    metadata: {annotations: {shipyard.secrets-checksum: n3wc4ec5}}
    spec: {containers: [{name: blog, env: [{name: MODE, value: new-mode}]}]}
`)); err != nil {
		t.Fatal(err)
	}
	diff := c.preview.diff.String()
	for _, want := range []string{"old-mode", "new-mode", "TOKEN", "secrets-checksum: (hidden, new value)"} {
		if !strings.Contains(diff, want) {
			t.Errorf("the preview does not say %q:\n%s", want, diff)
		}
	}
	for _, unwanted := range []string{"moved-value", "0ldc4ec5", "n3wc4ec5"} {
		if strings.Contains(diff, unwanted) {
			t.Errorf("the preview shows %q:\n%s", unwanted, diff)
		}
	}
}

func TestPreview(t *testing.T) {
	dir := t.TempDir()
	appDir := filepath.Join(dir, "apps", "Blog")
	if err := os.MkdirAll(appDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for file, content := range map[string]string{
		"deployment.yaml":  strings.Replace(scalableApp, "  name: blog\n", "  name: blog\n  labels: {app: blog, managed-by: shipyard}\n  annotations: {shipyard.version: v2}\n", 1),
		"service.yaml":     "apiVersion: v1\nkind: Service\nmetadata: {name: blog, namespace: blog}\n",
		RemovedIngressFile: "",
	} {
		if err := os.WriteFile(filepath.Join(appDir, file), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	scaler := autoscaler("blog")
	scaler.Labels = managedBy("blog")
	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "blog-secrets", Namespace: "blog"},
		Data: map[string][]byte{"SAME": []byte("same-value"), "OLD": []byte("old-value")}}
	c := deleteClient("default", scaler, secret)
	diff, err := c.Preview(dir, "Blog", "blog", "blog", []byte(`apiVersion: v1
kind: Secret
metadata: {name: blog-secrets, namespace: blog}
data: {SAME: c2FtZS12YWx1ZQ==, OLD: bmV3LXZhbHVl}
`))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Deployment blog (new)", "Service blog (new)", "HorizontalPodAutoscaler blog-hpa (removed)",
		"-  OLD: (hidden, current value)", "+  OLD: (hidden, new value)", "   SAME: (hidden)"} {
		if !strings.Contains(diff, want) {
			t.Errorf("the preview does not say %q:\n%s", want, diff)
		}
	}
	for _, unwanted := range []string{"c2FtZS12YWx1ZQ", "bmV3LXZhbHVl", "b2xkLXZhbHVl", "shipyard.version"} {
		if strings.Contains(diff, unwanted) {
			t.Errorf("the preview shows %q:\n%s", unwanted, diff)
		}
	}
	if c.preview != nil {
		t.Error("the next apply would be a preview too")
	}
}
