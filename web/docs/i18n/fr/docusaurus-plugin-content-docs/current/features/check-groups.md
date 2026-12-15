---
sidebar_position: 10
title: Groupes de contrôles
---

# Groupes de contrôles

Les groupes de contrôles vous permettent d'organiser des contrôles liés — tout ce qui se trouve derrière un service, un client ou un environnement — dans une collection nommée. Les groupes gardent les longues listes de contrôles navigables et pilotent deux comportements qui comptent pendant une panne : la **pagination groupée** et l'**affichage groupé des incidents**.

## Ce qu'est un groupe {#what-a-group-is}

Un groupe de contrôles possède un nom, un slug compatible URL, une description facultative et un ordre de tri. Chaque contrôle appartient facultativement à exactement un groupe via son `checkGroupUid` (un contrôle sans groupe est dit non groupé). Le groupe compte combien de contrôles il contient directement (`checkCount`, sous-groupes exclus).

## Sous-groupes {#sub-groups}

Un groupe peut se situer à l'intérieur d'un autre groupe, jusqu'à **trois niveaux** de profondeur : par exemple *Platform → Payments → Card API*. Un groupe sans parent est un groupe de premier niveau.

Tout ce qui cible un groupe couvre l'intégralité de son sous-arbre :

- les listes de contrôles et d'incidents filtrées par un groupe montrent aussi les contrôles de ses sous-groupes ;
- une fenêtre de maintenance, une section ou un composant de page de statut, un SLO, un rapport ou un incident déclaré ciblés sur un groupe couvrent ses sous-groupes ;
- le statut du groupe et `memberStatusCounts` agrègent tous les contrôles activés en dessous (`checkCount` reste le décompte direct) ;
- un sous-groupe sans politique d'escalade propre hérite de celle de l'ancêtre le plus proche (voir [Politique d'escalade au niveau du groupe](#group-level-escalation-policy)).

Choisissez le parent dans le champ **Parent group** du formulaire du groupe, ou définissez `parentUid` (UID ou slug de groupe) via l'API. Lors d'une mise à jour, un `parentUid` vide ramène le groupe au premier niveau, et un groupe se déplace toujours avec ses sous-groupes. Un déplacement qui placerait un groupe sous lui-même ou sous l'un de ses sous-groupes, ou qui dépasserait trois niveaux, est refusé avec un `VALIDATION_ERROR`. La suppression d'un groupe remonte ses sous-groupes à son parent, avec leurs contrôles ; les contrôles directs du groupe supprimé sont retirés du groupe et ne sont plus groupés (la confirmation de suppression indique combien).

Dans la liste des contrôles, les sous-groupes apparaissent dans la section de leur parent ; replier un parent les masque, et les flèches de déplacement haut/bas réordonnent un groupe parmi ses frères.

### Qui peut modifier un groupe {#who-can-edit-a-group}

Les membres dotés du rôle user ou supérieur modifient tous les groupes. Une [équipe](./teams.md) avec le droit edit sur un groupe permet à ses membres, viewers compris, de modifier ce groupe, ses sous-groupes et leurs contrôles. La page de modification du groupe liste ces équipes.

### Le slug est l'identifiant stable pour le scripting {#the-slug-is-the-stable-identifier-for-scripting}

Les requêtes `GET`/`PATCH`/`DELETE` acceptent dans l'URL soit l'UID du groupe, soit son slug, et c'est le slug qui apparaît dans les payloads d'incident sous la forme `checkGroupSlug`. Cela fait du slug — et non de l'UID — l'identifiant à mettre dans les scripts DevOps, les tâches de CI et les autres outils qui adressent un groupe par son nom. La page de modification d'un groupe du tableau de bord et la boîte de dialogue « New Group » permettent tous deux de le définir directement (dérivé automatiquement du nom si vous le laissez vide à la création) ; changer le slug d'un groupe existant casse tout ce qui utilise encore l'ancien, puisqu'il n'existe aucune redirection d'un ancien slug vers un nouveau.

## Statut du groupe {#group-status}

Chaque groupe porte aussi un `status` dérivé, calculé à la lecture, ainsi qu'une répartition `memberStatusCounts` (statut filaire → nombre), calculés à partir de ses contrôles membres **activés** — aucun nouvel état stocké, et rien qui change l'alerting (voir [Affichage groupé des incidents](#group-incident-correlation) ci-dessous). Les contrôles désactivés et supprimés n'affectent jamais l'agrégation.

| Membres activés | Statut du groupe |
|---|---|
| Aucun, ou tous `created` | `created` |
| Tous `down` | `down` |
| Certains (pas tous) `down` | `degraded` |
| Aucun `down`, au moins un `validating` | `validating` |
| Aucun `down`/`validating`, au moins un `warning` | `warning` |
| Sinon, au moins un `stale` (aucune donnée) | `stale` |
| Sinon, au moins un `up` | `up` |

Le membre le plus mauvais l'emporte : `down` > `validating` > `warning` > `stale` > `up`. Un groupe dont tous les membres ont cessé de remonter des données affiche `stale`, jamais `created`.

Cela reflète le vocabulaire de statut propre à un contrôle, de sorte que les mêmes couleurs et étiquettes de statut s'appliquent — un groupe se lit comme une seule entité, et non quatre.

## Politique d'escalade au niveau du groupe {#group-level-escalation-policy}

Un groupe peut porter sa propre politique d'escalade que les contrôles membres héritent. La résolution de l'escalade parcourt une chaîne, du plus spécifique au plus général :

1. La politique d'escalade **propre au contrôle**, si elle est définie.
2. Sinon la politique d'escalade **du groupe**, si le contrôle appartient à un groupe qui en a une.
   Un sous-groupe sans politique utilise celle de son parent, puis celle de son grand-parent.
3. Sinon la politique par défaut **de l'organisation**, si elle est configurée.
4. Sinon, aucune escalade.

Cela signifie que vous pouvez définir le comportement de notification une fois par groupe de services au lieu de le faire par contrôle, tout en le surchargeant sur un contrôle individuel au besoin.

## Pagination groupée {#grouped-pagination}

Lorsque les contrôles sont groupés, le tableau de bord pagine par groupe plutôt que d'aplatir le tout en une longue liste, si bien que vous voyez les contrôles d'un service ensemble et pouvez feuilleter de nombreux contrôles sans perdre cette structure.

## Vue par hôte {#by-host-view}

Les groupes sont ce que vous en avez fait — souvent organisés par *type* de contrôle (« expiration de certificat TLS » pour 40 hôtes) plutôt que par hôte, de sorte que le groupement qui correspond le mieux à la corrélation réelle des pannes — tout ce qui sonde le même hôte — peut ne exister nulle part dans votre structure de groupes. Le bouton à bascule **Group by: Groups / Host** de la liste des contrôles bascule vers une vue par hôte sans vous obliger à réorganiser quoi que ce soit : chaque contrôle est rangé selon son `targetHost` dérivé — le champ `host` de la configuration s'il est présent, sinon le nom d'hôte analysé depuis `url`, sinon `target` — les contrôles n'ayant aucun de ces champs (p. ex. les contrôles passifs heartbeat/email) figurant dans une section finale « No host ».

`targetHost` est **dérivé à la lecture, non stocké** : il est recalculé à partir de la configuration de chaque contrôle à chaque réponse, de sorte que renommer un hôte dans la configuration d'un contrôle déplace celui-ci vers une autre section au prochain chargement de la page — il n'y a rien à migrer ni à garder synchronisé. Cela n'a aucun effet sur l'alerting, les groupes ou les pages de statut ; c'est purement une vue du tableau de bord. L'API de la liste des contrôles accepte aussi `?sort=targetHost` si vous voulez feuilleter vous-même les contrôles dans l'ordre des hôtes.

## Affichage groupé des incidents {#group-incident-correlation}

Les incidents sont toujours par contrôle : un membre d'un groupe qui échoue ouvre son propre incident et notifie ses propres canaux. Le groupement apparaît là où il aide plutôt que dans les données — le tableau de bord liste les incidents actifs d'un groupe sous un en-tête *« RabbitMQ — 2/6 down »*, et un groupe publié comme un seul composant de page de statut produit un incident public quel que soit le nombre de membres en panne. Voir [Gestion des incidents](/features/incidents#group-incidents-correlated-outages) pour les détails, y compris ce qui a changé en v0.18.0.

## Gestion des groupes {#managing-groups}

Créez, listez, mettez à jour et supprimez des groupes depuis le tableau de bord ou l'API REST :

```bash
# List groups
curl -H "Authorization: Bearer $TOKEN" \
  http://localhost:4000/api/v1/orgs/default/check-groups

# Create a group
curl -X POST http://localhost:4000/api/v1/orgs/default/check-groups \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"Payments API","slug":"payments-api","description":"Everything behind checkout"}'

# Create a sub-group under it (parentUid takes a UID or a slug)
curl -X POST http://localhost:4000/api/v1/orgs/default/check-groups \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"Card API","parentUid":"payments-api"}'
```

## Affecter un contrôle à un groupe {#assigning-a-check-to-a-group}

Il y a quatre moyens, et tous écrivent le même champ :

- **Le formulaire du contrôle.** Ouvrez un contrôle (ou créez-en un) et choisissez un groupe dans le champ **Group**. Le champ est toujours là — si vous n'avez pas encore de groupes, il l'indique et propose d'en créer un sur place.
- **Un lien de nouveau contrôle prérempli.** `/orgs/<org>/checks/new?group=<slug>` ouvre le formulaire avec ce groupe déjà sélectionné — pratique depuis un runbook ou une page wiki.
- **L'action de ligne Change group** de la liste des contrôles, pour un contrôle déjà existant.
- **L'API**, en définissant `checkGroupUid` à la création ou à la mise à jour. Les documents config-as-code portent le même champ.

## Groupes vs étiquettes {#groups-vs-labels}

Un contrôle appartient à **un seul groupe** et porte **un nombre quelconque d'[étiquettes](./labels.md)**. Utilisez un groupe pour « à quoi ce contrôle appartient » — cela pilote l'escalade, la corrélation des incidents et les agrégations des pages de statut. Utilisez les étiquettes pour « comment je veux découper la liste » — elles filtrent et peuvent sélectionner des contrôles sur une page de statut.

| | Groupes de contrôles | [Étiquettes](./labels.md) |
|---|---|---|
| Nombre par contrôle | 0 ou 1 — exclusif | nombre quelconque |
| Forme | une entité nommée : nom, slug, description, ordre de tri | paires libres `key=value` |
| Organise la liste des contrôles | oui — la liste est paginée et rendue groupe par groupe | non — filtrage uniquement |
| Politique d'escalade | un groupe peut en porter une que ses membres héritent | jamais |
| Corrélation des incidents | oui — les incidents d'un groupe sont affichés ensemble | non |
| Pages de statut | publier un groupe entier comme un composant, ou sélectionner ses contrôles dans une section **By group** | sélectionner des contrôles dans une section par étiquette |
| SLO, fenêtres de maintenance | peuvent être ciblés sur un groupe | non |

Elles ne sont pas des alternatives. Un contrôle vit typiquement dans un groupe *et* porte plusieurs étiquettes — voir [Étiquettes](./labels.md) pour l'aspect étiquetage.
