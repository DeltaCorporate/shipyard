//go:build e2e

// Package e2e drives the real CLI against a real k3s cluster.
package e2e

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

const (
	imageV1     = "traefik/whoami:v1.10.2"
	imageV2     = "traefik/whoami:v1.10.3"
	imageBroken = "traefik/whoami:does-not-exist"
)

// whoami is a paas.yaml for a small web app that answers with its own name.
func whoami(name, image string, port int, extra string) string {
	return fmt.Sprintf(`app:
  name: %s
  image: %s
  port: %d
resources:
  cpu: 20m
  memory: 32Mi
env:
  WHOAMI_NAME: %s
  WHOAMI_PORT_NUMBER: "%d"
%s`, name, image, port, name, port, extra)
}

// The ingress path must work without Shipyard, or the domain tests below prove nothing.
func TestIngressControl(t *testing.T) {
	t.Parallel()
	name := unique("e2e-control")
	cleanNamespaces(t, name)
	host := name + ".test"
	for _, args := range [][]string{
		{"create", "namespace", name},
		{"-n", name, "create", "deployment", name, "--image=" + imageV1, "--port=80", "--", "/whoami", "--name", name},
		{"-n", name, "expose", "deployment", name, "--port=80"},
		{"-n", name, "create", "ingress", name, "--rule=" + host + "/*=" + name + ":80,tls"},
		{"-n", name, "rollout", "status", "deployment/" + name, "--timeout=90s"},
	} {
		if _, err := kubectl(args...); err != nil {
			t.Fatal(err)
		}
	}
	check(t, expectServedBy(host, name))
}

func TestTwoAppsOnOneDomain(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	shop, blog, team := unique("e2e-shop"), unique("e2e-blog"), unique("e2e-blog-team")
	cleanNamespaces(t, shop, blog, team)
	domain := unique("pair") + ".test"
	shopConfig := whoami(shop, imageV1, 8081, "domains: [shop."+domain+"]\n")
	blogConfig := whoami(blog, imageV1, 8082, "domains: [blog."+domain+"]\n")
	bothAnswer := func() {
		t.Helper()
		check(t, expectServedBy("shop."+domain, shop))
		check(t, expectServedBy("blog."+domain, blog))
	}

	shopDir := u.app(shop, shopConfig)
	u.mustDeploy(shopDir)
	check(t, expectServedBy("shop."+domain, shop))
	blogDir := u.app(blog, blogConfig)
	u.mustDeploy(blogDir)
	bothAnswer()
	u.mustDeploy(shopDir)
	bothAnswer()

	// The domain follows an app that changes namespace.
	u.app(blog, strings.Replace(blogConfig, "app:\n", "app:\n  namespace: "+team+"\n", 1))
	u.mustDeploy(blogDir)
	bothAnswer()
	check(t, expectHosts(blog, ""))
	check(t, expectHosts(team, "blog."+domain))

	if _, err := u.shipyard(u.home, 3*time.Minute, "delete", blog, "--force"); err != nil {
		t.Fatal(err)
	}
	check(t, expectHosts(team, ""))
	check(t, expectServedBy("shop."+domain, shop))

	// Without any domain left in paas.yaml, the ingress goes away.
	u.app(shop, whoami(shop, imageV1, 8081, ""))
	u.mustDeploy(shopDir)
	check(t, expectHosts(shop, ""))
}

// expectHosts checks the hosts of the ingresses of a namespace, separated by spaces.
func expectHosts(namespace, want string) error {
	return eventually(15*time.Second, func() error { // Kubernetes removes the redirects a bit later
		got, err := kubectl("-n", namespace, "get", "ingress", "-o", "jsonpath={.items[*].spec.rules[*].host}")
		if err != nil {
			return err
		}
		hosts := strings.Fields(got)
		slices.Sort(hosts)
		if got := strings.Join(slices.Compact(hosts), " "); got != want { // one for HTTPS, one for HTTP
			return fmt.Errorf("ingress hosts in namespace %s: got %q, want %q", namespace, got, want)
		}
		return nil
	})
}

func TestHTTPRedirectsToHTTPS(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	name := unique("e2e-redirect")
	cleanNamespaces(t, name)
	host := name + ".test"
	dir := u.app(name, whoami(name, imageV1, 80, "domains: ["+host+"]\n"))
	u.mustDeploy(dir)
	check(t, expectServedBy(host, name))
	check(t, expectHTTP(host, "/cart?id=1", 301, "https://"+host+"/cart?id=1"))

	// cert-manager proves over plain HTTP that the domain is ours, with such an ingress. A
	// redirect there would break the renewals.
	challenge := "/.well-known/acme-challenge/token"
	if _, err := kubectl("-n", name, "create", "ingress", "cm-acme-http-solver",
		"--rule="+host+challenge+"="+name+":80"); err != nil {
		t.Fatal(err)
	}
	check(t, expectHTTP(host, challenge, 200, ""))
	check(t, expectHTTP(host, "/", 301, "https://"+host+"/"))

	if _, err := u.shipyard(u.home, 3*time.Minute, "delete", name, "--force"); err != nil {
		t.Fatal(err)
	}
	check(t, expectHTTP(host, "/", 404, ""))
}

func TestRedeployAndRollback(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	name := unique("e2e-redeploy")
	cleanNamespaces(t, name)

	dir := u.app(name, whoami(name, imageV1, 80, ""))
	u.mustDeploy(dir)
	check(t, expectImage(name, name, imageV1))

	u.app(name, whoami(name, imageV2, 80, ""))
	u.mustDeploy(dir)
	check(t, expectRolledOut(name, name))
	check(t, expectImage(name, name, imageV2))

	if _, err := u.shipyard(dir, 2*time.Minute, "rollback", "v1.10.2"); err != nil {
		t.Fatal(err)
	}
	check(t, expectPinned(name, imageV1))
}

// expectPinned checks that a rollback asks for an exact image.
func expectPinned(name, image string) error {
	got, err := deployedImage(name, name)
	if err == nil && !strings.HasPrefix(got, image+"@sha256:") {
		err = fmt.Errorf("the image is %s, want %s with a digest", got, image)
	}
	return err
}

// A rollback restores the settings too, and the same image even if its tag moved.
func TestRollbackRestoresEverything(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	name, registry := unique("e2e-restore"), unique("e2e-registry")
	cleanNamespaces(t, name, registry)
	for _, args := range [][]string{
		{"create", "namespace", registry},
		{"-n", registry, "create", "deployment", "registry", "--image=registry:2", "--port=5000"},
		{"-n", registry, "expose", "deployment", "registry", "--type=NodePort", "--port=5000"},
		{"-n", registry, "rollout", "status", "deployment/registry", "--timeout=90s"},
	} {
		if _, err := kubectl(args...); err != nil {
			t.Fatal(err)
		}
	}
	port, err := kubectl("-n", registry, "get", "service", "registry", "-o", "jsonpath={.spec.ports[0].nodePort}")
	check(t, err)
	image := "localhost:" + port + "/whoami:latest" // containerd accepts plain HTTP on localhost only
	arch, err := kubectl("get", "nodes", "-o", "jsonpath={.items[0].status.nodeInfo.architecture}")
	check(t, err)
	// The label makes an image that this cluster never had: it gives an image a single name, which
	// could be the one of an earlier run
	tagAs := func(source string) {
		t.Helper()
		if out, err := kubectl("-n", registry, "run", "copy-"+strings.ReplaceAll(source[len(source)-3:], ".", "-"), "--rm", "-i", "--restart=Never",
			"--image=gcr.io/go-containerregistry/crane:v0.20.3", "--", "mutate", "--insecure", "--platform", "linux/"+arch,
			source, "--label", "run="+name, "-t", "registry:5000/whoami:latest"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	// The digest that the pod runs, the variable, and the memory limit
	running := func() string {
		t.Helper()
		out, err := kubectl("-n", name, "get", "pods", "-l", "app="+name, "--field-selector=status.phase=Running", "-o",
			`jsonpath={range .items[?(@.status.containerStatuses[0].ready==true)]}{.metadata.deletionTimestamp}|{.status.containerStatuses[0].imageID} {.spec.containers[0].env[?(@.name=="COLOR")].value} {.spec.containers[0].resources.limits.memory}{"\n"}{end}`)
		check(t, err)
		var pods []string
		for _, line := range strings.Split(out, "\n") {
			if stopping, pod, _ := strings.Cut(line, "|"); stopping == "" && pod != "" {
				pods = append(pods, pod)
			}
		}
		return strings.Join(pods, "\n")
	}
	config := func(color, host string) string {
		return strings.Replace(whoami(name, image, 80, "domains: ["+host+"]\n"), "env:\n", "env:\n  COLOR: "+color+"\n", 1)
	}
	oldHost, newHost := "old-"+name+".test", "new-"+name+".test"

	tagAs("traefik/whoami:v1.10.0")
	added := "added-" + name + ".test"
	dir := u.app(name, strings.Replace(config("blue", oldHost), "domains: ["+oldHost+"]\n", "", 1)) // not in paas.yaml
	for _, host := range []string{oldHost, added} {
		if _, err := u.shipyard(dir, time.Minute, "domain", "add", host); err != nil {
			t.Fatal(err)
		}
	}
	u.mustDeploy(dir)
	before := running()
	if !strings.Contains(before, "@sha256:") || !strings.Contains(before, " blue 32Mi") {
		t.Fatalf("first version: %s", before)
	}

	tagAs("traefik/whoami:v1.10.1")
	u.app(name, strings.Replace(config("red", newHost), "32Mi", "40Mi", 1))
	u.mustDeploy(dir)
	check(t, expectServedBy(newHost, name))
	after := running()
	if !strings.Contains(after, " red 40Mi") || strings.Fields(after)[0] == strings.Fields(before)[0] {
		t.Fatalf("second version: %s, first one: %s", after, before)
	}

	out, err := u.shipyard(dir, 2*time.Minute, "rollback", "--previous")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "digest of this image is not known") {
		t.Errorf("the rollback does not know the exact image:\n%s", out)
	}
	if got := running(); got != before {
		t.Errorf("after the rollback: %s, want %s", got, before)
	}
	check(t, expectHosts(name, added+" "+oldHost))
	check(t, expectServedBy(oldHost, name))
}

// The history of a machine does not know the domains that another one added.
func TestRollbackKeepsTheDomainsOfAnotherMachine(t *testing.T) {
	t.Parallel()
	a, b := newUser(t), newUser(t)
	name := unique("e2e-machines")
	cleanNamespaces(t, name)
	host := name + ".test"
	dirA := a.app(name, whoami(name, imageV1, 80, ""))
	if _, err := a.shipyard(dirA, time.Minute, "domain", "add", host); err != nil {
		t.Fatal(err)
	}
	a.mustDeploy(dirA)

	dirB := b.app(name, whoami(name, imageV1, 80, ""))
	b.mustDeploy(dirB)
	b.app(name, whoami(name, imageV2, 80, ""))
	b.mustDeploy(dirB)
	if _, err := b.shipyard(dirB, 2*time.Minute, "rollback", "--previous"); err != nil {
		t.Fatal(err)
	}
	check(t, expectHosts(name, host))
	check(t, expectServedBy(host, name))
}

// An app only gets the credentials that it needs, and new ones at its next deploy.
func TestRegistryCredentials(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	name, registry, other := unique("e2e-private"), unique("e2e-private-registry"), unique("e2e-other-secret")
	cleanNamespaces(t, name, registry)
	t.Cleanup(func() { _, _ = kubectl("-n", "default", "delete", "secret", other, "--ignore-not-found") })
	// bcrypt of "first-token" and "second-token", which only open this registry
	const accounts = "first:$2y$05$v7hUSrFCyVVfvFicQhjHTOwEj1EhiTZXkgX0c24qtGga8HC0GSkRS\nsecond:$2y$05$Mg.i005z7ANwKyuyHq66/eZ.1DYoboW/5nyEj2i7wGz5tyFR00aY.\n"
	for _, args := range [][]string{
		{"-n", "default", "create", "secret", "docker-registry", other, "--docker-server=ghcr.io", "--docker-username=me", "--docker-password=unused"},
		{"create", "namespace", registry},
		{"-n", registry, "create", "secret", "generic", "accounts", "--from-literal=htpasswd=" + accounts},
		{"-n", registry, "create", "deployment", "registry", "--image=registry:2", "--port=5000"},
		{"-n", registry, "patch", "deployment", "registry", "-p", `{"spec":{"template":{"spec":{
			"volumes":[{"name":"accounts","secret":{"secretName":"accounts"}}],
			"containers":[{"name":"registry","volumeMounts":[{"name":"accounts","mountPath":"/auth"}],
				"env":[{"name":"REGISTRY_AUTH","value":"htpasswd"},{"name":"REGISTRY_AUTH_HTPASSWD_REALM","value":"test"},
					{"name":"REGISTRY_AUTH_HTPASSWD_PATH","value":"/auth/htpasswd"}]}]}}}}`},
		{"-n", registry, "expose", "deployment", "registry", "--type=NodePort", "--port=5000"},
		{"-n", registry, "rollout", "status", "deployment/registry", "--timeout=90s"},
		{"-n", registry, "run", "copy", "--rm", "-i", "--restart=Never", "--image=gcr.io/go-containerregistry/crane:debug", "--command", "--", "sh", "-c",
			"crane auth login -u first -p first-token registry:5000 && crane copy --insecure " + imageV1 + " registry:5000/private:latest"},
	} {
		if _, err := kubectl(args...); err != nil {
			t.Fatal(err)
		}
	}
	port, err := kubectl("-n", registry, "get", "service", "registry", "-o", "jsonpath={.spec.ports[0].nodePort}")
	check(t, err)
	server := "localhost:" + port

	registerAs := func(user, token string) {
		t.Helper()
		if _, err := u.shipyard(u.home, time.Minute, "registry", "add", server, user, token); err != nil {
			t.Fatal(err)
		}
	}
	secrets := func() string {
		t.Helper()
		out, err := kubectl("-n", name, "get", "secrets", "--field-selector=type=kubernetes.io/dockerconfigjson", "-o",
			`go-template={{range .items}}{{.metadata.name}} {{index .data ".dockerconfigjson" | base64decode}}{{end}}`)
		check(t, err)
		return out
	}
	expectOnly := func(token string) {
		t.Helper()
		if got := secrets(); !strings.HasPrefix(got, name+"-registry-secret ") || strings.Count(got, "auths") != 1 || !strings.Contains(got, `"`+token+`"`) {
			t.Errorf("registry secrets of the app: %s, want only one with %s", got, token)
		}
	}

	registerAs("first", "first-token")
	image := server + "/private:latest"
	dir := u.app(name, whoami(name, image, 80, ""))
	u.mustDeploy(dir) // the image names the registry
	expectOnly("first-token")

	registerAs("second", "second-token")
	u.mustDeploy(dir)
	expectOnly("first-token")                                                    // another account is never taken without an answer
	u.app(name, strings.Replace(whoami(name, image, 80, ""), "32Mi", "40Mi", 1)) // new pods, which pull again
	if _, err := u.shipyard(dir, 2*time.Minute, "deploy", "--yes"); err != nil {
		t.Fatal(err)
	}
	expectOnly("second-token")
	registerAs("second", "second-token")

	// The pipeline of an app that pulls without credentials must not add some
	if _, err := u.shipyard(u.home, time.Minute, "registry", "add", "docker.io", "nobody", "expired"); err != nil {
		t.Fatal(err)
	}
	// A public image needs no secret, and a rollback brings back that of the private one
	u.app(name, whoami(name, imageV1, 80, ""))
	if _, err := u.shipyard(dir, 2*time.Minute, "deploy", "--registry", "none"); err != nil {
		t.Fatal(err)
	}
	if got := secrets(); got != "" {
		t.Errorf("registry secrets of a public image: %s", got)
	}
	if _, err := u.shipyard(dir, 2*time.Minute, "deploy", "--yes", "--image", imageV2); err != nil {
		t.Fatal(err)
	}
	if got := secrets(); got != "" {
		t.Errorf("registry secrets of the next public image: %s", got)
	}
	if _, err := u.shipyard(dir, 2*time.Minute, "rollback", "latest"); err != nil {
		t.Fatal(err)
	}
	expectOnly("second-token")
}

// A dry run tells what the next deploy does, and changes nothing.
func TestDryRun(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	name := unique("e2e-dry-run")
	cleanNamespaces(t, name)
	host := name + ".test"
	dryRun := func(dir string, want ...string) {
		t.Helper()
		out, err := u.shipyard(dir, time.Minute, "deploy", "--dry-run")
		check(t, err)
		for _, text := range want {
			if !strings.Contains(out, text) {
				t.Errorf("the dry run does not say %q:\n%s", text, out)
			}
		}
		if strings.Contains(out, "s3cret") {
			t.Errorf("the dry run shows a secret:\n%s", out)
		}
	}
	config := func(memory, secret string) string {
		return strings.Replace(whoami(name, imageV1, 80, "domains: ["+host+"]\nsecrets: {KEY: s3cret-"+secret+"}\n"), "32Mi", memory, 1)
	}

	dir := u.app(name, config("32Mi", "one"))
	dryRun(dir, "Namespace "+name+" (new)", "Deployment "+name+" (new)", "Ingress "+name+" (new)", "+  - host: "+host)
	if out, err := kubectl("get", "namespace", name); err == nil {
		t.Fatalf("the dry run created the namespace: %s", out)
	}
	if out, err := u.shipyard(dir, time.Minute, "releases"); err != nil || strings.Contains(out, "pending") {
		t.Errorf("the dry run is in the history: %s, %v", out, err)
	}

	u.mustDeploy(dir)
	dryRun(dir, "Nothing would change")
	u.app(name, config("48Mi", "two"))
	dryRun(dir, "-            memory: 32Mi", "+            memory: 48Mi", "(hidden, new value)")
	u.app(name, config("32Mi", "one"))
	dryRun(dir, "Nothing would change")
	u.app(name, whoami(name, imageV1, 80, "secrets: {KEY: s3cret-one}\n"))
	dryRun(dir, "Ingress "+name+" (removed)")
	check(t, expectServedBy(host, name))
}

func TestExitCodes(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	dir := u.app("codes", whoami("codes", imageV1, 80, ""))
	code := func(args ...string) int {
		t.Helper()
		_, err := u.shipyard(dir, time.Minute, args...)
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("shipyard %v: %v", args, err)
		}
		return exit.ExitCode()
	}
	if got := code("deploy", "-f", "missing.yaml"); got != 2 {
		t.Errorf("no configuration: exit code %d", got)
	}
	if got := code("deploy", "--image", "app:${TAG}"); got != 2 {
		t.Errorf("image with a variable: exit code %d", got)
	}
	if got := code("deploy", "--registry", "unknown.test"); got != 1 {
		t.Errorf("unknown registry: exit code %d", got)
	}
	offline := filepath.Join(u.home, "offline")
	check(t, os.WriteFile(offline, []byte("apiVersion: v1\nkind: Config\nclusters: [{name: c, cluster: {server: \"https://127.0.0.1:1\"}}]\ncontexts: [{name: c, context: {cluster: c}}]\ncurrent-context: c\n"), 0o600))
	for _, kubeconfig := range []string{offline, filepath.Join(u.home, "missing")} {
		u.kubeconfig = kubeconfig
		for _, command := range []string{"deploy", "status"} {
			if got := code(command); got != 3 {
				t.Errorf("%s without a cluster: exit code %d", command, got)
			}
		}
	}
}

func TestBrokenVersionFailsTheDeploy(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, image, port, want string }{
		{"e2e-no-image", imageBroken, "80", "ImagePull"},
		{"e2e-crash", imageV1, "not-a-port", "Last logs:"},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			u := newUser(t)
			name := unique(tc.name)
			cleanNamespaces(t, name)
			host := name + ".test"
			dir := u.app(name, whoami(name, imageV1, 80, "domains: ["+host+"]\n"))
			u.mustDeploy(dir)

			// A failed deploy does not publish the new domain.
			u.app(name, strings.Replace(whoami(name, tc.image, 80, "domains: [new-"+host+"]\n"), `PORT_NUMBER: "80"`, `PORT_NUMBER: "`+tc.port+`"`, 1))
			_, err := u.shipyard(dir, 100*time.Second, "deploy")
			if err == nil || errors.Is(err, errTimeout) {
				t.Fatalf("deploy of a broken version: %v", err)
			}
			for _, want := range []string{tc.want, "The previous version still answers"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the error does not say %q: %v", want, err)
				}
			}

			// The dashboard shows the reason, without the logs of the app
			db, err := sql.Open("sqlite", filepath.Join(u.home, ".shipyard", "manifests", "shipyard.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var reason string
			if err := db.QueryRow("SELECT error_message FROM deployments WHERE status = 'failed'").Scan(&reason); err != nil || reason == "" || strings.Contains(reason, "\n") {
				t.Errorf("reason of the failure: %q %v", reason, err)
			}
			t.Logf("reason kept: %s", reason)

			check(t, expectHosts(name, host))
			check(t, expectServedBy(host, name))
			check(t, u.expectOutput(dir, "Pod/"+name+"-", "events", name, "--type", "warning"))

			// The failed version is not offered as a rollback target.
			out, err := u.shipyard(dir, time.Minute, "rollback")
			if err == nil {
				t.Error("rollback claims a success although nobody chose a version")
			}
			if !strings.Contains(out, "\n1 ") || strings.Contains(out, "\n2 ") {
				t.Errorf("rollback should offer the first version only:\n%s", out)
			}
		})
	}
}

// Nothing may be shown that does not come from the cluster or the database.
func TestNoMadeUpData(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	for _, args := range [][]string{{"alerts", "list", "--format", "json"}, {"alerts", "history", "--format", "json"}} {
		out, err := u.shipyard(t.TempDir(), time.Minute, args...)
		check(t, err)
		if strings.TrimSpace(out) != "[]" {
			t.Errorf("%v: %s", args, out)
		}
	}
	if _, err := u.shipyard(t.TempDir(), time.Minute, "alerts", "resolve", "1"); err == nil {
		t.Error("an alert that does not exist was resolved")
	}
}

// The figures come from the metrics-server, and the health from the path of paas.yaml.
func TestMetricsAndHealth(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	name := unique("e2e-metrics")
	cleanNamespaces(t, name)
	dir := u.app(name, whoami(name, imageV1, 80, "health:\n  readiness:\n    path: /api\n"))
	u.mustDeploy(dir)

	var app struct {
		CPU    float64 `json:"max_cpu_percent"`
		Memory float64 `json:"max_memory_mb"`
		Pods   int     `json:"pod_count"`
	}
	check(t, eventually(2*time.Minute, func() error { // the metrics-server measures from time to time
		if _, err := u.shipyard(dir, time.Minute, "collect", name); err != nil {
			return err
		}
		out, err := u.shipyard(dir, time.Minute, "metrics", name, "--format", "json")
		if err != nil {
			return err
		}
		var answer struct{ Metrics []json.RawMessage }
		if err := json.Unmarshal([]byte(out), &answer); err != nil || len(answer.Metrics) != 1 {
			return fmt.Errorf("%v: %s", err, out)
		}
		if err := json.Unmarshal(answer.Metrics[0], &app); err != nil {
			return err
		}
		// whoami uses a few MB, and its limit is 32
		if app.Memory < 0.5 || app.Memory > 32 || app.CPU > 10 || app.Pods != 1 {
			return fmt.Errorf("got %s", answer.Metrics[0])
		}
		return nil
	}))
	check(t, u.expectOutput(dir, "/api", "health", name))
	check(t, u.expectOutput(dir, "🟢 healthy", "health", name))
}

func TestCICDMode(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	name := unique("e2e-cicd")
	cleanNamespaces(t, name)
	const cicd = "cicd: {enabled: true}\n"

	// Shipyard does not replace variables.
	dir := u.app(name, whoami(name, "traefik/whoami:${IMAGE_TAG}", 80, cicd))
	if _, err := u.shipyard(dir, 30*time.Second, "deploy"); err == nil || !strings.Contains(err.Error(), "--image") {
		t.Errorf("deploy of an image with a variable: %v", err)
	}

	// A typo in the first image can be fixed in paas.yaml.
	u.app(name, whoami(name, imageBroken, 80, cicd))
	_, _ = u.shipyard(dir, 15*time.Second, "deploy")
	u.app(name, whoami(name, imageV1, 80, cicd))
	u.mustDeploy(dir)
	check(t, expectImage(name, name, imageV1))

	// The pipeline ships v2. Changing a setting must not bring v1 back.
	if _, err := kubectl("-n", name, "set", "image", "deployment/"+name, name+"="+imageV2); err != nil {
		t.Fatal(err)
	}
	u.app(name, strings.Replace(whoami(name, imageV1, 80, cicd), "cpu: 20m", "cpu: 25m", 1))
	u.mustDeploy(dir)
	check(t, expectImage(name, name, imageV2))
	cpu, err := kubectl("-n", name, "get", "deployment", name, "-o", "jsonpath={.spec.template.spec.containers[0].resources.requests.cpu}")
	check(t, err)
	if cpu != "25m" {
		t.Errorf("the new CPU request was not applied: %q", cpu)
	}

	if _, err := u.shipyard(dir, 2*time.Minute, "rollback", "v1.10.2"); err != nil {
		t.Fatal(err)
	}
	check(t, expectPinned(name, imageV1))

	if _, err := u.shipyard(dir, 2*time.Minute, "deploy", "--image", imageV2); err != nil {
		t.Fatal(err)
	}
	check(t, expectImage(name, name, imageV2))
}

func TestStatusLogsAndDelete(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, namespace string }{
		{unique("e2e-own-ns"), unique("e2e-own-ns")},
		{unique("e2e-custom-ns"), unique("e2e-team")},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			u := newUser(t)
			cleanNamespaces(t, tc.namespace)
			config := whoami(tc.name, imageV1, 80, "")
			if tc.namespace != tc.name {
				config = strings.Replace(config, "app:\n", "app:\n  namespace: "+tc.namespace+"\n", 1)
			}
			dir := u.app(tc.name, config)
			u.mustDeploy(dir)

			check(t, u.expectOutput(dir, tc.namespace, "status"))
			check(t, u.expectOutput(dir, "Starting up on port 80", "logs", tc.name))
			check(t, u.expectOutput(dir, "Starting up on port 80", "logs"))
			if _, err := u.shipyard(dir, 30*time.Second, "logs", "missing-app"); err == nil {
				t.Error("logs of an unknown app exit with code 0")
			}

			neighbour := unique("e2e-neighbour")
			if tc.namespace != tc.name {
				u.mustDeploy(u.app(neighbour, strings.Replace(
					whoami(neighbour, imageV1, 80, ""), "app:\n", "app:\n  namespace: "+tc.namespace+"\n", 1)))
			}

			// Without the cluster, nothing is forgotten.
			offline := *u
			offline.kubeconfig = filepath.Join(t.TempDir(), "config")
			if _, err := kubectlWith(offline.kubeconfig, "config", "set-cluster", "down", "--server=https://127.0.0.1:1"); err != nil {
				t.Fatal(err)
			}
			if _, err := kubectlWith(offline.kubeconfig, "config", "set-context", "down", "--cluster=down"); err != nil {
				t.Fatal(err)
			}
			if _, err := kubectlWith(offline.kubeconfig, "config", "use-context", "down"); err != nil {
				t.Fatal(err)
			}
			if _, err := offline.shipyard(dir, time.Minute, "delete", tc.name, "--force"); err == nil {
				t.Error("delete succeeds without a cluster")
			}
			check(t, u.expectOutput(dir, "v1.10.2", "releases"))

			_, err := u.shipyard(dir, 3*time.Minute, "delete", tc.name, "--force")
			check(t, err)
			check(t, expectGone(tc.namespace, tc.name))
			if tc.namespace != tc.name {
				check(t, expectImage(tc.namespace, neighbour, imageV1))
			}
			if _, err := u.shipyard(dir, time.Minute, "delete", tc.name, "--force"); err == nil {
				t.Error("deleting an unknown app exits with code 0")
			}
		})
	}
}

// Two people use the same app name on one cluster.
func TestDeleteKeepsWhatBelongsToOthers(t *testing.T) {
	t.Parallel()
	mine, theirs := newUser(t), newUser(t)
	name, team := unique("e2e-namesake"), unique("e2e-namesake-team")
	cleanNamespaces(t, name, team)

	theirs.mustDeploy(theirs.app(name, whoami(name, imageV1, 80, "")))

	// This machine never deployed the app: its name is not enough.
	if out, err := mine.shipyard(mine.home, time.Minute, "delete", name, "--force"); err == nil {
		t.Errorf("the app of someone else can be deleted by its name:\n%s", out)
	}
	check(t, expectImage(name, name, imageV1))

	mine.mustDeploy(mine.app(name, strings.Replace(whoami(name, imageV1, 80, ""), "app:\n", "app:\n  namespace: "+team+"\n", 1)))
	if _, err := mine.shipyard(mine.home, 3*time.Minute, "delete", name, "--force"); err != nil {
		t.Fatal(err)
	}
	check(t, expectGone(team, name))
	check(t, expectImage(name, name, imageV1))

	// A secret made by hand keeps the namespace.
	if _, err := kubectl("-n", name, "create", "secret", "generic", "by-hand", "--from-literal=key=value"); err != nil {
		t.Fatal(err)
	}
	if _, err := theirs.shipyard(theirs.home, 3*time.Minute, "delete", name, "--force"); err != nil {
		t.Fatal(err)
	}
	if _, err := kubectl("-n", name, "get", "secret", "by-hand"); err != nil {
		t.Errorf("the secret is gone: %v", err)
	}
}

// A wrong secret makes the app crash: fixing it is enough.
func TestSecretChangeRestartsTheApp(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	name := unique("e2e-secret")
	cleanNamespaces(t, name)
	config := func(port string) string {
		return strings.Replace(whoami(name, imageV1, 80, "secrets:\n  WHOAMI_PORT_NUMBER: \""+port+"\"\n"),
			"  WHOAMI_PORT_NUMBER: \"80\"\n", "", 1)
	}
	dir := u.app(name, config("not-a-port"))
	if _, err := u.shipyard(dir, 100*time.Second, "deploy"); err == nil || errors.Is(err, errTimeout) {
		t.Fatalf("deploy with a wrong secret: %v", err)
	}
	u.app(name, config("80"))
	u.mustDeploy(dir)

	history, err := os.ReadFile(filepath.Join(u.home, ".shipyard", "manifests", "shipyard.db"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(history), "not-a-port") {
		t.Error("the history has the secret")
	}
	if files, err := filepath.Glob(filepath.Join(u.home, ".shipyard", "manifests", "apps", name, "*secret*")); err != nil || len(files) > 0 {
		t.Errorf("secret files: %v, %v", files, err)
	}
}

func TestDeployFromParis(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	u.tz = "Europe/Paris"
	name := unique("e2e-paris")
	cleanNamespaces(t, name)
	check(t, u.deploy(u.app(name, whoami(name, imageV1, 80, ""))))
}

func (u *user) expectOutput(dir, want string, args ...string) error {
	out, err := u.shipyard(dir, 30*time.Second, args...)
	if err != nil {
		return err
	}
	if !strings.Contains(out, want) {
		return fmt.Errorf("shipyard %s does not show %q:\n%s", strings.Join(args, " "), want, out)
	}
	return nil
}

func expectGone(namespace, name string) error {
	out, err := kubectl("-n", namespace, "get", "deployments,services", "-l", "app="+name, "-o", "name")
	if err != nil {
		return err
	}
	if out != "" {
		return fmt.Errorf("still in the cluster after delete: %s", out)
	}
	return nil
}

func TestDeployRefusesAnInvalidFile(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	name := unique("e2e-invalid")
	cleanNamespaces(t, name)
	out, err := u.shipyard(u.app(name, whoami(name, imageV1, 80, "helth: {}\n")), time.Minute, "deploy")
	if err == nil || !strings.Contains(out+err.Error(), `unknown key "helth"`) {
		t.Errorf("got %v\n%s", err, out)
	}
	if _, err := kubectl("get", "namespace", name); err == nil {
		t.Error("the deploy started anyway")
	}
}

func TestDeployKeepsValuesAndReplicas(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	name := unique("e2e-values")
	cleanNamespaces(t, name)
	value := "say \"hi\"\n---\nkind: Secret"
	config := strings.Replace(whoami(name, imageV1, 80, ""), "env:\n", fmt.Sprintf("env:\n  MESSAGE: %q\n", value), 1)
	dir := u.app(name, config)
	u.mustDeploy(dir)
	got, err := kubectl("-n", name, "get", "deployment", name, "-o",
		"jsonpath={.spec.template.spec.containers[0].env[?(@.name=='MESSAGE')].value}")
	if err != nil || strings.TrimSpace(got) != value {
		t.Errorf("got %q (%v), want %q", got, err, value)
	}

	// As the autoscaler does during a peak
	if _, err := kubectl("-n", name, "scale", "deployment", name, "--replicas=3"); err != nil {
		t.Fatal(err)
	}
	u.mustDeploy(dir)
	got, err = kubectl("-n", name, "get", "deployment", name, "-o", "jsonpath={.spec.replicas}")
	if err != nil || got != "3" {
		t.Errorf("got %s replicas (%v), want 3", got, err)
	}
}
