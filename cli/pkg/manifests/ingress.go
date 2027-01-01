package manifests

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/shipyard/cli/pkg/config"
	"github.com/shipyard/cli/pkg/domains"
	"github.com/shipyard/cli/pkg/k8s"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// UpdateIngress saves the domains of paas.yaml, then writes the ingress of the app
func (g *Generator) UpdateIngress() error {
	domainManager, err := domains.NewManager()
	if err != nil {
		return fmt.Errorf("failed to create domain manager: %w", err)
	}
	defer domainManager.Close()

	if g.preview {
		return g.previewIngress(domainManager)
	}
	if g.rollback {
		return g.restoreIngress(domainManager)
	}
	if err := g.forgetInterruptedRollback(); err != nil {
		return err
	}

	// "domains: []" removes them all
	if g.config.Domains != nil {
		if err := domainManager.SyncDomainsFromConfig(g.config.App.Name, g.config.Domains); err != nil {
			return fmt.Errorf("failed to sync domains from config: %w", err)
		}
		return g.GenerateIngress()
	}

	// Without domains in paas.yaml, those of "shipyard domain add" stay. Those that paas.yaml
	// had at the last deploy are gone.
	removed, err := g.removeOldDomains(domainManager)
	if err != nil {
		return err
	}
	if removed {
		return g.GenerateIngress()
	}
	_, err = g.writeIngress(domainManager)
	return err
}

// previewIngress writes the ingress that a deploy would publish, without saving its domains.
func (g *Generator) previewIngress(domainManager *domains.Manager) error {
	app := g.config.App.Name
	var published []domains.Domain
	removed := g.config.Domains != nil
	if removed {
		hosts := append([]string{}, g.config.Domains...)
		sort.Strings(hosts) // as the saved ones
		for i, host := range hosts {
			if i > 0 && host == hosts[i-1] {
				continue
			}
			domain, err := domainManager.Find(host)
			if err != nil {
				return err
			}
			if domain.AppName != "" && domain.AppName != app {
				return fmt.Errorf("domain %s is already used by app %s", host, domain.AppName)
			}
			published = append(published, domain)
		}
	} else {
		previous, saved, err := g.savedDomains(domainManager)
		if err != nil {
			return err
		}
		for _, domain := range saved {
			if contains(previous, domain.Hostname) {
				removed = true
			} else {
				published = append(published, domain)
			}
		}
	}
	written, err := g.writeDomains(published)
	if err != nil || written {
		return err
	}
	if !removed { // "shipyard domain remove" also leaves this to the next deploy
		appsDir, err := config.GetAppsDir()
		if err != nil {
			return err
		}
		reason, err := os.ReadFile(filepath.Join(appsDir, app, k8s.RemovedIngressFile))
		if os.IsNotExist(err) || err == nil && string(reason) == markOfRollback {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return g.markIngressRemoved("")
}

// restoreIngress writes the ingress of the version of a rollback. The saved domains only change
// in FinishRollback: after a rollback that fails, the next deploy must publish those of now.
func (g *Generator) restoreIngress(domainManager *domains.Manager) error {
	hosts := g.config.Domains
	if g.restored != nil && g.restored.Domains != nil {
		hosts = g.restored.Domains
	}
	if hosts == nil {
		fmt.Println("⚠️  The domains of this version are not known: those of now stay")
		_, err := g.writeIngress(domainManager)
		return err
	}

	g.restoredHosts = []string{}
	var restored []domains.Domain
	for _, host := range hosts {
		domain, err := domainManager.Find(host)
		if err != nil {
			return err
		}
		if domain.AppName != "" && domain.AppName != g.config.App.Name {
			fmt.Printf("⚠️  %s now belongs to the app %s: it stays there\n", host, domain.AppName)
			continue
		}
		g.restoredHosts = append(g.restoredHosts, host)
		restored = append(restored, domain)
	}
	written, err := g.writeDomains(restored)
	if err != nil || written {
		return err
	}
	return g.markIngressRemoved(markOfRollback)
}

// FinishRollback saves the domains that a rollback published, or forgets them if it failed.
func (g *Generator) FinishRollback(success bool) error {
	if g.restoredHosts == nil {
		return nil
	}
	if !success {
		return g.forgetInterruptedRollback()
	}
	domainManager, err := domains.NewManager()
	if err != nil {
		return err
	}
	defer domainManager.Close()
	return domainManager.SyncDomainsFromConfig(g.config.App.Name, g.restoredHosts)
}

// markOfRollback, in RemovedIngressFile, tells that only a rollback wanted to remove the ingress.
const markOfRollback = "rollback"

// forgetInterruptedRollback prevents a deploy from removing the ingress for a rollback that did
// not finish.
func (g *Generator) forgetInterruptedRollback() error {
	file := filepath.Join(g.outputDir, "apps", g.config.App.Name, k8s.RemovedIngressFile)
	reason, err := os.ReadFile(file)
	if err == nil && string(reason) == markOfRollback {
		err = os.Remove(file)
	}
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// savedDomains returns the domains that paas.yaml had before, and all those of the app.
func (g *Generator) savedDomains(domainManager *domains.Manager) (previous []string, saved []domains.Domain, err error) {
	versions := NewVersionManager(g.config.App.Name)
	defer versions.Close()
	current := ""
	if g.version != nil {
		current = g.version.Version
	}
	if previous, err = versions.publishedDomains(current); err != nil {
		return nil, nil, err
	}
	saved, err = domainManager.GetDomainsForApp(g.config.App.Name)
	return previous, saved, err
}

// removeOldDomains removes the domains that paas.yaml had before.
func (g *Generator) removeOldDomains(domainManager *domains.Manager) (bool, error) {
	previous, saved, err := g.savedDomains(domainManager)
	if err != nil {
		return false, err
	}
	removed := false
	for _, domain := range saved {
		if !contains(previous, domain.Hostname) {
			continue
		}
		if err := domainManager.RemoveDomain(g.config.App.Name, domain.Hostname); err != nil {
			return false, err
		}
		fmt.Printf("➖ Removed domain: %s\n", domain.Hostname)
		removed = true
	}
	return removed, nil
}

// GenerateIngress writes the ingress of the app after a change of its domains. Without any
// left, it tells the next deploy to remove the ingress from the cluster.
func (g *Generator) GenerateIngress() error {
	domainManager, err := domains.NewManager()
	if err != nil {
		return fmt.Errorf("failed to create domain manager: %w", err)
	}
	defer domainManager.Close()
	written, err := g.writeIngress(domainManager)
	if err != nil || written {
		return err
	}
	return g.markIngressRemoved("")
}

func (g *Generator) markIngressRemoved(reason string) error {
	appDir := filepath.Join(g.outputDir, "apps", g.config.App.Name)
	if err := os.MkdirAll(appDir, 0700); err != nil {
		return fmt.Errorf("failed to create app directory %s: %w", appDir, err)
	}
	return os.WriteFile(filepath.Join(appDir, k8s.RemovedIngressFile), []byte(reason), 0600)
}

// writeIngress reports whether the app has domains.
func (g *Generator) writeIngress(domainManager *domains.Manager) (bool, error) {
	appDomains, err := domainManager.GetDomainsForApp(g.config.App.Name)
	if err != nil {
		return false, fmt.Errorf("failed to get domains for app %s: %w", g.config.App.Name, err)
	}
	return g.writeDomains(appDomains)
}

func (g *Generator) writeDomains(appDomains []domains.Domain) (bool, error) {
	appDir := filepath.Join(g.outputDir, "apps", g.config.App.Name)
	ingressFile := filepath.Join(appDir, "ingress.yaml")
	if len(appDomains) == 0 {
		if err := os.Remove(ingressFile); err != nil && !os.IsNotExist(err) {
			return false, fmt.Errorf("failed to remove %s: %w", ingressFile, err)
		}
		return false, nil
	}

	if err := os.MkdirAll(appDir, 0700); err != nil {
		return false, fmt.Errorf("failed to create app directory %s: %w", appDir, err)
	}
	if err := writeManifest(ingressFile, g.ingress(appDomains)); err != nil {
		return false, err
	}
	if !g.preview {
		fmt.Printf("🌐 Generated ingress: %s (%d domains)\n", ingressFile, len(appDomains))
	}
	err := os.Remove(filepath.Join(appDir, k8s.RemovedIngressFile))
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	return true, nil
}

// ingress routes the domains of the app. Each app has its own, in its own namespace: an ingress
// can only lead to services of its namespace, and a deploy cannot change the routes of another app.
func (g *Generator) ingress(appDomains []domains.Domain) *networkingv1.Ingress {
	name := g.config.App.GetDNSName()
	result := &networkingv1.Ingress{
		TypeMeta:   metav1.TypeMeta{APIVersion: "networking.k8s.io/v1", Kind: "Ingress"},
		ObjectMeta: g.meta(name),
	}
	result.Annotations = map[string]string{
		// Traefik is the default ingress controller of k3s. HTTP has its own ingress: see
		// applyRedirect
		"traefik.ingress.kubernetes.io/router.entrypoints": "websecure",
		"traefik.ingress.kubernetes.io/router.tls":         "true",
		"cert-manager.io/cluster-issuer":                   "letsencrypt-prod",
	}

	prefix := networkingv1.PathTypePrefix
	certificates := map[string]int{} // one per base domain: one that fails does not block the others
	for _, domain := range appDomains {
		result.Spec.Rules = append(result.Spec.Rules, networkingv1.IngressRule{
			Host: domain.Hostname,
			IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{
				Paths: []networkingv1.HTTPIngressPath{{
					Path:     domain.Path,
					PathType: &prefix,
					Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{
						Name: name, Port: networkingv1.ServiceBackendPort{Number: int32(g.config.App.Port)},
					}},
				}},
			}},
		})
		if !domain.SSLEnabled {
			continue
		}
		i, ok := certificates[domain.BaseDomain]
		if !ok {
			i = len(result.Spec.TLS)
			certificates[domain.BaseDomain] = i
			result.Spec.TLS = append(result.Spec.TLS, networkingv1.IngressTLS{
				SecretName: name + "-" + domain.BaseDomain + "-tls",
			})
		}
		result.Spec.TLS[i].Hosts = append(result.Spec.TLS[i].Hosts, domain.Hostname)
	}
	return result
}
