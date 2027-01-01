# shipyard deploy

Deploy an application to Kubernetes using the configuration in `paas.yaml`.

## Synopsis

The deploy command reads your `paas.yaml` configuration file, generates Kubernetes manifests, and applies them to your cluster. It automatically handles versioning, registry authentication, and deployment tracking.

## Usage

```
shipyard deploy [flags]
```

## Flags

```
      --dry-run            Show what would change in the cluster, without deploying
  -f, --file string        Configuration file (default "paas.yaml")
  -h, --help               help for deploy
      --image string       Image to deploy, instead of the one in paas.yaml
      --registry strings   Saved registry to use, instead of the one of the image. "none" for no credentials
  -y, --yes                Use the registry account of this machine, without asking
```

## Registry

Shipyard reads the registry in the name of the image, and uses the credentials that you saved for it with [`shipyard registry add`](/cli/registry). Credentials for `ghcr.io/team` only open the images of this team, and win over those of `ghcr.io`.

An app that already runs without credentials keeps pulling the same image without any, even if this machine has some: use `--registry` to change that.

There is one question: when the app already pulls its image with another account than the one of this machine. Without a terminal, the app keeps its account. `--yes` takes the one of this machine.

## Dry Run

`shipyard deploy --dry-run` asks the cluster what the deploy would change, and shows the differences. It deploys nothing and adds nothing to the history.

```
Deployment web-app
@@ -41,7 +41,7 @@
-        image: myapp:v1
+        image: myapp:v2
```

The values of `secrets` are hidden. Those of `env` are not. The result leaves out the redirect to HTTPS, the cleanup of what older versions of Shipyard left, and the registry secrets that a deploy copies from the `default` namespace or removes because nothing uses them. It needs the same rights on the cluster as a deploy.

## Exit Codes

- `0`: the new version runs
- `1`: the deploy failed, for example because the new version does not start
- `2`: the configuration is not valid
- `3`: the cluster does not answer, or does not recognize the account

## CI/CD mode

With `cicd.enabled: true`, your pipeline owns the image. The first deployment uses the image in `paas.yaml`. After that, `shipyard deploy` applies the other changes and keeps the image that is running in the cluster. `--image` and `shipyard rollback` always win.

## Configuration

The deploy command requires a `paas.yaml` file in the current directory. See [Configuration Reference](/getting-started/configuration) for complete details.

## What Deploy Does

1. **Validates** `paas.yaml` configuration
2. **Generates** version identifier for deployment tracking
3. **Prepares** secrets, which go to the cluster without any file
4. **Generates** Kubernetes manifests:
   - `manifests/apps/{app-name}/deployment.yaml`
   - `manifests/apps/{app-name}/service.yaml`
5. **Updates** the ingress of the app (if domains configured)
6. **Applies** manifests to Kubernetes cluster
7. **Waits** until every replica runs the new version, 5 minutes at most
8. **Tracks** deployment in local database
9. **Reports** deployment status

## Examples

### Basic Deployment

```bash
# Create configuration
cat > paas.yaml << EOF
app:
  name: web-app
  image: nginx:latest
  port: 80
EOF

# Deploy
shipyard deploy
```

Expected output:
```
🚀 Starting deployment for web-app...
📁 Created directory: manifests/apps/web-app
📄 Generated: manifests/apps/web-app/deployment.yaml (version: v1703123456)
📄 Generated: manifests/apps/web-app/service.yaml
☸️  Applying manifests to Kubernetes cluster...
✅ Deployment successful!
   Version: v1703123456
   Image: nginx:latest
   Status: 1/1 pods running
```

### Deployment with Private Registry

```bash
# Add registry credentials first
shipyard registry add ghcr.io username token

# Create configuration with private image
cat > paas.yaml << EOF
app:
  name: private-app
  image: ghcr.io/user/private-repo:v1.0.0
  port: 3000
env:
  NODE_ENV: production
secrets:
  DATABASE_URL: postgresql://user:pass@host:5432/db
EOF

# Deploy
shipyard deploy
```

Output includes registry secret:
```
🚀 Starting deployment for private-app...
📁 Created directory: manifests/apps/private-app
📄 Generated: manifests/apps/private-app/deployment.yaml (version: v1703123500)
📄 Generated: manifests/apps/private-app/service.yaml
☸️  Applying manifests to Kubernetes cluster...
✅ Deployment successful!
```

### Deployment with Custom Domain

```bash
cat > paas.yaml << EOF
app:
  name: web-service
  image: myapp:latest
  port: 8080
domains:
  - api.example.com
  - app.example.com
EOF

shipyard deploy
```

This generates ingress configuration:
```
🌐 Generated ingress: ~/.shipyard/manifests/apps/web-app/ingress.yaml (2 domains)
```

## Generated Manifests

### Deployment Manifest

Contains:
- Pod specification with your container image
- Resource limits and requests
- Environment variables and secrets
- Liveness and readiness probes
- Horizontal Pod Autoscaler (if scaling configured)
- Registry pull secrets (if private image)

### Service Manifest

Creates a ClusterIP service exposing your application internally.

### Secrets Manifest

Base64-encoded secrets from your `paas.yaml` configuration. When one changes, the deploy restarts the app so that it reads the new value.

### Registry Secret Manifest

Docker registry authentication (generated only for private images).

## Version Tracking

Each deployment creates a version entry with:
- **Version ID** - Timestamp-based identifier (e.g., `v1703123456`)
- **Image** - Full container image with tag
- **Configuration** - Hash of your `paas.yaml` 
- **Status** - pending, success, or failed
- **Timestamp** - When deployment started

View deployment history:
```bash
shipyard releases
```

## Error Handling

### Configuration Errors

```bash
Error: failed to load paas.yaml: file not found
```
Solution: Create `paas.yaml` in current directory.

```bash
Error: invalid configuration: app.name is required
```
Solution: Add required fields to `paas.yaml`.

### Registry Errors

```bash
Error: failed to generate registry secrets: registry ghcr.io not found
```
Solution: Add registry credentials first:
```bash
shipyard registry add ghcr.io username token
```

### Kubernetes Errors

```bash
Deploy failed: failed to apply app manifests: connection refused
```
Solution: Check Kubernetes cluster connection:
```bash
kubectl cluster-info
```

### The New Version Does Not Start

```
Deploy failed: deployment failed to become ready: ImagePullBackOff: Back-off pulling image "myapp:v2"
   Pod: web-app-7d4b8c9f-xyz
   The previous version still answers. To cancel this one, run: shipyard rollback
```

`shipyard deploy` exits with code 1 when:
- the image cannot be pulled, or the container cannot be created, for a minute
- the app stopped 3 times. Its last logs are shown
- the new version is not ready after 5 minutes, for example because its readiness check fails or no server has enough memory

Kubernetes keeps trying after a failure. Deploy a fixed version, or go back to one that worked with `shipyard rollback`.

## Deployment States

| State | Description |
|-------|-------------|
| `pending` | Deployment started but not yet completed |
| `success` | Deployment completed successfully |
| `failed` | Deployment failed. It is not offered by `shipyard rollback` |

Failed deployments can be rolled back:
```bash
shipyard rollback
```

## Best Practices

### Image Tags
Use specific tags rather than `latest`:
```yaml
app:
  image: myapp:v1.2.3  # Good
  # image: myapp:latest  # Avoid
```

### Resource Limits
Always specify resource limits:
```yaml
resources:
  cpu: "100m"
  memory: "128Mi"
```

### Health Checks
Configure health check endpoints:
```yaml
health:
  liveness:
    path: /health    # Restart the container when it fails
  readiness:
    path: /ready     # Send no traffic until it works
```

### Secrets Management
Store sensitive values in secrets, not environment variables:
```yaml
env:
  NODE_ENV: production
secrets:
  DATABASE_PASSWORD: secret123
  API_KEY: abc123
```

## Integration with CI/CD

### GitHub Actions

```yaml
name: Deploy to Kubernetes
on:
  push:
    branches: [main]

jobs:
  deploy:
    runs-on: ubuntu-latest
    steps:
    - uses: actions/checkout@v4
    
    - uses: DeltaCorporate/shipyard@v0.1.2
      with:
        image: ghcr.io/${{ github.repository }}:${{ github.sha }}
        kubeconfig: ${{ secrets.KUBECONFIG }}
        # Only for a private image
        registry: ghcr.io
        registry-username: ${{ secrets.REGISTRY_USERNAME }}
        registry-password: ${{ secrets.REGISTRY_TOKEN }}
```

Use a token that lasts, with the right to read packages only. The cluster keeps it, because it pulls the image again when a pod moves to another server: `GITHUB_TOKEN` stops working at the end of the job.

| Input | |
|---|---|
| `image` | Image to deploy, instead of the one in `paas.yaml` |
| `file` | Configuration file, `paas.yaml` by default |
| `working-directory` | Directory of this file |
| `kubeconfig` | Content of the kubeconfig. Without it, the job must already have access to the cluster |
| `registry`, `registry-username`, `registry-password` | Account that pulls a private image |
| `dry-run` | `true` only shows what would change |
| `version` | Version of Shipyard. By default, the one of the action, or the latest when you use the action by commit or branch |

On a runner of your own, the registry account stays saved in `~/.shipyard` after the job, even with `dry-run`.

The history is on the machine that deploys, and GitHub deletes its machines after each job: `shipyard releases` and `shipyard rollback` do not find these versions elsewhere. To go back, run the workflow of an older commit again.

### GitLab CI

```yaml
deploy:
  image: alpine/kubectl
  before_script:
    - curl -fL https://github.com/DeltaCorporate/shipyard/releases/latest/download/shipyard-linux-amd64 -o shipyard
    - chmod +x shipyard
    - echo "$DEPLOY_TOKEN" | ./shipyard registry add $CI_REGISTRY $DEPLOY_USER --password-stdin
  script:
    - ./shipyard deploy --yes --image $CI_REGISTRY_IMAGE:$CI_COMMIT_SHORT_SHA
```