---
sidebar_position: 4
title: Migrer depuis UptimeRobot
description: Importez vos moniteurs UptimeRobot dans SolidPing via la réponse getMonitors de l'API v2.
---

# Migrer depuis UptimeRobot

SolidPing importe le JSON renvoyé par l'endpoint
[`getMonitors` de l'API v2 d'UptimeRobot](https://uptimerobot.com/api/) : chaque
entrée de `monitors` devient un contrôle.

## Récupérez vos moniteurs {#fetch-your-monitors}

Créez une clé d'API **en lecture seule** dans UptimeRobot (**My Settings → API Settings → Add
Read-Only API Key**), puis récupérez tous les moniteurs :

```bash
curl -s -X POST https://api.uptimerobot.com/v2/getMonitors \
  -d "api_key=$UPTIMEROBOT_API_KEY" \
  -d "format=json" \
  -d "alert_contacts=1" \
  -d "mwindows=1" \
  -d "custom_http_statuses=1" \
  -d "custom_http_headers=1" \
  > uptimerobot-monitors.json
```

Vérifiez que le fichier commence par `"stat":"ok"` :

```bash
head -c 100 uptimerobot-monitors.json
```

S'il commence par `"stat":"fail"`, UptimeRobot a refusé la requête et le fichier contient son
erreur à la place de vos moniteurs : `api_key is invalid`, par exemple. Corrigez la clé et
relancez la commande. L'importateur ne lit que les réponses de l'API v2, pas celles de
l'API v3.

Les options `alert_contacts`, `mwindows`, `custom_http_statuses` et `custom_http_headers`
sont facultatives — l'importateur remonte ces réglages sous forme d'avertissements quand ils
sont présents, donc les inclure rend simplement les avertissements plus complets. Si votre
compte a plus de moniteurs qu'une page n'en contient, répétez l'appel avec `offset` et
concaténez les réponses dans un tableau JSON — l'importateur accepte aussi cette forme (voir
ci-dessous).

## Importez-le {#import-it}

1. Ouvrez **Checks** dans le tableau de bord et cliquez sur **Import**.
2. Choisissez **UptimeRobot (getMonitors JSON)** comme source.
3. Collez le JSON, ou cliquez sur **Upload a file**.
4. Cliquez sur **Import preview** — rien n'est encore écrit.
5. Examinez les avertissements, puis confirmez.

Via l'API :

```bash
curl -s -X POST \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  --data-binary @uptimerobot-monitors.json \
  'https://your-instance/api/v1/orgs/myorg/checks/import/convert?source=uptimerobot&dryRun=true' | jq '.'
```

Retirez `&dryRun=true` pour appliquer. L'endpoint exige un jeton d'**administrateur
d'organisation**.

### Formes d'entrée acceptées {#accepted-input-shapes}

L'importateur accepte ce que votre export a produit :

- l'objet de réponse brut — `{"stat": "ok", "pagination": {...}, "monitors": [...]}` ;
- un tableau `monitors` nu — la liste elle-même, sans enveloppe ;
- un tableau d'objets de page — concaténez plusieurs réponses paginées de `getMonitors` en un
  seul tableau JSON et collez-le.

## Correspondances {#what-maps}

| Type de moniteur UptimeRobot | SolidPing |
|---|---|
| HTTP(s) | `http` |
| Keyword | `http`, le corps doit contenir le mot-clé (type de mot-clé « not exists » → ne doit pas contenir) |
| Ping | `icmp` |
| Port | `tcp` — les sous-types connus (HTTP, HTTPS, FTP, SMTP, POP3, IMAP) résolvent vers leur port standard ; un moniteur à port personnalisé utilise son port configuré |
| Heartbeat | `heartbeat` |

| Champ UptimeRobot | SolidPing |
|---|---|
| `friendly_name` | nom du contrôle (le slug en est dérivé) |
| `interval` | période du contrôle |
| `timeout` | délai d'expiration du vérificateur |
| `status: 0` (paused) | contrôle désactivé |
| `http_auth_type` basic + `http_username`/`http_password` | identifiant HTTP basic-auth |

:::info L'authentification basique est importée, contrairement aux autres importateurs de SolidPing
Tout autre importateur SolidPing supprime délibérément les identifiants trouvés dans un export
étranger, pour que vous les resaisissiez à la main. UptimeRobot est la seule exception : un
identifiant d'authentification HTTP **basique** est transporté directement dans le champ
d'identifiant chiffré du contrôle. L'authentification **Digest** n'est pas importée —
ressaisissez-la sur le contrôle.
:::

:::warning Les moniteurs Heartbeat reçoivent une nouvelle URL de ping
Un moniteur Heartbeat d'UptimeRobot devient un contrôle heartbeat SolidPing avec une
**nouvelle** URL de ping. Ouvrez le contrôle importé, copiez son URL, et repointez la tâche ou
l'agent qui lui envoie des pings.
:::

## Ce qui n'a pas de correspondance {#what-does-not-map}

Signalé sous forme d'avertissements dans l'aperçu d'import :

- **Contacts d'alerte et fenêtres de maintenance** — non importés. Configurez à la place les
  [intégrations](/features/incidents) et les fenêtres de maintenance de SolidPing.
- **Règles de statut HTTP personnalisées** — le contrôle utilise l'attente 2xx par défaut.
- **En-têtes HTTP personnalisés** — non importés.
- **Réglages de page de statut publique (PSP)** — SolidPing a ses propres
  [pages de statut](/features/status-pages) ; recréez-les là.
- **Types de moniteurs sans équivalent SolidPing** — ignorés, avec un avertissement nommant le
  type.
- **Historique des statuts** — les résultats de surveillance ne sont pas portables entre
  outils.

## Après l'import {#after-the-import}

Les contrôles créés ainsi portent l'étiquette `solidping-managed=uptimerobot`, pour que vous
puissiez les filtrer et relancer l'import pendant que les deux outils tournent côte à côte.
