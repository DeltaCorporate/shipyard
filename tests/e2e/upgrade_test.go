//go:build e2e

package e2e

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Users of v0.0.57 have apps online, behind one ingress for all the apps of a domain. The
// next version must take them over without breaking them.
func TestUpgradeFromOldVersion(t *testing.T) {
	old := os.Getenv("E2E_OLD_SHIPYARD")
	if old == "" {
		t.Skip("E2E_OLD_SHIPYARD is not set: path of a v0.0.57 binary")
	}
	u := newUser(t)
	shop, blog, solo, gone := unique("up-shop"), unique("up-blog"), unique("up-solo"), unique("up-gone")
	cleanNamespaces(t, shop, blog, solo, gone)
	domain := unique("up") + ".test"
	hosts := map[string]string{shop: "shop." + domain, blog: "blog." + domain, solo: "solo-" + domain, gone: "gone." + domain}
	dirs := map[string]string{}
	for name, host := range hosts {
		extra := "domains: [" + host + "]\n"
		if name == shop {
			extra += "secrets:\n  API_KEY: s3cret-of-the-shop\n"
		}
		dirs[name] = u.app(name, whoami(name, imageV1, 8080, extra))
	}

	allowOldRoutes(t)
	certificate := createCertificate(t, domain+"-tls", "*."+domain)
	for _, name := range []string{shop, blog, solo, gone} {
		if _, err := u.run(old, dirs[name], 2*time.Minute, "deploy"); err != nil {
			t.Fatalf("v0.0.57: %v", err)
		}
	}
	// v0.0.57 only publishes one app per domain: blog and gone never answered.
	online := map[string]bool{shop: true, solo: true}
	expectOnline := func() {
		t.Helper()
		for name := range online {
			check(t, expectServedBy(hosts[name], name))
		}
	}
	expectOnline()
	if t.Failed() {
		t.Fatal("v0.0.57 does not serve its own apps")
	}

	// The new version sees the apps before any deploy.
	out, err := u.shipyard(u.home, time.Minute, "status")
	check(t, err)
	for name := range dirs {
		if !strings.Contains(out, name) {
			t.Errorf("status does not show %s:\n%s", name, out)
		}
	}

	// blog first: the apps that are not deployed again yet must stay online.
	for _, name := range []string{blog, shop, solo} {
		failures := watch(hosts[shop], shop)
		u.mustDeploy(dirs[name])
		// The pods of the old version stop at once, while Traefik still sends them requests for
		// a second or two. Only the next deploys of shop lose nothing: see TestDeployLosesNoRequest.
		allowed := 0
		if name == shop {
			allowed = 2
		}
		if failed, total := failures(); len(failed) > allowed {
			t.Errorf("%s: %d of %d requests to %s failed during the deploy:\n%s", name, len(failed), total, shop, strings.Join(failed, "\n"))
		}
		online[name] = true
		expectOnline()
	}
	served, err := servedCertificate(hosts[shop])
	check(t, err)
	if served != certificate {
		t.Error("the certificate of the old version is not used any more")
	}

	// An app that only the old version deployed can be deleted.
	_, err = u.shipyard(dirs[gone], time.Minute, "delete", gone, "--yes")
	check(t, err)
	expectOnline()

	left, err := kubectl("-n", "default", "get", "ingress,service", "-o", "name")
	check(t, err)
	if strings.Contains(left, runID) {
		t.Errorf("left by the old version:\n%s", left)
	}
	check(t, filepath.WalkDir(filepath.Join(u.home, ".shipyard"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if strings.Contains(string(data), "s3cret-of-the-shop") || strings.Contains(string(data), "czNjcmV0LW9mLXRoZS1zaG9w") {
			t.Errorf("%s still has the secret", path)
		}
		return err
	}))
	_, err = u.shipyard(dirs[shop], 2*time.Minute, "rollback", "--previous")
	check(t, err)
	expectOnline()
}

// allowOldRoutes sets the option of Traefik without which no domain of v0.0.57 works on k3s.
func allowOldRoutes(t *testing.T) {
	t.Helper()
	config := filepath.Join(t.TempDir(), "traefik.yaml")
	if err := os.WriteFile(config, []byte(`apiVersion: helm.cattle.io/v1
kind: HelmChartConfig
metadata:
  name: traefik
  namespace: kube-system
spec:
  valuesContent: |-
    providers:
      kubernetesIngress:
        allowExternalNameServices: true
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := kubectl("apply", "-f", config); err != nil {
		t.Fatal(err)
	}
	if err := eventually(90*time.Second, func() error {
		args, err := kubectl("-n", "kube-system", "get", "deployment", "traefik", "-o", "jsonpath={.spec.template.spec.containers[0].args}")
		if err == nil && !strings.Contains(args, "allowExternalNameServices=true") {
			err = errors.New("Traefik did not take the option")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := kubectl("-n", "kube-system", "rollout", "status", "deployment/traefik", "--timeout=90s"); err != nil {
		t.Fatal(err)
	}
}

// createCertificate stands for the one that cert-manager got for the old ingress.
func createCertificate(t *testing.T, secret, host string) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{host}, NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for file, block := range map[string]*pem.Block{"crt": {Type: "CERTIFICATE", Bytes: der}, "key": {Type: "EC PRIVATE KEY", Bytes: keyDER}} {
		if err := os.WriteFile(filepath.Join(dir, file), pem.EncodeToMemory(block), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := kubectl("-n", "default", "create", "secret", "tls", secret,
		"--cert="+filepath.Join(dir, "crt"), "--key="+filepath.Join(dir, "key")); err != nil {
		t.Fatal(err)
	}
	return string(der)
}

func servedCertificate(host string) (string, error) {
	conn, err := tls.Dial("tcp", "127.0.0.1:"+os.Getenv("E2E_HTTPS_PORT"), &tls.Config{InsecureSkipVerify: true, ServerName: host})
	if err != nil {
		return "", err
	}
	defer conn.Close()
	return string(conn.ConnectionState().PeerCertificates[0].Raw), nil
}

// watch sends requests until the returned function is called, which counts them.
func watch(host, app string) func() (failed []string, total int) {
	stop, done := make(chan struct{}), make(chan struct{})
	var failed []string
	total, start := 0, time.Now()
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-time.After(100 * time.Millisecond):
				total++
				if err := getFrom(host, app); err != nil {
					failed = append(failed, fmt.Sprintf("after %s: %v", time.Since(start).Round(time.Millisecond), err))
				}
			}
		}
	}()
	return func() ([]string, int) {
		close(stop)
		<-done
		return failed, total
	}
}
