---
sidebar_position: 12
title: Placement par région
---

# Placement par région

Chaque contrôle s'exécute depuis une ou plusieurs régions. Un contrôle est
placé de deux manières :

|                          | Épinglé | Automatique |
|---|---|---|
| Qui choisit les régions  | Vous, explicitement | SolidPing |
| Quand une région tombe hors ligne | Le contrôle cesse de recevoir des résultats et affiche **Aucune donnée** | Le contrôle est déplacé vers une région saine en moins d'une minute |
| Localisations privées    | Oui | Jamais |

## Placement automatique (le défaut) {#automatic-placement-the-default}

Un nouveau contrôle sans liste de régions est placé **automatiquement** sur
**2 régions** (`regionCount`). SolidPing considère les régions dans cet ordre :

1. les régions par défaut de votre organisation ;
2. les régions par défaut de la plateforme ;
3. toutes les autres régions ;

et ne garde que celles qui :

- appartiennent au `regionPool` du contrôle, quand vous en définissez un (vide
  signifie toute région cloud) ;
- peuvent exécuter le contrôle : un contrôle `browser` a besoin d'une région
  avec Chrome headless, une cible `ipVersion: ipv6` d'une région avec sortie
  IPv6 ;
- sont saines à cet instant (un worker vivant, aucune panne en cours).

Il prend ensuite les N premières. Les mêmes entrées donnent toujours le même
placement.

`regionCount` est réduit, avec un avertissement dans la réponse et dans le
formulaire, lorsque moins de régions peuvent exécuter le contrôle, ou lorsque
la limite de contrôles-par-minute de votre offre n'accueille que moins
d'exécutions par période (chaque région exécute le contrôle une fois par
période).

### Quand une région tombe hors ligne {#when-a-region-goes-offline}

SolidPing évalue chaque région une fois par minute. Lorsqu'une région a des
contrôles assignés et aucun worker vivant (environ 5 minutes après la dernière
détection de son worker), chaque contrôle placé automatiquement qui s'y exécute
est déplacé :

- vers la prochaine région saine dans son propre ordre qu'il n'utilise pas déjà ;
- sa nouvelle exécution est due immédiatement ;
- un événement **Check Moved to Another Region** (`check.placement_changed`)
  enregistre `from`, `to` et la raison, et s'affiche sur la page du contrôle
  comme historique de placement.

Un contrôle sans région saine restante conserve son placement et affiche
**Aucune donnée**, exactement comme un contrôle épinglé, et est retenté chaque
minute tant que la région reste hors ligne. **Un contrôle ne revient jamais de
lui-même** quand la région se rétablit : les placements restent stables, ce qui
maintient aussi la stabilité du calendrier de chaque contrôle.

## Placement épinglé {#pinned-placement}

Choisir vous-même les régions (**Choisir les régions** dans le formulaire du
contrôle, ou une liste `regions` explicite via l'API) épingle le contrôle : il
s'exécute exactement depuis ces régions et n'est jamais déplacé. Si une région
épinglée tombe hors ligne, le contrôle affiche **Aucune donnée** et les
administrateurs de votre organisation en sont informés par e-mail.

Les localisations privées (`@my-location`) sont toujours épinglées : leurs
identifiants sont scellés aux agents de cette localisation et la cible peut
n'être joignable que depuis l'intérieur de celle-ci.

## Bascule {#switching}

- **Un contrôle :** dans le formulaire du contrôle, **Choisir les régions** le
  épingle et **Utiliser le placement automatique** le rend automatique. Via
  l'API, `PATCH` avec `"placement": "auto"` (il conserve ses régions et son
  nombre de régions actuels) ou `"placement": "pinned"` (il conserve ses
  régions actuelles), ou une liste `regions` explicite pour l'épingler
  ailleurs. `"regions": []` remet un contrôle au placement par défaut.
- **Tous les contrôles épinglés à la fois :** **Placement automatique** sur la
  liste des contrôles. Chaque contrôle conserve son nombre de régions, et ses
  régions tant qu'elles sont saines, si bien que son coût ne change pas ; il
  gagne un basculement. Les contrôles sur une localisation privée restent
  épinglés.
- **Épingler plusieurs contrôles aux mêmes régions :** **Définir les
  régions…** dans le menu ⋯ de la liste des contrôles ouvre une boîte de
  dialogue avec un sélecteur de régions. Elle s'applique aux contrôles
  actuellement correspondant aux filtres de la liste (type, statut, groupe,
  recherche) et montre combien cela représente avant confirmation.
- **Via l'API, plusieurs contrôles à la fois :**
  `PATCH /api/v1/orgs/{org}/checks` avec
  `{"checkUids": [...], "changes": {...}, "dryRun": false}` applique `changes`,
  façonné comme un corps de `PATCH` mono-contrôle, à chaque contrôle listé
  (au plus 1000). Par exemple `{"placement": "auto"}`,
  `{"regions": ["eu-fr-paris"]}`, `{"enabled": false}` ou
  `{"period": "00:05:00"}`. Une mise à jour en masse accepte `enabled`,
  `resolveOpenIncidents`, `period`, `checkGroupUid` (un groupe de
  l'organisation, ou `""` pour dégrouper), `placement`, `regions`,
  `regionCount`, `regionPool`, `confirmationPeriodSeconds` et
  `recoveryPeriodSeconds` ; tout autre champ est refusé. La réponse liste les
  contrôles mis à jour dans `data` et ceux `skipped` avec leur raison
  (`not_found`, `read_only`, `rejected` avec le message de validation,
  `error`), plus les `warnings` qu'une mise à jour simple renverrait.
  `"dryRun": true` exécute toutes les validations sans écrire.
- `POST /api/v1/orgs/{org}/checks/auto-placement` est déprécié et sera retiré
  après le 2026-12-15 : utilisez le `PATCH` en masse avec
  `{"placement": "auto"}`.

Les contrôles créés avant l'existence du placement automatique sont épinglés,
avec une exception : un contrôle dont les régions étaient exactement les
régions par défaut de la plateforme (personne ne les a choisies) a été basculé
en placement automatique avec les mêmes régions et le même nombre de régions.

## Confirmation multi-régions (`failQuorum`) {#confirming-across-regions-failquorum}

Lorsqu'un contrôle s'exécute depuis plusieurs régions, `failQuorum` indique
combien d'entre elles doivent échouer, pendant toute la période de
confirmation, avant que le contrôle soit **down** et qu'un incident s'ouvre.

| `failQuorum` | Signification |
|---|---|
| `default` | toutes les régions pour 1 ou 2 régions, la majorité pour 3 ou plus |
| `all` | chaque région. Toute région qui réussit relance la confirmation |
| `majority` | plus de la moitié : 2 sur 3, 3 sur 4, 3 sur 5 |
| un nombre | autant de régions (plafonné au nombre de régions du contrôle) |

Avec 3 régions et le défaut (2 sur 3) :

- une région en échec : le contrôle affiche **Problème régional** (un
  `warning`) avec la région en échec. Pas d'incident, pas de notification.
- deux régions en échec pendant la période de confirmation : le contrôle est
  **down** et un incident s'ouvre.
- le rétablissement fonctionne de la même manière : l'incident se résout dès
  que moins de 2 régions ont été en échec pendant la période de rétablissement.
  Une région toujours en échec s'affiche alors comme problème régional.

Seules les régions actuelles du contrôle comptent. Lorsqu'un contrôle est
déplacé vers une autre région, ce que l'ancienne région a rapporté en dernier
est ignoré, et la nouvelle région compte dès qu'elle rapporte. Une région
silencieuse plus longtemps que le seuil « Aucune donnée » (3 périodes, au moins
5 minutes) ne compte pas non plus.

Depuis la v0.78, un contrôle qui exige l'échec de toutes ses régions (2 régions
avec le défaut, ou `all`) suit la même règle quand ses régions se contredisent :

- une région reste en échec pendant qu'une autre réussit : le contrôle est
  **validating** pendant la période de confirmation, puis affiche **Problème
  régional** jusqu'à ce que les régions s'accordent. Aucun incident ne s'ouvre.
- un incident déjà ouvert se résout dès qu'une région a réussi pendant la
  période de rétablissement, même si une autre région est toujours en échec.

Avec une période de confirmation de 0, l'incident s'ouvre quand la dernière
région confirme l'échec, et non dès la première région en échec. Pour ouvrir un
incident dès une région en échec, réglez `failQuorum` sur `1`. Sur la page de statut publique, un problème régional
s'affiche comme un avertissement, comme tout autre.

## API et config-as-code {#api-and-config-as-code}

| Champ | Signification |
|---|---|
| `placement` | `pinned` ou `auto` |
| `regionCount` | automatique uniquement : combien de régions exécutent le contrôle |
| `regionPool` | automatique uniquement : régions cloud candidates ; vide signifie toutes |
| `regions` | où le contrôle s'exécute maintenant : votre liste quand épinglé, le placement courant quand automatique |
| `failQuorum` | `default`, `all`, `majority` ou un nombre (chaîne ou nombre JSON) |
| `effectiveFailQuorum` | lecture seule : ce à quoi `failQuorum` se résout pour les régions actuelles |

Un contrôle placé automatiquement s'exporte en `placement: auto` avec son
`regionCount` et son `regionPool`, et **sans** `regions` : celles-ci
appartiennent au planificateur, et les réimporter épinglerait le contrôle.
Dans un document, `placement: auto` sans `regions` a un sens : il bascule un
contrôle épinglé existant vers le placement automatique.
`placement: auto` accompagné d'une liste `regions` est refusé
(`INVALID_PLACEMENT`).
