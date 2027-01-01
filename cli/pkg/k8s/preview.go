package k8s

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pmezard/go-difflib/difflib"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

// preview collects what an apply would change.
type preview struct {
	diff       strings.Builder
	secretKeys map[string]bool // the variables that are or become secret
}

// dryRun makes the cluster check a change, and complete it, without keeping it.
func (c *Client) dryRun() []string {
	if c.preview == nil {
		return nil
	}
	return []string{metav1.DryRunAll}
}

// Preview returns the differences between the cluster and the manifests of an app, that the
// generator wrote to dir. The redirect to HTTPS, and the registry secrets that a deploy copies from
// the default namespace or cleans up, are not in it.
func (c *Client) Preview(dir, appName, name, namespace string, secrets []byte) (string, error) {
	scoped := c.InNamespace(namespace)
	scoped.preview = &preview{secretKeys: map[string]bool{}}
	namespaceFile := filepath.Join(dir, "shared", "namespace-"+namespace+".yaml")
	if _, err := os.Stat(namespaceFile); err == nil {
		if err := scoped.applyManifest(namespaceFile); err != nil {
			return "", err
		}
	}
	if err := scoped.applyYAML(secrets); err != nil {
		return "", err
	}
	appDir := filepath.Join(dir, "apps", appName)
	for _, file := range []string{"service.yaml", "deployment.yaml", "ingress.yaml"} {
		err := scoped.applyManifest(filepath.Join(appDir, file))
		if err != nil && !(file == "ingress.yaml" && errors.Is(err, os.ErrNotExist)) {
			return "", err
		}
	}
	if _, err := os.Stat(filepath.Join(appDir, RemovedIngressFile)); err == nil {
		ingresses, err := scoped.listApp(ingressResource, name)
		if err != nil {
			return "", err
		}
		for i := range ingresses {
			if err := scoped.preview.add(&ingresses[i], nil); err != nil {
				return "", err
			}
		}
	}
	return scoped.preview.diff.String(), nil
}

// add compares an object before and after the apply. nil means that it does not exist.
func (p *preview) add(before, after *unstructured.Unstructured) error {
	object := after
	if object == nil {
		object = before
	}
	p.hideSecrets(&before, &after)
	old, err := comparable(before)
	if err != nil {
		return err
	}
	new, err := comparable(after)
	if err != nil {
		return err
	}
	if old == new {
		return nil
	}
	title := object.GetKind() + " " + object.GetName()
	switch {
	case before == nil:
		title += " (new)"
	case after == nil:
		title += " (removed)"
	}
	diff, err := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
		A: lines(old), B: lines(new), Context: 3,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(&p.diff, "%s\n%s\n", title, diff)
	return nil
}

func lines(text string) []string {
	split := strings.SplitAfter(text, "\n")
	return split[:len(split)-1] // after the last line break
}

// bookkeeping changes at each deploy, or belongs to the cluster.
var bookkeeping = []string{
	"shipyard.version", "shipyard.image-tag", "shipyard.image-hash", "shipyard.deployed-at", "shipyard.rollback-from",
	SavedAtAnnotation, revisionAnnotation, "kubectl.kubernetes.io/last-applied-configuration",
}

// comparable writes an object without what the user did not decide.
func comparable(object *unstructured.Unstructured) (string, error) {
	if object == nil {
		return "", nil
	}
	object = object.DeepCopy()
	delete(object.Object, "status")
	for _, field := range []string{"managedFields", "resourceVersion", "uid", "generation", "creationTimestamp", "selfLink"} {
		unstructured.RemoveNestedField(object.Object, "metadata", field)
	}
	annotations := object.GetAnnotations()
	for _, key := range bookkeeping {
		delete(annotations, key)
	}
	if len(annotations) == 0 {
		annotations = nil
	}
	object.SetAnnotations(annotations)
	data, err := yaml.Marshal(object.Object)
	return string(data), err
}

// hideSecrets replaces the values of a Secret, and only tells which ones change.
func (p *preview) hideSecrets(before, after **unstructured.Unstructured) {
	values := func(object *unstructured.Unstructured) map[string]interface{} {
		if object == nil || object.GetKind() != "Secret" {
			return nil
		}
		data, _, _ := unstructured.NestedMap(object.Object, "data")
		return data
	}
	old, new := values(*before), values(*after)
	hide := func(object **unstructured.Unstructured, own, other map[string]interface{}, changed string) {
		if own == nil {
			return
		}
		hidden := map[string]interface{}{}
		for key, value := range own {
			hidden[key] = "(hidden)"
			if otherValue, found := other[key]; found && otherValue != value {
				hidden[key] = changed
			}
		}
		copied := (*object).DeepCopy()
		copied.Object["data"] = hidden
		*object = copied
	}
	for _, data := range []map[string]interface{}{old, new} {
		for key := range data {
			p.secretKeys[key] = true
		}
	}
	hide(before, old, new, "(hidden, current value)")
	hide(after, new, old, "(hidden, new value)")
	p.hideInDeployment(before, after)
}

// hideInDeployment hides the variables that move between env and secrets, and the checksum of the
// secrets: it would confirm a guess.
func (p *preview) hideInDeployment(before, after **unstructured.Unstructured) {
	checksum := []string{"spec", "template", "metadata", "annotations", "shipyard.secrets-checksum"}
	sums := [2]string{}
	objects := [2]**unstructured.Unstructured{before, after}
	for i, object := range objects {
		if *object == nil || (*object).GetKind() != "Deployment" {
			continue
		}
		copied := (*object).DeepCopy()
		*object = copied
		sums[i], _, _ = unstructured.NestedString(copied.Object, checksum...)
		containers, _, _ := unstructured.NestedSlice(copied.Object, "spec", "template", "spec", "containers")
		for _, item := range containers {
			container, _ := item.(map[string]interface{})
			variables, _ := container["env"].([]interface{})
			for _, item := range variables {
				variable, _ := item.(map[string]interface{})
				if name, _ := variable["name"].(string); p.secretKeys[name] && variable["value"] != nil {
					variable["value"] = "(hidden)"
				}
			}
		}
		if len(containers) > 0 {
			_ = unstructured.SetNestedSlice(copied.Object, containers, "spec", "template", "spec", "containers")
		}
	}
	for i, text := range []string{"(hidden, current value)", "(hidden, new value)"} {
		if sums[i] == "" {
			continue
		}
		if sums[0] == sums[1] {
			text = "(hidden)"
		}
		_ = unstructured.SetNestedField((*objects[i]).Object, text, checksum...)
	}
}
