---
sidebar_position: 6
title: Fenêtres de maintenance
---

# Fenêtres de maintenance

Les fenêtres de maintenance vous permettent de **supprimer les alertes pendant
les travaux planifiés** — déploiements, mises à niveau, changements
d'infrastructure — pour que votre équipe ne soit pas alertée pour une
indisponibilité déjà connue. Tant qu'une fenêtre est active, les contrôles en
échec concernés ne créent pas d'incident et n'envoient pas de notification.

## Définir une fenêtre {#defining-a-window}

| Réglage | Description |
|---------|-------------|
| Titre / Description | À quoi sert la maintenance |
| Début / Fin | Quand la fenêtre s'ouvre et se ferme |
| Récurrence | `none`, `daily`, `weekly` ou `monthly` |
| Fin de récurrence | Date facultative après laquelle la récurrence s'arrête |

Une fenêtre ponctuelle utilise `recurrence: none`. Les fenêtres récurrentes
sont **ancrées à `Start At`** et répètent le même créneau (longueur
`End At − Start At`) au rythme choisi jusqu'à la fin de récurrence (ou
indéfiniment) :

- **daily** — répète l'heure de `Start At` chaque jour.
- **weekly** — répète le jour de la semaine de `Start At`.
- **monthly** — répète le jour du mois de `Start At`. Sur les mois plus courts,
  le jour est **borné au dernier jour** : une fenêtre mensuelle ancrée le 31
  s'exécute le 28 février (29 en année bissextile), le 31 mars, le 30 avril,
  etc. — elle ne dérive jamais sur le mauvais jour.

Les horaires récurrents sont ancrés en UTC (ils se décalent d'une heure en heure
locale lors des changements d'heure).

### Champs de réponse {#response-fields}

Chaque fenêtre de maintenance renvoyée par l'API comporte aussi deux champs en
lecture seule, calculés par le serveur :

| Champ | Description |
|-------|-------------|
| `status` | Cycle de vie actuel : `active`, `upcoming` ou `past` |
| `nextOccurrences` | Les prochaines activations concrètes (paires `startAt`/`endAt`, RFC3339 UTC) — l'activement en cours en premier |

## Périmètre {#scope}

Une fenêtre de maintenance peut s'appliquer à :

- **Des contrôles précis** — seuls les contrôles listés sont supprimés
- **Des groupes de contrôles** — chaque contrôle du groupe est supprimé
- **Toute l'organisation** — quand aucun contrôle ni groupe n'est attaché, tous
  les contrôles sont supprimés

## Publication sur les pages de statut {#publishing-on-status-pages}

Une fenêtre est **interne par défaut** : rien ne devient public tant que vous
ne choisissez pas une page de statut. Choisissez les pages dans le multi-select
« Publier sur les pages de statut » du formulaire de la fenêtre (API :
`statusPageUids`, le tableau de bord, les outils MCP, le manifeste `sp apply`
par slug de page `statusPages`, et le provider Terraform). La page affiche le
titre et la description propres de la fenêtre, gardez donc vos notes internes
hors de ces champs. Les pages ne sont jamais déduites des contrôles de la
fenêtre, et une fenêtre peut être publiée sur une page qui n'affiche aucun de
ses contrôles.

Chaque page sélectionnée liste la fenêtre dans un bloc **en cours**,
**à venir** ou **passé**, selon les deux horizons de la page
(`maintenanceUpcomingDays` et `maintenancePastDays`, 7 jours par défaut, `0`
masque le bloc). Une fenêtre récurrente apparaît une fois par bloc. Voir
[Pages de statut](./status-pages.md#maintenance).

| Champ | Description |
|-------|-------------|
| `statusPageUids` | Les pages sur lesquelles la fenêtre est publiée. Vide = interne. À la mise à jour, passer la liste la remplace |
| `notifySubscribers` | Désactivé par défaut. Quand activé, les abonnés des pages sélectionnées reçoivent un courriel **une seule fois**, quand la fenêtre est publiée (ni au début ni à la fin) |

La notification unique est envoyée quand la fenêtre est enregistrée avec
`notifySubscribers` activé, au moins une page et une occurrence qui n'est pas
terminée. Modifier les dates ne notifie pas à nouveau, et une page ajoutée plus
tard à une fenêtre déjà notifiée n'est pas notifiée.

En venant d'une version qui annonçait les fenêtres implicitement : la migration
lie chaque fenêtre pas encore terminée aux pages qui l'affichaient déjà, pour
que rien ne change à l'écran, et ces liens ne notifient jamais. À partir de là,
une nouvelle fenêtre n'apparaît que là où vous la choisissez.

## Comportement {#behavior}

Quand un contrôle échoue pendant qu'une fenêtre le couvrant est active,
SolidPing **saute entièrement le traitement d'incident** — aucun incident
n'est ouvert, escaladé ou notifié. Les résultats sont tout de même enregistrés,
pour que votre historique et vos métriques de disponibilité restent exacts ;
vous n'êtes simplement pas alerté. Chaque résultat est marqué comme enregistré
pendant la maintenance : les pages de statut excluent ces résultats de leur
disponibilité par défaut (voir [Pages de statut](./status-pages.md#planned-maintenance-and-availability)),
et un SLO peut aussi les exclure.

### Disponibilité du tableau de bord {#dashboard-availability}

Le tableau de bord fait de même par défaut : les bandeaux de l'aperçu, les
tuiles de disponibilité 24 h / 7 j / 30 j, ainsi que le bandeau et le tableau de
disponibilité de la page de contrôle excluent les sondes de maintenance. Une
cellule mesurée uniquement pendant la maintenance, ou qui n'a échoué que
pendant celle-ci, est peinte en bleu et étiquetée « Maintenance planifiée », de
sorte qu'une panne planifiée reste visible tandis qu'une panne non planifiée en
dehors de la fenêtre conserve son rouge. Désactivez cela avec **Exclure la
maintenance planifiée** dans les paramètres de l'organisation
(`availabilityExcludeMaintenance` dans `PATCH /api/v1/orgs/:org/settings`,
stocké comme paramètre `availability.exclude_maintenance`) pour voir les
chiffres bruts. Les badges et le courriel de rapport de disponibilité suivent le
même réglage : la barre de disponibilité d'un badge et la bande journalière du
rapport peignent un jour de maintenance en bleu, et leurs pourcentages excluent
ces sondes. Les pages de statut et les SLO gardent leur propre réglage, puisque
leurs chiffres sont souvent publiés ou contractuels.

Les fenêtres peuvent être listées par statut (`active`, `upcoming`, `past`)
depuis le tableau de bord ou l'API, ce qui facilite la vue de ce qui est
actuellement silencié et de ce qui est planifié.
