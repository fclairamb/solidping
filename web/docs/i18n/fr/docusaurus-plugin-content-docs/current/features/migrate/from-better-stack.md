---
sidebar_position: 2
title: Migrer depuis Better Stack
description: Importez vos moniteurs et heartbeats Better Stack dans SolidPing avec un seul jeton d'API.
---

# Migrer depuis Better Stack

SolidPing lit votre compte [Better Stack](https://betterstack.com/uptime) via son
API publique et convertit chaque moniteur **et** chaque heartbeat en contrôle
SolidPing. Vous collez un seul jeton d'API ; nous nous occupons du reste.

## Où trouver votre jeton d'API {#where-to-find-your-api-token}

1. Connectez-vous à Better Stack et ouvrez **Uptime**.
2. Allez dans **Settings → API tokens** (`https://uptime.betterstack.com/team/…/api-tokens`).
3. Créez un jeton — l'accès en lecture suffit — et copiez-le.

:::info Le jeton n'est jamais stocké
Le jeton est envoyé une seule fois, utilisé comme identifiant bearer pour lire
`/api/v2/monitors` et `/api/v2/heartbeats`, puis jeté. SolidPing ne l'écrit jamais
dans la base de données, ne le journalise jamais et ne le renvoie jamais dans un
message d'erreur. Révoquez-le dans Better Stack une fois la migration terminée.
:::

## Importer {#import-it}

1. Ouvrez **Checks** dans le tableau de bord et cliquez sur **Import**.
2. Choisissez **Better Stack (API token)** comme source.
3. Collez le jeton et cliquez sur **Import preview** — rien n'est encore écrit.
4. Passez en revue ce qui serait créé et la liste des éléments qui ne se sont pas
   mappés exactement.
5. Confirmez.

Via l'API :

```bash
curl -s -X POST \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"token":"YOUR_BETTER_STACK_TOKEN"}' \
  'https://your-instance/api/v1/orgs/myorg/checks/import/convert?source=betterstack&dryRun=true' | jq '.'
```

Retirez `&dryRun=true` pour appliquer. L'endpoint exige un jeton **d'admin
d'organisation**.

## Correspondances {#what-maps}

| `monitor_type` Better Stack | SolidPing |
|---|---|
| `status`, `expected_status_code` | `http` |
| `keyword` | `http`, le corps doit contenir le mot-clé |
| `keyword_absence` | `http`, le corps ne doit **pas** contenir le mot-clé |
| `ping` | `icmp` |
| `tcp` | `tcp` |
| `udp` | `udp` |
| `smtp` | `smtp` |
| `pop` | `pop3` |
| `imap` | `imap` |
| `dns` | `dns` |

| Champ Better Stack | SolidPing |
|---|---|
| `pronounceable_name` | nom du contrôle (le slug en est dérivé) |
| `check_frequency` | période du contrôle |
| `request_timeout` | délai d'expiration du vérificateur |
| `http_method`, `request_body` | méthode et corps HTTP |
| `request_headers` | en-têtes HTTP — ceux qui ressemblent à des identifiants (`Authorization`, `Cookie`, `X-Api-Key`, tout en-tête `token` / `secret` / `password`) atterrissent dans le champ de headers secrets **chiffré**, avec un avertissement d'import chacun |
| `required_keyword` | le corps doit / ne doit pas contenir |
| `expected_status_codes` | codes de statut attendus |
| `paused` | le contrôle est importé **désactivé** |
| `ip_version` | `ipVersion` — mais voir l'avertissement ci-dessous |

:::warning `ip_version` n'a pas la même signification des deux côtés
Dans Better Stack, un `ip_version` **non défini** signifie *surveillance à la fois
en IPv4 et en IPv6*. Dans SolidPing, un contrôle sonde **une** famille — `auto`
signifie « en choisir une », exactement comme cela a toujours été (voir
[Version IP](/features/check-types#ip-version)).

Les moniteurs qui ont épinglé `ipv4` ou `ipv6` sont importés épinglés. Les moniteurs
qui l'ont laissé non défini sont importés comme `auto`, et l'aperçu d'import indique
combien — car ce sont eux dont la couverture est silencieusement divisée par deux.
Créez un second contrôle épinglé à `ipv6` pour chaque cible où la joignabilité IPv6
compte.

Une valeur épinglée sur un type que SolidPing ne peut pas épingler (par exemple
`dns`) est rapportée comme son propre avertissement plutôt qu'abandonnée
silencieusement.
:::

### Heartbeats {#heartbeats}

Chaque heartbeat devient un [contrôle heartbeat](/features/check-types) SolidPing :

| Better Stack | SolidPing |
|---|---|
| `name` | nom du contrôle |
| `period` | l'intervalle de ping attendu (période du contrôle) |
| `grace` | la période de confirmation d'incident |
| `paused` | le contrôle est importé désactivé |

:::warning Redirigez vos tâches cron
SolidPing émet ses **propres** URL de ping — les URL de heartbeat Better Stack ne
fonctionneront pas. Après l'import, ouvrez chaque contrôle heartbeat, copiez sa
nouvelle URL de ping, et mettez à jour la tâche cron ou l'agent qui pousse vers elle.
:::

## Ce qui ne se mappe pas {#what-does-not-map}

Rapporté comme avertissements dans l'aperçu d'import :

- **Moniteurs `playwright`** — les parcours navigateur ne sont pas convertis.
  Recréez-les comme contrôles navigateur SolidPing.
- **Identifiants basic-auth** (`auth_username` / `auth_password`) — délibérément
  jamais importés. SolidPing possède un champ pour eux, mais un import ne doit pas
  re-persister silencieusement des secrets lus dans le compte d'un autre fournisseur.
  Ressaisissez-les sur le contrôle.
- **`verify_ssl: false` et `follow_redirects: false`** — SolidPing vérifie les
  certificats et suit les redirections.
- **Groupes de moniteurs** — assignez un groupe de contrôles SolidPing à la main
  après l'import.
- **`ssl_expiration` / `domain_expiration`** — dans SolidPing ce sont des contrôles
  dédiés `ssl` et `domain` ; ajoutez-en un par hôte.
- **Politiques d'escalade et astreintes** — configurez
  [l'astreinte](/features/on-call) de SolidPing séparément.

## Après l'import {#after-the-import}

Les contrôles créés ainsi portent le libellé `solidping-managed=betterstack`, pour
que vous puissiez filtrer dessus et relancer l'import pendant que vous êtes encore
en cours de bascule.
