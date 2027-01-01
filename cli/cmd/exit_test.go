package cmd

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/shipyard/cli/pkg/k8s"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
)

func TestExitCode(t *testing.T) {
	_, missing := loadValidConfig(filepath.Join(t.TempDir(), "paas.yaml"))
	t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "missing"))
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	_, unreachable := k8s.NewClient()
	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"no paas.yaml":   {missing, exitConfig},
		"no kubeconfig":  {unreachable, exitConnection},
		"refused":        {&url.Error{Op: "Get", URL: "https://cluster", Err: errors.New("connection refused")}, exitConnection},
		"unauthorized":   {k8serrors.NewUnauthorized("token expired"), exitConnection},
		"another reason": {errors.New("the image does not exist"), exitError},
	} {
		if tc.err == nil {
			t.Fatalf("%s: no error", name)
		}
		if got := ExitCode(fmt.Errorf("deploy: %w", tc.err)); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
}
