package k8s

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestRunningDigest(t *testing.T) {
	const a, b = "sha256:aaa", "sha256:bbb"
	yes := true
	owner := func(kind, name string) []metav1.OwnerReference {
		return []metav1.OwnerReference{{Kind: kind, Name: name, UID: "uid-x", Controller: &yes}}
	}
	for _, tc := range []struct {
		name, image string
		ids         []string
		want        string
	}{
		{"docker hub", "nginx:latest", []string{"docker.io/library/nginx@" + a}, a},
		{"user of docker hub", "me/blog", []string{"docker.io/me/blog@" + a, "docker.io/me/blog@" + a}, a},
		{"docker hub with its name", "docker.io/nginx:1", []string{"docker.io/library/nginx@" + a}, a},
		{"registry with a port", "localhost:5000/blog:1", []string{"localhost:5000/blog@" + a}, a},
		{"docker runtime", "ghcr.io/me/blog:1", []string{"docker-pullable://ghcr.io/me/blog@" + a}, a},
		{"imported", "me/blog:1", []string{a}, ""},
		{"imported by k3d", "me/blog:1", []string{"docker.io/library/import-2026@" + a}, ""},
		{"the tag moved in between", "me/blog:1", []string{"docker.io/me/blog@" + a, "docker.io/me/blog@" + b}, ""},
		{"no pod yet", "me/blog:1", nil, ""},
	} {
		labels := map[string]string{"app": "blog"}
		deployment := &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: "blog", Namespace: "blog", UID: "uid-x"},
			Spec:       appsv1.DeploymentSpec{Selector: &metav1.LabelSelector{MatchLabels: labels}},
		}
		client := fake.NewSimpleClientset(deployment, &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{
			Name: "blog-1", Namespace: "blog", UID: "uid-x", Labels: labels, OwnerReferences: owner("Deployment", "blog")}})
		for i, id := range tc.ids {
			if err := client.Tracker().Add(&corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{Name: string(rune('a' + i)), Namespace: "blog", Labels: labels, OwnerReferences: owner("ReplicaSet", "blog-1")},
				Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{
					{Name: "sidecar", ImageID: "docker.io/library/other@" + b}, {Name: "blog", ImageID: id}}},
			}); err != nil {
				t.Fatal(err)
			}
		}
		got, err := (&Client{clientset: client}).RunningDigest("blog", "blog", tc.image)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q, %v, want %q", tc.name, got, err, tc.want)
		}
	}
}
