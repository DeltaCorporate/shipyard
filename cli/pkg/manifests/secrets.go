package manifests

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// appSecret holds the secrets of paas.yaml.
func (g *Generator) appSecret() *corev1.Secret {
	data := map[string][]byte{}
	for key, value := range g.config.Secrets {
		data[key] = []byte(value)
	}
	return &corev1.Secret{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
		ObjectMeta: g.meta(g.config.App.GetDNSName() + "-secrets"),
		Type:       corev1.SecretTypeOpaque,
		Data:       data,
	}
}
