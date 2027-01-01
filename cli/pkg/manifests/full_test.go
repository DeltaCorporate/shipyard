package manifests

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

const fullDeployment = `apiVersion: apps/v1
kind: Deployment
metadata:
  annotations:
    shipyard.deployed-at: "2026-12-31T01:00:00Z"
    shipyard.image-hash: abc
    shipyard.image-tag: "2"
    shipyard.rollback-from: v0
    shipyard.version: v1
  labels:
    app: my-blog
    managed-by: shipyard
  name: my-blog
  namespace: team
spec:
  replicas: 2
  selector:
    matchLabels:
      app: my-blog
  strategy: {}
  template:
    metadata:
      annotations:
        shipyard.secrets-checksum: f1dd36bc
      labels:
        app: my-blog
    spec:
      containers:
      - env:
        - name: A
          value: "1"
        envFrom:
        - secretRef:
            name: my-blog-secrets
        image: ghcr.io/me/blog:2
        lifecycle:
          preStop:
            sleep:
              seconds: 10
        livenessProbe:
          httpGet:
            path: /up
            port: 8080
          initialDelaySeconds: 30
          periodSeconds: 10
        name: my-blog
        ports:
        - containerPort: 8080
        readinessProbe:
          initialDelaySeconds: 5
          periodSeconds: 5
          tcpSocket:
            port: 8080
        resources:
          limits:
            cpu: 250m
            memory: 256Mi
          requests:
            cpu: 250m
            memory: 256Mi
      imagePullSecrets:
      - name: my-blog-registry-secret
      terminationGracePeriodSeconds: 40
`

const fullAutoscaler = `---
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  labels:
    app: my-blog
    managed-by: shipyard
  name: my-blog-hpa
  namespace: team
spec:
  maxReplicas: 5
  metrics:
  - resource:
      name: cpu
      target:
        averageUtilization: 80
        type: Utilization
    type: Resource
  minReplicas: 2
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: my-blog
`

const fullService = `apiVersion: v1
kind: Service
metadata:
  labels:
    app: my-blog
    managed-by: shipyard
  name: my-blog
  namespace: team
spec:
  ports:
  - name: http
    nodePort: 30080
    port: 8080
    protocol: TCP
    targetPort: 8080
  selector:
    app: my-blog
  type: NodePort
`

func TestFullConfiguration(t *testing.T) {
	dir := t.TempDir()
	g := &Generator{
		imagePullSecrets: []string{"my-blog-registry-secret"},
		version: &DeploymentVersion{Version: "v1", ImageTag: "2", ImageHash: "abc", RollbackTo: "v0",
			Timestamp: time.Date(2026, 12, 31, 2, 0, 0, 0, time.FixedZone("Paris", 3600))},
		config: &Config{
			App:       AppConfig{Name: "my_blog", Image: "ghcr.io/me/blog:2", Port: 8080, Namespace: "team"},
			Resources: ResourcesConfig{CPU: "250m", Memory: "256Mi"},
			Scaling:   ScalingConfig{Min: 2, Max: 5, TargetCPU: 80},
			Health:    HealthConfig{Liveness: ProbeConfig{Path: "/up"}},
			Service:   ServiceConfig{Type: "NodePort", ExternalPort: 30080},
			Env:       map[string]string{"A": "1"},
			Secrets:   map[string]string{"TOKEN": "t"},
		},
	}
	expect := func(file, want string) {
		t.Helper()
		got, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Errorf("%s: got\n%s\nwant\n%s", file, got, want)
		}
	}
	if err := g.generateDeployment(dir); err != nil {
		t.Fatal(err)
	}
	expect("deployment.yaml", fullDeployment+fullAutoscaler)
	if err := g.generateService(dir); err != nil {
		t.Fatal(err)
	}
	expect("service.yaml", fullService)

	g.config.Scaling.Max = 2
	if err := g.generateDeployment(dir); err != nil {
		t.Fatal(err)
	}
	expect("deployment.yaml", fullDeployment)
}
