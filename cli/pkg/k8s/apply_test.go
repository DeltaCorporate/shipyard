package k8s

import (
	"context"
	"testing"

	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
)

const scalableApp = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: blog
  namespace: blog
spec:
  replicas: 2
`

const appAutoscaler = `---
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: blog-hpa
  namespace: blog
spec:
  minReplicas: 2
  maxReplicas: 6
  scaleTargetRef: {kind: Deployment, name: blog}
`

func (c *Client) replicas(t *testing.T) int64 {
	t.Helper()
	got, err := c.dynamicClient.Resource(deploymentResource).Namespace("blog").Get(context.TODO(), "blog", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	replicas, _, err := unstructured.NestedInt64(got.Object, "spec", "replicas")
	if err != nil {
		t.Fatal(err)
	}
	return replicas
}

func TestDeployKeepsTheReplicasOfTheAutoscaler(t *testing.T) {
	for name, tc := range map[string]struct {
		running    int32
		autoscaler string
		want       int64
	}{
		"during a peak":     {5, appAutoscaler, 5},
		"below the minimum": {1, appAutoscaler, 2},
		"above the maximum": {9, appAutoscaler, 6},
		"no autoscaler":     {5, "", 2},
	} {
		t.Run(name, func(t *testing.T) {
			running := deployment("blog", "blog", true)
			running.Spec.Replicas = &tc.running
			scaler := autoscaler("blog")
			scaler.Labels = managedBy("blog")
			c := deleteClient("default", running, scaler)
			if err := c.applyYAML([]byte(scalableApp + tc.autoscaler)); err != nil {
				t.Fatal(err)
			}
			if got := c.replicas(t); got != tc.want {
				t.Errorf("got %d replicas, want %d", got, tc.want)
			}
			_, err := c.dynamicClient.Resource(hpaResource).Namespace("blog").Get(context.TODO(), "blog-hpa", metav1.GetOptions{})
			if (err == nil) != (tc.autoscaler != "") {
				t.Errorf("autoscaler: %v", err)
			}
		})
	}
}

func TestApplyReadsAnyYAML(t *testing.T) {
	c := deleteClient("team")
	manifest := "# comment\n---\n---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: a\ndata:\n  text: |\n    one\n    ---\n    two --- three\n---\n# end\n"
	if err := c.applyYAML([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	gvr := deploymentResource
	gvr.Group, gvr.Resource = "", "configmaps"
	got, err := c.dynamicClient.Resource(gvr).Namespace("team").Get(context.TODO(), "a", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if text, _, _ := unstructured.NestedString(got.Object, "data", "text"); text != "one\n---\ntwo --- three\n" {
		t.Errorf("got %q", text)
	}
}

func TestDeployKeepsTheAutoscalerOfSomeoneElse(t *testing.T) {
	c := deleteClient("default", deployment("blog", "blog", true), autoscaler("blog"))
	if err := c.applyYAML([]byte(scalableApp)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.dynamicClient.Resource(hpaResource).Namespace("blog").Get(context.TODO(), "blog-hpa", metav1.GetOptions{}); err != nil {
		t.Errorf("the autoscaler is gone: %v", err)
	}
}

func TestDeployWithoutRightsOnAutoscalers(t *testing.T) {
	c := deleteClient("default", deployment("blog", "blog", true))
	c.dynamicClient.(*dynamicfake.FakeDynamicClient).PrependReactor("get", "horizontalpodautoscalers",
		failOn("get", "horizontalpodautoscalers", "blog", k8serrors.NewForbidden(schema.GroupResource{}, "", nil)))
	if err := c.applyYAML([]byte(scalableApp)); err != nil {
		t.Error(err)
	}
}
