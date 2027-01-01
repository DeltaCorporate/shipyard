//go:build e2e

package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// A deploy replaces the pods while people use the app: no request may fail.
func TestDeployLosesNoRequest(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	name := unique("e2e-busy")
	cleanNamespaces(t, name)
	host := name + ".test"
	config := func(round int) string {
		return whoami(name, imageV1, 8080, fmt.Sprintf("  ROUND: \"%d\"\ndomains: [%s]\n", round, host))
	}
	u.mustDeploy(u.app(name, config(0)))
	if err := expectServedBy(host, name); err != nil {
		t.Fatal(err)
	}

	for round := 1; round <= 2; round++ {
		// Enough requests to have some at any moment
		var watchers []func() ([]string, int)
		for i := 0; i < 10; i++ {
			watchers = append(watchers, watch(host, name))
		}
		u.mustDeploy(u.app(name, config(round)))
		// The old pod only stops after the end of the deploy
		check(t, eventually(time.Minute, func() error {
			pods, err := kubectl("-n", name, "get", "pods", "-l", "app="+name, "-o", "name")
			if err == nil && len(strings.Fields(pods)) != 1 {
				err = fmt.Errorf("the old pod is still there: %s", pods)
			}
			return err
		}))
		total := 0
		var failed []string
		for _, stop := range watchers {
			lost, sent := stop()
			failed = append(failed, lost...)
			total += sent
		}
		if len(failed) > 0 {
			t.Errorf("deploy %d: %d of %d requests failed:\n%s", round, len(failed), total, strings.Join(failed, "\n"))
		}
		if total < 100 {
			t.Errorf("deploy %d: only %d requests, too few to prove anything", round, total)
		}
	}
}
