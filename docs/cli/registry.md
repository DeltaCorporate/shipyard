# shipyard registry

Manage container registry credentials for private images.

## Synopsis

The registry command allows you to add, list, remove, and manage container registry credentials. These credentials are encrypted and stored locally, then used automatically when deploying applications with private images.

## Usage

```
shipyard registry [command]
```

## Available Commands

- [`add`](#add) - Add new registry credentials
- [`list`](#list) - List configured registries  
- [`remove`](#remove) - Remove registry credentials
- [`default`](#default) - Set default registry

## add

Add credentials for a container registry.

### Usage

```
shipyard registry add [registry-url] [username] [password/token] [flags]
```

### Arguments

- `registry-url` - Registry URL (e.g., `ghcr.io`, `docker.io`, `my-registry.com:5000`)
- `username` - Registry username or identifier
- `password/token` - Password, access token, or personal access token

### Flags

```
      --default          Mark this registry as the default one in the list
      --password-stdin Read the password or token from the standard input
  -h, --help           help for add
```

Adding a registry again replaces its username and its token.

### Examples

```bash
# Add GitHub Container Registry token
shipyard registry add ghcr.io myuser ghp_token123

# Add Docker Hub credentials as default
shipyard registry add --default docker.io myuser mypassword

# Keep the token out of the shell history
echo "$TOKEN" | shipyard registry add my-registry.com:5000 user --password-stdin

# Add AWS ECR registry
shipyard registry add 123456789.dkr.ecr.us-west-2.amazonaws.com user token --type aws
```

## list

Display all configured registry credentials.

### Usage

```
shipyard registry list
```

### Example Output

```
📋 Container Registry Credentials:

Registry URL                     Username        Type      Default   Created
─────────────────────────────────────────────────────────────────────────────────
ghcr.io                         myuser          github              2024-01-15 10:30
docker.io                       dockeruser      docker    ✓         2024-01-14 15:45
my-registry.com:5000            admin           docker              2024-01-16 09:15
```

::: warning Security Note
Passwords are displayed as `***` for security. They are encrypted in the local database.
:::

## remove

Remove credentials for a container registry.

### Usage

```
shipyard registry remove [registry-url]
```

### Arguments

- `registry-url` - Registry URL to remove

### Example

```bash
shipyard registry remove ghcr.io
```

## default

Set a registry as the default for image pulls.

### Usage

```
shipyard registry default [registry-url]
```

### Arguments

- `registry-url` - Registry URL to set as default

### Example

```bash
shipyard registry default docker.io
```

## Registry Detection

Shipyard automatically detects which registry credentials to use based on your image name:

| Image Format | Detected Registry |
|--------------|-------------------|
| `nginx` | `docker.io` (Docker Hub) |
| `myuser/myapp` | `docker.io` (Docker Hub) |
| `ghcr.io/user/app` | `ghcr.io` (GitHub Container Registry) |
| `my-registry.com/app` | `my-registry.com` |
| `localhost:5000/app` | `localhost:5000` |

## Security

- **Encryption**: passwords and tokens are encrypted with AES-256-GCM and a random key, `~/.shipyard/registry.key`. Someone who has both the key and the database can read them: do not share this folder
- **Rights**: only your account can read `~/.shipyard`
- **Network**: credentials only go to your cluster, as Kubernetes secrets, during a deploy

::: warning Old project folders
The first versions wrote manifests in a `manifests/` folder of your project, with secrets in clear. `shipyard migrate` moves them to `~/.shipyard` without the secrets, then removes the folder. Check that it was never committed.
:::

::: danger Renew the tokens saved with older versions
They were encrypted with a key written in the public source code. Shipyard encrypts them again with your own key at the next deploy, but copies of the old database can still be read. Create new tokens, then run `shipyard registry remove` and `shipyard registry add`.
:::

## Supported Registries

- **Docker Hub** (`docker.io`)
- **GitHub Container Registry** (`ghcr.io`) 
- **GitLab Container Registry** (`registry.gitlab.com`)
- **AWS Elastic Container Registry** (`*.dkr.ecr.*.amazonaws.com`)
- **Azure Container Registry** (`*.azurecr.io`)
- **Google Container Registry** (`gcr.io`, `*.gcr.io`)
- **Private/Self-hosted registries**

## Troubleshooting

### Registry not found
```bash
Error: registry ghcr.io not found
```
Make sure you've added the registry first:
```bash
shipyard registry add ghcr.io username token
```

### Authentication failed
```bash
Error: failed to pull image: authentication required
```
Verify your credentials:
```bash
shipyard registry list
docker login ghcr.io  # Test credentials manually
```

### Permission denied
```bash
Error: failed to add registry: permission denied
```
Check that you have write permissions to the Shipyard data directory.

## Integration with Deployment

`shipyard deploy` reads the registry in the name of the image, and writes the credentials that you saved for it in a Kubernetes `imagePullSecret`, in the namespace of the app only. `--registry` chooses others, and `--registry none` uses none.

At each deploy, the secret gets the token saved on this machine, if it is for the same account and not older: after `shipyard registry add` with a new token, deploy each app that uses it. For another account, the deploy asks first. In a pipeline, `--yes` accepts.

You can also create a registry secret yourself in the `default` namespace. Shipyard copies it to the namespace of an app when the app, or the default service account of its namespace, refers to it. It updates its copy at each deploy. The other secrets of `default` stay there.

## Examples

### GitHub Actions Workflow

```yaml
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

### Private Registry Setup

```bash
# Add private registry
shipyard registry add my-company-registry.com builduser $BUILD_TOKEN

# Deploy app using private image
echo 'app:
  name: internal-app
  image: my-company-registry.com/team/app:latest
  port: 8080' > paas.yaml

shipyard deploy
```