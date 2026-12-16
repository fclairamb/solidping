---
sidebar_position: 4
title: Observabilité
---

# Observabilité

SolidPing s'intègre aux outils d'observabilité les plus répandus pour vous aider à superviser la plateforme de supervision elle-même. Les trois intégrations se configurent indépendamment et peuvent être activées côte à côte.

## Métriques Prometheus {#prometheus-metrics}

SolidPing expose un endpoint de métriques compatible Prometheus, protégé par un jeton de scrape bearer. L'activité des contrôles et des incidents par organisation est sensible sur toute instance exposée sur Internet, si bien que `/metrics` répond **404** — de manière indiscernable d'un endpoint désactivé — tant que vous n'avez pas défini de jeton ; il ne sert jamais de requêtes non authentifiées.

| Variable | Défaut | Description |
|----------|---------|-------------|
| `SP_PROMETHEUS_ENABLED` | `true` | Interrupteur général de l'endpoint de métriques. `false` répond toujours 404, quel que soit le jeton ci-dessous |
| `SP_PROMETHEUS_PATH` | `/metrics` | Chemin de l'endpoint de métriques |
| `SP_METRICS_SCRAPE_TOKEN` | - | Jeton bearer requis pour scraper `/metrics`. Non défini signifie 404 ; défini signifie que chaque requête doit porter `Authorization: Bearer <token>` ou recevoir un 401. Peut aussi être défini comme paramètre système `metrics.scrape_token` depuis la base de données, ce qui prend effet au prochain redémarrage |

:::note Si vous passez d'une version qui scapait sans jeton
Définissez `SP_METRICS_SCRAPE_TOKEN` (ou le paramètre système
`metrics.scrape_token`) une fois, puis ajoutez-le à votre configuration de
scrape comme montré ci-dessous. Un correctif de sécurité qui reste désactivé
par défaut n'est pas un correctif : il s'agit donc d'un changement cassant
volontaire — il n'y a aucune période de grâce pendant laquelle l'endpoint
accepterait à la fois des requêtes authentifiées et non authentifiées.
:::

### Configuration du scrape {#scrape-configuration}

```yaml
scrape_configs:
  - job_name: solidping
    static_configs:
      - targets: ['solidping:4000']
    metrics_path: /metrics
    authorization:
      credentials: <token>
```

### Métriques disponibles {#available-metrics}

Les métriques couvrent l'exécution des contrôles, la santé des workers, l'ordonnancement des tâches et les performances applicatives.

#### Métriques de vivacité des régions {#region-liveness-metrics}

`solidping_workers_active{region}` est le nombre de workers actifs desservant chaque région cloud, et `solidping_region_dark{region}` vaut `1` tant qu'une région a des contrôles assignés mais aucun worker actif, `0` sinon. Les deux sont rafraîchis chaque minute et existent même lorsque le watchdog de la plateforme est désactivé. Une alerte sur `solidping_region_dark == 1` détecte une région « sombre » dans les 6 minutes environ après le dernier heartbeat de son worker.

#### Métriques de requêtes base de données {#database-query-metrics}

`solidping_db_query_duration_seconds` observe la latence des requêtes SQL, étiquetée par `operation` (`SELECT`, `INSERT`, …), `backend` (`postgres`/`sqlite`), `status` (`ok`/`error`) et `callsite` — le chemin de code qui a émis la requête (p. ex. `uptimebar.bucket_availability`, `results.list`), ou `unlabelled` lorsque le package appelant n'a pas été annoté. Seul un petit ensemble fixe de chemins de lecture chauds définit actuellement `callsite`, de sorte que l'ensemble de valeurs de l'étiquette reste borné ; il ne contiendra jamais de SQL brut ni de données propres à une requête.

**Si vous avez construit des tableaux de bord ou des alertes sur une version antérieure :** `callsite` élargit l'ensemble d'étiquettes de cette métrique, si bien qu'un sélecteur qui renvoyait auparavant une série par combinaison `operation`/`backend`/`status` renvoie désormais une série *par combinaison et par valeur distincte de `callsite`* — un panneau qui traçait une seule ligne peut maintenant en tracer plusieurs, et une alerte écrite sur une seule série s'évalue désormais une fois par callsite. Les ruptures concrètes possibles : opérations binaires et correspondances `on()`/`ignoring()` qui supposaient des ensembles d'étiquettes identiques entre deux vecteurs (elles peuvent désormais échouer avec « many-to-many matching not allowed » ou supprimer silencieusement des échantillons) ; règles d'enregistrement et alertes qui supposaient une série par `operation`/`backend` ; et un `histogram_quantile` sur un `sum by (...)` qui n'inclut pas chaque étiquette discriminante. Si vous voulez retrouver la forme d'avant la mise à niveau, agrégez explicitement la nouvelle étiquette plutôt que d'ajouter un matcher joker — p. ex. `sum by (operation, backend, status, le) (rate(solidping_db_query_duration_seconds_bucket[5m]))`.

Les requêtes plus lentes que `db.slow_query_threshold` (défaut `500ms`, `SP_DB_SLOW_QUERY_THRESHOLD` ; voir [Configuration de la base de données](../configuration/database.md)) sont aussi journalisées en `WARN` comme `slow SQL query`, avec au plus une ligne par instruction normalisée et par minute (les occurrences suivantes sont comptées dans un champ `suppressed` sur la ligne d'après). L'instruction journalisée a toujours ses valeurs littérales retirées, quel que soit le réglage de journalisation SQL `Verbose`.

`solidping_results_rows` mesure le nombre total de lignes de la table `results`, étiqueté par `period_type` (`raw`, `hour`, `day`, `month`). Il est rafraîchi au rythme propre de la tâche d'agrégation en arrière-plan (au plus une fois toutes les 5 minutes, pas par requête), si bien qu'il est peu coûteux à scraper mais peut être en retard de quelques minutes sur un décompte en direct — utile comme alerte précoce signalant que l'ingestion dépasse les `shared_buffers` de Postgres bien avant qu'un scan de table ne devienne limité par le disque.

### ServiceMonitor Kubernetes {#kubernetes-servicemonitor}

Stockez le jeton dans un `Secret` et référencez-le avec `authorization.credentials`
— ne l'inlinez jamais dans le `ServiceMonitor` lui-même, qui est généralement
beaucoup moins étroitement contrôlé en accès que le stockage des `Secret`.

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: solidping-metrics-token
stringData:
  token: <token>
---
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: solidping
spec:
  selector:
    matchLabels:
      app: solidping
  endpoints:
    - port: http
      path: /metrics
      interval: 30s
      authorization:
        credentials:
          name: solidping-metrics-token
          key: token
```

## Sentry {#sentry}

SolidPing prend en charge Sentry pour le suivi d'erreurs et la supervision des performances. Définissez un DSN pour l'activer.

| Variable | Défaut | Description |
|----------|---------|-------------|
| `SP_SENTRY_DSN` | - | DSN Sentry (vide = désactivé) |
| `SP_SENTRY_ENVIRONMENT` | `production` (`test` sous `SP_RUN_MODE=test`) | Nom de l'environnement (`development`, `staging`, `production`) |

Laisser `SP_SENTRY_ENVIRONMENT` non défini ne produit jamais d'événements sans environnement : le défaut est `production`, ou `test` lorsque le serveur s'exécute avec `SP_RUN_MODE=test`. Définissez-le explicitement pour distinguer staging et production.

```bash
SP_SENTRY_DSN=https://your-key@sentry.io/your-project
SP_SENTRY_ENVIRONMENT=production
```

Des réglages supplémentaires comme le taux d'échantillonnage des traces et la journalisation de debug sont disponibles via la section `sentry` de `config.yml`, ou via `SP_SENTRY_TRACES_SAMPLE_RATE` / `SP_SENTRY_DEBUG` :

```yaml
sentry:
  dsn: https://your-key@sentry.io/your-project
  environment: production
  traces_sample_rate: 0.0   # 0.0 to 1.0, default 0.0 (errors/panics are always captured at 100%; this only controls transaction/performance sampling, which duplicates the OpenTelemetry tracing above for a self-hostable product)
  debug: false
```

## OpenTelemetry {#opentelemetry}

SolidPing prend en charge OpenTelemetry pour le traçage distribué, les métriques et l'export de logs via OTLP. Traces, métriques et logs se activent indépendamment.

| Variable | Défaut | Description |
|----------|---------|-------------|
| `SP_OTEL_ENABLED` | `false` | Activer l'export OpenTelemetry |
| `SP_OTEL_ENDPOINT` | - | Endpoint du collecteur OTLP |
| `SP_OTEL_PROTOCOL` | - | Protocole OTLP : `http` ou `grpc` |
| `SP_OTEL_INSECURE` | `false` | Ignorer la vérification TLS du collecteur |
| `SP_OTEL_TRACES` | - | Exporter les traces |
| `SP_OTEL_METRICS` | - | Exporter les métriques |
| `SP_OTEL_LOGS` | - | Exporter les logs |
| `SP_OTEL_AUDIT_ENABLED` | `false` | Envoyer aussi les événements d'audit de toutes les organisations comme logs OTLP (depuis la v0.70 ; exige `SP_OTEL_ENABLED`, pas `SP_OTEL_LOGS`). Voir [le journal d'audit](./audit-log.md#for-the-whole-server-self-hosted) |
| `SP_OTEL_AUDIT_CATEGORIES` | l'ensemble par défaut | Catégories d'audit de ce flux, séparées par des virgules |

```yaml
otel:
  enabled: true
  endpoint: otel-collector:4317
  protocol: grpc
  traces: true
  metrics: true
  logs: false
```
