package k8s

import (
	"context"
	"errors"
	"testing"

	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	apiversion "k8s.io/apimachinery/pkg/version"
	fakediscovery "k8s.io/client-go/discovery/fake"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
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

const delayedApp = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: blog
  namespace: blog
spec:
  template:
    spec:
      containers:
      - name: blog
        image: blog:1
        lifecycle: {preStop: {sleep: {seconds: 10}}}
`

func TestStopDelayNeedsARecentCluster(t *testing.T) {
	for version, want := range map[string]bool{
		"v1.28.15+k3s1": false, "v1.29.1": false, "v1.30.0": true, "v1.33.5+k3s1": true, "v1.31.2-eks-7f9249a": true,
	} {
		c := deleteClient("blog")
		c.clientset.Discovery().(*fakediscovery.FakeDiscovery).FakedServerVersion = &apiversion.Info{GitVersion: version}
		if err := c.applyYAML([]byte(delayedApp)); err != nil {
			t.Fatal(err)
		}
		got, err := c.dynamicClient.Resource(deploymentResource).Namespace("blog").Get(context.TODO(), "blog", metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		containers, _, _ := unstructured.NestedSlice(got.Object, "spec", "template", "spec", "containers")
		container := containers[0].(map[string]interface{})
		if _, found := container["lifecycle"]; found != want || container["image"] != "blog:1" {
			t.Errorf("%s: got %v, want a delay: %v", version, container, want)
		}
	}
}

func TestGetPodsSkipsThoseThatStop(t *testing.T) {
	labels := map[string]string{"app": "blog"}
	now := metav1.Now()
	c := deleteClient("blog",
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "new", Namespace: "blog", Labels: labels}},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "old", Namespace: "blog", Labels: labels,
			DeletionTimestamp: &now, Finalizers: []string{"test"}}})
	pods, err := c.GetPods("blog")
	if err != nil || len(pods) != 1 || pods[0].Name != "new" {
		t.Errorf("got %v, %v", pods, err)
	}
}

func TestDeployWithoutTheVersionOfTheCluster(t *testing.T) {
	version := schema.GroupResource{Resource: "version"}
	for name, tc := range map[string]struct {
		answer  error
		deploys bool
	}{
		"refused":    {k8serrors.NewForbidden(version, "", nil), true},
		"no network": {errors.New("connection refused"), false},
	} {
		t.Run(name, func(t *testing.T) {
			c := deleteClient("blog")
			c.clientset.(*fake.Clientset).PrependReactor("get", "version", func(k8stesting.Action) (bool, runtime.Object, error) {
				return true, nil, tc.answer
			})
			if err := c.applyYAML([]byte(delayedApp)); (err == nil) != tc.deploys {
				t.Fatal(err)
			}
			got, err := c.dynamicClient.Resource(deploymentResource).Namespace("blog").Get(context.TODO(), "blog", metav1.GetOptions{})
			if (err == nil) != tc.deploys {
				t.Fatal(err)
			}
			if err != nil {
				return
			}
			containers, _, _ := unstructured.NestedSlice(got.Object, "spec", "template", "spec", "containers")
			if _, found := containers[0].(map[string]interface{})["lifecycle"]; found {
				t.Error("the cluster may refuse the delay")
			}
		})
	}
}
