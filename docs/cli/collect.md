# shipyard collect

Collecte les métriques et les health checks depuis vos applications Kubernetes déployées.

## Description

La commande `collect` permet de collecter des métriques (CPU, mémoire, pods) et des résultats de health checks HTTP depuis le cluster Kubernetes. Les données sont stockées dans la base de données SQLite locale pour consultation ultérieure via les commandes `metrics`, `health` et `monitor`.

Cette commande peut s'exécuter en mode ponctuel (une seule collecte) ou en mode daemon (collecte continue en arrière-plan).

## Usage

```bash
# Collecte unique pour toutes les applications
shipyard collect

# Collecte unique pour une application spécifique
shipyard collect <app-name>

# Mode daemon avec intervalle par défaut (15 secondes)
shipyard collect daemon

# Mode daemon avec intervalle personnalisé
shipyard collect daemon --interval <duration>

# Mode daemon pour applications spécifiques
shipyard collect daemon --apps <app1>,<app2>
```

## Options

### Collecte ponctuelle

Aucune option spécifique. Accepte un nom d'application en argument optionnel.

### Mode daemon

| Option | Raccourci | Description | Défaut |
|--------|-----------|-------------|--------|
| `--interval` | `-i` | Intervalle de collecte | `15s` |
| `--apps` | `-a` | Applications à monitorer (séparées par virgules) | Toutes |

## Exemples

### Collecte ponctuelle

```bash
# Collecter les métriques de toutes les applications
shipyard collect

# Collecter uniquement pour "web-app"
shipyard collect web-app
```

**Output** :
```
📊 Collecting metrics...
✅ Successfully collected metrics for 3 app(s) in 234ms
  web-app              CPU: 45.2%  Memory: 256MB  Pods: 3  🟢 Healthy
  api-service          CPU: 67.8%  Memory: 512MB  Pods: 2  🟡 Degraded
  worker               CPU: 23.1%  Memory: 128MB  Pods: 1  🟢 Healthy

💡 Tip: Use 'shipyard metrics' to view detailed metrics
```

### Mode Daemon

```bash
# Démarrer le daemon avec l'intervalle par défaut
shipyard collect daemon

# Collecter toutes les 30 secondes
shipyard collect daemon --interval 30s

# Collecter toutes les minutes
shipyard collect daemon --interval 1m

# Monitorer uniquement certaines applications
shipyard collect daemon --apps web-app,api-service

# Intervalle personnalisé avec filtrage
shipyard collect daemon --interval 45s --apps production-api
```

**Output daemon** :
```
🚀 Starting Shipyard Metrics Collector Daemon
   Interval: 30s
   Monitoring: All applications
   Press Ctrl+C to stop

[14:23:15] ✅ Collection #0: 5 apps, 287ms
[14:23:45] ✅ Collection #1: 5 apps, 245ms
[14:24:15] ✅ Collection #2: 5 apps, 267ms | ⚠️  2 alerts
[14:24:45] ✅ Collection #3: 5 apps, 234ms | ⚠️  3 alerts
^C
📡 Received signal interrupt, shutting down gracefully...
👋 Daemon stopped
```

## Données collectées

### Métriques Kubernetes

Le collecteur récupère les métriques depuis le metrics-server Kubernetes :

- **CPU** : Utilisation CPU par pod (millicores → pourcentage)
- **Mémoire** : Utilisation mémoire par pod (bytes → MB)
- **Pods** : Nombre de pods actifs et prêts
- **Replicas** : Nombre de réplicas désirées vs disponibles

### Health Checks HTTP

Pour chaque application, le collecteur effectue un health check HTTP :

- **Endpoint** : Par défaut `/health` (configurable dans `paas.yaml`)
- **Méthode** : GET
- **Status** : healthy, unhealthy, timeout, error
- **Response time** : Temps de réponse en millisecondes
- **Status code** : Code HTTP retourné

### Alertes

Le collecteur évalue automatiquement les seuils d'alertes :

- **CPU élevé** : Alerte si CPU > 80% (warning) ou > 96% (critical)
- **Mémoire élevée** : Alerte si Memory > 85%
- **Health check failed** : Alerte si status code ≠ 2xx

## Stockage des données

Toutes les données sont stockées dans la base SQLite locale :

```bash
~/.shipyard/shipyard.db
```

### Rétention automatique

Les données sont automatiquement supprimées après **7 jours** via des triggers SQLite. Aucune maintenance manuelle n'est nécessaire.

### Tables utilisées

- `metrics` : Métriques CPU, mémoire, pods
- `health_checks` : Résultats des health checks
- `alerts` : Alertes actives et résolues
- `monitoring_config` : Configuration par application

## Déploiement en production

### Option 1: Systemd (Linux)

Créer `/etc/systemd/system/shipyard-collector.service` :

```ini
[Unit]
Description=Shipyard Metrics Collector
After=network.target

[Service]
Type=simple
User=shipyard
ExecStart=/usr/local/bin/shipyard collect daemon --interval 30s
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
```

Activer :
```bash
sudo systemctl enable shipyard-collector
sudo systemctl start shipyard-collector
sudo systemctl status shipyard-collector
```

### Option 2: Kubernetes Deployment

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: shipyard-collector
spec:
  replicas: 1
  template:
    spec:
      containers:
      - name: collector
        image: shipyard/cli:latest
        command: ["shipyard", "collect", "daemon", "--interval", "30s"]
        resources:
          requests:
            memory: "64Mi"
            cpu: "100m"
```

### Option 3: Docker Compose

```yaml
services:
  shipyard-collector:
    image: shipyard/cli:latest
    command: collect daemon --interval 30s
    restart: unless-stopped
    volumes:
      - ~/.kube/config:/root/.kube/config:ro
```

### Option 4: Cron

```bash
# Éditer crontab
crontab -e

# Collecte toutes les minutes
* * * * * /usr/local/bin/shipyard collect >> /var/log/shipyard-collect.log 2>&1
```

## Configuration

### Seuils d'alertes

Par défaut (définis dans le collecteur) :

```go
CPUThreshold:           80.0%
MemoryThreshold:        85.0%
ErrorRateThreshold:     5.0%
ResponseTimeThreshold:  1000ms
HealthCheckInterval:    30s
```

### Configuration par application

Dans votre `paas.yaml`, vous pouvez configurer le monitoring :

```yaml
app:
  name: my-app
  image: myapp:latest
  port: 3000

monitoring:
  enabled: true
  health_check:
    path: /health
    interval: 30s
    timeout: 5s
  metrics:
    enabled: true
    path: /metrics
    port: 9090
  alerts:
    cpu_threshold: 80%
    memory_threshold: 85%
    response_time_threshold: 1000ms
  retention: 7d
```

## Prérequis

### Cluster Kubernetes

- **metrics-server** doit être installé et fonctionnel
- Permissions RBAC pour lire pods, deployments, services
- Permissions pour accéder à l'API `metrics.k8s.io`

Vérifier metrics-server :
```bash
kubectl top pods
```

Si metrics-server n'est pas installé :
```bash
kubectl apply -f https://github.com/kubernetes-sigs/metrics-server/releases/latest/download/components.yaml
```

### Permissions RBAC

Le collecteur nécessite les permissions suivantes :

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: shipyard-collector
rules:
- apiGroups: [""]
  resources: ["pods", "services", "deployments"]
  verbs: ["get", "list", "watch"]
- apiGroups: ["metrics.k8s.io"]
  resources: ["pods"]
  verbs: ["get", "list"]
```

## Consultation des données

Après la collecte, utilisez les commandes suivantes pour consulter les données :

```bash
# Voir les métriques agrégées
shipyard metrics

# Vérifier la santé des applications
shipyard health

# Dashboard temps réel
shipyard monitor

# Lister les alertes actives
shipyard alerts list

# Inspecter directement la base de données
shipyard db query "SELECT * FROM metrics ORDER BY timestamp DESC LIMIT 10"
```

## Performance

### Temps de collecte

- **5 applications** : ~250ms
- **10 applications** : ~450ms
- **20 applications** : ~800ms

### Utilisation ressources (daemon)

- **Mémoire** : ~30-50 MB
- **CPU** : <5% (collecte toutes les 15s)
- **DB size** : ~10 MB pour 7 jours d'historique (5 apps)

### Optimisations

- Indexes sur `(app_id, timestamp)` pour queries rapides
- Batch inserts avec transactions
- Auto-cleanup via triggers (pas de cron)
- Connection pooling SQLite

## Troubleshooting

### Erreur "failed to get pod metrics"

**Cause** : metrics-server pas installé ou non fonctionnel

**Solution** :
```bash
# Vérifier metrics-server
kubectl top pods

# Si erreur, installer
kubectl apply -f https://github.com/kubernetes-sigs/metrics-server/releases/latest/download/components.yaml

# Attendre que metrics-server soit prêt
kubectl wait --for=condition=ready pod -l k8s-app=metrics-server -n kube-system --timeout=60s
```

### Erreur "no apps found"

**Cause** : Aucune application déployée dans le namespace

**Solution** :
```bash
# Vérifier les apps déployées
shipyard status

# Déployer une application
shipyard deploy myapp.yaml
```

### Daemon ne collecte pas

**Vérifications** :
```bash
# Vérifier connectivité K8s
kubectl get pods

# Vérifier logs daemon
journalctl -u shipyard-collector -n 50

# Tester collecte ponctuelle
shipyard collect
```

### Base de données corrompue

**Solution** :
```bash
# Backup
cp ~/.shipyard/shipyard.db ~/.shipyard/shipyard.db.backup

# Vérifier intégrité
shipyard db query "PRAGMA integrity_check"

# Si nécessaire, recréer
rm ~/.shipyard/shipyard.db
shipyard db init
shipyard collect
```

## Commandes associées

- [`shipyard metrics`](./metrics.md) - Consulter les métriques collectées
- [`shipyard health`](./health.md) - Vérifier la santé des applications
- [`shipyard monitor`](./monitor.md) - Dashboard temps réel
- [`shipyard alerts`](./alerts.md) - Gérer les alertes
- [`shipyard db`](./db.md) - Inspecter la base de données

## Voir aussi

- [Guide de monitoring](../guides/monitoring.md)
- [Configuration paas.yaml](../guides/paas-yaml.md)
- [Alerting](../guides/alerting.md)
