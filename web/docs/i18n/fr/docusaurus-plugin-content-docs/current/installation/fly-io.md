---
sidebar_position: 10
title: Fly.io
---

# Installation sur Fly.io

[Fly.io](https://fly.io/) exécute des images Docker sous forme de Machines avec
un domaine HTTPS généré et des volumes persistants. SolidPing y fonctionne
comme une seule Machine directement à partir de l'image publiée, avec SQLite
sur un volume. Rien à cloner ni à construire : un seul `fly.toml` suffit.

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

Créez un répertoire vide contenant ce `fly.toml` (également présent dans le
dépôt :
[`deploy/fly/server/fly.toml`](https://github.com/solidping/solidping/blob/main/deploy/fly/server/fly.toml)).
Définissez `app` sur un nom unique et `SP_BASE_URL` sur `https://<app>.fly.dev` :

```toml
app = "my-solidping"
primary_region = "cdg"

[build]
  # The published image. Fly resolves the tag when you deploy, never on a restart.
  image = "ghcr.io/fclairamb/solidping:latest"

[env]
  SP_BASE_URL = "https://my-solidping.fly.dev"

[[mounts]]
  source = "solidping_data"
  destination = "/data"

[http_service]
  internal_port = 4000
  force_https = true
  auto_stop_machines = "off"
  auto_start_machines = true
  min_machines_running = 1

  [[http_service.checks]]
    grace_period = "20s"
    interval = "30s"
    method = "GET"
    path = "/api/mgmt/health"
    timeout = "5s"

[[restart]]
  policy = "always"

[[vm]]
  size = "shared-cpu-1x"
  memory = "512mb"
```

Puis, depuis ce répertoire :

```bash
fly apps create my-solidping
fly volumes create solidping_data --app my-solidping --region cdg --size 1
fly deploy
```

Le tableau de bord est sur `https://my-solidping.fly.dev`. Le volume doit se
trouver dans la même région que la Machine (`primary_region`). Si l'application
n'obtient pas d'adresse lors de son premier déploiement, lancez
`fly ips allocate-v6` et `fly ips allocate-v4 --shared`.

Pourquoi ces réglages :

- L'image range déjà tout sous `/data` (`SP_DB_DIR`,
  `SP_FILESTORAGE_LOCAL_ROOT`) : monter le volume à cet endroit suffit. Fly
  attribue un nouveau volume à l'utilisateur de l'image (uid 65532), aucune
  surcouche en root n'est donc nécessaire.
- `auto_stop_machines = "off"` et `min_machines_running = 1` maintiennent la
  Machine en marche. Par défaut, Fly arrête les Machines inactives, et un outil
  de supervision arrêté n'exécute aucun contrôle.
- Fly ne définit aucun `PORT` : SolidPing écoute sur `:4000`, qui est
  `internal_port`. Le health check utilise `/api/mgmt/health`.
- Un volume vit sur un seul hôte et n'est pas répliqué, gardez donc une seule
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

## Votre propre domaine {#your-own-domain}

Fly termine le TLS : laissez désactivé l'ACME intégré de SolidPing.

- **Toute l'instance sur votre domaine** : lancez
  `fly certs add monitoring.acme.com`, créez l'enregistrement DNS indiqué et
  définissez `SP_BASE_URL = "https://monitoring.acme.com"`.
- **Seulement une page de statut publique sur votre domaine**, le tableau de
  bord restant sur `<app>.fly.dev` : gardez `SP_BASE_URL` sur le nom Fly,
  rattachez `status.acme.com` à la page de statut comme
  [domaine personnalisé](/features/custom-domains) (un `CNAME` vers
  `<app>.fly.dev`), puis lancez `fly certs add status.acme.com`. La page est
  alors servie sur `/` de ce nom d'hôte.

## Contrôles ICMP {#icmp-checks}

Une Machine Fly n'autorise aucun socket ping non privilégié, et l'utilisateur
de l'image n'a pas `CAP_NET_RAW` : les contrôles ICMP échouent avec
`operation not permitted`. Pour les exécuter, construisez à partir d'un
`Dockerfile` de deux lignes placé à côté de `fly.toml` :

```dockerfile
FROM ghcr.io/fclairamb/solidping:latest
USER 0
```

et remplacez la ligne `image = ...` de `[build]` par
`dockerfile = "Dockerfile"`. La Machine est une VM à locataire unique : root
n'y détient rien d'autre que SolidPing.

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

Lancez `fly deploy`. Fly ne récupère l'image qu'au déploiement, jamais lors
d'un redémarrage : `latest` reste donc sur la version de votre dernier
déploiement jusqu'au suivant. Pour choisir quand arrive une nouvelle version
mineure, fixez-en une (`ghcr.io/fclairamb/solidping:0.76` suit les versions
correctives de cette version mineure) et changez-la lors de la mise à niveau. Les migrations de base de données s'exécutent au
démarrage.

## Prochaines étapes {#next-steps}

- [Guide de configuration](/configuration) - Toutes les options de configuration
- [Stockage de fichiers](/configuration/file-storage) - Volume local vs. S3 pour les blobs téléversés
