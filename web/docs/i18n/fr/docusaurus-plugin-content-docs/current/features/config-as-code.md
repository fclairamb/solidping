---
sidebar_position: 23
title: Config as Code
---

# Config as code

Conservez les contrôles d'une organisation dans un fichier, dans git, et laissez SolidPing se
réconcilier avec lui : exportez l'état actuel, éditez-le, validez-le en CI, puis réappliquez-le. Le
fichier est le document d'export — il n'y a pas de second schéma à apprendre, ni de couche de
traduction qui puisse diverger.

Déjà sur Terraform ou OpenTofu ? Le
[fournisseur `solidping/solidping`](/terraform) gère les mêmes objets depuis là, et
[Ansible](/ansible) peut faire le templating de ce fichier et exécuter `sp apply`.

```bash
sp checks export --file config.yaml   # bootstrap from live state
sp checks validate config.yaml        # offline: no token, no network
sp checks diff config.yaml            # has anything drifted?
sp apply -f config.yaml               # reconcile (prints the plan first)
```

## La garantie du aller-retour {#the-round-trip-guarantee}

**Un export frais, réinjecté tel quel, est un no-op.** Cette phrase est tout le contrat, et c'est
ce qui rend tout le reste sûr à construire dessus :

```
export → validate  = 0 issues
export → dry run   = 0 created, 0 updated, 0 deleted, N unchanged
```

`created=0 updated=0 deleted=0` est le *« le fichier correspond à l'instance »*
lisible par la machine. C'est ce qu'une tâche CI affirme après chaque fusion, et ce qui vous dit
qu'une pull request ne change réellement que ce que son diff montre.

La comparaison se fait sur la configuration **effective normalisée**, pas sur le texte : les
orthographes de régions sont unifiées, `expectedStatus` et `expectedStatusCodes` sont réconciliés,
les périodes sont comparées comme des durées, et les défauts au niveau du document sont résolus
des deux côtés. Ainsi, une différence signalée dans un plan est une vraie différence.

Une entrée `update` nomme les champs qui changent :

```json
{"slug": "api", "action": "update",
 "changes": [{"field": "config.url",
              "from": "\"https://acme.com/api\"",
              "to": "\"https://acme.com/api-v2\""}]}
```

Les valeurs secrètes, et toute valeur contenant une référence `${param:…}` / `${env:…}`, sont
masquées en `***` (une valeur `${var:…}` générée n'est pas un secret et est affichée telle
quelle) — un plan se retrouve collé dans des tickets et des logs de CI, et ne doit
jamais être ce qui publie un identifiant.

### Les références `${env:}` exigent la liste blanche de l'opérateur {#env-references-need-the-operator-allowlist}

Une référence `${env:NAME}` ne se résout que pour un nom listé dans
`SP_CHECK_ENV_ALLOWLIST` (séparés par des virgules, vide par défaut) sur le processus qui
exécute le contrôle — le serveur, et chaque agent de localisation privée pour ses propres
contrôles. `sp checks import` et `sp apply`, `--dry-run` compris, refusent un fichier dont le
`${env:NAME}` n'est pas listé par le serveur, ou listé mais non défini, avec
`VALIDATION_ERROR` ; les deux cas échouent de manière identique, donc un plan ne révèle jamais si
une variable serveur existe. Préférez `${param:…}` pour tout ce que l'organisation doit gérer
elle-même. Détails :
[`${env:}` ne lit que les variables en liste blanche](/cli#env-allowlist).

:::warning Mise à niveau vers une version avec la liste blanche
Les références `${env:NAME}` existantes sont conservées, mais cessent de se résoudre tant que le
nom n'est pas listé : ces contrôles passent en rouge avec `unresolved secret reference: env:NAME`
à leur prochaine exécution, et réappliquer un fichier qui les porte est refusé. Définissez
`SP_CHECK_ENV_ALLOWLIST` sur le serveur et sur chaque agent de localisation privée avant ou juste
après la mise à niveau. Aucune migration n'est nécessaire. Voir la
[note de mise à niveau](/cli#env-allowlist) pour le conseil de rotation des secrets.
:::

### Deux choses qu'un plan vous signale {#two-things-a-plan-will-tell-you-about}

**`unmanaged` est une dérive, pas un accord.** Cela signifie que le contrôle existe mais qu'aucun
manifeste ne le possède encore. Pour une organisation qui n'a jamais exécuté `sp apply`, *tous* les
contrôles sont non gérés — donc une entrée unmanaged porte son diff de champs comme les autres, et
`sp checks diff` sort avec un code non nul pour un fichier qui ne correspond, peu importe qui
possède les contrôles.

**`escalationThreshold` est signalé mais ne peut pas être appliqué.** L'export le porte, mais
aucune requête d'écriture ne le fait, donc l'éditer dans le fichier suivi ne change rien sur
l'instance. Le plan signale la différence et avertit, en nommant le champ et les contrôles — plutôt
que de répondre `unchanged` pour un fichier qui diffère réellement. Tout le reste du document
s'applique normalement.

## Orthographes canoniques {#canonical-spellings}

Un fichier et un serveur peuvent écrire la même chose de deux manières. Là où c'est possible,
SolidPing accepte les deux et en émet une :

| | Écrit par l'export | Également accepté |
|---|---|---|
| Localisation privée | `@paris` | `@acme/paris` |
| Attente de statut HTTP | `expectedStatusCodes: [200]` | `expectedStatus: 200` |

**La forme unifiée `@location` est canonique.** `@acme/paris` (l'ancienne forme entièrement
qualifiée) est normalisée en `@paris` à l'entrée lorsque `acme` est votre propre organisation, et
refusée lorsqu'elle désigne celle de quelqu'un d'autre. Les deux sont *la même région* : un
fichier écrit de la manière longue se planifie comme `unchanged`, jamais comme un changement.

**`expectedStatusCodes` remplace `expectedStatus`.** Définir les deux est une erreur plutôt qu'une
préférence silencieuse, car le perdant serait une configuration morte qui paraît encore
significative.

## Placement régional {#region-placement}

Un contrôle placé automatiquement s'exporte avec `placement: auto` et ses `regionCount` et
`regionPool`, sans `regions` (ce sont le choix actuel de l'ordonnanceur, pas une partie du
document). `placement: auto` sans `regions` fait passer un contrôle épinglé existant au placement
automatique ; une liste `regions` explicite épingle un contrôle. Voir
[Placement régional](./region-placement.md).

`failQuorum` (`all`, `majority` ou un nombre) n'est exporté que lorsqu'il n'est pas la valeur par
défaut. Un document qui l'omet remet le contrôle sur la valeur par défaut, et le plan montre ce
changement.

`inverted` inverse le sens du résultat — un contrôle qui réussit est signalé indisponible et un
contrôle qui échoue disponible (voir [Résultat inversé](./check-types.md#inverted-result)).
Il n'est exporté sous `inverted: true` que lorsqu'il est défini ; l'omettre remet le contrôle sur
la valeur par défaut (`false`), et le plan montre le changement. Le round-trip fonctionne :
l'export le porte et un import ou un apply le restaure.

## Ce que signifie `secrets: stripped` {#what-secrets-stripped-means}

Chaque export porte `secrets: stripped`, et c'est une promesse sur deux ensembles de clés :

- **Secrets déclarés** — mots de passe, clés privées, `secretHeaders`, `basicAuth`,
  la map `secrets` d'un contrôle JS. Ils vivent chiffrés et n'apparaissent dans aucune réponse
  d'API non plus.
- **Champs rédigés à l'export** — clés parfaitement ordinaires au repos mais qui ne doivent pas
  atteindre un fichier commité : le token d'ingestion d'un contrôle email, et le `delivery_to`
  d'une sonde SMTP (qui en contient un).

Les deux sont **restaurés à l'import**, c'est pourquoi un export rédigé se réimporte proprement et
pourquoi le réappliquer ne fait jamais tourner un token ni ne casse un contrôle appairé. Le token
d'un contrôle email n'est jamais non plus *pris* dans un document : un contrôle existant garde le
sien, et un nouveau reçoit toujours un token frais du serveur, pour qu'une adresse entrante ne
puisse pas être transportée vers une autre instance. Un fichier marqué `secrets: stripped` n'est
pas un fichier incomplet, et le validateur ne le traite pas comme tel.

Un secret que vous voulez *vraiment* dans le contrôle de version appartient dans une référence :

```yaml
config:
  url: https://sso.acme.com/token
  method: POST
  body: "grant_type=password&username=probe&password=${param:sso-authtest-password}"
```

La référence est ce qui est stocké et ce qui ressort ; la valeur est résolue au moment où le
contrôle s'exécute. Gérez ces valeurs sous **Organization → Variables** ou avec `sp params set`.

### Valeurs générées {#generated-values}

Une référence `${var:NAME}` est remplacée par une valeur que SolidPing génère à chaque exécution.
Utilisez-la pour passer un CDN ou un proxy de cache qui, sinon, répondrait avec un 200 en cache
alors que l'origine est en panne.

| Nom | Valeur | Exemple |
|------|-------|---------|
| `${var:timestamp}` | Heure UTC, 17 chiffres `YYYYMMDDhhmmssSSS` | `20261012143005123` |
| `${var:iso8601}` | Heure UTC à la seconde | `2026-10-12T14:30:05Z` |
| `${var:uuid}` | UUID aléatoire (v4) | `3f6c1a2e-8b4d-4f0a-9c1e-2d7b5a9e0f13` |
| `${var:random}` | 8 caractères de `a-z0-9` | `k3x9q0az` |

```yaml
config:
  url: https://acme.com/health?cb=${var:timestamp}
  headers:
    X-Request-Id: ${var:uuid}
```

- Chaque occurrence d'un nom reçoit la même valeur au sein d'une exécution, et une nouvelle valeur
  à l'exécution suivante. Chaque région obtient la sienne.
- Les noms sont en minuscules. Un nom inconnu (`${var:UUID}`, `${var:foo}`) est refusé lors de la
  sauvegarde ou de la validation du contrôle.
- Le résultat stocke l'URL avec les valeurs générées. Un `${param:…}` dans la même URL y reste une
  référence, jamais le secret.
- Un agent déporté plus ancien que cette version ne connaît pas `${var:…}` : ses exécutions
  rapportent `unresolved secret reference: var:…` comme résultat d'erreur. Mettez d'abord à jour
  l'agent.

## Valider en CI {#validating-in-ci}

`POST /api/v1/orgs/:org/checks/validate` accepte un document entier — JSON ou YAML — et répond avec
**tous** les problèmes d'un coup :

```json
{
  "valid": false,
  "issues": [
    {"slug": "api", "field": "regions", "code": "REGION_FORMAT",
     "message": "region \"Paris!\" must be a slug or \"@private-location\""}
  ]
}
```

`code` est stable et `message` est de la prose, donc un pipeline se branche sur le code et jamais
sur la formulation. N'importe quel **membre** de l'organisation peut l'appeler — valider ne change
rien, et une tâche qui demande seulement « ce fichier est-il valide ? » ne devrait pas avoir
besoin d'un token capable de supprimer des contrôles. Ajoutez `?plan=true` (admin) pour obtenir le
plan de réconciliation dans le même appel.

Hors ligne, sans aucun token :

```bash
sp checks validate config.yaml
```

Cela exécute les propres règles du serveur, livrées dans le même binaire — et c'est tout l'intérêt.
Un validateur qui réimplémente les règles prend du retard le jour où un type de contrôle est
ajouté, puis signale l'export même du serveur comme cassé.

Deux règles nécessitent votre organisation et ne sont donc répondues que par le point de
terminaison : est-ce qu'une référence `${param:…}` se résout, et est-ce que le contrôle existe déjà.
La seconde importe parce qu'un document `secrets: stripped` omet légitimement un secret déclaré
pour un contrôle qui existe (l'import le restaure) et illégitimement pour un qui n'existe pas.
Hors ligne, `sp checks validate` suppose que le contrôle existe ; envoyez le fichier au point de
terminaison lorsque vous voulez la réponse que donnera le chemin d'écriture.

Intégrez `sp` dans un pipeline depuis les archives de version ou l'image — voir
[la page CLI](../cli.md#installing).

## Réconcilier, et supprimer en toute sécurité {#reconciling-and-deleting-safely}

`sp apply` ajoute ce qu'`import` ne fait délibérément pas : la **suppression par absence**, dans un
périmètre que vous acceptez explicitement. Un apply tamponne chaque contrôle qu'il possède avec une
étiquette réservée, et seuls les contrôles portant cette étiquette sont jamais supprimés. Tout ce
que vous avez créé à la main apparaît dans le plan comme `unmanaged` et est laissé tranquille.

Supprimer davantage exige `--prune`, et est plafonné (10 par défaut) sauf si vous passez
`--force` — un mauvais manifeste ne peut pas effacer discrètement une flotte entière.

```bash
sp apply -f config.yaml --dry-run          # plan only
sp apply -f config.yaml                    # prompts, then applies
sp apply -f config.yaml --prune --yes      # non-interactive, deletes by absence
```

## Modèles de contrôles {#check-templates}

Les étiquettes réservées de [modèles de contrôles](/features/check-templates)
(`solidping-template` et ses sœurs `-linked`, `-source`, `-hash`) sont
écrites par SolidPing uniquement. `apply` et `import` conservent celles stockées
d'un contrôle existant quoi que dise le document, les retirent d'un contrôle
qu'ils créent, et le signalent dans leurs avertissements au lieu de faire échouer
le document. Elles n'apparaissent jamais comme un changement dans un plan.

## Au-delà des contrôles : canaux, fenêtres de maintenance et pages de statut {#beyond-checks-channels-maintenance-windows-and-status-pages}

Un manifeste peut aussi porter `channels`, `maintenanceWindows` et `statusPages` à côté de
`checks` (même `version`). Au moins un genre doit être non vide, donc un manifeste de seules pages
de statut est valide. Un genre dont le tableau est absent ou vide n'**est pas réconcilié du tout** :
il n'est jamais élagué, vous pouvez donc gérer un genre par fichier.

```yaml
version: 2
organization: prod            # the manifest name; owns every row it creates
checks:
  - { name: Web, slug: web, type: http, config: { url: https://acme.example } }
channels:
  - slug: ops-alerts
    name: Ops alerts
    type: ntfy
    settings:
      topic: acme-ops
      auth_token: ${env:ACME_NTFY_TOKEN}
maintenanceWindows:
  - slug: nightly-patching
    title: Nightly patching
    startAt: 2030-01-01T02:00:00Z
    endAt: 2030-01-01T03:00:00Z
    recurrence: daily
    checks: [web]              # check slugs
statusPages:
  - slug: public
    name: Public status
    visibility: public
    sections:
      - { slug: core, name: Core, checks: [web] }
```

- **Identité.** Les pages de statut correspondent sur `slug`. Les canaux et fenêtres de maintenance
  ont un `slug` facultatif, unique par organisation (définissable aussi via l'API) ;
  `sp apply` correspond dessus. Une ligne sans slug n'est jamais touchée, sauf qu'une entrée de
  manifeste dont le slug est inutilisé adopte une ligne sans slug portant exactement le même nom
  (title pour une fenêtre) lorsque cela est sans ambiguïté, pour qu'un manifeste d'amorçage ne
  crée pas de doublons.
- **Propriété.** Chaque ligne qu'un apply écrit est tamponnée avec le nom du manifeste
  (`managed_by`). `--prune` ne supprime que les lignes possédées par le manifeste, sous le même
  plafond de suppression (compté sur tous les genres). Une ligne existante avec le slug mais un
  autre propriétaire apparaît comme `unmanaged` dans le plan et est adoptée par l'apply, comme un
  contrôle.
- **Ordre.** Contrôles, canaux, fenêtres de maintenance, pages de statut ; le prune exécute pages,
  fenêtres, canaux. Les références (`checks:` d'une fenêtre ou d'une section) sont des slugs de
  contrôles, résolus après les contrôles du même manifeste, pour qu'une fenêtre puisse référencer
  un contrôle créé par le même apply. Une référence inconnue refuse le manifeste entier avant que
  quoi que ce soit soit écrit.
- **Sections de page de statut.** `sections` fait autorité lorsqu'il est présent (les sections
  absentes en sont retirées ; les ressources suivent l'ordre du manifeste) ; omettez-le pour laisser
  les sections d'une page tranquilles.
- **Secrets de canaux.** Écrivez des références `${env:NAME}` ou `${param:key}`, jamais des valeurs.
  Les expéditeurs de notifications ne résolvent pas les références au moment de l'envoi, donc les
  références d'un canal sont résolues **au moment où le manifeste est appliqué** et la valeur est
  stockée chiffrée comme tout secret de canal ; faire tourner le secret signifie réappliquer. Le
  plan masque les paramètres secrets. Une référence n'est acceptée que sous un paramètre que le
  type de canal conserve chiffré (par exemple `auth_token` pour ntfy, `access_token` pour Slack) ou
  sous son URL de webhook : sous tout autre paramètre, comme les `headers` simples d'un webhook,
  l'apply est refusé, car ce paramètre est stocké en clair.
- **URL et en-têtes de webhook.** Un export garde le schéma et l'hôte d'une URL de webhook ainsi que
  les noms des `headers` simples d'un webhook, et remplace le reste par `…` (les valeurs d'en-têtes
  sont masquées depuis la version qui suit la v0.77.0). À l'apply, `…` signifie « garder la valeur
  stockée », en-tête par en-tête : vous pouvez donc en changer un et laisser les autres masqués. Un
  en-tête masqué sans valeur stockée est refusé : donnez-lui une vraie valeur. Un en-tête qui porte
  un identifiant secret, comme `Authorization`, a sa place dans `secretHeaders`, qui est stocké
  chiffré, n'est jamais exporté et accepte une référence `${env:NAME}` ou `${param:key}`.

`sp checks export --all-kinds` (API : `GET /orgs/:org/export`) écrit les quatre genres depuis une
organisation réelle. Les secrets sont omis (`secrets: stripped`) ; un canal ou une fenêtre sans
slug en reçoit un dérivé de son nom. Le plan imprimé par `sp apply` est groupé par genre. Le point
de terminaison neutre par genre est `POST /orgs/:org/apply` ;
`POST /orgs/:org/checks/apply` continue de fonctionner.
