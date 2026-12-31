//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

var shipyardBin string

var runID = strconv.FormatInt(time.Now().Unix(), 36)

// unique lets the tests run again on the same cluster without meeting old resources.
func unique(name string) string { return name + "-" + runID }

// cleanNamespaces removes the test's own namespaces, so that a cluster can be reused.
func cleanNamespaces(t *testing.T, names ...string) {
	t.Cleanup(func() {
		for _, name := range names {
			if _, err := kubectl("delete", "namespace", name, "--ignore-not-found", "--wait=false"); err != nil {
				t.Logf("cleanup: %v", err)
			}
		}
	})
}

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	// Never fall back to the developer's own cluster.
	for _, name := range []string{"E2E_KUBECONFIG", "E2E_HTTPS_PORT", "E2E_HTTP_PORT"} {
		if os.Getenv(name) == "" {
			fmt.Fprintf(os.Stderr, "%s is not set. Run: eval \"$(tests/e2e/k3s.sh up)\"\n", name)
			return 1
		}
	}

	dir, err := os.MkdirTemp("", "shipyard-e2e-bin")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)

	shipyardBin = filepath.Join(dir, "shipyard")
	build := exec.Command("go", "build", "-o", shipyardBin, ".")
	build.Dir = filepath.Join("..", "..", "cli")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to build the CLI: %v\n%s", err, out)
		return 1
	}
	return m.Run()
}

// user is one Shipyard user: an isolated HOME, so an isolated local state.
type user struct {
	t          *testing.T
	home       string
	tz         string
	kubeconfig string
	input      string // what the user types
}

func newUser(t *testing.T) *user {
	return &user{t: t, home: t.TempDir(), tz: "UTC", kubeconfig: os.Getenv("E2E_KUBECONFIG")}
}

func (u *user) env() []string {
	var env []string
	for _, variable := range os.Environ() {
		// Inside a pod, the first two would send the CLI to the host cluster.
		switch name, _, _ := strings.Cut(variable, "="); name {
		case "KUBERNETES_SERVICE_HOST", "KUBERNETES_SERVICE_PORT", "SHIPYARD_NAMESPACE":
		default:
			env = append(env, variable)
		}
	}
	return append(env,
		"HOME="+u.home,
		"KUBECONFIG="+u.kubeconfig,
		"TZ="+u.tz,
	)
}

// app writes a paas.yaml in its own directory and returns that directory.
func (u *user) app(name, config string) string {
	u.t.Helper()
	dir := filepath.Join(u.home, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		u.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "paas.yaml"), []byte(config), 0o644); err != nil {
		u.t.Fatal(err)
	}
	return dir
}

// shipyard runs the CLI in dir. A command that outlives the timeout is an error.
func (u *user) shipyard(dir string, timeout time.Duration, args ...string) (string, error) {
	u.t.Helper()
	return u.run(shipyardBin, dir, timeout, args...)
}

func (u *user) run(bin, dir string, timeout time.Duration, args ...string) (string, error) {
	u.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = u.env()
	cmd.Stdin = strings.NewReader(u.input)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if ctx.Err() != nil {
		err = fmt.Errorf("%w after %s", errTimeout, timeout)
	}
	if err != nil {
		err = fmt.Errorf("shipyard %s: %w\n%s", strings.Join(args, " "), err, out.String())
	}
	return out.String(), err
}

var errTimeout = errors.New("timed out")

func (u *user) deploy(dir string) error {
	u.t.Helper()
	_, err := u.shipyard(dir, 2*time.Minute, "deploy")
	return err
}

func (u *user) mustDeploy(dir string) {
	u.t.Helper()
	if err := u.deploy(dir); err != nil {
		u.t.Fatal(err)
	}
}

// kubectl runs against the test cluster only.
func kubectl(args ...string) (string, error) {
	return kubectlWith(os.Getenv("E2E_KUBECONFIG"), args...)
}

func kubectlWith(kubeconfig string, args ...string) (string, error) {
	cmd := exec.Command("kubectl", append([]string{"--kubeconfig", kubeconfig}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("kubectl %s: %w\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

// deployedImage is the image the Deployment asks for.
func deployedImage(namespace, name string) (string, error) {
	return kubectl("-n", namespace, "get", "deployment", name, "-o", "jsonpath={.spec.template.spec.containers[0].image}")
}

func expectImage(namespace, name, want string) error {
	got, err := deployedImage(namespace, name)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("deployment %s/%s asks for image %q, want %q", namespace, name, got, want)
	}
	return nil
}

// expectRolledOut checks, without waiting, that every replica runs the latest spec.
func expectRolledOut(namespace, name string) error {
	got, err := kubectl("-n", namespace, "get", "deployment", name, "-o",
		"jsonpath={.metadata.generation}/{.status.observedGeneration} {.spec.replicas}/{.status.updatedReplicas}/{.status.availableReplicas}/{.status.replicas}")
	if err != nil {
		return err
	}
	var gen, seen, want, updated, available, total int
	if _, err := fmt.Sscanf(got, "%d/%d %d/%d/%d/%d", &gen, &seen, &want, &updated, &available, &total); err != nil {
		return fmt.Errorf("rollout of %s/%s is not finished: %q", namespace, name, got)
	}
	if gen != seen || updated != want || available != want || total != want {
		return fmt.Errorf("rollout of %s/%s is not finished: %q", namespace, name, got)
	}
	return nil
}

// expectServedBy checks that https://host answers from the given app, through the cluster's ingress.
func expectServedBy(host, app string) error {
	return eventually(15*time.Second, func() error { return getFrom(host, app) })
}

func getFrom(host, app string) error {
	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			// The test cluster has no public certificate.
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: host},
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:"+os.Getenv("E2E_HTTPS_PORT"))
			},
		},
	}
	defer client.CloseIdleConnections()
	resp, err := client.Get("https://" + host + "/")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Name: "+app+"\n") {
		return fmt.Errorf("https://%s answered %d instead of app %q: %.200s", host, resp.StatusCode, app, body)
	}
	return nil
}

// expectHTTP checks what http://host/path answers, without following redirects.
func expectHTTP(host, path string, status int, location string) error {
	return eventually(15*time.Second, func() error {
		request, err := http.NewRequest("GET", "http://127.0.0.1:"+os.Getenv("E2E_HTTP_PORT")+path, nil)
		if err != nil {
			return err
		}
		request.Host = host
		resp, err := (&http.Transport{DisableKeepAlives: true}).RoundTrip(request)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if got := resp.Header.Get("Location"); resp.StatusCode != status || got != location {
			return fmt.Errorf("http://%s%s answered %d to %q, want %d to %q", host, path, resp.StatusCode, got, status, location)
		}
		return nil
	})
}

// eventually retries f until it returns nil, and returns its last error after the timeout.
func eventually(timeout time.Duration, f func() error) error {
	deadline := time.Now().Add(timeout)
	for {
		err := f()
		if err == nil || time.Now().After(deadline) {
			return err
		}
		time.Sleep(time.Second)
	}
}

// check fails the test when err is not nil.
func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Error(err)
	}
}

// knownBug documents a bug that has a ticket. It passes while the bug shows its symptom and
// fails once it is fixed, so that the fix has to turn it into a regular check. Any other
// error is a real failure.
func knownBug(t *testing.T, ticket, symptom string, err error) {
	t.Helper()
	if err == nil {
		t.Errorf("%s looks fixed: replace knownBug with check", ticket)
		return
	}
	intermittentBug(t, ticket, symptom, err)
}

// intermittentBug is a knownBug that does not show every time.
func intermittentBug(t *testing.T, ticket, symptom string, err error) {
	t.Helper()
	switch {
	case err == nil:
		t.Logf("known bug %s did not show this time", ticket)
	case strings.Contains(err.Error(), symptom):
		t.Logf("known bug %s: %v", ticket, err)
	default:
		t.Errorf("unexpected error instead of the known bug %s: %v", ticket, err)
	}
}
