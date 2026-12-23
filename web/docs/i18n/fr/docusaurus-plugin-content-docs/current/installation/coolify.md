---
sidebar_position: 6
title: Coolify
---

# Installation avec Coolify

[Coolify](https://coolify.io/) est une PaaS auto-hébergeable qui déploie des applications et
des services depuis un fichier Docker Compose, avec HTTPS automatique et un domaine généré
par service. SolidPing n'est pas encore dans le catalogue en un clic de Coolify (le catalogue
exige 1 000 étoiles GitHub sur le dépôt du service), mais son type de ressource « Docker
Compose Empty » déploie n'importe quel fichier compose, si bien que le modèle ci-dessous
fonctionne dès aujourd'hui.

## Ce que vous obtenez {#what-you-get}

Un conteneur, du stockage SQLite, un volume nommé pour la base de données et les fichiers
téléversés (logos d'organisation, ressources de pages de statut, captures d'écran
d'incidents). Aucun service de base de données séparé à gérer — voir
[Passer à Postgres](#switch-to-postgres) ci-dessous si vous en dépassez les limites.

## Déployer avec « Docker Compose Empty » {#deploy-with-docker-compose-empty}

1. Dans Coolify, créez une nouvelle ressource et choisissez **Docker Compose Empty**.
2. Collez le fichier compose ci-dessous. Il est conservé dans le dépôt SolidPing à
   [`deploy/coolify/solidping.yaml`](https://github.com/solidping/solidping/blob/main/deploy/coolify/solidping.yaml) —
   importez-le depuis là plutôt que de le retaper, pour que votre déploiement ne puisse pas
   diverger de ce qui est testé en CI.

   ```yaml
   # documentation: https://docs.solidping.io/installation/coolify
   # slogan: Uptime monitoring, alerting and status pages, self-hosted in one container.
   # category: monitoring
   # tags: monitoring,uptime,status-page,alerting,ssl,cron
   # logo: svgs/solidping.svg
   # port: 4000

   services:
     solidping:
       image: ghcr.io/fclairamb/solidping:0.70
       environment:
         - SERVICE_URL_SOLIDPING_4000
       volumes:
         - solidping-data:/data
       # ICMP checks need a raw socket; drop this block if you never use ping checks.
       cap_add:
         - NET_RAW
       healthcheck:
         test: ["CMD", "/app/solidping", "healthcheck"]
         interval: 30s
         timeout: 5s
         retries: 3

   volumes:
     solidping-data:
   ```

   :::info Gardez-le synchronisé
   Ce bloc doit correspondre exactement à `deploy/coolify/solidping.yaml` dans le dépôt. La
   CI valide ce fichier à chaque changement (`docker compose config`) ; cette copie n'est pas
   vérifiée indépendamment, donc si vous l'éditez, éditez d'abord le fichier source.
   :::

3. `SERVICE_URL_SOLIDPING_4000` est une variable magique de Coolify, pas un réglage
   SolidPing — elle dit à Coolify de générer un domaine pour le service et de le router vers
   le port 4000. Vous n'avez rien à y remplir.
4. Définissez votre propre domaine dans le réglage **Domains** du service, ou gardez celui
   généré.
5. Déployez. Coolify tire l'image, démarre le conteneur et attend le `HEALTHCHECK` avant de
   marquer le service comme sain.

## Première connexion {#first-login}

Connectez-vous avec le compte admin amorcé :

| Email | Mot de passe | Org |
|---|---|---|
| `admin@solidping.io` | généré, voir ci-dessous | `default` |

Le mot de passe est généré au premier démarrage et affiché une fois dans les journaux :
ouvrez l'onglet **Logs** du service dans Coolify et cherchez la ligne commençant par
`First login`. Pour le choisir vous-même, ou pour récupérer un mot de passe perdu, définissez
la variable `SP_ADMIN_PASSWORD` et redémarrez. Voir
[Mot de passe du premier admin](/configuration/authentication#password-of-the-first-admin).

Mot de passe déjà changé, puis perdu ? Depuis la v0.78, lancez `docker exec <container> /app/solidping admin reset-password` sur le serveur : voir
[Réinitialiser un mot de passe en ligne de commande](/configuration/authentication#resetting-a-password-from-the-command-line).

La première connexion réussie impose un changement de mot de passe — SolidPing vous redirige
vers un écran de changement de mot de passe avant que quoi que ce soit d'autre soit
accessible dans le tableau de bord. Choisissez-y un nouveau mot de passe avant toute autre
chose.

## Passer à Postgres {#switch-to-postgres}

Le modèle utilise SQLite pour qu'il n'y ait rien d'autre à provisionner. Si vous préférez
faire tourner Postgres, ajoutez un service `postgres` au fichier compose (voir la page
[Docker Compose](./docker-compose.md) pour un exemple travaillé avec un healthcheck et
`depends_on`), puis définissez `SP_DB_TYPE: postgres` et `SP_DB_URL` sur le service
`solidping` pour pointer vers lui. Le volume `solidping-data` reste nécessaire pour les
fichiers téléversés même quand la base de données elle-même est externe.

## Prochaines étapes {#next-steps}

- [Guide de configuration](/configuration) - Toutes les options de configuration
- [Stockage de fichiers](/configuration/file-storage) - Volume local vs S3 pour les blobs téléversés
- [Docker Compose](./docker-compose.md) - Configurations multi-conteneurs, Postgres, Traefik
