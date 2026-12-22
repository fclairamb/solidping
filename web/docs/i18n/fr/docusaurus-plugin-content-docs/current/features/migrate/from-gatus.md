---
sidebar_position: 1
title: Migrer depuis Gatus
description: Importez vos endpoints config.yaml de Gatus dans SolidPing comme contrôles, en un seul collage.
---

# Migrer depuis Gatus

SolidPing importe directement un `config.yaml`
[Gatus](https://github.com/TwiN/gatus) : chaque entrée de la liste `endpoints:`
devient un contrôle SolidPing, conditions comprises. Rien ne doit être recréé à
la main.

## Où trouver votre configuration {#where-to-find-your-configuration}

Gatus n'a pas d'API d'export de configuration — son API d'exécution renvoie des
statuts, pas des définitions d'endpoints — donc le fichier YAML lui-même est la
source de vérité.

- **Docker / Compose** : le fichier que vous montez à `/config/config.yaml`.
- **Kubernetes** : la ConfigMap montée par le pod Gatus
  (`kubectl get configmap gatus-config -o jsonpath='{.data.config\.yaml}'`).
- **Installation binaire** : `config/config.yaml` à côté du binaire, ou ce que
  `GATUS_CONFIG_PATH` désigne.

Si vous répartissez votre configuration dans un répertoire `config/`,
concaténez les fichiers contenant des entrées `endpoints:` en un seul document
avant l'import.

## Importer {#import-it}

1. Ouvrez **Contrôles** dans le tableau de bord et cliquez **Importer**.
2. Choisissez **Gatus (config.yaml)** comme source.
3. Collez le YAML, ou cliquez **Téléverser un fichier**.
4. Cliquez **Aperçu de l'import**. Rien n'est encore écrit : vous voyez
   exactement ce qui serait créé, ce qui serait mis à jour, et tout ce qui ne
   correspond pas proprement.
5. Revoyez les avertissements, puis confirmez.

Réimporter le même fichier plus tard est sûr — les contrôles sont appariés par
slug et mis à jour sur place, jamais dupliqués.

Vous préférez l'API ? Ce n'est qu'un appel :

```bash
curl -s -X POST \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/yaml' \
  --data-binary @config.yaml \
  'https://your-instance/api/v1/orgs/myorg/checks/import/convert?source=gatus&dryRun=true' | jq '.'
```

Retirez `&dryRun=true` pour appliquer. Le point d'accès exige un token
**admin d'organisation**.

## Correspondances {#what-maps}

| Gatus | SolidPing |
|---|---|
| scheme de `endpoints[].url` `http(s)://` | un contrôle `http` |
| `tcp://`, `tls://`, `starttls://` | un contrôle `tcp` (TLS activé pour `tls`/`starttls`) |
| `udp://` | un contrôle `udp` |
| `icmp://`, `ping://` | un contrôle `icmp` |
| `ssh://` | un contrôle `ssh` |
| `ws://`, `wss://` | un contrôle `websocket` |
| un bloc `dns:` | un contrôle `dns` (`url` devient le résolveur) |
| `name`, `group`, `enabled` | nom/slug du contrôle, groupe de contrôles, drapeau d'activation |
| `interval` | période du contrôle |
| `method`, `body`, `headers`, `client.timeout` | les réglages de la requête HTTP — ceux qui ressemblent à des identifiants (`Authorization`, `Cookie`, `X-Api-Key`, tout en-tête `token` / `secret` / `password`) atterrissent dans le champ de secrets d'en-têtes **chiffré**, avec un avertissement d'import chacun |

### Conditions {#conditions}

| Condition Gatus | SolidPing |
|---|---|
| `[STATUS] == 200` | statut attendu |
| `[STATUS] == any(200, 301)`, `[STATUS] == 2XX` | codes de statut attendus |
| `[BODY] == value` / `!= value` | le corps doit contenir / ne doit pas contenir |
| `[BODY] == pat(*glob*)` | regex du corps |
| `[BODY].path == value` (et `!=`, `>`, `>=`, `<`, `<=`) | une assertion JSONPath |
| `has([BODY].path) == true/false` | une assertion `exists` / `not_exists` |
| `[CERTIFICATE_EXPIRATION] > 48h` | un contrôle `ssl` séparé avec ce seuil |
| `[DOMAIN_EXPIRATION] > 720h` | un contrôle `domain` séparé avec ce seuil |
| `[CONNECTED] == true`, `[DNS_RCODE] == NOERROR` | implicite — chaque contrôle SolidPing asserte déjà la joignabilité |

## Ce qui ne correspond pas {#what-does-not-map}

Ceux-ci sont signalés comme avertissements dans l'aperçu d'import ; sauf
mention contraire, le contrôle est quand même importé.

- **Conditions `[RESPONSE_TIME]` et `[IP]`** — SolidPing enregistre le temps de
  réponse comme métrique plutôt que comme condition de réussite/échec.
- **Conditions `len([BODY].path)`** — pas d'équivalent direct.
- **`alerts:`** — les liaisons de notification ne sont pas importées. Configurez
  les [intégrations](/features/incidents) SolidPing après l'import.
- **`external-endpoints:`** — les endpoints push de Gatus. Recréez-les comme
  contrôles heartbeat SolidPing.
- **`client.insecure` / `client.ignore-redirect`** — SolidPing vérifie les
  certificats et suit les redirections.
- **Endpoints `sctp://`** — pas d'équivalent dans SolidPing ; l'endpoint est ignoré.
- **Identifiants SSH** — délibérément jamais importés. SolidPing a des champs
  pour eux, mais un import ne doit pas re-persister silencieusement des secrets
  copiés hors d'un fichier de config étranger. Ressaisissez-les sur le contrôle.

## Après l'import {#after-the-import}

Les contrôles créés ainsi portent le label `solidping-managed=gatus`, pour
pouvoir les filtrer et relancer l'import à mesure que votre config Gatus évolue.
