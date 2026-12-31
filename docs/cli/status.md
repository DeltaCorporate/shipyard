# shipyard status

Show the current status of deployed applications.

## Synopsis

Displays the applications deployed by Shipyard in every namespace. Set `SHIPYARD_NAMESPACE` to look at a single one.

## Usage

```
shipyard status [flags]
```

## Flags

```
  -h, --help   help for status
```

## Example Output

```
📊 Application Status:
APP                      NAMESPACE                STATUS     REPLICAS   AGE
api-service              team-a                   Updating   1/2        24h0m0s
web-app                  web-app                  Running    3/3        48h0m0s
```

- **Running** - every replica is ready and up to date
- **Updating** - some replicas are not ready, or still run the previous version
- **Down** - no replica is ready
- **Stopped** - scaled to zero

## Examples

### Basic Status Check

```bash
shipyard status
```

### Monitor Deployment Status

```bash
# Check status after deployment
shipyard deploy
shipyard status

# Verify all pods are running
kubectl get pods -l managed-by=shipyard
```

## Integration with Other Commands

Status is commonly used with other Shipyard commands:

```bash
# Deploy and check status
shipyard deploy && shipyard status

# Check status before rollback
shipyard status
shipyard rollback

# Monitor logs for failing pods
shipyard status
shipyard logs failing-app
```

## Troubleshooting

### No Applications Found

```
📊 Application Status:
No applications deployed
```

This means no Shipyard-managed applications are deployed. Deploy an app first:

```bash
shipyard deploy
```

### Pods Not Ready

```
APP                      NAMESPACE                STATUS     REPLICAS   AGE
web-app                  web-app                  Down       0/3        0s
```

Common causes:
- Insufficient cluster resources
- Image pull errors
- Configuration issues

Check pod details:
```bash
kubectl describe pods -n web-app -l app=web-app
shipyard logs web-app
```

### Connection Issues

```
Error: failed to create k8s client: connection refused
```

Verify Kubernetes cluster connection:
```bash
kubectl cluster-info
kubectl get nodes
```