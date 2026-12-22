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

1. [Ouvrez l'intégration dans le Marketplace](https://my.home-assistant.io/redirect/marketplace_repository/?owner=solidping&repository=home-assistant&category=integration) de votre Home Assistant et choisissez
   **Installer**. À la main : **Paramètres > Marketplace > Ajouter grâce à un lien**, avec
   `https://github.com/solidping/home-assistant`.
2. Redémarrez Home Assistant s'il le demande.
3. [Ajoutez l'intégration](https://my.home-assistant.io/redirect/config_flow_start/?domain=solidping), ou allez dans **Paramètres > Appareils et services > Ajouter une intégration >
   SolidPing**, et donnez l'adresse de votre serveur.
4. SolidPing s'ouvre dans votre navigateur : choisissez l'organisation et cliquez sur **Approuver**.

Home Assistant 2026.10 n'a pas de Marketplace : utilisez-y [HACS](https://www.hacs.xyz/), et ajoutez la même adresse
dans **Dépôts personnalisés** avec le type **Intégration**.

Ajoutez l'intégration une fois par organisation.

L'approbation crée un jeton d'API dans votre compte, valable 90 jours ou la durée que vous choisissez en approuvant
(depuis la v0.74). Quand il expire, Home Assistant vous demande d'approuver de nouveau. Vous pouvez aussi créer un jeton vous-même, dans la page **Jetons** de votre compte, et le saisir dans le
formulaire.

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
