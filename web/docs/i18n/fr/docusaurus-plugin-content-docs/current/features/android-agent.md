---
sidebar_position: 11.5
title: Application agent Android
---

# Application agent Android

**SolidPing Agent** est une application Android qui transforme un téléphone en
[emplacement privé](./private-locations.md). Le téléphone exécute les contrôles que vous
assignez à cet emplacement, depuis le réseau auquel il est connecté, et rapporte les
résultats à votre serveur SolidPing.

Il exécute le même agent que le [conteneur](./private-locations.md#3-run-the-agent)
(`SP_NODE_ROLE=agent`), compilé pour Android, donc tout ce que dit la page des emplacements
privés à propos de l'enrôlement, des identifiants scellés et du modèle de sécurité
s'applique sans changement. Il fonctionne avec le service hébergé et avec un serveur
auto-hébergé.

## Pourquoi un téléphone {#why-a-phone}

- **Atteindre ce que l'internet ne peut pas** : sur le Wi-Fi d'un lab domestique, le LAN d'un
  bureau ou un VPN, le téléphone contrôle des services qui n'existent que là (un NAS, une
  imprimante, un intranet, une page d'admin de routeur).
- **Voir ce qu'une vraie connexion voit** : sur données mobiles ou ligne résidentielle, les
  contrôles mesurent la latence et les échecs que vos utilisateurs constatent, pas ce que
  voit un datacenter.
- **Réutiliser un téléphone de rechange** : un vieux téléphone sur chargeur est une sonde
  silencieuse et toujours active avec sa propre alimentation de secours.

## Installation {#install}

- **Google Play** : l'application est en test fermé avant sa sortie publique. Rejoignez le
  [groupe de testeurs](https://groups.google.com/g/solidping-android-testers), puis optez-y à
  [play.google.com/apps/testing/io.solidping.agent](https://play.google.com/apps/testing/io.solidping.agent).
- **APK** : chaque version joint un APK signé aux
  [releases GitHub](https://github.com/fclairamb/solidping-android-agent/releases) de
  `fclairamb/solidping-android-agent`.

Il faut Android 7.0 (API 24) ou plus, sur un appareil arm64 ou x86_64. Aucun root n'est
nécessaire, contrôles ICMP inclus.

## Configuration {#set-it-up}

1. Dans le tableau de bord, ouvrez **Organisation → Emplacements privés**, ajoutez un
   emplacement (ou choisissez-en un) et générez un **token d'enrôlement** (`spe_…`). Le token
   n'est affiché qu'une fois, enrôle un seul agent et expire après 24 heures.
2. Dans l'application, vérifiez l'URL du serveur (par défaut le service hébergé,
   `https://solidping.io`), collez le token et touchez **Start agent**.
3. Autorisez les notifications, et désactivez l'optimisation de batterie pour l'application
   quand elle le demande. Gardez le téléphone branché.
4. [Ciblez l'emplacement depuis un contrôle](./private-locations.md#4-target-the-location-from-a-check).

L'agent fonctionne comme un service au premier plan avec une notification permanente. Il
redémarre après un redémarrage de l'appareil s'il tournait, et se reconnecte tout seul quand
le réseau revient.

Sur le service hébergé, chaque forfait inclut un nombre d'agents d'emplacement privé (un sur
le forfait gratuit). Un serveur auto-hébergé n'a pas de limite.

## Mises à jour {#updates}

L'application embarque une version de SolidPing, et l'auto-mise-à-jour de l'agent est
désactivée : une nouvelle version de SolidPing sort comme nouvelle version de l'application.
Mettez à jour l'application quand le tableau de bord marque l'agent comme
[périmé](./private-locations.md#the-outdated-badge).

## Identité et retrait {#identity-and-removal}

Les clés de l'agent (`agent-keys.json`) restent dans le stockage privé de l'application, sont
exclues des sauvegardes et ne sont jamais journalisées. **Réinitialiser l'identité** dans
l'application les supprime. Pour retirer un téléphone, réinitialisez son identité ou
désinstallez l'application, puis supprimez l'agent dans le tableau de bord. Pour l'enrôler à
nouveau, générez un nouveau token.

L'application ne parle qu'au serveur que vous saisissez : pas de pub, pas d'analytique, pas
de SDK tiers. Voir la [politique de confidentialité](https://www.solidping.io/legal/android-agent).

## Source {#source}

L'application est open source : [fclairamb/solidping-android-agent](https://github.com/fclairamb/solidping-android-agent).
