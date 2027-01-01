# 🚀 Shipyard - Kubernetes PaaS made simple

Shipyard is a modern Platform-as-a-Service (PaaS) built on top of Kubernetes, designed to simplify application deployment and management.

## ✨ Features

- **🚀 One-command installation** with k3s and SSL certificates
- **📦 Interactive CLI** for registries, domains, and rollback management  
- **🎯 Simple deployment** from Docker images or Git repositories
- **🌐 Automatic ingress** and SSL certificate management with Let's Encrypt
- **📊 Built-in monitoring** and logging
- **🔄 Easy rollbacks** with deployment history
- **⚙️ Flexible service types** (ClusterIP, NodePort) 
- **🎨 Web Dashboard** for application management with real-time metrics
- **📡 REST API** for integration and automation

## 🚀 Quick Start

### Development Setup

Use the Makefile to quickly start the development environment:

```bash
# Start both API and Web app
make dev

# In another terminal, view API logs
make api-logs

# Stop everything
make dev-stop
```

**Available Commands:**
```bash
make help              # Show all available commands

# Development
make dev               # Start API + Web (development mode)
make dev-stop          # Stop all servers

# API
make api-start         # Start API server
make api-stop          # Stop API server
make api-logs          # View API logs
make api-restart       # Restart API

# Web App
make web-dev           # Start web dev server
make web-build         # Build for production

# CLI & Testing
make build             # Build CLI
make test              # Run tests
make lint              # Run linter
```

## 🎯 Usage

### Installation

#### One-line installation (with k3s + SSL):
```bash
curl -sSL https://github.com/DeltaCorporate/shipyard/releases/latest/download/install.sh | bash
```
*The installer will prompt for your email to configure SSL certificates.*

#### Install without k3s:
```bash
curl -sSL https://github.com/DeltaCorporate/shipyard/releases/latest/download/install.sh | INSTALL_K3S=false bash
```

#### Windows PowerShell:
```powershell
Invoke-WebRequest -Uri "https://github.com/DeltaCorporate/shipyard/releases/latest/download/install.ps1" -OutFile "install.ps1"; .\install.ps1
```

### Your first deployment

1. **Create your app directory:**
```bash
mkdir my-app && cd my-app
```

2. **Create a paas.yaml:**
```yaml
app:
  name: my-app            # Also used as namespace
  image: nginx:latest
  port: 80
  # namespace: custom-ns  # Optional: overrides app name

service:
  type: ClusterIP

resources:
  cpu: 100m
  memory: 128Mi

scaling:
  min: 1
  max: 3
  target_cpu: 70

domains:
  - my-app.example.com
```

3. **Deploy:**
```bash
shipyard deploy
```

## 📖 Documentation

### Interactive CLI Commands

Shipyard provides interactive modes for easier management:

#### Registry Management
```bash
shipyard registry
```
- Add/remove Docker registries
- Set default registry
- Simplified configuration (URL, username, token only)

#### Domain Management  
```bash
shipyard domain
```
- Add/remove domains
- Automatic SSL certificate generation
- Real-time DNS verification

#### Rollback Management
```bash
shipyard rollback  
```
- Interactive deployment history
- One-click rollback to any successful deployment
- Deployment status tracking

### Service Configuration

Shipyard supports both internal and external service exposure:

#### ClusterIP (Internal only)
```yaml
service:
  type: ClusterIP
```

#### NodePort (External access)
```yaml
service:
  type: NodePort
  externalPort: 30080  # Port 30000-32767
```

### Web Interface

Generate `paas.yaml` files with a user-friendly web interface:

```bash
cd webapp
npm install
npm run dev
```

Features:
- 🎨 **Visual configuration** of all paas.yaml options
- ⚡ **Real-time YAML preview** 
- 🌐 **Service type selection** (ClusterIP vs NodePort)
- 📧 **Environment variable management**
- 🔧 **Resource and scaling configuration**
- 📋 **Copy/download generated YAML**

## 🛠️ CLI Reference

### Core Commands

| Command | Description |
|---------|-------------|
| `shipyard deploy` | Deploy application from paas.yaml |
| `shipyard status` | Show application status |
| `shipyard logs <app>` | View application logs |
| `shipyard delete <app>` | Delete application |

### Interactive Commands

| Command | Description |
|---------|-------------|
| `shipyard registry` | Manage Docker registries interactively |
| `shipyard domain` | Manage domains and SSL certificates |
| `shipyard rollback` | Interactive rollback to previous deployments |

### Configuration

| Command | Description |
|---------|-------------|
| `shipyard init` | Initialize new application |
| `shipyard config` | Show current configuration |

## 📋 paas.yaml Reference

Complete configuration example:

```yaml
app:
  name: my-app          # Also used as namespace
  image: ghcr.io/user/my-app:latest
  port: 3000
  # namespace: production  # Optional: overrides app name

service:
  type: NodePort        # ClusterIP or NodePort
  externalPort: 30080   # Required for NodePort

cicd:
  enabled: true         # Enable CI/CD mode

resources:
  cpu: 500m
  memory: 512Mi

scaling:
  min: 2
  max: 10
  target_cpu: 70

env:
  NODE_ENV: production
  API_URL: https://api.example.com

domains:
  - my-app.example.com
  - api.my-app.example.com

health:
  liveness:
    path: /health
  readiness:
    path: /ready
```

## 🔧 Installation Details

### What gets installed:

1. **Shipyard CLI** - Main management tool
2. **k3s Kubernetes** - Lightweight Kubernetes distribution  
3. **Traefik Ingress** - Load balancer and reverse proxy
4. **cert-manager** - Automatic SSL certificate management
5. **Let's Encrypt ClusterIssuer** - Free SSL certificates

### Requirements:

- **Linux/macOS**: Docker (for k3d on macOS)
- **Windows**: Docker Desktop
- **Ports**: 80, 443 (HTTP/HTTPS)
- **Email**: For SSL certificate registration

## 🐛 Troubleshooting

### Common Issues

**SSL certificates not working:**
```bash
# Check certificate status
kubectl get certificate

# Reconfigure Let's Encrypt email
kubectl apply -f - <<EOF
apiVersion: cert-manager.io/v1
kind: ClusterIssuer
metadata:
  name: letsencrypt-prod
spec:
  acme:
    server: https://acme-v02.api.letsencrypt.org/directory
    email: your-email@example.com
    privateKeySecretRef:
      name: letsencrypt-prod
    solvers:
    - http01:
        ingress:
          class: traefik
EOF
```

**App not accessible:**
```bash
# Check application status  
shipyard status

# Check ingress
kubectl get ingress

# Check service
kubectl get svc
```

**Port issues:**
Make sure your `paas.yaml` port matches your application's exposed port, not the service port.

## 🔄 CI/CD Integration

Shipyard supports seamless CI/CD integration with automatic image updates:

### Configuration

Add the `cicd` section to your `paas.yaml`:

```yaml
app:
  name: my-api                       # Also used as namespace
  image: ghcr.io/user/my-api:v1.0.0  # Initial image for first deployment
  port: 3000
  # namespace: production            # Optional: overrides app name

cicd:
  enabled: true                      # Enable CI/CD mode

# ... rest of your config
```

### How it works

1. **First deployment**: Shipyard deploys with your specified image (`ghcr.io/user/my-api:v1.0.0`)
2. **CI/CD updates**: Your pipeline deploys each new image with `shipyard deploy --image`
3. **Next deployments**: `shipyard deploy` applies every other change in `paas.yaml` and keeps the image that is running

To choose the image yourself, use `shipyard deploy --image ghcr.io/user/my-api:v1.2.0` or `shipyard rollback`.

### CI/CD Pipeline Example

```yaml
# GitHub Actions
- uses: DeltaCorporate/shipyard@v0.1.2
  with:
    image: ghcr.io/${{ github.repository }}:${{ github.sha }}
    kubeconfig: ${{ secrets.KUBECONFIG }}
    # Only for a private image
    registry: ghcr.io
    registry-username: ${{ secrets.REGISTRY_USERNAME }}
    registry-password: ${{ secrets.REGISTRY_TOKEN }}
```

It applies `paas.yaml` with this image, waits until the new version runs, and fails if it does not. See [deploy](docs/cli/deploy.md#integration-with-ci-cd) for the other options.

### Namespaces

Shipyard automatically manages namespaces:

- **Default behavior**: Uses app name as namespace (e.g., `name: my-api` → namespace `my-api`)
- **Override option**: Set `namespace: custom-name` to use a different namespace  
- **Automatic creation**: Namespace is created automatically if it doesn't exist
- **Isolation**: Each app gets its own namespace for better isolation

### Benefits

- ✅ **Separation of concerns**: Shipyard handles infrastructure, CI/CD handles updates
- ✅ **No conflicts**: CI/CD doesn't interfere with Shipyard manifests
- ✅ **One step**: The image and the rest of `paas.yaml` go online together
- ✅ **No accidental downgrade**: Changing a setting never brings an old image back
- ✅ **Namespace isolation**: Each app in its own namespace by default

## 🤝 Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md).

## 📄 License

Shipyard is free to use, and its source code is available under the **MIT License with the Commons Clause**. See the [LICENSE](LICENSE) file for the full terms.

In short:

- ✅ Use it for free, including inside a company
- ✅ Modify it and share it for free
- ✅ Run your own paid product on it, such as an online shop or a SaaS app, when customers pay for that product and not for Shipyard
- ❌ Sell Shipyard, or a modified copy whose value still comes mainly from Shipyard
- ❌ Charge for a hosted Shipyard, or for consulting or support whose value comes mainly from Shipyard

This summary is only a guide: the LICENSE file is what applies. Because selling is restricted, Shipyard is "source available" rather than "open source" as defined by the Open Source Initiative.

## 🔗 Links

- [Documentation](https://deltacorporate.github.io/shipyard/)
- [GitHub Repository](https://github.com/DeltaCorporate/shipyard)
- [Issues & Bug Reports](https://github.com/DeltaCorporate/shipyard/issues)
- [Releases](https://github.com/DeltaCorporate/shipyard/releases)