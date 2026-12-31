# shipyard events

Affichez ce que Kubernetes signale sur vos applications : pods qui démarrent ou plantent, images introuvables, vérifications de santé en échec, mises à l'échelle.

```bash
shipyard events [app-name] [flags]
```

Sans nom, la commande affiche les événements de toutes les applications déployées par Shipyard. Avec `SHIPYARD_NAMESPACE`, elle se limite à ce namespace.

## Options

| Flag | Description | Défaut |
|------|-------------|---------|
| `--follow, -f` | Continuer à afficher les nouveaux événements | `false` |
| `--since, -s` | Durée à afficher | `1h` |
| `--type, -t` | `normal` ou `warning` | tous |
| `--format` | `table` ou `json` | `table` |

::: tip Kubernetes oublie vite
Un cluster garde ses événements environ une heure par défaut. Un `--since` plus long n'en montre pas forcément plus.
:::

## Exemple

```
TIME             TYPE     APP   OBJECT                     REASON             MESSAGE
Jan 15 14:15:20  normal   blog  Deployment/blog            ScalingReplicaSet  Scaled up replica set blog-6b8f4d9c7a to 1
Jan 15 14:15:21  normal   blog  Pod/blog-6b8f4d9c7a-xyz12  Pulling            Pulling image "ghcr.io/me/blog:2.0"
Jan 15 14:15:42  warning  blog  Pod/blog-6b8f4d9c7a-xyz12  BackOff (x3)       Back-off restarting failed container blog
```

Les plus récents sont en bas. Kubernetes n'a que deux types d'événements : les erreurs sont des `warning`.

## Événements fréquents

| Raison | Ce qu'il faut regarder |
|--------|------------------------|
| `BackOff` | L'application plante au démarrage : `shipyard logs my-app` |
| `Failed`, avec un message sur l'image | Nom de l'image, ou accès au [registre](./registry.md) |
| `Unhealthy` | Les chemins de la section `health` de `paas.yaml` |
| `FailedScheduling` | Pas assez de CPU ou de mémoire dans le cluster |

## Dans un script

```bash
shipyard events my-app --type warning --since 5m --format json | jq length
```

## Voir aussi

- [shipyard logs](./logs.md) - Logs des applications
- [shipyard alerts](./alerts.md) - Alertes
- [shipyard status](./status.md) - État des applications
