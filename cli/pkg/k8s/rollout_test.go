package k8s

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestRolloutStatus(t *testing.T) {
	two := int32(2)
	for _, tc := range []struct {
		name   string
		status appsv1.DeploymentStatus
		done   bool
	}{
		{"status of the previous version",
			appsv1.DeploymentStatus{ObservedGeneration: 1, Replicas: 2, ReadyReplicas: 2, UpdatedReplicas: 2, AvailableReplicas: 2}, false},
		{"old pods ready, new one failing",
			appsv1.DeploymentStatus{ObservedGeneration: 2, Replicas: 3, ReadyReplicas: 2, UpdatedReplicas: 1, AvailableReplicas: 2}, false},
		{"new pods not ready",
			appsv1.DeploymentStatus{ObservedGeneration: 2, Replicas: 2, UpdatedReplicas: 2, AvailableReplicas: 1}, false},
		{"old pod still there",
			appsv1.DeploymentStatus{ObservedGeneration: 2, Replicas: 3, UpdatedReplicas: 2, AvailableReplicas: 3}, false},
		{"done",
			appsv1.DeploymentStatus{ObservedGeneration: 2, Replicas: 2, UpdatedReplicas: 2, AvailableReplicas: 2}, true},
	} {
		done, _ := rolloutStatus(&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Generation: 2},
			Spec:       appsv1.DeploymentSpec{Replicas: &two},
			Status:     tc.status,
		})
		if done != tc.done {
			t.Errorf("%s: got %v", tc.name, done)
		}
	}
}

func TestPodProblem(t *testing.T) {
	waiting := func(reason string, restarts int32) *corev1.Pod {
		return &corev1.Pod{Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{
			RestartCount: restarts,
			State:        corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: reason}},
		}}}}
	}
	for _, tc := range []struct {
		pod               *corev1.Pod
		problem, crashing bool
	}{
		{&corev1.Pod{}, false, false},
		{waiting("ContainerCreating", 0), false, false},
		{waiting("ImagePullBackOff", 0), true, false},
		{waiting("CrashLoopBackOff", 1), false, false},
		{waiting("CrashLoopBackOff", podMaxRestarts), true, true},
	} {
		reason, crashing := podProblem(tc.pod, 0)
		if (reason != "") != tc.problem || crashing != tc.crashing {
			t.Errorf("%+v: got %q, %v", tc.pod.Status.ContainerStatuses, reason, crashing)
		}
	}
}

func TestOldRestartsDoNotFailANewDeploy(t *testing.T) {
	p := &corev1.Pod{Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{RestartCount: 7}}}}
	if _, crashing := podProblem(p, 7); crashing {
		t.Error("the restarts of an earlier deploy count")
	}
	if _, crashing := podProblem(p, 7-podMaxRestarts); !crashing {
		t.Error("new restarts do not count")
	}
}

func TestNewPodsIgnoresThePreviousVersion(t *testing.T) {
	labels := map[string]string{"app": "blog"}
	controller := true
	owned := func(name string, uid types.UID, kind string) metav1.ObjectMeta {
		return metav1.ObjectMeta{Name: name, Namespace: "blog", Labels: labels, UID: types.UID(name),
			OwnerReferences: []metav1.OwnerReference{{UID: uid, Kind: kind, Controller: &controller}}}
	}
	replicaSet := func(name, revision string) *appsv1.ReplicaSet {
		meta := owned(name, "deployment", "Deployment")
		meta.Annotations = map[string]string{revisionAnnotation: revision}
		return &appsv1.ReplicaSet{ObjectMeta: meta}
	}
	c := testClient(replicaSet("old", "1"), replicaSet("new", "2"),
		&corev1.Pod{ObjectMeta: owned("old-pod", "old", "ReplicaSet")},
		&corev1.Pod{ObjectMeta: owned("new-pod", "new", "ReplicaSet")})

	pods, err := c.newPods(&appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "blog", Namespace: "blog", UID: "deployment",
			Annotations: map[string]string{revisionAnnotation: "2"}},
		Spec: appsv1.DeploymentSpec{Selector: &metav1.LabelSelector{MatchLabels: labels}},
	})
	if err != nil || len(pods) != 1 || pods[0].Name != "new-pod" {
		t.Errorf("got %v, %v", pods, err)
	}
}

func TestRolloutStatusSaysWhyThereIsNoPod(t *testing.T) {
	_, message := rolloutStatus(&appsv1.Deployment{Status: appsv1.DeploymentStatus{Conditions: []appsv1.DeploymentCondition{
		{Type: appsv1.DeploymentReplicaFailure, Status: corev1.ConditionTrue, Message: "exceeded quota"}}}})
	if !strings.Contains(message, "exceeded quota") {
		t.Errorf("got %q", message)
	}
}

// Nothing changes in the deployment, but what a pod needed is there now, such as its image.
func TestRestartFailing(t *testing.T) {
	status := func(ready bool, restarts int32, waiting string) corev1.PodStatus {
		container := corev1.ContainerStatus{Ready: ready, RestartCount: restarts}
		if waiting != "" {
			container.State.Waiting = &corev1.ContainerStateWaiting{Reason: waiting}
		}
		return corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{container}}
	}
	for _, tc := range []struct {
		name   string
		status corev1.PodStatus
		want   bool
	}{
		{"works", status(true, 0, ""), false},
		{"works after a crash", status(true, 4, ""), false},
		{"starting", status(false, 0, "ContainerCreating"), false},
		{"crashing", status(false, 5, "CrashLoopBackOff"), true},
		{"no image", status(false, 0, "ImagePullBackOff"), true},
	} {
		p := pod("blog", "blog-1", "blog")
		p.Status = tc.status
		if got := testClient(p).restartFailing([]corev1.Pod{*p}); got != tc.want {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}

// The same version again: only a new pod can work.
func TestWaitForRolloutRestartsFailingPods(t *testing.T) {
	controller, one := true, int32(1)
	labels := map[string]string{"app": "blog"}
	owner := func(uid types.UID) []metav1.OwnerReference {
		return []metav1.OwnerReference{{UID: uid, Controller: &controller}}
	}
	revision := map[string]string{revisionAnnotation: "1"}
	app := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "blog", Namespace: "blog", UID: "deployment", Annotations: revision},
		Spec:       appsv1.DeploymentSpec{Replicas: &one, Selector: &metav1.LabelSelector{MatchLabels: labels}},
		Status:     appsv1.DeploymentStatus{Replicas: 1, UpdatedReplicas: 1},
	}
	failing := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "blog-1", Namespace: "blog", Labels: labels, OwnerReferences: owner("rs")},
		Status:     corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{RestartCount: 7}}},
	}
	c := testClient(app, failing, &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{
		Name: "rs", Namespace: "blog", UID: "rs", Labels: labels, Annotations: revision, OwnerReferences: owner("deployment")}})
	clientset := c.clientset.(*fake.Clientset)
	clientset.PrependReactor("delete", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		ready := app.DeepCopy()
		ready.Status.AvailableReplicas = 1
		return false, nil, clientset.Tracker().Update(appsv1.SchemeGroupVersion.WithResource("deployments"), ready, "blog")
	})
	if err := c.waitForRollout("blog", "blog", 10*time.Second); err != nil {
		t.Error(err)
	}
}

func TestTheDeploymentIsAppliedLast(t *testing.T) {
	dir := t.TempDir()
	for file, kind := range map[string]string{"deployment.yaml": "Deployment", "secrets.yaml": "Secret", "service.yaml": "Service"} {
		version := "v1"
		if kind == "Deployment" {
			version = "apps/v1"
		}
		manifest := "apiVersion: " + version + "\nkind: " + kind + "\nmetadata:\n  name: blog\n  namespace: blog\n"
		if err := os.WriteFile(filepath.Join(dir, file), []byte(manifest), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c := deleteClient("blog")
	if err := c.applyManifestsFromDir(dir); err != nil {
		t.Fatal(err)
	}
	last := ""
	for _, action := range c.dynamicClient.(*dynamicfake.FakeDynamicClient).Actions() {
		if action.GetVerb() == "create" {
			last = action.GetResource().Resource
		}
	}
	if last != "deployments" {
		t.Errorf("%s comes last: the first pods can miss it", last)
	}
}

func TestSecretsReachTheClusterBeforeThePods(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".shipyard", "manifests", "apps", "blog")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	manifest := "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: blog\n  namespace: blog\n"
	if err := os.WriteFile(filepath.Join(dir, "deployment.yaml"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	one := int32(1)
	ready := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "blog", Namespace: "blog"},
		Spec:       appsv1.DeploymentSpec{Replicas: &one, Selector: &metav1.LabelSelector{}},
		Status:     appsv1.DeploymentStatus{Replicas: 1, UpdatedReplicas: 1, AvailableReplicas: 1},
	}
	c := deleteClient("blog")
	c.clientset = fake.NewSimpleClientset(ready)
	secret := "apiVersion: v1\nkind: Secret\nmetadata:\n  name: blog-secrets\n  namespace: blog\n"
	if err := c.ApplyManifests("blog", "blog", "blog", []byte(secret)); err != nil {
		t.Fatal(err)
	}
	var created []string
	for _, action := range c.dynamicClient.(*dynamicfake.FakeDynamicClient).Actions() {
		if action.GetVerb() == "create" {
			created = append(created, action.GetResource().Resource)
		}
	}
	if strings.Join(created, " ") != "secrets deployments" {
		t.Errorf("created %v", created)
	}
}
