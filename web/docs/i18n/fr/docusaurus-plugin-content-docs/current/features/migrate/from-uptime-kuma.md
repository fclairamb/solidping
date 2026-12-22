---
sidebar_position: 3
title: Migrer depuis Uptime Kuma
description: Importez votre base SQLite Uptime Kuma 2.x ou votre JSON de sauvegarde 1.x dans SolidPing — chaque type de moniteur, groupes compris.
---

# Migrer depuis Uptime Kuma

SolidPing importe depuis [Uptime Kuma](https://github.com/louislam/uptime-kuma) : chaque
moniteur devient un contrôle, et les groupes de moniteurs de Kuma deviennent des groupes de
contrôles SolidPing.

## Uptime Kuma 2.x (actuel) — la CLI `sp` {#uptime-kuma-2x-current--the-sp-cli}

Kuma 2.0 a retiré l'export de sauvegarde JSON sur lequel les anciens guides de cette page
s'appuyaient, si bien que c'est désormais le chemin principal : la CLI
[`sp`](/cli) lit directement votre base SQLite Kuma (`kuma.db`), sur votre propre machine, et
n'envoie que la poignée de champs dont chaque moniteur a besoin. **Le fichier de base de
données ne quitte jamais votre machine** — `sp` l'ouvre en lecture seule et lit exactement
trois petites tables (`monitor`, `tag`, `monitor_tag`), jamais l'historique
`heartbeat`/`stat_*`, et jamais les tables `notification` ou `user`, qui sont là où Kuma
garde ses tokens d'intégration et ses hachés de mots de passe. Cela compte, car `kuma.db` est
généralement volumineux (l'historique heartbeat la domine — des gigaoctets sont normaux) et
contient des secrets qu'aucun outil de migration ne devrait jamais vous demander de
téléverser.

### Trouver `kuma.db` {#find-kumadb}

| Installation | Emplacement |
|---|---|
| Bare metal | `data/kuma.db` sous le répertoire de travail de Kuma |
| Docker | Dans le volume nommé monté sur `/app/data` — copiez-le avec `docker cp <container>:/app/data/kuma.db .` |

Kuma fonctionne en mode WAL, si bien qu'une instance active peut aussi avoir `kuma.db-wal` et
`kuma.db-shm` à côté de `kuma.db`. **Copiez les trois fichiers ensemble** (ou arrêtez d'abord
Kuma) — sans le fichier `-wal`, les moniteurs créés depuis le dernier point de contrôle WAL
de Kuma manqueraient silencieusement.

### Convertir {#convert}

```bash
sp checks import --from uptime-kuma-db ./kuma.db            # preview only
sp checks import --from uptime-kuma-db ./kuma.db --apply    # create/update
```

L'aperçu est le défaut — examinez les compteurs de créations/mises à jour et la liste
d'avertissements, puis relancez avec `--apply` quand tout semble bon. Voir
[la doc de la CLI](/cli) pour la référence complète de `--from`.

:::info Kuma sur MariaDB
Kuma 2.x peut fonctionner sur MariaDB/MySQL au lieu de SQLite. Il n'y a pas de `kuma.db`
dans cette configuration, si bien que cet importateur ne s'applique pas — il lit
spécifiquement un fichier SQLite.
:::

## Uptime Kuma 1.x — le JSON de sauvegarde {#uptime-kuma-1x--the-backup-json}

Si vous êtes encore en 1.x, exportez depuis **Profile → Settings → Backup → Export** et
téléversez-le soit dans le tableau de bord, soit envoyez-le directement :

1. Ouvrez **Checks** dans le tableau de bord et cliquez sur **Import**.
2. Choisissez **Uptime Kuma (backup JSON)** comme source.
3. Collez le JSON, ou cliquez sur **Upload a file**.
4. Cliquez sur **Import preview** — rien n'est encore écrit.
5. Examinez les avertissements, puis confirmez.

Via l'API :

```bash
curl -s -X POST \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  --data-binary @uptime-kuma-backup.json \
  'https://your-instance/api/v1/orgs/myorg/checks/import/convert?source=uptime-kuma&dryRun=true' | jq '.'
```

Retirez `&dryRun=true` pour appliquer. Le point de terminaison exige un token
**admin d'organisation**. C'est le même point de terminaison vers lequel le
`--from uptime-kuma-db` de la CLI envoie le JSON dérivé du SQLite — un convertisseur, deux
façons de produire l'entrée.

## Correspondances {#what-maps}

| Type Uptime Kuma | SolidPing |
|---|---|
| `http` | `http` |
| `keyword` | `http`, le corps doit contenir le mot-clé (inversé → ne doit pas contenir) |
| `json-query` | `http` avec une assertion JSONPath |
| `port` | `tcp` |
| `ping` | `icmp` |
| `dns` | `dns` |
| `docker` | `docker` |
| `push` | `heartbeat` |
| `grpc-keyword` | `grpc` |
| `mqtt` | `mqtt` |
| `postgres` | `postgresql` |
| `mysql` | `mysql` |
| `redis` | `redis` |
| `sqlserver` | `mssql` |
| `mongodb` | `mongodb` |
| `steam` | `a2s` (serveurs de jeux Source) |
| `real-browser` | `browser` |
| `group` | un **groupe de contrôles** SolidPing — ses enfants lui sont assignés |

| Champ Uptime Kuma | SolidPing |
|---|---|
| `name`, `description` | nom du contrôle (le slug en est dérivé), description |
| `active` | drapeau enabled |
| `interval` | période du contrôle |
| `maxretries` × `retryInterval` | la période de confirmation d'incident |
| `timeout` | timeout du vérificateur |
| `accepted_statuscodes` | codes de statut attendus (`200-299` devient `2XX`) |
| `headers` | en-têtes HTTP — ceux qui ressemblent à des identifiants (`Authorization`, `Cookie`, `X-Api-Key`, tout en-tête `token` / `secret` / `password`) atterrissent dans le champ de secret-headers **chiffré**, avec un avertissement d'import chacun |
| `databaseConnectionString` | hôte, port, nom d'utilisateur et nom de base de données |
| `dns_resolve_server`, `dns_resolve_type` | serveur de noms et type d'enregistrement |

:::warning Les moniteurs push reçoivent de nouvelles URL
Un moniteur `push` de Kuma devient un contrôle heartbeat SolidPing avec une URL de ping
**nouvelle**. Ouvrez chaque contrôle heartbeat importé, copiez son URL, et repointez la tâche
qui pousse vers lui.
:::

## Ce qui ne se mappe pas {#what-does-not-map}

Signalé comme avertissements sur l'aperçu d'import :

- **Les mots de passe** — les identifiants de base de données, MQTT et basic-auth ne sont
  délibérément jamais importés. SolidPing a des champs pour tous, mais un import ne doit pas
  persister silencieusement des secrets copiés hors d'un fichier de sauvegarde. Ressaisissez-les
  sur le contrôle.
- **Les notifications** — les liaisons de notification de Kuma ne sont pas importées. Câblez
  plutôt les [intégrations](/features/incidents) SolidPing.
- **Les tags** — ajoutez les labels SolidPing à la main.
- **`ignoreTls`** — SolidPing vérifie les certificats.
- **`upsideDown`** — pas d'équivalent ; le contrôle rapporte normalement.
- **Les moniteurs `gamedig`, `radius`, `tailscale-ping`** — pas d'équivalent SolidPing
  encore ; ils sont ignorés.
- **L'hôte Docker** — les contrôles Docker importés passent par défaut au socket Docker local
  du worker. Définissez un hôte personnalisé sur le contrôle si le vôtre diffère. Les
  conteneurs ajoutés plus tard peuvent recevoir leurs contrôles tout seuls, voir
  [Créer les contrôles automatiquement](../discovery.md#automatic-checks).
- **L'historique de statut** — les résultats de surveillance ne sont pas portables entre
  outils.

## Après l'import {#after-the-import}

Les contrôles créés ainsi portent le label `solidping-managed=uptime-kuma`, si bien que vous
pouvez filtrer dessus et relancer l'import tant que les deux outils tournent côte à côte.
