package k8s

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

func TestRequestService(t *testing.T) {
	followed := false
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed = true }))
	defer elsewhere.Close()

	const proxy = "/api/v1/namespaces/team/services/http:blog:8080/proxy"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("the cluster got no credentials")
		}
		switch strings.TrimPrefix(r.URL.RequestURI(), proxy) {
		case "/ok?deep=1":
		case "/login":
			http.Redirect(w, r, elsewhere.URL, http.StatusFound)
		case "/broken":
			http.Error(w, "oops", http.StatusServiceUnavailable)
		case "/refused":
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","code":403}`))
		case "/slow":
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		default:
			t.Errorf("unexpected address %s", r.URL)
		}
	}))
	defer server.Close()

	config := &rest.Config{Host: server.URL, BearerToken: "secret"}
	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{clientset: clientset, config: config, namespace: "team"}
	for path, want := range map[string]int{"/ok?deep=1": 200, "/login": 302, "/broken": 503} {
		if got, err := c.RequestService("blog", 8080, path, time.Second); got != want || err != nil {
			t.Errorf("%s: got %d, %v", path, got, err)
		}
	}
	if followed {
		t.Error("a redirect was followed with the credentials of the cluster")
	}
	if _, err := c.RequestService("blog", 8080, "/refused", time.Second); !k8serrors.IsForbidden(err) {
		t.Errorf("Kubernetes refused, not the app: %v", err)
	}
	var timeout interface{ Timeout() bool }
	if _, err := c.RequestService("blog", 8080, "/slow", 50*time.Millisecond); !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Errorf("got %v, want a timeout", err)
	}
}
