---
sidebar_position: 21
title: API de preuves
---

# API de preuves

*Depuis la v0.70.*

Une entreprise certifiée SOC 2 ou ISO 27001 collecte ses preuves de façon
planifiée, avec un script ou une plateforme de conformité. L'API de preuves sert
ce que contient le [dossier de preuves](./evidence-pack.md), fichier par
fichier, en JSON, et un **jeton de preuves** en lecture seule permet à un
collecteur de la lire sans détenir l'accès complet d'un administrateur.

## Le jeton de preuves {#the-evidence-token}

Créez-le dans **Compte > Jetons API** : **Nouveau jeton**, type **Preuves, lecture
seule**. Une validité d'un an est présélectionnée ; vous pouvez en choisir une
autre, ou aucune. **Organisation > Conformité** liste les jetons de preuves de
l'organisation (nom, propriétaire, création, dernière utilisation,
expiration), pour qu'un administrateur voie quels collecteurs existent.

Par l'API, c'est un jeton d'accès personnel créé avec un seul scope :

```bash
curl -X POST https://solidping.acme.com/api/v1/orgs/acme/tokens \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
  -d '{"name": "evidence collector", "scopes": ["evidence:read"]}'
```

Ce qu'il peut faire :

- Un `GET` sur les routes listées ci-dessous, et rien d'autre. Toute autre
  route, et toute autre méthode, répond `403 EVIDENCE_TOKEN_FORBIDDEN` (« This
  token can only read the evidence API »). Il ne peut pas lire `/checks` (la
  configuration d'une sonde peut contenir des identifiants), lister les
  membres, créer un jeton, ouvrir une session, atteindre le socket temps réel
  ou le point d'accès MCP, ni marquer une revue des accès comme faite.
- Seul un propriétaire ou un administrateur de l'organisation peut en créer un
  (`403 FORBIDDEN` pour un membre). `evidence:read` ne se combine avec aucun
  autre scope (`400 VALIDATION_ERROR`).

Il appartient au membre qui l'a créé et fonctionne **tant que ce membre est
administrateur de l'organisation**. S'il quitte l'organisation ou perd ce rôle,
le jeton répond `403`. Créez-le depuis un compte administrateur partagé, ou
recréez-le quand son créateur part. La lecture de l'API n'enregistre aucun
événement d'audit : la « dernière utilisation » du jeton montre l'activité du
collecteur. La création du jeton est enregistrée comme événement
`auth.token_created`, avec ses scopes.

## Points d'accès {#endpoints}

Chaque point d'accès est réservé aux administrateurs, et fonctionne aussi avec
une session du tableau de bord ou le jeton complet d'un administrateur. `from`
(inclus) et `to` (exclu) sont des horodatages RFC 3339 ou des dates simples
interprétées selon `timezone` (défaut UTC), avec au plus 366 jours d'écart,
`to` borné à maintenant, comme pour le dossier de preuves ; sinon
`400 VALIDATION_ERROR`. Les listes sont dans `data`, avec la `period` et
`generatedAt`. Les horodatages sont en RFC 3339 UTC, les durées en secondes.

| Route | Contenu |
|---|---|
| `GET /api/v1/orgs/{org}/evidence` | Index : l'organisation, ces ressources avec leurs URL, la rétention du journal d'audit, la version du serveur |
| `GET /api/v1/orgs/{org}/evidence/inventory` | Les lignes de `inventory.csv`, plus le routage de chaque sonde active |
| `GET /api/v1/orgs/{org}/evidence/incidents` | Les lignes de `incidents.csv`, paginées, avec un résumé |
| `GET /api/v1/orgs/{org}/evidence/changes` | Les lignes de `changes.csv` |
| `GET /api/v1/orgs/{org}/evidence/availability` | Les tableaux par sonde et par SLO de `availability.html` |
| `GET /api/v1/orgs/{org}/access-review` | La [revue des accès](./access-review.md) : membres, rôles, méthodes de connexion, 2FA, jetons, dernière revue |
| `GET /api/v1/orgs/{org}/events` et `/events/export` | Le [journal d'audit](./audit-log.md), paginé par curseur, et son export CSV ou NDJSON |
| `GET /api/v1/orgs/{org}/monitoring-coverage` | Le rapport de [couverture de la surveillance](./monitoring-coverage.md) |
| `GET /api/v1/orgs/{org}/evidence-pack` | Le zip du [dossier de preuves](./evidence-pack.md) |

Les lignes de `/inventory`, `/incidents` et `/changes` sont construites par le
même code que les fichiers CSV du dossier : les deux concordent toujours. Les
post-mortems ne sont pas servis ici (c'est du texte libre ; le zip les
contient).

### Index {#index}

```bash
curl -H "Authorization: Bearer $EVIDENCE_TOKEN" https://solidping.acme.com/api/v1/orgs/acme/evidence
```

`organization` (`uid`, `slug`, `name`), `resources` (`name`, `url`,
`description`), `auditRetention` (`days`, `source`, `keptForever`, `horizon`),
`solidpingVersion`, `generatedAt`.

### Inventaire {#inventory}

```bash
curl -H "Authorization: Bearer $EVIDENCE_TOKEN" https://solidping.acme.com/api/v1/orgs/acme/evidence/inventory
```

Un instantané de chaque sonde : `uid`, `name`, `type`, `target`,
`intervalSeconds`, `regions`, `labels` (`key`, `value`), `enabled`,
`escalationPolicy`, `channels`, et pour une sonde active son `routing` effectif
(`paged`, `channel_only` ou `none`) et sa `policySource` (`check`, `group`,
`org_default`). La cible est assainie comme dans le dossier : les identifiants
d'une URL sont retirés et chaque valeur de paramètre est remplacée par
`REDACTED` (`https://user:pass@acme.com/?token=abc` devient
`https://acme.com/?token=REDACTED`). La configuration d'une sonde n'est jamais
servie.

### Incidents {#incidents}

```bash
curl -H "Authorization: Bearer $EVIDENCE_TOKEN" \
  "https://solidping.acme.com/api/v1/orgs/acme/evidence/incidents?from=2026-07-01&to=2026-10-01&limit=100"
```

Les incidents qui chevauchent la période, du plus ancien au plus récent :
`uid`, `number`, `checkUid`, `check`, `severity`, `state`, `openedAt`,
`acknowledgedAt`, `acknowledgedBy`, `resolvedAt`, `resolvedBy`,
`durationSeconds`, `timeToAcknowledgeSeconds`, `timeToResolveSeconds`,
`hasPostmortem`. `summary` porte sur toute la période, quelle que soit la page :
`incidentCount`, `acknowledgedCount`, `timeToAcknowledge` et `timeToResolve`
(`medianSeconds`, `p90Seconds`, `sampleCount`). `limit` vaut 100 par défaut,
1000 au plus ; passez `pagination.cursor` en `cursor` pour la page suivante,
absent sur la dernière.

### Changements {#changes}

```bash
curl -H "Authorization: Bearer $EVIDENCE_TOKEN" \
  "https://solidping.acme.com/api/v1/orgs/acme/evidence/changes?from=2026-07-01&to=2026-10-01"
```

Les versions de sondes créées dans la période, puis les fenêtres de
maintenance qui la chevauchent : `kind` (`check_version` ou
`maintenance_window`), `time`, `end`, `checkUid`, `check`, `version`, `origin`,
`status`, `actor`, `scope`, `title`.

### Disponibilité {#availability}

```bash
curl -H "Authorization: Bearer $EVIDENCE_TOKEN" \
  "https://solidping.acme.com/api/v1/orgs/acme/evidence/availability?from=2026-07-01&to=2026-10-01"
```

`data`, une ligne par sonde (`uid`, `name`, `hasData`, `availabilityPercent`,
`downAllPeriod`), et `slos`, une ligne par objectif (`uid`, `name`, `hasData`,
`attainmentPercent`, `targetPercent`, `state`, `budgetRemainingSeconds`).

## Alimenter une plateforme de conformité {#feeding-a-compliance-platform}

Les plateformes qui acceptent des preuves personnalisées attendent qu'on les
**pousse** vers leur API. Le principe : une tâche planifiée (un cron, une
planification de CI) lit ces points d'accès et pousse les documents. Une
ébauche, à adapter à l'API d'envoi de votre plateforme :

```bash
#!/bin/sh
# Daily: read last quarter's evidence and push it to the compliance platform.
set -eu
API=https://solidping.acme.com/api/v1/orgs/acme
AUTH="Authorization: Bearer $SOLIDPING_EVIDENCE_TOKEN"
FROM=$(date -u -d '90 days ago' +%Y-%m-%d)
TO=$(date -u +%Y-%m-%d)

curl -sf -H "$AUTH" "$API/access-review" > access-review.json
curl -sf -H "$AUTH" "$API/evidence/inventory" > inventory.json
curl -sf -H "$AUTH" "$API/evidence/changes?from=$FROM&to=$TO" > changes.json
curl -sf -H "$AUTH" "$API/evidence/availability?from=$FROM&to=$TO" > availability.json
curl -sf -H "$AUTH" "$API/evidence/incidents?from=$FROM&to=$TO&limit=1000" > incidents.json

# A one-line check before pushing: how many incidents were acknowledged.
jq '{acknowledged: .summary.acknowledgedCount, total: .summary.incidentCount}' incidents.json

# Push each file to the platform (placeholder URL and token).
for file in access-review.json inventory.json changes.json availability.json incidents.json; do
  curl -sf -X POST https://compliance.acme.example/api/evidence \
    -H "Authorization: Bearer $COMPLIANCE_PLATFORM_TOKEN" \
    -F "name=solidping-$file" -F "file=@$file"
done
```

Gardez le jeton de preuves dans le coffre à secrets de la tâche, comme tout
autre identifiant.

## Quel point d'accès répond à quelle demande {#which-endpoint-answers-which-request}

| Demande de l'auditeur | Point d'accès |
|---|---|
| MFA sur chaque compte | `/access-review` (`twoFactor` de chaque membre) |
| Incidents pris en compte et résolus à temps | `/evidence/incidents` |
| Chaque système surveillé et routé vers quelqu'un | `/evidence/inventory`, `/monitoring-coverage` |
| Changements tracés | `/evidence/changes` |
| Journaux conservés | `/events`, et `auditRetention` dans `/evidence` |

## Non inclus {#not-included}

Un jeton appartenant à l'organisation plutôt qu'à un membre, des connecteurs
qui poussent vers une plateforme de conformité donnée et des webhooks qui
poussent les preuves quand elles changent ne sont pas encore disponibles.
