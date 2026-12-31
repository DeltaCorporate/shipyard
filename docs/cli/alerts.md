# shipyard alerts

Affichez et résolvez les alertes de vos applications.

Les alertes sont vérifiées **uniquement pendant que [`shipyard collect`](./collect.md) ou [`shipyard monitor`](./monitor.md) tourne**, à partir des mesures de `metrics-server`. Elles sont enregistrées sur la machine qui lance ces commandes.

## Commandes

| Commande | Description |
|----------|-------------|
| `shipyard alerts` ou `alerts list [app]` | Alertes actives |
| `shipyard alerts history [app]` | Alertes d'une période, résolues comprises |
| `shipyard alerts resolve <id>` | Résoudre une alerte |
| `shipyard alerts config <app>` | Voir les seuils d'une application |

| Flag | Description | Défaut |
|------|-------------|---------|
| `--format, -f` | Format des listes : `table` ou `json` | `table` |
| `--period, -p` | Période de `history`, par exemple `48h` | `24h` |

## Exemple

```
ID  APP   SEVERITY  STATUS  SINCE             LASTED  MESSAGE
12  blog  critical  active  2026-01-15 14:30  45m     CPU usage 97.0% exceeds threshold 80.0%
11  shop  warning   active  2026-01-15 13:15  2.0h    Memory usage 612 MB exceeds threshold 500 MB
```

## Types d'alertes

| Type | Condition, pour un pod | Sévérité |
|------|------------------------|----------|
| `cpu_high` | Plus de 80 % d'un cœur | `warning`, puis `critical` au-delà de 96 % |
| `memory_high` | Plus de 500 Mo | `warning` |

Une alerte se résout toute seule quand la mesure repasse sous le seuil. Si vous la résolvez à la main alors que le problème continue, elle revient à la vérification suivante.

`acknowledged` signifie que quelqu'un l'a prise en compte dans le dashboard : elle reste active.

## Changer le seuil de CPU

Le seuil de mémoire est le même pour toutes les applications. Celui du CPU se change dans la base de données, une fois l'application vérifiée au moins une fois :

```bash
sqlite3 ~/.shipyard/manifests/shipyard.db \
  "UPDATE monitoring_config SET cpu_threshold = 60 WHERE app_id = (SELECT id FROM apps WHERE name = 'my-app')"

shipyard alerts config my-app
```

## Dans un script

```bash
# Échouer s'il y a une alerte critique
shipyard alerts list --format json | jq -e 'all(.severity != "critical")'
```

Shipyard n'envoie pas encore de notifications.

## Aucune alerte ne s'affiche

1. `shipyard collect` ou `shipyard monitor` tourne-t-il sur cette machine ?
2. `kubectl top pods` répond-il ? Sinon, `metrics-server` manque dans le cluster.

## Voir aussi

- [shipyard events](./events.md) - Événements Kubernetes
- [shipyard health](./health.md) - Vérifications de santé
- [shipyard metrics](./metrics.md) - Métriques détaillées
