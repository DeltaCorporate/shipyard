package manifests

import (
	"bytes"
	"errors"
	"fmt"
	"io/ioutil"
	"regexp"
	"sort"
	"strings"

	"github.com/shipyard/cli/pkg/domains"
	"gopkg.in/yaml.v2"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation"
)

var (
	unknownField = regexp.MustCompile(`field (\S+) not found in type \S+`)
	repeatedKey  = regexp.MustCompile(`(?:field|key) "?([^\s"]+)"? already set in \S+(?: \S+)?`)
	safeName     = regexp.MustCompile(`^[A-Za-z0-9 ._-]*[A-Za-z0-9][A-Za-z0-9 ._-]*$`)
)

// LoadValidConfig loads paas.yaml and refuses what cannot work, before anything changes in the
// cluster. The error lists every problem. Warnings are about what Shipyard accepts but changes
// or ignores. Commands that only need the name of the app use LoadConfig.
func LoadValidConfig(filename string) (config *Config, warnings []string, err error) {
	config, err = LoadConfig(filename)
	if err != nil {
		return nil, nil, err
	}
	data, err := ioutil.ReadFile(filename)
	if err != nil {
		return nil, nil, err
	}

	problems := unknownKeys(data)
	problems = append(problems, config.problems()...)
	if len(problems) > 0 {
		return nil, nil, fmt.Errorf("%s is not valid:\n   - %s", filename, strings.Join(problems, "\n   - "))
	}
	return config, config.warnings(), nil
}

// unknownKeys finds misspelled and repeated keys, with their line.
func unknownKeys(data []byte) []string {
	err := yaml.UnmarshalStrict(data, &Config{})
	var typeError *yaml.TypeError
	if !errors.As(err, &typeError) {
		return nil // LoadConfig reports the others
	}
	var problems []string
	merges := bytes.Contains(data, []byte("<<:")) // a key can then replace the merged one
	for _, message := range typeError.Errors {
		if merges && repeatedKey.MatchString(message) {
			continue
		}
		message = unknownField.ReplaceAllString(message, `unknown key "$1"`)
		problems = append(problems, repeatedKey.ReplaceAllString(message, `key "$1" is there twice`))
	}
	return problems
}

func (c *Config) problems() []string {
	var found []string
	add := func(format string, args ...interface{}) {
		found = append(found, fmt.Sprintf(format, args...))
	}

	checkName := func(key, value, normalized string) {
		if !safeName.MatchString(value) {
			add("%s: %q can only have letters, digits, hyphens, underscores, dots and spaces", key, value)
		} else if len(normalized) > validation.DNS1035LabelMaxLength {
			add("%s: %q is too long, the limit is %d characters", key, value, validation.DNS1035LabelMaxLength)
		}
	}
	if c.App.Name == "" {
		add("app.name is missing")
	} else {
		checkName("app.name", c.App.Name, c.App.GetDNSName())
	}
	if c.App.Namespace != "" {
		checkName("app.namespace", c.App.Namespace, c.App.GetNamespace())
	}
	if c.App.Image == "" {
		if !c.CICD.Enabled { // the pipeline gives it with --image
			add("app.image is missing")
		}
	} else if strings.ContainsAny(c.App.Image, " \t\n\"") {
		add("app.image: %q is not an image", c.App.Image)
	}

	checkPort := func(key string, port int) {
		if port < 1 || port > 65535 {
			add("%s: %d is not between 1 and 65535", key, port)
		}
	}
	checkPort("app.port", c.App.Port)
	for key, probe := range map[string]ProbeConfig{"health.liveness": c.Health.Liveness, "health.readiness": c.Health.Readiness} {
		if probe.Port != 0 {
			checkPort(key+".port", probe.Port)
		}
		if probe.Path != "" && !strings.HasPrefix(probe.Path, "/") {
			add("%s.path: %q must start with /", key, probe.Path)
		}
		if probe.InitialDelaySeconds < 0 || probe.PeriodSeconds < 0 {
			add("%s: delays cannot be negative", key)
		}
	}

	for key, value := range map[string]string{"resources.cpu": c.Resources.CPU, "resources.memory": c.Resources.Memory} {
		if quantity, err := resource.ParseQuantity(value); err != nil || quantity.Sign() <= 0 {
			add("%s: %q is not a quantity such as 250m or 256Mi", key, value)
		}
	}
	if c.Scaling.Min < 1 {
		add("scaling.min: %d is less than 1", c.Scaling.Min)
	}
	if c.Scaling.Max < c.Scaling.Min {
		add("scaling.max (%d) is less than scaling.min (%d)", c.Scaling.Max, c.Scaling.Min)
	}
	if c.Scaling.TargetCPU < 1 {
		add("scaling.target_cpu: %d is not a percentage", c.Scaling.TargetCPU)
	}

	switch c.Service.Type {
	case "", "ClusterIP", "NodePort", "LoadBalancer":
	default:
		add("service.type: %q is not ClusterIP, NodePort or LoadBalancer", c.Service.Type)
	}
	if c.Service.ExternalPort != 0 {
		if c.Service.Type != "NodePort" {
			add("service.externalPort only works with type: NodePort")
		} else {
			checkPort("service.externalPort", c.Service.ExternalPort)
		}
	}

	for section, values := range map[string]map[string]string{"env": c.Env, "secrets": c.Secrets} {
		for key := range values {
			if len(validation.IsEnvVarName(key)) > 0 {
				add("%s: %q is not a valid variable name", section, key)
			}
		}
	}
	seen := map[string]bool{}
	for _, hostname := range c.Domains {
		if err := domains.ValidateHostname(hostname); err != nil {
			add("domains: %v", err)
		}
		if seen[hostname] {
			add("domains: %s is there twice", hostname)
		}
		seen[hostname] = true
	}

	sort.Strings(found) // maps have no order
	return found
}

func (c *Config) warnings() []string {
	var found []string
	if name := c.App.GetDNSName(); name != c.App.Name {
		found = append(found, fmt.Sprintf("app.name: Kubernetes does not accept %s, so its resources are called %s", c.App.Name, name))
	}
	if namespace := c.App.GetNamespace(); c.App.Namespace != "" && namespace != c.App.Namespace {
		found = append(found, fmt.Sprintf("app.namespace: Kubernetes does not accept %s, so the namespace is called %s", c.App.Namespace, namespace))
	}
	if c.Build != (BuildConfig{}) {
		found = append(found, "build is ignored: Shipyard does not build images yet, only app.image counts")
	}
	if len(c.Addons) > 0 {
		found = append(found, "addons is ignored: Shipyard does not install databases or other services yet")
	}
	if c.CICD.ImageTag != "" {
		found = append(found, "cicd.image_tag is ignored: use shipyard deploy --image")
	}
	if c.CICD.Namespace != "" {
		found = append(found, "cicd.namespace is ignored: use app.namespace")
	}
	return found
}
