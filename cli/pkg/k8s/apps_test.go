package k8s

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
)

func deployment(namespace, name string, managed bool) *appsv1.Deployment {
	labels := map[string]string{"app": name}
	if managed {
		labels["managed-by"] = "shipyard"
	}
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace, Labels: labels},
		Status:     appsv1.DeploymentStatus{ReadyReplicas: 1, UpdatedReplicas: 1},
	}
}

func pod(namespace, name, app string) *corev1.Pod {
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
		Name: name, Namespace: namespace, Labels: map[string]string{"app": app},
	}}
}

func testClient(objects ...runtime.Object) *Client {
	return &Client{clientset: fake.NewSimpleClientset(objects...), namespace: "default"}
}

func TestLocateApp(t *testing.T) {
	t.Setenv("SHIPYARD_NAMESPACE", "")
	c := testClient(
		deployment("prod", "blog", true),
		deployment("team-a", "api", true),
		deployment("team-b", "api", true),
		deployment("other", "legacy", false),
	)

	scoped, err := c.LocateApp("blog", "")
	if err != nil || scoped.Namespace() != "prod" {
		t.Fatalf("blog: got %v, %v", scoped, err)
	}
	if c.Namespace() != "default" {
		t.Error("LocateApp changed the original client")
	}

	scoped, err = c.LocateApp("api", "team-b")
	if err != nil || scoped.Namespace() != "team-b" {
		t.Errorf("api with a preference: got %v, %v", scoped, err)
	}
	if _, err = c.LocateApp("api", ""); err == nil || !strings.Contains(err.Error(), "team-a, team-b") {
		t.Errorf("api without a preference: got %v", err)
	}
	if _, err = c.LocateApp("blog", "mine"); err == nil || !strings.Contains(err.Error(), "prod") {
		t.Errorf("an app of someone else is used: %v", err)
	}
	for _, name := range []string{"legacy", "missing"} {
		if _, err = c.LocateApp(name, ""); !errors.Is(err, ErrAppNotFound) {
			t.Errorf("%s: got %v, want ErrAppNotFound", name, err)
		}
	}

	t.Setenv("SHIPYARD_NAMESPACE", "forced")
	scoped, err = c.LocateApp("api", "team-b")
	if err != nil || scoped.Namespace() != "forced" {
		t.Errorf("SHIPYARD_NAMESPACE is ignored: got %v, %v", scoped, err)
	}
}

func TestShowStatusListsEveryNamespace(t *testing.T) {
	t.Setenv("SHIPYARD_NAMESPACE", "")
	c := testClient(deployment("prod", "blog", true), deployment("api", "api", true), deployment("x", "other", false))
	var out bytes.Buffer
	if err := c.ShowStatus(&out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"blog", "prod", "api", "Running", "1/1"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("status does not show %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "other") {
		t.Errorf("status shows an app that Shipyard does not manage:\n%s", out.String())
	}
}

func TestShowStatusOfAStuckUpdate(t *testing.T) {
	t.Setenv("SHIPYARD_NAMESPACE", "")
	stuck := deployment("blog", "blog", true)
	stuck.Status = appsv1.DeploymentStatus{Replicas: 2, ReadyReplicas: 1, UpdatedReplicas: 1, UnavailableReplicas: 1}
	var out bytes.Buffer
	if err := testClient(stuck).ShowStatus(&out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Updating") {
		t.Errorf("the old pod answers, but the new version does not start:\n%s", out.String())
	}
}

func TestGetLogsReadsEveryPod(t *testing.T) {
	c := testClient(pod("prod", "blog-1", "blog"), pod("prod", "blog-2", "blog"), pod("prod", "api-1", "api")).InNamespace("prod")

	for _, follow := range []bool{false, true} {
		var out bytes.Buffer
		if err := c.GetLogs("blog", LogsOptions{Follow: follow}, &out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "blog-1 | ") || !strings.Contains(out.String(), "blog-2 | ") {
			t.Errorf("follow=%v: logs of a pod are missing:\n%s", follow, out.String())
		}
	}

	var out bytes.Buffer
	if err := c.GetLogs("api", LogsOptions{}, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), " | ") {
		t.Errorf("a single pod needs no prefix:\n%s", out.String())
	}
	if err := c.GetLogs("missing", LogsOptions{}, &out); err == nil {
		t.Error("no error for an app without pods")
	}
}
