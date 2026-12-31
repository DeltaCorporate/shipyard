package manifests

import (
	"bytes"
	"fmt"
	"os"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/yaml"
)

// meta describes a resource of the app.
func (g *Generator) meta(name string) metav1.ObjectMeta {
	return metav1.ObjectMeta{
		Name:      name,
		Namespace: g.config.App.GetNamespace(),
		Labels:    map[string]string{"app": g.config.App.GetDNSName(), "managed-by": "shipyard"},
	}
}

// encodeManifest encodes Kubernetes objects in YAML. Encoding real objects, instead of filling a
// text template, keeps any value intact: quotes, line breaks, or "---".
func encodeManifest(objects ...runtime.Object) ([]byte, error) {
	var out bytes.Buffer
	for i, object := range objects {
		content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(object)
		if err != nil {
			return nil, fmt.Errorf("failed to encode manifest: %w", err)
		}
		// Go writes these empty fields, which belong to the cluster
		delete(content, "status")
		unstructured.RemoveNestedField(content, "metadata", "creationTimestamp")
		unstructured.RemoveNestedField(content, "spec", "template", "metadata", "creationTimestamp")
		data, err := yaml.Marshal(content)
		if err != nil {
			return nil, fmt.Errorf("failed to encode manifest: %w", err)
		}
		if i > 0 {
			out.WriteString("---\n")
		}
		out.Write(data)
	}
	return out.Bytes(), nil
}

func writeManifest(file string, objects ...runtime.Object) error {
	data, err := encodeManifest(objects...)
	if err != nil {
		return err
	}
	if err := os.WriteFile(file, data, 0600); err != nil {
		return fmt.Errorf("failed to write %s: %w", file, err)
	}
	return nil
}
