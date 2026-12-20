---
sidebar_position: 9
title: Railway
---

# Installation sur Railway

[Railway](https://railway.com/) exécute des images Docker avec un domaine HTTPS
généré, des volumes persistants et un Postgres géré. SolidPing y tourne comme un
seul service à partir de l'image publiée, avec SQLite sur un volume.

Pour les contrôles navigateur, utilisez plutôt l'image
`ghcr.io/fclairamb/solidping:latest-chrome` (voir [Docker](./docker.md#browser-checks)).

## Ce que vous obtenez {#what-you-get}

Un service, du stockage SQLite, un volume à `/data` pour la base de données et les
fichiers téléversés (logos d'organisation, ressources des pages de statut, captures
d'écran d'incidents). Voir [Passer à Postgres](#switch-to-postgres)
pour utiliser le Postgres géré de Railway à la place.

## Déployer depuis le tableau de bord {#deploy-from-the-dashboard}

1. Créez un nouveau projet, puis **Deploy a Docker Image** avec
   `ghcr.io/fclairamb/solidping:0.70`.
2. Cliquez droit sur le service, **Attach volume**, et montez-le à `/data`.
3. Dans **Variables**, ajoutez :

   | Variable | Valeur |
   |---|---|
   | `RAILWAY_RUN_UID` | `0` |
   | `SP_BASE_URL` | `https://${{RAILWAY_PUBLIC_DOMAIN}}` |

4. Dans **Settings > Networking**, cliquez sur **Generate Domain** (ou ajoutez le
   vôtre).
5. Dans **Settings > Deploy**, définissez le chemin du healthcheck à
   `/api/mgmt/health`.
6. Déployez.

`RAILWAY_RUN_UID=0` est requis. Railway monte les volumes en root, et l'image tourne
comme un utilisateur non privilégié qui ne peut sinon pas écrire le fichier SQLite.

Il n'y a pas de port à configurer. Railway définit `PORT` et SolidPing écoute
dessus.

## Déployer depuis la CLI {#deploy-from-the-cli}

La même configuration est conservée en Railway Infrastructure as Code dans
[`deploy/railway/.railway/railway.ts`](https://github.com/solidping/solidping/blob/main/deploy/railway/.railway/railway.ts).
Elle nécessite la [CLI Railway](https://docs.railway.com/cli) 5.42.1 ou plus récente
et Node.js 22.

```bash
git clone https://github.com/solidping/solidping.git
cd solidping/deploy/railway
npm install railway
railway login
railway config plan
railway config apply
railway domain
```

`railway config plan` demande quel projet et quel environnement cibler et montre ce
qu'il va créer. `railway domain` génère le domaine public, que le fichier ne peut pas
déclarer.

## Première connexion {#first-login}

Connectez-vous avec le compte admin pré-rempli :

| E-mail | Mot de passe | Org |
|---|---|---|
| `admin@solidping.io` | généré, voir plus bas | `default` |

Le mot de passe est généré au premier démarrage et affiché une seule fois dans les
logs : ouvrez les **Deploy Logs** du service dans Railway (ou
`railway logs | grep "First login"`)
et cherchez la ligne commençant par `First login`. Pour le choisir vous-même, ou pour
en retrouver un perdu, définissez la variable `SP_ADMIN_PASSWORD` et redémarrez.
Voir
[Mot de passe du premier admin](/configuration/authentication#password-of-the-first-admin).

La première connexion force un changement de mot de passe avant que quoi que ce soit
d'autre dans le tableau de bord soit accessible.

## Passer à Postgres {#switch-to-postgres}

Ajoutez une base de données Postgres au projet, puis définissez ces variables sur le
service `solidping` :

| Variable | Valeur |
|---|---|
| `SP_DB_TYPE` | `postgres` |
| `SP_DB_URL` | `${{Postgres.DATABASE_URL}}` |

Conservez le volume `/data` : les fichiers téléversés y sont toujours stockés. Dans
`deploy/railway/.railway/railway.ts`, le même changement est une ressource
`postgres("postgres")` et `SP_DB_URL: db.env.DATABASE_URL` dans le `env` du service.

## Mise à niveau {#upgrading}

Changez le tag de l'image (`0.38` suit les versions de correctif de 0.38) et
redéployez. Les migrations de base de données s'exécutent au démarrage.

## Étapes suivantes {#next-steps}

- [Guide de configuration](/configuration) - Toutes les options de configuration
- [Stockage de fichiers](/configuration/file-storage) - Volume local vs. S3 pour les blobs téléversés
