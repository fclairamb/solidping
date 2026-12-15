---
sidebar_position: 10
title: Fly.io
---

# Installation sur Fly.io

[Fly.io](https://fly.io/) exécute des images Docker sous forme de Machines avec
un domaine HTTPS généré et des volumes persistants. SolidPing y fonctionne
comme une seule Machine à partir de l'image publiée, avec SQLite sur un volume.

Pour les contrôles navigateur, utilisez plutôt l'image
`ghcr.io/fclairamb/solidping:latest-chrome` (voir [Docker](./docker.md#browser-checks)).

## Ce que vous obtenez {#what-you-get}

Une Machine, du stockage SQLite, un volume sur `/data` pour la base de données
et les fichiers téléversés (logos d'organisation, ressources de page de statut,
captures d'écran d'incidents). Voir [Passer à Postgres](#switch-to-postgres)
pour utiliser Postgres à la place.

## Déploiement {#deploy}

Vous avez besoin de la [CLI flyctl](https://fly.io/docs/flyctl/install/) et
d'un compte Fly.

```bash
git clone https://github.com/fclairamb/solidping.git
cd solidping/deploy/fly/server
```

Modifiez `fly.toml` : définissez `app` sur un nom unique et `SP_BASE_URL` sur
`https://<app>.fly.dev` (ou votre propre domaine). Puis :

```bash
fly apps create my-solidping
fly volumes create solidping_data --app my-solidping --region cdg --size 1
fly deploy
```

Le volume doit se trouver dans la même région que la Machine
(`primary_region` dans `fly.toml`).

Pourquoi un `Dockerfile` : l'image publiée s'exécute sous un utilisateur sans
privilèges (uid 65532). Le `Dockerfile` à deux lignes de
`deploy/fly/server/Dockerfile` repasse en root pour que le processus puisse
écrire le volume sur `/data`, la même raison qui impose `RAILWAY_RUN_UID=0` à
Railway.

`fly.toml` maintient une Machine toujours en marche
(`auto_stop_machines = "off"`). Un outil de supervision arrêté quand il est
inactif n'exécute pas ses contrôles. Fly ne définit aucun `PORT` : SolidPing
écoute sur `:4000`, qui est `internal_port`. Le health check utilise
`/api/mgmt/health`.

Un volume vit sur un seul hôte et n'est pas répliqué, gardez donc une seule
Machine.

## Première connexion {#first-login}

Connectez-vous avec le compte administrateur amorcé :

| E-mail | Mot de passe | Organisation |
|---|---|---|
| `admin@solidping.io` | généré, voir ci-dessous | `default` |

Le mot de passe est généré au premier démarrage et affiché une seule fois dans
les journaux : lancez `fly logs | grep "First login"` et cherchez la ligne
commençant par `First login`. Pour le choisir vous-même, ou pour récupérer un
mot de passe perdu, définissez la variable `SP_ADMIN_PASSWORD` et redémarrez.
Voir [Mot de passe du premier administrateur](/configuration/authentication#password-of-the-first-admin).

La première connexion impose un changement de mot de passe avant que quoi que
ce soit d'autre du tableau de bord soit accessible.

## Passer à Postgres {#switch-to-postgres}

Définissez la base de données sur l'application, avec n'importe quel Postgres
que vous exécutez (celui de Fly ou un externe) :

```bash
fly secrets set --app my-solidping \
  SP_DB_TYPE=postgres \
  SP_DB_URL='postgresql://user:password@host:5432/solidping?sslmode=require'
```

Conservez le volume `/data` : les fichiers téléversés y sont toujours stockés.

## Mise à niveau {#upgrading}

Changez le tag dans `deploy/fly/server/Dockerfile` (`0.38` suit les versions
correctives de 0.38) et lancez `fly deploy`. Les migrations de base de données
s'exécutent au démarrage.

## Prochaines étapes {#next-steps}

- [Guide de configuration](/configuration) - Toutes les options de configuration
- [Stockage de fichiers](/configuration/file-storage) - Volume local vs. S3 pour les blobs téléversés
