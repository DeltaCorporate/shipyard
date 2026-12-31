package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
)

// RequestService sends a GET to a service and returns the status code of the app. It goes
// through the Kubernetes API, because the address of a service only works inside the cluster.
func (c *Client) RequestService(name string, port int32, path string, timeout time.Duration) (int, error) {
	client, err := rest.HTTPClientFor(c.config)
	if err != nil {
		return 0, err
	}
	// Following a redirect would send the credentials of the cluster to the address that the
	// app chose.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	address := c.clientset.CoreV1().RESTClient().Get().Namespace(c.namespace).Resource("services").
		Name(fmt.Sprintf("http:%s:%d", name, port)).SubResource("proxy").URL().String()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/"+strings.TrimPrefix(path, "/"), nil)
	if err != nil {
		return 0, err
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()

	if response.StatusCode >= 400 {
		// Kubernetes describes its own errors, for example when no pod is ready
		var status metav1.Status
		body, _ := io.ReadAll(io.LimitReader(response.Body, 64*1024))
		if json.Unmarshal(body, &status) == nil && status.Kind == "Status" && status.APIVersion == "v1" {
			return 0, &k8serrors.StatusError{ErrStatus: status}
		}
	}
	return response.StatusCode, nil
}
