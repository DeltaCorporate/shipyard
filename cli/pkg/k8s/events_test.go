package k8s

import (
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func event(namespace, object string, minute int) *corev1.Event {
	kind := "Pod"
	if !strings.Contains(object, "xz2kp") {
		kind = "Deployment"
	}
	return &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: object + ".1", Namespace: namespace},
		InvolvedObject: corev1.ObjectReference{Kind: kind, Name: object},
		Type:           "Warning",
		LastTimestamp:  metav1.NewTime(time.Date(2026, 1, 1, 12, minute, 0, 0, time.UTC)),
	}
}

func TestAppEvents(t *testing.T) {
	c := testClient(
		deployment("team", "blog", true), deployment("team", "blog-api", true),
		deployment("team", "blog-db", false), deployment("other", "blog", true),
		event("team", "blog-7d4b9c8f5c-xz2kp", 3), event("team", "blog", 1), event("team", "blog-api-7d4b9c8f5c-xz2kp", 2),
		event("team", "blog-db-7d4b9c8f5c-xz2kp", 2), event("team", "blogger-7d4b9c8f5c-xz2kp", 2), event("other", "blog-9c8f7d4b5c-xz2kp", 2),
	)
	for _, tc := range []struct{ namespace, name, want string }{
		{"team", "blog", "blog:blog blog:blog-7d4b9c8f5c-xz2kp"},
		{"team", "blog-api", "blog-api:blog-api-7d4b9c8f5c-xz2kp"},
		{"other", "", "blog:blog-9c8f7d4b5c-xz2kp"},
		{"team", "", "blog:blog blog-api:blog-api-7d4b9c8f5c-xz2kp blog:blog-7d4b9c8f5c-xz2kp"},
	} {
		events, err := c.InNamespace(tc.namespace).AppEvents(tc.name)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range events {
			got = append(got, e.App+":"+e.Object)
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%s in %s: got %v, want %s", tc.name, tc.namespace, got, tc.want)
		}
	}
	all, err := c.InNamespace("").AppEvents("")
	if err != nil || len(all) != 4 || all[0].Type != "warning" {
		t.Errorf("every namespace: %+v, %v", all, err)
	}
}

func TestLastSeen(t *testing.T) {
	early, late := time.Unix(1000, 0), time.Unix(2000, 0)
	for name, tc := range map[string]struct {
		event corev1.Event
		when  time.Time
		count int32
	}{
		"old style": {corev1.Event{LastTimestamp: metav1.NewTime(late), Count: 3}, late, 3},
		"new style": {corev1.Event{EventTime: metav1.NewMicroTime(late)}, late, 1},
		"series": {corev1.Event{EventTime: metav1.NewMicroTime(early),
			Series: &corev1.EventSeries{Count: 5, LastObservedTime: metav1.NewMicroTime(late)}}, late, 5},
		"no date": {corev1.Event{ObjectMeta: metav1.ObjectMeta{CreationTimestamp: metav1.NewTime(late)}}, late, 1},
	} {
		if when, count := lastSeen(tc.event); !when.Equal(tc.when) || count != tc.count {
			t.Errorf("%s: got %v, %d", name, when, count)
		}
	}
}

func TestBelongsTo(t *testing.T) {
	long := strings.Repeat("a", 60)
	for _, tc := range []struct {
		kind, object, app string
		want              bool
	}{
		{"Pod", "blog-7d4b9c8f5c-xz2kp", "blog", true},
		{"Pod", "blog-db-0", "blog", false},                  // StatefulSet
		{"Pod", "blog-backup-x7k2p", "blog", false},          // Job
		{"Pod", "blog-backup-29384000-x7k2p", "blog", false}, // CronJob
		{"Pod", long[:58] + "xz2kp", long, true},             // cut by Kubernetes
		{"Pod", long[:58] + "xz2kp", "b" + long[1:], false},
		{"ReplicaSet", "blog-7d4b9c8f5c", "blog", true},
		{"ReplicaSet", "blog-api-7d4b9c8f5c", "blog", false},
		{"HorizontalPodAutoscaler", "blog-hpa", "blog", true},
		{"Certificate", "blog-example.com-tls", "blog", true},
		{"StatefulSet", "blog", "blog", false},
	} {
		if got := belongsTo(tc.kind, tc.object, tc.app); got != tc.want {
			t.Errorf("%s %s of %s: got %v", tc.kind, tc.object, tc.app, got)
		}
	}
}
