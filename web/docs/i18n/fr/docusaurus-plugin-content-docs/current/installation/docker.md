---
sidebar_position: 1
title: Docker
---

# Installation avec Docker

Docker est la manière recommandée d'exécuter SolidPing. Il apporte l'isolation, des mises à jour faciles et un comportement cohérent d'un environnement à l'autre.

## Démarrage rapide {#quick-start}

### Avec SQLite (le plus simple) {#with-sqlite-simplest}

Pour un test ou un petit déploiement, vous pouvez utiliser SQLite comme base de données. L'image
en fait déjà le défaut, en stockant le fichier de base de données et les blobs téléversés sous
`/data`, de sorte qu'un seul volume monté suffit :

```bash
docker run -d \
  --pull always \
  --name solidping \
  --hostname solidping \
  -p 4000:4000 \
  -v solidping-data:/data \
  -e SP_ADMIN_PASSWORD='solidpass' \
  ghcr.io/fclairamb/solidping:latest
```

`SP_ADMIN_PASSWORD` est le mot de passe de la première connexion (voir
[Accès au tableau de bord](#accessing-the-dashboard)). Omettez-le et un mot de
passe est généré puis affiché une fois dans les logs.

`--pull always` fait vérifier à Docker s'il existe une image plus récente dans le registre. Sans
cela, `docker run` réutilise une image `latest` déjà présente sur la machine, qui peut dater de
plusieurs versions.

`--hostname` conserve le même nom de worker lors de la recréation du conteneur (à chaque mise à
niveau). Sans cela, le nom est l'ID du conteneur : chaque recréation enregistre un nouveau worker,
et l'ancien est retiré après 7 jours sans activité. `SP_NODE_NAME` fait la même chose
([configuration](../configuration/index.md)).

### Avec PostgreSQL (recommandé en production) {#with-postgresql-recommended-for-production}

Pour les déploiements en production, PostgreSQL est recommandé. Les blobs téléversés gardent
toujours `/data/files` comme défaut, continuez donc à monter `/data` :

```bash
docker run -d \
  --pull always \
  --name solidping \
  --hostname solidping \
  -p 4000:4000 \
  -v solidping-data:/data \
  -e SP_DB_TYPE=postgres \
  -e SP_DB_URL="postgresql://user:password@host:5432/solidping" \
  -e SP_ADMIN_PASSWORD='solidpass' \
  ghcr.io/fclairamb/solidping:latest
```

#### PostgreSQL via son socket Unix {#postgresql-over-its-unix-socket}

Quand PostgreSQL s'exécute sur l'hôte Docker, montez son répertoire de socket et laissez le champ
host de l'URL vide : c'est le **répertoire** de socket qui va dans le paramètre `host`.

```bash
docker run -d \
  --pull always \
  --name solidping \
  --hostname solidping \
  -p 4000:4000 \
  -v solidping-data:/data \
  -v /var/run/postgresql:/var/run/postgresql \
  -e SP_DB_TYPE=postgres \
  -e SP_DB_URL="postgresql://user:password@/solidping?host=/var/run/postgresql&sslmode=disable" \
  ghcr.io/fclairamb/solidping:latest
```

Un port non standard nécessite `&port=5433` (cela nomme le fichier de socket,
`.s.PGSQL.5433`). Un hôte encodé en pourcentage (`@%2Fvar%2Frun%2Fpostgresql/`) ne
fonctionne pas : l'analyseur d'URL de Go le rejette avant que le driver ne le voie, utilisez donc
le paramètre `host`, qui l'emporte aussi sur un hôte présent dans l'URL (`@localhost:5432/`). Plus
de détails dans [Configuration de la base de données](../configuration/database.md#unix-domain-socket).

Chaque valeur peut être surchargée avec `-e` — Postgres ci-dessus est la raison habituelle, mais
cela vaut aussi pour `SP_FILESTORAGE_LOCAL_ROOT` si vous voulez les téléversements sur un autre
chemin.

:::warning Ne sautez pas le volume
SolidPing stocke la base de données SQLite (sauf si vous passez à Postgres) et une
poignée de blobs (logos d'organisation, ressources de pages de statut, captures d'écran
d'incidents) sous `/data` par défaut. Sans volume monté à cet endroit, tout est
détruit au prochain cycle `docker stop` / `docker run` — en silence. Voir
[File Storage](/configuration/file-storage) pour l'alternative S3, qui n'a
aucune de ces contraintes.
:::

### Permissions du répertoire de données {#data-directory-permissions}

L'image s'exécute avec l'utilisateur distroless `nonroot` (uid/gid `65532`). Les montages de
type bind (`-v /srv/solidping:/data`) conservent la propriété du répertoire hôte, et Docker crée
un répertoire hôte manquant avec `root:root`, que cet utilisateur ne peut pas écrire. SolidPing
refuse alors de démarrer avec `data directory not writable`. Les versions plus anciennes signalaient
`unable to open database file (14)` à la place.

Cela s'applique aussi avec PostgreSQL : `/data/files` contient toujours les fichiers envoyés et le
[cache d'images d'agent](../configuration/file-storage.md#what-it-holds). Le serveur démarre
alors quand même, et journalise `agent image cache disabled: the file storage
directory is not writable` (versions plus anciennes : `could not cache an agent image
layer ... permission denied`).

Corrigez cela de l'une des trois façons suivantes :

- Donnez le répertoire à l'utilisateur du conteneur : `sudo chown -R 65532:65532 /srv/solidping`.
- Exécutez le conteneur avec un utilisateur propriétaire du répertoire : `docker run --user "$(id -u):$(id -g)" ...`.
- Utilisez un volume nommé (`-v solidping-data:/data`, comme ci-dessus). Docker l'initialise
  depuis l'image avec la bonne propriété.

## Variables d'environnement {#environment-variables}

| Variable | Défaut dans l'image | Défaut en binaire nu | Description |
|----------|---------|---------|-------------|
| `SP_ADMIN_PASSWORD` | - | - | Premier mot de passe de `admin@solidping.io`, à changer à la première connexion. Non défini : généré puis affiché une fois dans les logs |
| `SP_DB_TYPE` | `sqlite` | `sqlite` | Type de base de données : `postgres`, `sqlite`, `sqlite-memory` |
| `SP_DB_URL` | - | - | Chaîne de connexion PostgreSQL (requise si `SP_DB_TYPE=postgres`) |
| `SP_DB_DIR` | `/data` | `.` | Répertoire du fichier de base de données SQLite |
| `SP_SERVER_LISTEN` | `:4000` | `:4000` | Adresse et port d'écoute du serveur |
| `SP_FILESTORAGE_LOCAL_ROOT` | `/data/files` | `./data/files` | Où sont écrits les blobs téléversés (logos d'organisation, ressources de pages de statut, captures d'écran) — doit être un volume monté, voir [File Storage](/configuration/file-storage) |

La colonne « défaut en binaire nu » ne s'applique qu'à l'exécution directe de `solidping`, hors
Docker — l'image publiée définit les trois premiers via `ENV`, de sorte qu'un simple
`docker run -v solidping-data:/data` fonctionne tel quel.

Sur une petite machine (1 Go de RAM ou moins), voir
[Petites machines](/installation/linux#small-hosts-1-gb-and-less) pour les
réglages mémoire. Notez que `docker stats` compte aussi le cache de pages de l'image lue par le
conteneur ; lisez plutôt `RssAnon`.

## Exemple Docker Compose {#docker-compose-example}

Créez un fichier `docker-compose.yml` :

```yaml
version: '3.8'

services:
  postgres:
    image: postgres:16-alpine
    environment:
      POSTGRES_USER: solidping
      POSTGRES_PASSWORD: solidping
      POSTGRES_DB: solidping
    volumes:
      - postgres-data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U solidping"]
      interval: 5s
      timeout: 5s
      retries: 5

  solidping:
    image: ghcr.io/fclairamb/solidping:latest
    ports:
      - "4000:4000"
    environment:
      SP_DB_TYPE: postgres
      SP_DB_URL: postgresql://solidping:solidping@postgres:5432/solidping?sslmode=disable
      SP_ADMIN_PASSWORD: ${SP_ADMIN_PASSWORD:-}
    volumes:
      - solidping-data:/data
    depends_on:
      postgres:
        condition: service_healthy

volumes:
  postgres-data:
  solidping-data:
```

Choisissez le mot de passe du premier administrateur dans un fichier `.env` à côté, puis démarrez
les services :

```bash
echo "SP_ADMIN_PASSWORD=solidpass" > .env
docker compose up -d
```

## Accès au tableau de bord {#accessing-the-dashboard}

Une fois le serveur lancé, accédez au tableau de bord sur [http://localhost:4000](http://localhost:4000).

**Première connexion :**
- E-mail : `admin@solidping.io`
- Mot de passe : la valeur de `SP_ADMIN_PASSWORD`

`SP_ADMIN_PASSWORD` est lu lors de la création du compte, au premier démarrage.
Sans lui, SolidPing génère un mot de passe et l'affiche une fois dans les logs :
`docker logs <container> 2>&1 | grep "First login"` (Compose :
`docker compose logs solidping | grep "First login"`). Perdu ? Redémarrez avec
`SP_ADMIN_PASSWORD` défini : voir
[Mot de passe du premier administrateur](/configuration/authentication#password-of-the-first-admin).

Mot de passe déjà changé, puis perdu ? Depuis la v0.78, lancez `docker exec <container> /app/solidping admin reset-password` : voir
[Réinitialiser un mot de passe en ligne de commande](/configuration/authentication#resetting-a-password-from-the-command-line).

:::warning La première connexion impose un nouveau mot de passe
Le premier mot de passe ne vaut qu'une seule connexion. SolidPing vous amène sur un écran « set a
new password » et le compte ne peut rien faire d'autre tant que vous ne l'avez pas complété — via
l'API, chaque endpoint sauf
`POST /api/v1/auth/change-password`, `GET /api/v1/auth/me` et
`POST /api/v1/auth/logout` répond `403` avec le code `PASSWORD_CHANGE_REQUIRED`.

Cela s'applique à toute base de données neuve, auto-hébergée ou non. Aucun réglage ne permet de le
désactiver.
:::

Le même écran demande votre propre adresse e-mail tant que le compte utilise encore
`admin@solidping.io`. C'est facultatif à ce stade, et vous pouvez la changer plus tard depuis
**Account > Profile**. Pour démarrer directement avec votre propre adresse, définissez
`SP_ADMIN_EMAIL` avant le premier démarrage (voir [Changer une adresse e-mail](/configuration/authentication#changing-an-email-address)).

## Mise à jour {#updating}

`latest` est la dernière version stable. Pour la mettre à jour :

```bash
docker pull ghcr.io/fclairamb/solidping:latest
docker rm -f solidping
# Run the docker run command again
```

Les données vivent sur le volume `solidping-data`, elles survivent donc au nouveau
conteneur. Les migrations s'exécutent au premier démarrage de la nouvelle version.

Ou avec Docker Compose :

```bash
docker compose pull
docker compose up -d
```

### Tags d'images {#image-tags}

| Tag | Contenu |
|---|---|
| `latest` | La dernière version stable, déplacé à chaque publication |
| `X.Y` (p. ex. `0.68`) | Le dernier patch d'une version mineure : épinglez-le pour mettre à niveau à votre rythme |
| `X.Y.Z` (p. ex. `0.68.0`) | Une publication exacte, jamais déplacé |
| `nightly` | Construit depuis `main` chaque nuit, pour tester ce qui vient ensuite. Pas pour la production |

Les mêmes tags sont publiés sur Docker Hub (`solidping/solidping`).

## Surveiller les conteneurs de cet hôte {#monitor-containers}

*Depuis la v0.75.* Montez le socket Docker, ajoutez son groupe au conteneur, et
un contrôle `docker` peut créer un contrôle pour chaque conteneur, d'après ses
labels ou pour tous :

```yaml
services:
  solidping:
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
    group_add:
      - "988" # stat -c %g /var/run/docker.sock
```

Voir [Créer les contrôles automatiquement](../features/discovery.md#automatic-checks)
pour les labels et un exemple complet.

## Contrôles navigateur (Chrome headless) {#browser-checks}

L'image par défaut est distroless et n'embarque aucun navigateur. Pour les
[contrôles navigateur](/features/check-types#browser) dans un seul conteneur, utilisez la
variante `-chrome`, qui est la même version sur une base Chrome headless :

```bash
docker run -d -p 4000:4000 -v solidping-data:/data ghcr.io/fclairamb/solidping:latest-chrome
```

Tags : `<version>-chrome`, `<major>.<minor>-chrome` et `latest-chrome`. Elle est
construite uniquement pour `linux/amd64` et `linux/arm64` (Chrome headless n'a pas de build
riscv64) et pèse 263 Mo compressés (mesuré sur arm64 avec `docker save`, 0.64.0), contre 122 Mo pour l'image par
défaut. Aucun drapeau supplémentaire n'est nécessaire : pas de `--shm-size`, aucune capacité
ajoutée. Avec Docker Compose, `docker compose --profile browser up -d` fait la même chose avec un
conteneur Chrome séparé, voir
[Docker Compose](./docker-compose.md#browser-checks-headless-chrome).

Les tags `latest-chrome`, `<major>.<minor>-chrome` et `<version>-chrome` de la dernière
publication sont reconstruits chaque lundi à partir d'une version fraîche de l'image de base
Chrome headless, si bien que ses mises à jour de sécurité système arrivent sans attendre la
prochaine publication de SolidPing. Téléchargez à nouveau l'image pour les obtenir.

:::warning Frontière de confiance
L'image `-chrome` exécute Chrome **sans son sandbox** (un conteneur par défaut ne
lui en donne aucun), dans le même conteneur et avec le même utilisateur que le serveur, donc à côté
de la base de données et de la clé de chiffrement dans `/data`. Un exploit d'un renderer Chrome
servi par une page surveillée atteindrait tout cela. Si les auteurs de contrôles ne sont pas
entièrement dignes de confiance (plusieurs organisations, membres non fiables) ou si les contrôles
chargent des pages tierces, exécutez plutôt Chrome dans un conteneur séparé : le profil `browser`
de Compose, ou tout conteneur headless-shell atteint via
`SP_CHECKERS_BROWSER_CDP_URL`.
:::

## Health Check {#health-check}

Le serveur expose un endpoint de health check :

```bash
curl http://localhost:4000/api/mgmt/health
```

## Étapes suivantes {#next-steps}

- [Guide de configuration](/configuration) - Toutes les variables d'environnement
- [File Storage](/configuration/file-storage) - Volume local vs S3 pour les blobs téléversés
- [Déploiement Kubernetes](/installation/kubernetes) - Pour les déploiements orchestrés
