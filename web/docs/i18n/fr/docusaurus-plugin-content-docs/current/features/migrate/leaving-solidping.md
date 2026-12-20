---
sidebar_position: 99
title: Quitter SolidPing
description: Reprenez vos contrôles, canaux, fenêtres de maintenance et pages de statut hors de SolidPing, sous forme d'un simple fichier ou d'une configuration Gatus prête à l'emploi.
---

# Quitter SolidPing

Savoir que vous pouvez partir rend l'arrivée plus facile. Tout ce que vous avez
configuré dans SolidPing sort sous forme d'un simple fichier, et vos contrôles
sortent aussi comme une configuration [Gatus](https://github.com/TwiN/gatus)
prête à l'emploi. Ni l'un ni l'autre n'exige d'assistant IA ni de code.

## Tout exporter {#export-everything}

```bash
sp checks export --all-kinds --file solidping.yaml
```

Cela écrit vos contrôles, canaux de notification, fenêtres de maintenance et
pages de statut dans un seul fichier YAML (`--file solidping.json`, ou
`--format json`, pour du JSON). Le même document est disponible via l'API, avec
un token d'admin d'organisation :

```bash
curl -s -H "Authorization: Bearer $TOKEN" \
  'https://your-instance/api/v1/orgs/myorg/export'
```

Les secrets (mots de passe, clés d'API, tokens, clés privées) ne sont jamais
écrits : le fichier indique `secrets: stripped`, et vous les ressaisissez dans
l'outil suivant. Les résultats de surveillance et l'historique des incidents ne
font pas partie de l'export. Lisez-les via l'[API REST](/api) (résultats,
incidents) si vous voulez les conserver.

## Le format de fichier {#the-file-format}

```yaml
version: 2
exportedAt: "2026-12-10T09:00:00Z"
organization: acme
secrets: stripped
defaults:               # values shared by most checks
  period: 1m
checks:
  - name: API
    slug: api
    type: http
    group: core
    period: 30s         # overrides the default
    config:
      url: https://api.acme.com/health
      method: GET
      expected_status: 200
      timeout: 10s
  - name: Database
    slug: database
    type: tcp
    disabled: true
    config:
      host: db.acme.com
      port: 5432
channels: []            # with --all-kinds
maintenanceWindows: []  # with --all-kinds
statusPages: []         # with --all-kinds
```

Chaque contrôle comporte :

| Champ | Signification |
|---|---|
| `name`, `slug` | Nom d'affichage, et l'identifiant stable (unique dans l'organisation) |
| `type` | Le type du contrôle : `http`, `tcp`, `udp`, `icmp`, `dns`, `ssl`, `domain`, `ssh`, `websocket`, `heartbeat`, et les autres listés dans [types de contrôles](/features/check-types) |
| `config` | Les réglages du type. Pour les contrôles réseau, `url` ou `host` et `port` portent la cible |
| `period` | La fréquence d'exécution du contrôle, comme une durée (`30s`, `5m`). Absent : la valeur sous `defaults` |
| `group`, `labels` | Le [groupe de contrôles](/features/check-groups) et les labels |
| `disabled` | `true` pour un contrôle en pause |
| `regions` | Où le contrôle s'exécute, quand il est épinglé. Absent : la valeur sous `defaults` |

Un champ absent d'un contrôle prend sa valeur dans le bloc `defaults`.

Les réglages de chaque type, avec un exemple, sont dans
[types de contrôles](/features/check-types). Ils sont aussi servis par l'API :
`GET /api/v1/check-types` et les exemples de chaque type.

### Correspondance avec d'autres outils {#how-it-maps-to-other-tools}

La plupart des outils de disponibilité ont le même cœur, donc les champs
ci-dessus se transposent directement :

| SolidPing | Gatus | Uptime Kuma | UptimeRobot |
|---|---|---|---|
| contrôle `http`, `config.url` | endpoint `url: https://…` | Moniteur HTTP(s) | Moniteur HTTP(s) |
| contrôle `tcp`, `host` + `port` | `url: tcp://host:port` | Moniteur TCP Port | Moniteur de port |
| contrôle `icmp`, `host` | `url: icmp://host` | Moniteur Ping | Moniteur Ping |
| contrôle `dns`, `host` + `record_type` | bloc `dns:` | Moniteur DNS | Moniteur DNS |
| contrôle `heartbeat` | `external-endpoints:` | Moniteur Push | Moniteur Heartbeat |
| contrôle `ssl` | condition `[CERTIFICATE_EXPIRATION]` | notification d'expiration de certificat | Alertes d'expiration SSL |
| `period` | `interval` | Heartbeat Interval | Intervalle de surveillance |
| `group` | `group` | Moniteur de groupe | (aucun) |
| `expected_status` / `expected_status_codes` | condition `[STATUS]` | Accepted Status Codes | (aucun) |
| `body_expect` | `[BODY] == pat(*text*)` | Moniteur HTTP(s) Keyword | Moniteur de mot-clé |

## Export vers Gatus {#export-to-gatus}

Gatus est configuré par un seul fichier, donc c'est une voie de sortie
complète :

```bash
sp checks export --format gatus --file config.yaml
```

Le fichier est un `config.yaml` Gatus avec lequel vous pouvez démarrer Gatus
tel quel. La correspondance est celle de
[l'importeur Gatus](./from-gatus.md), à l'envers :

| Contrôle SolidPing | Endpoint Gatus |
|---|---|
| `http` | `url`, `method`, `body`, `headers`, `client.timeout`, `client.insecure` (`verifySsl: false`), `client.ignore-redirect` (`followRedirects: false`) |
| statut attendu | `[STATUS] == 200`, `[STATUS] == any(…)`, ou `[STATUS] >= 200` et `< 300` pour `2XX` (le défaut) |
| le corps doit contenir / ne doit pas contenir | `[BODY] == pat(*text*)` / `[BODY] != pat(*text*)` |
| assertions JSONPath (`eq`, `neq`, `gt`, `gte`, `lt`, `lte`, `exists`, `not_exists`) | conditions `[BODY].path …` et `has([BODY].path)` |
| `tcp` (`tls` activé) | `tcp://host:port` (`tls://host:port`) avec `[CONNECTED] == true` |
| `udp`, `icmp`, `ssh`, `websocket` | `udp://`, `icmp://`, `ssh://`, `ws(s)://` avec `[CONNECTED] == true` |
| `dns` | un bloc `dns:`, le serveur de noms comme `url`, `[DNS_RCODE] == NOERROR` |
| `ssl` | `tls://host:443` avec `[CERTIFICATE_EXPIRATION] > <jours critiques>` |
| `domain` | `https://domain` avec `[DOMAIN_EXPIRATION] > <seuil>`, au moins toutes les 5 minutes |
| `heartbeat` | une entrée `external-endpoints:` |
| `name`, `group`, `period`, `disabled` | `name`, `group`, `interval`, `enabled: false` |

Ce que Gatus ne peut pas exprimer est laissé de côté, et listé en commentaires
en haut du fichier, contrôle par contrôle, pour que rien ne disparaisse
silencieusement :

- **Les autres types de contrôles** (navigateur, JavaScript, bases de données,
  serveurs de messagerie…) n'ont pas d'endpoint Gatus et sont ignorés.
- **Les expressions régulières** deviennent des globs `pat()` quand elles sont
  du texte simple avec jokers, et sont abandonnées sinon. De même pour les
  groupes d'assertions `OR` et les assertions insensibles à la casse : Gatus
  combine ses conditions avec un ET.
- **Secrets** : un heartbeat devient un endpoint externe avec le token
  `CHANGE-ME`, et les identifiants SSH sont laissés vides. Remplissez-les.
- **Les canaux de notification, pages de statut et fenêtres de maintenance** ne
  sont pas convertis : configurez `alerting:`, `ui:` et `maintenance:` de Gatus
  vous-même.
- Un **contrôle DNS sur le résolveur système** interroge `8.8.8.8`, puisque
  Gatus exige un résolveur explicite.

## Uptime Kuma et les autres {#uptime-kuma-and-the-rest}

Il n'y a pas d'export direct vers Uptime Kuma : Uptime Kuma 2.x n'a plus
d'import de sauvegarde, donc y écrire signifie piloter son API interne.
Utilisez le fichier ci-dessus et la table de correspondance pour recréer les
moniteurs, ou donnez le fichier à n'importe quel assistant IA, ou lisez vos
contrôles en direct via le [serveur MCP](/features/mcp) (`list_checks`,
`get_check`).
