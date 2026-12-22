---
sidebar_position: 1
slug: /intro
title: Introduction
---

# Introduction à SolidPing

SolidPing est une **plateforme de surveillance distribuée** conçue pour vérifier la disponibilité et les performances de services à travers de multiples protocoles. Elle est construite pour les équipes qui ont besoin d'une surveillance fiable et auto-hébergée avec des exigences d'infrastructure minimales.

## Fonctionnalités clés {#key-features}

- **50 types de contrôles** - HTTP/HTTPS, TCP, UDP, ICMP, DNS, DNSBL, NTP, SSL, Domain, WebSocket, Prometheus, VNC, crawl de site, endpoint de santé, page de statut de fournisseur, navigateur headless, JS personnalisé, heartbeat, bases de données (PostgreSQL, MySQL, Redis, MongoDB, MSSQL, Oracle, ClickHouse), e-mail (SMTP, IMAP, POP3, et boîte JMAP passive), messagerie (gRPC, Kafka, RabbitMQ, MQTT), SSH, proxies SOCKS5, RDP, FTP, SFTP, SNMP, Docker, unités systemd, ressources d'hôte, Kubernetes, SIP, serveurs de jeux (A2S, Minecraft, panneaux Pterodactyl), lignes Freebox, et plus
- **Workers distribués et agents système** - Exécutez des contrôles depuis plusieurs localisations et régions avec une distribution de tâches par bail ; les agents système couvrent des régions via un WebSocket sortant uniquement, sans aucune exposition de base de données
- **Architecture multi-tenant** - Isolation des données par organisation avec contrôle d'accès par rôle et authentification à deux facteurs TOTP
- **Faible empreinte de ressources** - Binaire unique avec PostgreSQL ou SQLite comme seule dépendance
- **Contrôles en moins d'une minute** - Exécutez des contrôles aussi fréquemment que toutes les 5 secondes pour les services critiques
- **Notifications flexibles** - Slack, Discord, e-mail, Webhooks, Google Chat, Mattermost, ntfy, Matrix, PagerDuty, Pushover, et Web Push
- **Gestion intelligente des incidents** - Seuils adaptatifs, cooldown, rollup de dépendances, acquittement, snooze, et commentaires par incident
- **Astreinte et escalade** - Plannings de rotation avec overrides et flux iCal, plus des politiques d'escalade multi-étapes
- **Fenêtres de maintenance** - Suppression ponctuelle ou récurrente des alertes pendant les travaux planifiés
- **Pages de statut publiques** - Tableaux de statut intégrables avec abonnés e-mail et un flux Atom
- **Scripting JavaScript** - Logique de surveillance personnalisée pour des workflows complexes multi-étapes
- **Chiffrement des identifiants au repos** - Chiffrement d'enveloppe avec une clé maître hors bande ; les secrets ne sont jamais renvoyés au tableau de bord
- **Authentification unique** - Connectez-vous avec Google, GitHub, GitLab, Microsoft, Slack, ou Discord, ou branchez votre propre fournisseur via OIDC, SAML ou LDAP génériques
- **Serveur MCP** - Exposez contrôles, incidents et pages de statut aux assistants IA via le Model Context Protocol
- **Observabilité** - Suivi d'erreurs Sentry, métriques Prometheus, prise en charge OpenTelemetry
- **Client CLI** - Gérez contrôles, incidents et résultats depuis le terminal avec le binaire `sp`
- **Tableau de bord internationalisé** - Disponible en anglais, français, allemand, espagnol, chinois simplifié et portugais (Brésil et Portugal ; un `pt` nu correspond au Portugal). Ajoutez `?lang=fr` (ou `en`, `de`, `es`, `zh`, `pt-BR`, `pt-PT`) à toute URL de tableau de bord ou de page de statut pour changer de langue

## Vue d'ensemble de l'architecture {#architecture-overview}

SolidPing se compose de quatre composants principaux :

1. **Serveur** - L'application principale qui gère l'API, le tableau de bord et l'ordonnancement des tâches
2. **Workers** - Exécuteurs de contrôles qui se connectent **directement à la base de données** et claim des tâches avec `SELECT FOR UPDATE SKIP LOCKED` pour une distribution par bail — bascule fiable, aucun contrôle dupliqué. Le bon choix lorsque l'exécuteur vit à côté de PostgreSQL (même cluster ou réseau de confiance).
3. **Agents système** - Exécuteurs de contrôles qui servent **les mêmes régions que les workers** mais ne détiennent **aucun identifiant de base de données du tout**. Un agent appelle le serveur *en sortie* via un unique WebSocket sortant et claim les tâches à travers lui, si bien que vous pouvez faire tourner une région depuis un autre datacenter, fournisseur cloud ou continent sans y exposer PostgreSQL. Les régions ne changent pas — un agent est un remplacement transparent d'un worker dans n'importe quelle région.
4. **Base de données** - PostgreSQL (recommandé en production) ou SQLite (pour des installations simples)

```mermaid
flowchart LR
    Dashboard["Dashboard<br/>(React 19)"] --> Server["Server<br/>(Go)"]
    Server --> DB[("PostgreSQL<br/>or SQLite")]
    W1["Worker<br/>(US-East)"] --> DB
    W2["Worker<br/>(EU-West)"] --> DB
    A1["System agent<br/>(AP-Northeast)"] -. "outbound WebSocket" .-> Server
```

### Agents système : une couche de sécurité supplémentaire {#system-agents-an-extra-layer-of-security}

Les agents système échangent la connexion directe à la base de données contre un protocole minimal et durci :

- **Aucun port entrant, aucun accès à la base de données** — l'agent n'appelle qu'en sortie ; il n'a aucun serveur HTTP, aucune migration, et aucun moyen d'interroger vos données.
- **Les clés sont générées sur l'agent, jamais par le serveur.** À l'enrôlement (un jeton `spe_` à usage unique, seedé par région via `SP_SYSTEM_AGENT_ENROLLMENT_TOKENS` sur le serveur), l'agent crée sa propre identité Ed25519 localement et n'envoie que la clé publique. Après quoi il n'y a aucun identifiant bearer longue durée à voler : chaque reconnexion est signée, avec des vérifications d'horodatage et de nonce pour bloquer le replay.
- **Contrôles uniquement par construction.** Le protocole est exactement *claim de tâches / soumission de résultats*. Le serveur cantonne chaque claim côté serveur, et les identifiants des contrôles sont re-chiffrés (age/X25519) vers l'agent qui claim au moment du claim — un agent compromis ne peut voir que les tâches qui lui ont été confiées.

C'est le même binaire : exécutez-le avec `SP_NODE_ROLE=agent`, pointez `SP_AGENT_SERVER_URL` vers votre serveur, et passez le jeton d'enrôlement de la région. Le même transport alimente aussi les [localisations privées](/features/private-locations) exploitées par les clients, qui surveillent des réseaux que la plateforme ne peut pas atteindre du tout. Une localisation privée peut aussi être un téléphone Android, avec l'[application agent Android](/features/android-agent).

## Essayez la démo en direct {#try-the-live-demo}

Avant d'installer quoi que ce soit, vous pouvez explorer une vraie instance SolidPing —
des semaines d'historique sur une vraie flotte multi-régions, une page de statut, des SLO et une
politique d'escalade déjà en action :

**[https://solidping.io/demo](https://solidping.io/demo)**

Ce lien vous connecte au chargement — aucun formulaire, aucune inscription. Vous pouvez créer un contrôle
et voir les résultats arriver, et éditer ou supprimer les contrôles que vous avez créés ; tout
le reste est en lecture seule. Vos contrôles sont nettoyés après une heure.

La démo est une fonctionnalité optionnelle du serveur lui-même, **désactivée par défaut**, si
bien que votre propre installation ne montre rien de tel tant que vous ne l'activez pas — voir
[Démo publique en direct](/configuration#public-live-demo).

## Démarrage rapide {#quick-start}

La façon la plus rapide de commencer est avec Docker :

```bash
docker run --pull always -p 4000:4000 --name solidping --hostname solidping \
  -v solidping-data:/data \
  -e SP_ADMIN_PASSWORD='solidpass' \
  ghcr.io/fclairamb/solidping:latest
```

L'image stocke la base de données SQLite et les blobs téléversés (logos d'org,
assets de pages de statut, captures d'écran) sous `/data`, si bien qu'un seul volume monté
suffit. Voir [Stockage de fichiers](/configuration/file-storage) pour les détails et
l'alternative S3.

Ouvrez ensuite [http://localhost:4000](http://localhost:4000) dans votre navigateur.

**Première connexion :**
- E-mail : `admin@solidping.io`
- Mot de passe : la valeur de `SP_ADMIN_PASSWORD`
- Organisation : `default`

Omettez `SP_ADMIN_PASSWORD` et SolidPing génère le mot de passe au premier
démarrage et l'affiche une fois dans les logs :
`docker logs solidping 2>&1 | grep "First login"`. Perdu ? Redémarrez avec
`SP_ADMIN_PASSWORD` défini. Voir [Mot de passe du premier admin](/configuration/authentication#password-of-the-first-admin).

:::warning La première connexion impose un nouveau mot de passe
Le premier mot de passe ne sert qu'à exactement une connexion. SolidPing vous emmène
directement sur un écran « set a new password », et le compte ne peut rien faire
d'autre tant que vous ne l'avez pas complété.
:::

Le même écran demande votre propre adresse e-mail (optionnelle, et modifiable plus tard
depuis **Account > Profile**). Vous pouvez aussi définir `SP_ADMIN_EMAIL` avant le premier démarrage. Voir [Changer une adresse e-mail](/configuration/authentication#changing-an-email-address).

L'organisation `default` démarre avec une dizaine de contrôles d'exemple : HTTP, DNS, SSL,
TCP et ping contre des endpoints publics. Ils n'exigent aucun service local. Ils sont
seedés une seule fois, si bien que vous pouvez les supprimer. Davantage d'exemples, pour chaque type de contrôle, sont dans
le sélecteur **Load sample** du formulaire de nouveau contrôle.

## Prochaines étapes {#next-steps}

- [Installation rapide Linux](/installation/linux) - `curl -fsSL https://solidping.io/install.sh | sh`
- [Installation Docker](/installation/docker) - Recommandée pour la plupart des utilisateurs
- [Guide de configuration](/configuration) - Variables d'environnement et réglages
- [Types de contrôles](/features/check-types) - Les 38 protocoles et options pris en charge
- [Notifications](/configuration/notifications) - Mettez en place les canaux d'alerte
- [Astreinte et escalade](/features/on-call) - Plannings de rotation et politiques d'escalade
- [Fenêtres de maintenance](/features/maintenance-windows) - Silencier les alertes pendant les travaux planifiés
- [Serveur MCP](/features/mcp) - Connectez des assistants IA à vos données de surveillance
- [Client CLI](/cli) - Pilotez SolidPing depuis le terminal
- [Terraform / OpenTofu](/terraform) - Gérez contrôles, canaux et pages de statut en code
