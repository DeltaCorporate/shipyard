package monitoring

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func TestProbePath(t *testing.T) {
	http := func(path string, port int) *corev1.Probe {
		return &corev1.Probe{ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: path, Port: intstr.FromInt(port)}}}
	}
	tcp := &corev1.Probe{ProbeHandler: corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromInt(80)}}}
	for _, tc := range []struct {
		readiness, liveness *corev1.Probe
		want                string
	}{
		{http("/ready", 80), http("/live", 80), "/ready"},
		{tcp, http("/live", 80), "/live"},
		{http("/admin", 9000), tcp, ""}, // the service does not lead there
		{nil, nil, ""},
	} {
		deployment := &appsv1.Deployment{}
		deployment.Spec.Template.Spec.Containers = []corev1.Container{{ReadinessProbe: tc.readiness, LivenessProbe: tc.liveness}}
		if got := probePath(deployment, intstr.FromInt(80)); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

func TestIsHealthy(t *testing.T) {
	for code, want := range map[int][2]bool{ // with a chosen path, without
		200: {true, true}, 302: {true, true}, 404: {false, true}, 503: {false, false},
	} {
		if got := [2]bool{isHealthy(code, true), isHealthy(code, false)}; got != want {
			t.Errorf("%d: got %v, want %v", code, got, want)
		}
	}
}
