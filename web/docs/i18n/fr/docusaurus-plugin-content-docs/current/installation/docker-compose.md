---
sidebar_position: 2
title: Docker Compose
---

# Installation avec Docker Compose

Docker Compose est idéal pour le développement local ou les petits déploiements en
production où vous voulez faire tourner SolidPing avec sa base de données dans une
seule configuration.

## Configuration de développement {#development-setup}

Cette configuration inclut le rechargement à chaud pour le développement :

```yaml
version: '3.8'

services:
  postgres:
    image: postgres:16-alpine
    ports:
      - "55432:5432"
    environment:
      POSTGRES_USER: postgres
      POSTGRES_PASSWORD: postgres
      POSTGRES_DB: postgres
    volumes:
      - postgres-data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U postgres"]
      interval: 5s
      timeout: 5s
      retries: 5

  solidping:
    image: ghcr.io/fclairamb/solidping:latest
    ports:
      - "4000:4000"
    environment:
      SP_DB_TYPE: postgres
      SP_DB_URL: postgresql://postgres:postgres@postgres:5432/postgres?sslmode=disable
      SP_LOG_LEVEL: debug
      # Password of the first login as admin@solidping.io.
      SP_ADMIN_PASSWORD: solidpass
    volumes:
      - solidping-data:/data
    depends_on:
      postgres:
        condition: service_healthy

volumes:
  postgres-data:
  solidping-data:
```

:::warning Ne sautez pas le volume `solidping-data`
SolidPing stocke aussi une poignée de blobs (logos d'organisation, ressources des
pages de statut, captures d'écran d'incidents) hors de la base de données, à
`SP_FILESTORAGE_LOCAL_ROOT` (défaut `/data/files` dans l'image). Sans volume monté
là, chaque téléversement est détruit au prochain recréation du conteneur —
silencieusement. Voir [Stockage de fichiers](/configuration/file-storage) pour
l'alternative S3, qui n'a pas cette contrainte et qui est la seule option dès que
vous faites tourner plus d'un réplica `solidping`.
:::

## Configuration de production {#production-setup}

Le
[`docker-compose.yml`](https://github.com/solidping/solidping/blob/main/docker-compose.yml)
à la racine du dépôt est un fichier de production prêt à l'emploi (image publiée,
PostgreSQL, volumes persistants, aucun identifiant par défaut). Depuis un clone :

```bash
echo "POSTGRES_PASSWORD=$(openssl rand -hex 24)" > .env
echo "SP_ADMIN_PASSWORD=solidpass" >> .env
docker compose up -d
```

Ouvrez ensuite [http://localhost:4000](http://localhost:4000) et connectez-vous en
`admin@solidping.io` avec la valeur de `SP_ADMIN_PASSWORD`. La première connexion
demande un nouveau mot de passe. Sans `SP_ADMIN_PASSWORD` dans `.env`, le mot de
passe est généré et affiché une seule fois :
`docker compose logs solidping | grep "First login"`.

Mot de passe déjà changé, puis perdu ? Depuis la v0.78, lancez `docker compose exec solidping /app/solidping admin reset-password` : voir
[Réinitialiser un mot de passe en ligne de commande](/configuration/authentication#resetting-a-password-from-the-command-line).

`docker compose up` refuse de démarrer tant que `.env` ne définit pas le mot de
passe. Chaque secret que SolidPing stocke (identifiants de contrôles, jetons
d'intégration, clé de signature JWT) est chiffré avec une clé maîtresse qui n'entre
jamais dans la base de données. Au premier démarrage, le serveur la génère dans le
volume `solidping-data` (`/data/encryption.key`, `SP_ENCRYPTION_GENERATE_KEY`).
Sauvegardez ce volume séparément de la base de données : perdre la clé, c'est perdre
ces secrets. Pour gérer la clé vous-même à la place, ajoutez
`SP_ENCRYPTION_MASTER_KEY=$(openssl rand -base64 32)` à `.env` : elle prime sur le
fichier généré. Voir
[Sécurité](/configuration/security).

Une installation faite à partir de ce fichier avant qu'il ne configure la clé n'a
rien à faire : après la mise à niveau, le serveur génère la clé, et
`SP_ENCRYPTION_AUTO_MIGRATE` (activé par défaut) chiffre les secrets stockés en
clair jusqu'alors, clé de signature JWT comprise. Les utilisateurs connectés restent
connectés.

Pour écrire le vôtre, utilisez des identifiants plus forts et un stockage
persistant :

```yaml
version: '3.8'

services:
  postgres:
    image: postgres:16-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: solidping
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}
      POSTGRES_DB: solidping
    volumes:
      - postgres-data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U solidping"]
      interval: 10s
      timeout: 5s
      retries: 5

  solidping:
    image: ghcr.io/fclairamb/solidping:latest
    restart: unless-stopped
    ports:
      - "4000:4000"
    environment:
      SP_DB_TYPE: postgres
      SP_DB_URL: postgresql://solidping:${POSTGRES_PASSWORD}@postgres:5432/solidping?sslmode=disable
      SP_ENCRYPTION_MASTER_KEY_FILE: /data/encryption.key
      SP_ENCRYPTION_GENERATE_KEY: "true"
      SP_ADMIN_PASSWORD: ${SP_ADMIN_PASSWORD:-}
      SP_EMAIL_ENABLED: "true"
      SP_EMAIL_HOST: ${SMTP_HOST}
      SP_EMAIL_PORT: "587"
      SP_EMAIL_USERNAME: ${SMTP_USERNAME}
      SP_EMAIL_PASSWORD: ${SMTP_PASSWORD}
      SP_EMAIL_FROM: ${SMTP_FROM}
      SP_LOG_LEVEL: info
    volumes:
      - solidping-data:/data
    depends_on:
      postgres:
        condition: service_healthy

volumes:
  postgres-data:
  solidping-data:
```

Créez un fichier `.env` avec vos secrets :

```bash
POSTGRES_PASSWORD=your-secure-database-password
SMTP_HOST=smtp.example.com
SMTP_USERNAME=your-smtp-username
SMTP_PASSWORD=your-smtp-password
SMTP_FROM=noreply@example.com
```

## Exécution {#running}

```bash
# Start in background
docker-compose up -d

# View logs (coloured "pretty" format by default in a container)
docker-compose logs -f solidping

# Stop
docker-compose down

# Stop and remove volumes (WARNING: deletes data)
docker-compose down -v
```

Si vous expédiez les logs du conteneur vers un collecteur de logs, définissez
`SP_LOG_FORMAT: json`. Voir [Journalisation](/configuration#logging).

## Avec un reverse proxy (Traefik) {#with-reverse-proxy-traefik}

Exemple avec Traefik pour un HTTPS automatique :

```yaml
version: '3.8'

services:
  traefik:
    image: traefik:v2.10
    command:
      - "--api.insecure=true"
      - "--providers.docker=true"
      - "--entrypoints.web.address=:80"
      - "--entrypoints.websecure.address=:443"
      - "--certificatesresolvers.letsencrypt.acme.httpchallenge=true"
      - "--certificatesresolvers.letsencrypt.acme.httpchallenge.entrypoint=web"
      - "--certificatesresolvers.letsencrypt.acme.email=admin@example.com"
      - "--certificatesresolvers.letsencrypt.acme.storage=/letsencrypt/acme.json"
    ports:
      - "80:80"
      - "443:443"
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
      - letsencrypt:/letsencrypt

  postgres:
    image: postgres:16-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: solidping
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}
      POSTGRES_DB: solidping
    volumes:
      - postgres-data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U solidping"]
      interval: 10s
      timeout: 5s
      retries: 5

  solidping:
    image: ghcr.io/fclairamb/solidping:latest
    restart: unless-stopped
    environment:
      SP_DB_TYPE: postgres
      SP_DB_URL: postgresql://solidping:${POSTGRES_PASSWORD}@postgres:5432/solidping?sslmode=disable
      SP_ENCRYPTION_MASTER_KEY_FILE: /data/encryption.key
      SP_ENCRYPTION_GENERATE_KEY: "true"
      SP_ADMIN_PASSWORD: ${SP_ADMIN_PASSWORD:-}
    volumes:
      - solidping-data:/data
    labels:
      - "traefik.enable=true"
      - "traefik.http.routers.solidping.rule=Host(`monitoring.example.com`)"
      - "traefik.http.routers.solidping.entrypoints=websecure"
      - "traefik.http.routers.solidping.tls.certresolver=letsencrypt"
      - "traefik.http.services.solidping.loadbalancer.server.port=4000"
    depends_on:
      postgres:
        condition: service_healthy

volumes:
  postgres-data:
  solidping-data:
  letsencrypt:
```

## Contrôles navigateur (Chrome headless) {#browser-checks-headless-chrome}

L'image SolidPing est distroless et n'embarque pas de navigateur. Le
`docker-compose.yml` de production embarque déjà un service `browser` Chrome headless
épinglé, et `SP_CHECKERS_BROWSER_CDP_URL: ws://browser:9222` est défini sur
`solidping`. Il est désactivé par défaut (un profil compose) ; un seul drapeau
l'active :

```bash
docker compose --profile browser up -d
```

Jusque-là, le tableau de bord avertit que le serveur n'a pas de Chrome headless.
SolidPing re-sonde dans la minute, donc démarrer le profil plus tard ne nécessite
pas de redémarrage. Pour tourner sans second conteneur, utilisez plutôt l'
[image `-chrome`](./docker.md#browser-checks).

Remarques :

- **Épinglez le tag.** Chaque worker devrait faire tourner la même version de
  Chrome, pour qu'une page rendue dans une région se rende dans toutes.
- **Ne publiez pas le port 9222.** Un endpoint CDP joignable est une télécommande de
  navigateur ; gardez-le sur le réseau compose uniquement.
- **Sous une [politique de sortie](/configuration/egress-policy#browser-checks) en
  mode strict**, un service `browser` séparé ne peut pas joindre le proxy de sortie
  de SolidPing, donc une page peut encore envoyer des requêtes vers des adresses
  privées (leur contenu n'atteint jamais le résultat). Pour les bloquer à la
  connexion, faites tourner le navigateur dans l'espace de noms réseau de SolidPing
  (`network_mode: "service:solidping"` sur `browser`) et définissez
  `SP_CHECKERS_BROWSER_CDP_URL: ws://127.0.0.1:9222`.
- **Derrière un proxy HTTP sortant**, définissez `HTTP_PROXY` / `HTTPS_PROXY` (avec
  les identifiants dans l'URL) et `NO_PROXY` sur `solidping`, pas sur `browser` :
  SolidPing transmet le proxy à Chrome et répond à son authentification. Le proxy
  doit être joignable depuis le conteneur `browser`. Voir
  [Proxy HTTP sortant](/configuration/outbound-proxy#browser-checks).
- Le `docker-compose.dev.yml` de développement du dépôt embarque ce service derrière
  un profil — `docker compose -f docker-compose.dev.yml --profile browser up -d`.
- Sans `SP_CHECKERS_BROWSER_CDP_URL`, SolidPing retombe sur un Chrome installé
  localement (`SP_CHECKERS_BROWSER_CHROME_PATH`, ou les noms de binaires habituels).
  Il n'en télécharge jamais un.

## Étapes suivantes {#next-steps}

- [Guide de configuration](/configuration) - Toutes les options de configuration
- [Stockage de fichiers](/configuration/file-storage) - Volume local vs. S3 pour les blobs téléversés
- [Déploiement Kubernetes](/installation/kubernetes) - Pour les déploiements plus grands
