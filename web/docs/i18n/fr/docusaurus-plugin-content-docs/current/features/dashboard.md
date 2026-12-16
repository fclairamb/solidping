---
sidebar_position: 40
title: Tableau de bord
---

# Tableau de bord

Le tableau de bord est la première page d'une organisation : l'état général, les
chiffres de disponibilité, les incidents actifs, une carte « Contrôles en un
coup d'œil » et l'activité récente.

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

## Contrôles en un coup d'œil {#checks-at-a-glance}

La carte liste d'abord les contrôles qui demandent votre attention (la modification la plus récente d'abord), puis les sains par nom, puis les désactivés. Elle affiche 10 contrôles par défaut. Utilisez le sélecteur **10 / 25 / 50 / 100** dans l'en-tête de la carte pour en afficher davantage, par exemple lorsque vous surveillez quelques dizaines de conteneurs et voulez tous les voir sur la première page.

Le choix est enregistré sur votre compte (`glanceRows` dans les préférences
utilisateur, voir `PATCH /api/v1/auth/me`). Dans une session de démo ou
d'impersonnalisation, il ne s'applique qu'à la page que vous consultez. Le lien
« Tout afficher » en bas de la carte ouvre toujours la liste complète des
contrôles, quel que soit le nombre de lignes.
