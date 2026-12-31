//go:build e2e

// Package e2e drives the real CLI against a real k3s cluster.
package e2e

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

	// Without any domain left, the ingress goes away.
	u.app(shop, whoami(shop, imageV1, 8081, ""))
	if _, err := u.shipyard(shopDir, time.Minute, "domain", "remove", "shop."+domain); err != nil {
		t.Fatal(err)
	}
	u.mustDeploy(shopDir)
	check(t, expectHosts(shop, ""))
}

// expectHosts checks the hosts of the ingresses of a namespace, separated by spaces.
func expectHosts(namespace, want string) error {
	got, err := kubectl("-n", namespace, "get", "ingress", "-o", "jsonpath={.items[*].spec.rules[*].host}")
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("ingress hosts in namespace %s: got %q, want %q", namespace, got, want)
	}
	return nil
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
	intermittentBug(t, "SHIP-12", "is not finished", expectRolledOut(name, name))
	check(t, expectImage(name, name, imageV2))
	check(t, eventually(time.Minute, func() error { return expectRolledOut(name, name) }))

	if _, err := u.shipyard(dir, 2*time.Minute, "rollback", "v1.10.2"); err != nil {
		t.Fatal(err)
	}
	check(t, expectImage(name, name, imageV1))
}

func TestBrokenImageFailsTheDeploy(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	name := unique("e2e-broken")
	cleanNamespaces(t, name)

	dir := u.app(name, whoami(name, imageV1, 80, ""))
	u.mustDeploy(dir)

	u.app(name, whoami(name, imageBroken, 80, ""))
	// The bug shows in two ways: a false success, or a wait that never looks at the pods.
	_, err := u.shipyard(dir, 45*time.Second, "deploy")
	switch {
	case err == nil:
		err = fmt.Errorf("deploy of a missing image reported success")
	case errors.Is(err, errTimeout):
		err = fmt.Errorf("deploy of a missing image kept waiting")
	default:
		err = nil
	}
	knownBug(t, "SHIP-12", "deploy of a missing image", err)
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
	check(t, expectImage(name, name, imageV1))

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
