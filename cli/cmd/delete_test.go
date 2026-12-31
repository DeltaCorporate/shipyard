package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shipyard/cli/pkg/database"
	"github.com/shipyard/cli/pkg/k8s"
	"github.com/shipyard/cli/pkg/manifests"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/kubernetes/scheme"
)

func testDB(t *testing.T) *database.DB {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SHIPYARD_NAMESPACE", "")
	db, err := database.NewDB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func clusterWith(apps ...string) *k8s.Client {
	var objects []runtime.Object
	for _, app := range apps {
		namespace, name, _ := strings.Cut(app, "/")
		objects = append(objects, &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name,
			Labels: map[string]string{"app": name, "managed-by": "shipyard"}}})
	}
	return k8s.NewClientFor(fake.NewSimpleClientset(objects...), dynamicfake.NewSimpleDynamicClient(scheme.Scheme, objects...))
}

// deployedFromHere records a deployment like the deploy command does.
func deployedFromHere(t *testing.T, db *database.DB, namespace, name string) {
	t.Helper()
	vm := manifests.NewVersionManagerWithDB(name, db)
	version, err := vm.GenerateVersion(&manifests.Config{App: manifests.AppConfig{Name: name, Namespace: namespace, Image: "blog:1"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := vm.SaveVersion(version); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond) // the version is a time
}

func expectHistory(t *testing.T, db *database.DB, name string, want bool) {
	t.Helper()
	versions, err := manifests.NewVersionManagerWithDB(name, db).ListVersions(1)
	if err != nil {
		t.Fatal(err)
	}
	if (len(versions) > 0) != want {
		t.Errorf("history of %s kept: %v, want %v", name, len(versions) > 0, want)
	}
}

func TestDeleteForgetsAnAppOnceItIsGone(t *testing.T) {
	db := testDB(t)
	deployedFromHere(t, db, "", "blog")
	if err := deleteApp(clusterWith("blog/blog"), db, "blog", "", true); err != nil {
		t.Fatal(err)
	}
	expectHistory(t, db, "blog", false)
}

func TestDeleteInTheWrongClusterForgetsNothing(t *testing.T) {
	db := testDB(t)
	deployedFromHere(t, db, "", "blog")
	deployedFromHere(t, db, "", "shop")

	err := deleteApp(clusterWith(), db, "blog", "", true)
	if err == nil || !strings.Contains(err.Error(), "--forget") {
		t.Errorf("got %v", err)
	}
	expectHistory(t, db, "blog", true)

	forceDelete = true
	t.Cleanup(func() { forceDelete = false })
	if err := deleteAllApps(clusterWith("shop/shop"), db); err == nil || !strings.Contains(err.Error(), "blog") {
		t.Errorf("--all hides a failure: %v", err)
	}
	expectHistory(t, db, "blog", true)
	expectHistory(t, db, "shop", false)

	if err := forget(db, "blog", true); err != nil {
		t.Fatal(err)
	}
	expectHistory(t, db, "blog", false)
}

func TestDeletingANamesakeKeepsMyHistory(t *testing.T) {
	db := testDB(t)
	deployedFromHere(t, db, "mine", "blog")
	t.Setenv("SHIPYARD_NAMESPACE", "other")
	client := clusterWith("mine/blog", "other/blog")
	if err := deleteApp(client, db, "blog", "", true); err != nil {
		t.Fatal(err)
	}
	expectHistory(t, db, "blog", true)
	if found, err := client.FindApp("blog"); err != nil || len(found) == 0 {
		t.Errorf("got %v, %v", found, err)
	}
}

// This machine only has a domain of the app, which was deployed from a pipeline.
func TestDeleteOfAnAppDeployedElsewhereForgetsNothing(t *testing.T) {
	db := testDB(t)
	if _, err := db.GetConnection().Exec("INSERT INTO apps (name) VALUES ('blog')"); err != nil {
		t.Fatal(err)
	}
	client := clusterWith("blog/blog")
	if err := deleteApp(client, db, "blog", "", true); err == nil || !strings.Contains(err.Error(), "SHIPYARD_NAMESPACE") {
		t.Errorf("got %v", err)
	}
	if names, err := knownApps(db); err != nil || len(names) != 1 {
		t.Errorf("known apps: %v, %v", names, err)
	}
}

// Another machine stopped after the deployment was gone.
func TestDeleteResumesWithoutHistory(t *testing.T) {
	db := testDB(t)
	service := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Namespace: "team", Name: "blog",
		Labels: map[string]string{"app": "blog", "managed-by": "shipyard"}}}
	client := k8s.NewClientFor(fake.NewSimpleClientset(service), dynamicfake.NewSimpleDynamicClient(scheme.Scheme, service))
	if err := deleteApp(client, db, "blog", "team", true); err != nil {
		t.Fatal(err)
	}
	if err := deleteApp(client, db, "blog", "team", true); err == nil {
		t.Error("something is still there")
	}
}

func TestDeletingStagingKeepsTheHistoryOfProduction(t *testing.T) {
	db := testDB(t)
	deployedFromHere(t, db, "prod", "blog")
	deployedFromHere(t, db, "staging", "blog")
	if err := deleteApp(clusterWith("prod/blog", "staging/blog"), db, "blog", "", true); err != nil {
		t.Fatal(err)
	}
	expectHistory(t, db, "blog", true)

	t.Setenv("SHIPYARD_NAMESPACE", "prod")
	if err := deleteApp(clusterWith("prod/blog"), db, "blog", "", true); err != nil {
		t.Fatal(err)
	}
	expectHistory(t, db, "blog", false)
}

func TestDeleteRefusesUnsafeNames(t *testing.T) {
	db := testDB(t)
	home, _ := os.UserHomeDir()
	for _, name := range []string{"", ".", "..", "../..", `a\b`, "Blog", "###"} {
		if err := deleteApp(clusterWith("blog/blog", "my-app/my-app"), db, name, "", true); err == nil {
			t.Errorf("%q is accepted", name)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".shipyard")); err != nil {
		t.Error(err)
	}

	deployedFromHere(t, db, "", "my_app")
	deployedFromHere(t, db, "", "my-app")
	if err := deleteApp(clusterWith("my-app/my-app"), db, "my_app", "", true); err == nil {
		t.Error("two local apps share this deployment")
	}
}
