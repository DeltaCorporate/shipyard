package manifests

import (
	"fmt"
	"os"
	"path/filepath"
	"text/template"

	"github.com/shipyard/cli/pkg/domains"
	"github.com/shipyard/cli/pkg/k8s"
)

// Each app has its own ingress, in its own namespace: an ingress can only lead to services
// of its namespace, and a deploy cannot change the routes of another app.
// Hosts are quoted, since "*.example.com" means something else in YAML.
const ingressTemplate = `apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: {{ .App.GetDNSName }}
  namespace: {{ .App.GetNamespace }}
  labels:
    app: {{ .App.GetDNSName }}
    managed-by: shipyard
  annotations:
    # Traefik annotations (k3s default ingress controller)
    traefik.ingress.kubernetes.io/router.entrypoints: web,websecure
    traefik.ingress.kubernetes.io/router.tls: "true"
    traefik.ingress.kubernetes.io/redirect-to-https: "true"
    # Cert-manager annotations (if cert-manager is installed)
    cert-manager.io/cluster-issuer: letsencrypt-prod
spec:
  {{- if .TLS }}
  tls:
  {{- range .TLS }}
  - hosts:
    {{- range .Hosts }}
    - "{{ . }}"
    {{- end }}
    secretName: {{ $.App.GetDNSName }}-{{ .BaseDomain }}-tls
  {{- end }}
  {{- end }}
  rules:
  {{- range .Domains }}
  - host: "{{ .Hostname }}"
    http:
      paths:
      - path: {{ .Path }}
        pathType: Prefix
        backend:
          service:
            name: {{ $.App.GetDNSName }}
            port:
              number: {{ $.App.Port }}
  {{- end }}
`

// UpdateIngress saves the domains of paas.yaml, then writes the ingress of the app
func (g *Generator) UpdateIngress() error {
	domainManager, err := domains.NewManager()
	if err != nil {
		return fmt.Errorf("failed to create domain manager: %w", err)
	}
	defer domainManager.Close()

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

// removeOldDomains removes the domains that paas.yaml had before.
func (g *Generator) removeOldDomains(domainManager *domains.Manager) (bool, error) {
	versions := NewVersionManager(g.config.App.Name)
	defer versions.Close()
	current := ""
	if g.version != nil {
		current = g.version.Version
	}
	previous, err := versions.publishedDomains(current)
	if err != nil || len(previous) == 0 {
		return false, err
	}
	saved, err := domainManager.GetDomainsForApp(g.config.App.Name)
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
	appDir := filepath.Join(g.outputDir, "apps", g.config.App.Name)
	if err := os.MkdirAll(appDir, 0755); err != nil {
		return fmt.Errorf("failed to create app directory %s: %w", appDir, err)
	}
	return os.WriteFile(filepath.Join(appDir, k8s.RemovedIngressFile), nil, 0644)
}

// writeIngress reports whether the app has domains.
func (g *Generator) writeIngress(domainManager *domains.Manager) (bool, error) {
	appDomains, err := domainManager.GetDomainsForApp(g.config.App.Name)
	if err != nil {
		return false, fmt.Errorf("failed to get domains for app %s: %w", g.config.App.Name, err)
	}

	appDir := filepath.Join(g.outputDir, "apps", g.config.App.Name)
	ingressFile := filepath.Join(appDir, "ingress.yaml")
	if len(appDomains) == 0 {
		if err := os.Remove(ingressFile); err != nil && !os.IsNotExist(err) {
			return false, fmt.Errorf("failed to remove %s: %w", ingressFile, err)
		}
		return false, nil
	}

	if err := os.MkdirAll(appDir, 0755); err != nil {
		return false, fmt.Errorf("failed to create app directory %s: %w", appDir, err)
	}
	file, err := os.Create(ingressFile)
	if err != nil {
		return false, fmt.Errorf("failed to create ingress file %s: %w", ingressFile, err)
	}
	defer file.Close()
	if err := g.renderIngress(file, appDomains); err != nil {
		return false, err
	}
	fmt.Printf("🌐 Generated ingress: %s (%d domains)\n", ingressFile, len(appDomains))
	err = os.Remove(filepath.Join(appDir, k8s.RemovedIngressFile))
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	return true, nil
}

// certificate covers the domains of an app under one base domain: a base domain that cannot be
// validated does not block the others.
type certificate struct {
	BaseDomain string
	Hosts      []string
}

func (g *Generator) renderIngress(out *os.File, appDomains []domains.Domain) error {
	data := struct {
		*Config
		Domains []domains.Domain
		TLS     []*certificate
	}{Config: g.config, Domains: appDomains}
	certificates := map[string]*certificate{}
	for _, domain := range appDomains {
		if domain.SSLEnabled {
			entry := certificates[domain.BaseDomain]
			if entry == nil {
				entry = &certificate{BaseDomain: domain.BaseDomain}
				certificates[domain.BaseDomain] = entry
				data.TLS = append(data.TLS, entry)
			}
			entry.Hosts = append(entry.Hosts, domain.Hostname)
		}
	}

	tmpl, err := template.New("ingress").Parse(ingressTemplate)
	if err != nil {
		return fmt.Errorf("failed to parse ingress template: %w", err)
	}
	if err := tmpl.Execute(out, data); err != nil {
		return fmt.Errorf("failed to execute ingress template: %w", err)
	}
	return nil
}
