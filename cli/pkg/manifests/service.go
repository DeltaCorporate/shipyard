package manifests

import (
	"path/filepath"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// generateService creates the service.yaml file for an application
func (g *Generator) generateService(appDir string) error {
	name, port := g.config.App.GetDNSName(), g.config.App.Port
	serviceType := corev1.ServiceType(g.config.Service.Type)
	if serviceType == "" {
		serviceType = corev1.ServiceTypeClusterIP
	}
	servicePort := corev1.ServicePort{
		Name: "http", Protocol: corev1.ProtocolTCP, Port: int32(port), TargetPort: intstr.FromInt(port),
	}
	if serviceType == corev1.ServiceTypeNodePort {
		servicePort.NodePort = int32(g.config.Service.ExternalPort)
	}
	return writeManifest(filepath.Join(appDir, "service.yaml"), &corev1.Service{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Service"},
		ObjectMeta: g.meta(name),
		Spec: corev1.ServiceSpec{
			Type:     serviceType,
			Ports:    []corev1.ServicePort{servicePort},
			Selector: map[string]string{"app": name},
		},
	})
}
