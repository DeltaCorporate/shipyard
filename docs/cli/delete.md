# shipyard delete

Delete an application and clean up all associated resources.

## Usage

```bash
shipyard delete [app-name] [flags]
```

## Description

The `delete` command removes an application and cleans up all associated resources:

- **Kubernetes resources**: deployment, service, routes, secrets, ConfigMaps, HPA, in the namespace where the app runs
- **Local manifest files**: removes the app directory from `~/.shipyard/manifests/apps/`
- **Database entries**: removes app data, deployment history, metrics, and events

It does not need `kubectl`.

## Examples

### Delete current application

Delete the application defined in the current directory's `paas.yaml`:

```bash
shipyard delete
```

### Delete specific application

Delete a specific application by name:

```bash
shipyard delete hello-world
```

### Delete all applications

Delete all applications managed by Shipyard:

```bash
shipyard delete --all
```

### Force deletion without confirmation

Skip the interactive confirmation prompt:

```bash
shipyard delete --force
shipyard delete hello-world --yes
```

## Flags

| Flag | Description |
|------|-------------|
| `--all` | Delete all applications |
| `--force` | Force deletion without confirmation |
| `--yes` | Automatically confirm deletion |
| `--forget` | Only drop local files and history, without looking at the cluster |
| `-h, --help` | Help for delete command |

## Interactive Confirmation

By default, `shipyard delete` will prompt for confirmation before deleting:

```bash
$ shipyard delete hello-world
⚠️  This will permanently delete the application 'hello-world' and all its resources:
   - Kubernetes deployment, service, routes and secrets in namespace 'hello-world'
   - Local manifest files
   - Database entries and deployment history

Are you sure you want to continue? [y/N]: 
```

## What Gets Deleted

### Kubernetes Resources

The following Kubernetes resources are removed:

- **Deployment**: The main application deployment
- **Service**: Load balancer and service discovery
- **Secrets**: Application secrets and registry credentials
- **ConfigMaps**: Configuration data
- **Ingress**: HTTP/HTTPS routing rules of the app. The rules of other apps on the same domain stay
- **HorizontalPodAutoscaler**: Auto-scaling configuration
- **Namespace**: only when it has the name of the app, was created by Shipyard, and holds nothing else. A volume, a database, another app, a job, a Secret, a ConfigMap, a service account, a role or a network policy that you added keeps it. Custom resources are not checked. A namespace chosen with `app.namespace` is never deleted

### Local Files

- **Manifest directory**: `~/.shipyard/manifests/apps/[app-name]/` and all contents
- **Generated YAML files**: deployment.yaml, service.yaml, secrets.yaml, etc.

### Database Data

- **Application record**: Main app entry
- **Deployment history**: All past deployments and versions
- **Metrics data**: CPU, memory, and custom metrics
- **Health checks**: Health monitoring data
- **Events**: Application events and logs
- **Domain associations**: Connected domains and routing

## Safety Features

### Transaction Safety

Database deletions use transactions to ensure atomicity:
- If any part of the deletion fails, the entire operation is rolled back
- Prevents partial deletions that could leave the system in an inconsistent state

### Nothing Is Forgotten

- Resources that are already gone are skipped
- If the cluster cannot be cleaned up, the command stops with exit code 1 and keeps the local files and history: run it again once the problem is solved
- With `--all`, the other apps are still deleted, and the exit code is 1 if one failed

### Namespaces

Without a name, the app is deleted from the namespace of `paas.yaml`. With a name, from the namespace of its last deployment made on this machine. If it does not run there but somewhere else, it may be the app of someone else: the command stops and asks you to choose:

```bash
SHIPYARD_NAMESPACE=staging shipyard delete hello-world
```

If this machine also deployed the app to another namespace where it still runs, its local files and history stay.

### Wrong Cluster

If the cluster has nothing of an app that you deployed, the command fails and keeps the local files and history: you may be connected to another cluster. When the app really no longer exists:

```bash
shipyard delete hello-world --forget
```

### Confirmation Prompts

- Interactive confirmation by default
- Clear explanation of what will be deleted
- Support for automated environments with `--force` and `--yes` flags

## Error Handling

Common scenarios and how they're handled:

### Application Not Found

```bash
$ shipyard delete nonexistent-app
❌ Deletion failed: app not found in the cluster: nonexistent-app
```

### Kubernetes Access Issues

```bash
$ shipyard delete hello-world --yes
❌ Deletion failed: failed to look for app hello-world: connection refused
```

The app is still known locally: run the command again when the cluster answers.

## Use Cases

### Development Cleanup

Quickly remove test applications during development:

```bash
# Clean up after testing
shipyard delete test-app --yes

# Remove all test deployments
shipyard delete --all --force
```

### Environment Reset

Clean slate for staging environments:

```bash
# Remove all applications
shipyard delete --all

# Verify cleanup
shipyard status
```

## Related Commands

- [`shipyard deploy`](deploy.md) - Deploy applications
- [`shipyard status`](status.md) - View application status
- [`shipyard rollback`](rollback.md) - Rollback to previous version
- [`shipyard releases`](releases.md) - View deployment history