---
sidebar_position: 40
title: Tableau de bord
---

# Tableau de bord

Le tableau de bord est la première page d'une organisation : l'état général, les
chiffres de disponibilité, les incidents actifs, la liste de tous les
contrôles. L'activité récente est sur la page Événements, dans la barre latérale.

## Premiers pas {#first-steps}

Sur une installation neuve, le tableau de bord montre déjà quelques
[contrôles d'exemple](./sample-checks.md) sur des sites publics, avec une ligne
sous les compteurs qui dit combien il y en a et combien n'ont pas pu s'exécuter
depuis votre serveur. Suivez son lien vers la liste des contrôles pour les
supprimer ou les garder en un clic, puis ajoutez vos propres contrôles.

## Fenêtre de disponibilité {#availability-window}

Le sélecteur dans l'en-tête de la page bascule les chiffres de disponibilité
entre les dernières 24 heures, 7 jours et 30 jours. Le choix est enregistré sur
votre compte.

Les sondes enregistrées pendant une [fenêtre de maintenance](./maintenance-windows.md#dashboard-availability) planifiée sont exclues par défaut des chiffres et des bandeaux de l'aperçu (un réglage dans les paramètres de l'organisation).

## Filtres {#filters}

*Depuis la v0.71.*

La barre sous l'en-tête de la page est la barre de filtres de la page des
contrôles : une recherche sur le nom et le slug des contrôles, puis les filtres
de statut, de type, de groupe et de labels. Elle s'applique à tout ce qui est
en dessous, comme la fenêtre de disponibilité : la carte **Contrôles** ne liste
que les contrôles retenus, et le bandeau et les compteurs (nombre de contrôles,
contrôles en panne, disponibilité) sont calculés sur eux par le serveur, si
bien que le nombre de contrôles est toujours celui des lignes. Un badge
**Filtré** à côté du nom de l'organisation rappelle que la page n'en montre
qu'une partie.

La carte et le compteur **Incidents actifs** ne suivent pas encore le filtre :
ils portent sur tous les contrôles de l'organisation et l'indiquent (« tous les
contrôles ») tant qu'un filtre est actif.

Le filtre est dans l'adresse de la page (`?group=production&status=down`, les
mêmes paramètres que la page des contrôles) : un tableau de bord filtré se
partage, se met en favori et survit à un rechargement. Il n'est pas enregistré
sur votre compte : le lien **Tableau de bord** de la barre latérale ouvre
toujours toute l'organisation. Les liens des compteurs et du bandeau ouvrent la
page des contrôles avec le même filtre, le compteur **En panne** ajoutant
`status=down`.

**Réinitialiser** efface les filtres de statut, de type, de groupe et de
labels. Un filtre qui ne retient aucun contrôle le dit, avec un bouton qui
l'efface.

Les compteurs viennent de
`GET /api/v1/orgs/{org}/checks/stats`, qui prend les
mêmes paramètres `q`, `status`, `type`, `checkGroupUid` et `labels` que la
liste des contrôles.

## Contrôles {#checks}

La carte **Contrôles** liste tous les contrôles de l'organisation, avec leur
nombre à côté de son titre. L'ordre est calculé par le serveur sur toute
l'organisation : un contrôle en échec est donc toujours en haut, quel que soit
le nombre de contrôles :

1. les contrôles activés qui demandent votre attention (tout statut autre que
   « up » et « créé »), le changement de statut le plus récent d'abord ;
2. les autres contrôles activés, par nom (sans tenir compte de la casse) ;
3. les contrôles désactivés, par nom, quel que soit leur dernier statut.

Chaque ligne montre le bandeau du contrôle sur la
[fenêtre de disponibilité](#availability-window) choisie : cliquez sur une
case pour ouvrir le graphique du contrôle sur cette période. La liste charge
50 contrôles à la fois pendant que vous faites défiler la page, et sa dernière
ligne indique quand tous les contrôles sont affichés. Le lien **Gérer les
sondes** ouvre la page des contrôles, où vous les modifiez, les groupez et les
importez.

La liste suit les statuts pendant que vous la lisez : un contrôle qui change
de statut prend sa nouvelle place au rafraîchissement suivant (toutes les
quelques secondes).

L'ancien sélecteur 10 / 25 / 50 / 100 lignes a disparu, et avec lui l'usage de
la préférence utilisateur `glanceRows` : l'API l'accepte et la renvoie
toujours, mais le tableau de bord l'ignore.
