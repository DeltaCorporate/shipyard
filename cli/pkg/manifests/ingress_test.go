package manifests

import (
	"os"
	"path/filepath"
	"testing"

	networkingv1 "k8s.io/api/networking/v1"
	"sigs.k8s.io/yaml"
)

func TestEachAppHasItsOwnIngress(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	generate := func(name, namespace string, port int, hosts ...string) string {
		t.Helper()
		config := &Config{App: AppConfig{Name: name, Namespace: namespace, Port: port}, Domains: hosts}
		generator := NewGenerator(config)
		if err := generator.UpdateIngress(); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(generator.outputDir, "apps", name, "ingress.yaml")
	}
	read := func(path string) networkingv1.Ingress {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var ingress networkingv1.Ingress
		if err := yaml.UnmarshalStrict(data, &ingress); err != nil {
			t.Fatalf("%v\n%s", err, data)
		}
		return ingress
	}

	shopFile := generate("my_shop", "team", 3000, "shop.example.com", "*.shop.example.com")
	blogFile := generate("blog", "", 8080, "blog.example.com")

	shop, blog := read(shopFile), read(blogFile)
	if shop.Name != "my-shop" || shop.Namespace != "team" || blog.Name != "blog" || blog.Namespace != "blog" {
		t.Errorf("got %s/%s and %s/%s", shop.Namespace, shop.Name, blog.Namespace, blog.Name)
	}
	if len(shop.Spec.Rules) != 2 || len(blog.Spec.Rules) != 1 {
		t.Fatalf("rules: %+v and %+v", shop.Spec.Rules, blog.Spec.Rules)
	}
	for _, rule := range shop.Spec.Rules {
		backend := rule.HTTP.Paths[0].Backend.Service
		if backend.Name != "my-shop" || backend.Port.Number != 3000 {
			t.Errorf("%s leads to %s:%d", rule.Host, backend.Name, backend.Port.Number)
		}
	}
	if len(shop.Spec.TLS) != 1 || len(shop.Spec.TLS[0].Hosts) != 2 || shop.Spec.TLS[0].SecretName != "my-shop-example.com-tls" {
		t.Errorf("tls: %+v", shop.Spec.TLS)
	}

	two := read(generate("two", "", 80, "a.example.com", "b.example.org"))
	if len(two.Spec.TLS) != 2 || two.Spec.TLS[0].SecretName == two.Spec.TLS[1].SecretName {
		t.Errorf("two base domains share a certificate: %+v", two.Spec.TLS)
	}

	// Without domains in paas.yaml, the saved ones stay
	generate("blog", "", 8081)
	if got := read(blogFile).Spec.Rules[0].HTTP.Paths[0].Backend.Service.Port.Number; got != 8081 {
		t.Errorf("port: %d", got)
	}
}
