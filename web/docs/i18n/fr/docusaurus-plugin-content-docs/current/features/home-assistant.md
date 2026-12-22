---
sidebar_position: 11.6
title: Intégration Home Assistant
---

# Intégration Home Assistant

L'[intégration SolidPing](https://github.com/solidping/home-assistant) ajoute vos checks à Home Assistant sous forme
d'entités, mises à jour dès qu'un service tombe, et permet à SolidPing de vous alerter quand Home Assistant lui-même est
hors ligne. Elle se connecte au service hébergé ou à votre propre serveur, et demande Home Assistant 2026.10 ou plus
récent.

## Installation {#install}

1. Dans [HACS](https://www.hacs.xyz/), ouvrez le menu, **Dépôts personnalisés**, et ajoutez
   `https://github.com/solidping/home-assistant` avec le type **Intégration**.
2. Téléchargez **SolidPing** et redémarrez Home Assistant.
3. Créez un jeton d'API dans SolidPing, dans la page **Jetons** de votre compte.
4. Dans Home Assistant, allez dans **Paramètres > Appareils et services > Ajouter une intégration > SolidPing**, et
   donnez l'adresse de votre serveur et le jeton.

Un jeton appartient à une organisation : ajoutez l'intégration une fois par organisation.

## Ce que vous obtenez {#what-you-get}

- Pour chaque check : s'il est en ligne, son statut, son temps de réponse, sa disponibilité, et un interrupteur qui le
  met en pause.
- Pour l'organisation : le nombre de checks en panne et d'incidents ouverts, et un événement quand un incident est
  ouvert, pris en charge ou résolu.
- Deux actions, `solidping.start_maintenance` et `solidping.end_maintenance`, pour intervenir sans alerte.
- Un [check heartbeat](./check-types.md#heartbeat) que Home Assistant contacte chaque minute, si vous le demandez à la
  configuration. Il n'est utile que si SolidPing tourne ailleurs que Home Assistant.

Le jeton d'un lecteur suffit pour consulter. La mise en pause, les fenêtres de maintenance et le heartbeat demandent le
rôle utilisateur.

Les mises à jour passent par le [WebSocket de mise à jour en direct](./live-updates.md), que Home Assistant ouvre : rien
n'a besoin d'être exposé sur Internet.

## Ou MQTT {#or-mqtt}

Si vous avez déjà un broker MQTT, SolidPing peut aussi [y publier l'état de vos checks](./home-assistant-mqtt.md). Cette
voie ne demande pas d'intégration, mais un capteur à déclarer par check, et ne transmet que les états et les incidents.
