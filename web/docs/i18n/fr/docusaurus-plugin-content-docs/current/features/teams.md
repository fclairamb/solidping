---
sidebar_position: 11
title: Équipes
---

# Équipes

Une équipe est une liste nommée de membres de l'organisation. Un administrateur lie une équipe à un [groupe de contrôles](./check-groups.md) avec un droit, et les membres de l'équipe obtiennent ce droit sur le groupe, en plus de leur rôle.

Les équipes sont facultatives (opt-in). Une organisation qui n'en crée jamais fonctionne exactement comme avant, et les membres dotés du rôle **user** ou supérieur ne voient aucun changement : ils peuvent déjà tout modifier.

## Ce qu'une équipe apporte {#what-a-team-gives}

Le rôle au sein de l'organisation reste la base, et **une équipe n'ajoute que des droits**. Rien n'est jamais retiré par une équipe.

Un **viewer** membre d'une équipe avec le droit **edit** sur un groupe peut :

- modifier, cloner et supprimer les contrôles de ce groupe et de ses sous-groupes, et créer de nouveaux contrôles à l'intérieur ;
- créer, renommer, déplacer et supprimer les sous-groupes de ce groupe ;
- modifier le groupe lui-même (son nom, sa description et sa politique d'escalade).

Un sous-groupe hérite des équipes de ses parents, si bien qu'une équipe liée à *Platform* peut également modifier *Platform → Payments → Card API*.

Ce qu'un droit d'équipe n'apporte pas :

- un nouveau groupe de premier niveau : il faut le rôle user (puis un administrateur lie l'équipe) ;
- déplacer un contrôle ou un groupe hors des groupes de l'équipe, ou vers l'intérieur depuis l'extérieur : un déplacement nécessite le droit edit sur la source et sur la destination ;
- supprimer ou déplacer le groupe lié lui-même lorsqu'il s'agit d'un groupe de premier niveau ;
- lier ou délier des équipes, ce qui reste une tâche d'administrateur ;
- tout le reste de l'organisation (intégrations, pages de statut, membres…).

Le droit **view** est accepté mais ne change rien aujourd'hui : chaque membre peut déjà lire tous les contrôles. Il prendra son sens avec le rôle guest.

Un jeton d'accès personnel possède les droits de son propriétaire ; ainsi, un jeton détenu par un viewer membre d'une équipe est un jeton limité aux groupes de cette équipe, utile pour Terraform ou une tâche de CI.

## Gestion des équipes {#managing-teams}

Les administrateurs gèrent les équipes sous **Organization → Teams** : créer une équipe, y ajouter des membres de l'organisation, puis lui attribuer un droit sur un groupe de contrôles. La page de modification d'un groupe de contrôles liste les équipes ayant un droit sur celui-ci, les siennes comme celles héritées.

Chaque modification est consignée dans le [journal d'audit](./audit-log.md) sous la forme d'un événement `team.*` :
`team.created`, `team.updated`, `team.deleted`, `team.members_changed` et
`team.links_changed`.

La suppression d'une équipe retire ses membres et ses droits d'un coup. La suppression d'un groupe de contrôles retire les droits que les équipes avaient sur lui.

## Dans l'API {#in-the-api}

Les contrôles et les groupes de contrôles portent `canEdit`, qui indique si l'appelant peut les modifier. Le tableau de bord s'en sert pour masquer les boutons d'édition, et une écriture en dehors des équipes de l'appelant renvoie `403 FORBIDDEN`.

| Méthode | Chemin | Objectif |
|---|---|---|
| `GET` / `POST` | `/api/v1/orgs/{org}/teams` | Lister ou créer des équipes (admin) |
| `GET` / `PATCH` / `DELETE` | `/api/v1/orgs/{org}/teams/{team}` | Lire, mettre à jour ou supprimer une équipe, par UID ou slug (admin) |
| `PUT` / `DELETE` | `/api/v1/orgs/{org}/teams/{team}/members/{userUid}` | Ajouter ou retirer un membre (admin) |
| `PUT` | `/api/v1/orgs/{org}/teams/{team}/links` | Attribuer un droit : `{"entityType":"check_group","entityUid":"payments","access":"edit"}` (admin) |
| `DELETE` | `/api/v1/orgs/{org}/teams/{team}/links/check_group/{groupUid}` | Retirer un droit (admin) |
| `GET` | `/api/v1/orgs/{org}/check-groups/{uid}/teams` | Les équipes ayant un droit sur un groupe, héritées incluses (tout membre) |

La référence complète se trouve dans la [documentation de l'API](/api).
