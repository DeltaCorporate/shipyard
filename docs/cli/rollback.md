# shipyard rollback

Rollback to a previous deployment version.

## Synopsis

Restore your application to a previous deployment version. This command can rollback to the latest successful deployment or to a specific version.

## Usage

```
shipyard rollback [version|image-tag] [flags]
```

## Arguments

- `version|image-tag` (optional) - Version or image tag to go back to. Without it, Shipyard lists the deployments that worked and asks which one.

## Flags

```
  -f, --file string   Configuration file (default "paas.yaml")
  -h, --help          help for rollback
      --previous      Rollback to the last deployment that worked before the latest one, without questions
```

## What Comes Back

A rollback restores the whole configuration of the version: environment variables, resources, scaling, health checks, service, domains and registries. It also restores the exact image. Shipyard saves its digest at each deployment, so you get the same image even if a tag such as `latest` moved since then.

The domains are those that the app had then, including those of `shipyard domain add`. The registries are saved without their password: this machine must still have the credentials of the registry, or the rollback stops before it changes anything. If it has another account for it, the rollback uses that one and says so. A domain that belongs to another app now stays there. For versions deployed before v0.1.1, Shipyard does not know them. The app then keeps its current registries and, if the `paas.yaml` of the version had no `domains`, its current domains.

Some things do not come back:

- **Secrets** are those of the current `paas.yaml`, because Shipyard does not keep them in its history
- **The namespace** stays the current one
- **Data**, such as the content of a database

`paas.yaml` does not change either. Correct it before the next `shipyard deploy`, which applies it again.

Sometimes Shipyard does not know the digest: for versions deployed before v0.1.1, for images imported into the cluster by hand, and for images that the server already had from another registry. The rollback then uses the tag, and says so.

## Examples

### Rollback to the Previous Version

```bash
shipyard rollback --previous
```

Output:
```
🔄 Starting rollback...
🎯 Rolling back to:
   Version: v1703120000000
   Image: myapp:v1.2.0
   Deployed: 2024-01-15 14:30:00
📦 Generating rollback manifests...
☸️  Applying rollback to Kubernetes cluster...
✅ Rollback successful!
   Rolled back from current to v1703120000000 (v1.2.0)
   New deployment version: v1703123456000
💡 paas.yaml did not change: correct it before the next deploy, which applies it again.
```

### Rollback to Specific Version

```bash
# Rollback to specific version ID
shipyard rollback v1703120000

# Rollback to specific image tag
shipyard rollback v1.2.0
```

### View Available Versions

```bash
# List deployment history first
shipyard releases

# Then rollback to chosen version
shipyard rollback v1703118000
```

## Rollback Tracking

Each rollback creates a new deployment entry:

```bash
shipyard releases
```

Output shows rollback entries:
```
🕐 Deployment History for web-app:

VERSION        IMAGE           STATUS    DEPLOYED             ROLLBACK
v1703123456    myapp:v1.2.0    success   2024-01-15 15:45:00  ← to v1703120000
v1703122000    myapp:v1.3.0    failed    2024-01-15 15:30:00
v1703120000    myapp:v1.2.0    success   2024-01-15 14:30:00
v1703118000    myapp:v1.1.0    success   2024-01-15 13:15:00
```

## Safety Features

### Target Selection

`--previous` and the list only offer deployments that worked. Run `--previous` twice, and you are back to where you were. If a rollback fails, running it again tries the same version again.

After a deploy that failed, `--previous` applies again the last version that worked. If that version still runs, nothing changes for your users.

If someone deployed the app from another machine since your last deploy, `--previous` stops: this machine does not know what came before.

In CI/CD mode, Shipyard only knows the images that it deployed itself. If your pipeline changes the image with `kubectl`, `--previous` can restore an older one: use your pipeline to go back instead.

In a script, where nobody can answer, `shipyard rollback` alone is an error.

### Configuration Validation

Before it changes anything, a rollback checks that the version exists and that its configuration is still valid.

### Graceful Failure

If rollback fails:
- Original deployment remains active
- Rollback is marked as "failed" in history
- Detailed error message provided

## Use Cases

### Failed Deployment Recovery

```bash
# Deploy new version
shipyard deploy

# Check if it's working
shipyard status
shipyard logs web-app

# If broken, rollback immediately
shipyard rollback --previous
```

### Planned Rollback

```bash
# List available versions
shipyard releases

# Choose stable version for rollback
shipyard rollback v1703118000

# Verify rollback worked
shipyard status
```

### Emergency Rollback

```bash
# Quick rollback during incident
shipyard rollback --previous

# Monitor the rollback
shipyard logs web-app --follow
```

## Integration with CI/CD

### GitHub Actions

```yaml
- name: Deploy with rollback on failure
  run: |
    if ! shipyard deploy; then
      echo "Deployment failed, rolling back..."
      shipyard rollback --previous
      exit 1
    fi
```

### Rollback Script

```bash
#!/bin/bash
# safe-deploy.sh

echo "Deploying..."
if shipyard deploy; then
  echo "✅ Deployment successful"
  
  # Wait and check health
  sleep 30
  if ! curl -f https://app.example.com/health; then
    echo "❌ Health check failed, rolling back"
    shipyard rollback --previous
    exit 1
  fi
else
  echo "❌ Deployment failed, rolling back"
  shipyard rollback --previous
  exit 1
fi
```

## Troubleshooting

### No Successful Deployments

```
Error: no deployment worked before the latest one
```

This means all previous deployments failed. Check deployment history:
```bash
shipyard releases
```

Manual recovery may be needed.

### Version Not Found

```
Error: failed to find version v1703120000
```

Check available versions:
```bash
shipyard releases
```

Use a valid version ID.

### Rollback Failed

```
Error: failed to apply rollback manifests
```

Common causes:
- Kubernetes connection issues
- Resource constraints
- Image no longer available

Check cluster status:
```bash
shipyard status
kubectl get events
```

### Image Pull Errors

```
Error: failed to pull image myapp:v1.2.0
```

The target image may no longer exist in the registry. Choose a different version:
```bash
shipyard releases
shipyard rollback v1703118000  # Try older version
```

## Best Practices

1. **Test Before Rollback** - Check deployment history first
2. **Monitor After Rollback** - Verify the rollback worked
3. **Document Rollbacks** - Note why rollback was needed
4. **Keep Images Available** - Don't delete old container images
5. **Use Health Checks** - Implement proper health endpoints for validation