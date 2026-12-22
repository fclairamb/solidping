---
sidebar_position: 9.5
title: DigitalOcean
---

# Installation sur DigitalOcean

Deux façons d'exécuter SolidPing sur DigitalOcean (un [droplet 1-Click du Marketplace](#marketplace-1-click) arrive) :

| | [App Platform](#app-platform) | [Droplet](#droplet-with-sqlite) |
|---|---|---|
| Mise en place | Un clic | Coller un script à la création du droplet |
| Base de données | PostgreSQL managé (App Platform n'a pas de disque persistant) | SQLite sur le disque du droplet |
| Fichiers téléversés | Perdus à chaque redéploiement, sauf stockage dans Spaces | Sur le disque du droplet |
| HTTPS | Domaine généré, automatique | Avec votre propre domaine, via Caddy |
| Coût (prix catalogue) | environ 12 $ par mois | à partir de 4 $ par mois |

## App Platform {#app-platform}

[DigitalOcean App Platform](https://www.digitalocean.com/products/app-platform) exécute SolidPing
depuis l'image publiée, avec un domaine HTTPS généré et une base PostgreSQL managée.

[![Deploy to DigitalOcean](https://www.deploytodo.com/do-btn-blue.svg)](https://cloud.digitalocean.com/apps/new?repo=https://github.com/solidping/solidping/tree/main)

### Ce que vous obtenez {#what-you-get}

Le bouton lit [`.do/deploy.template.yaml`](https://github.com/solidping/solidping/blob/main/.do/deploy.template.yaml)
et crée :

| Composant | Ce que c'est | Coût (prix catalogue) |
|---|---|---|
| service `solidping` | Un conteneur, 1 vCPU et 512 Mo de mémoire, supervisé via `/api/mgmt/health` | environ 5 $ par mois |
| `db` | Une base PostgreSQL de type dev | environ 7 $ par mois |

App Platform n'a pas de volume persistant, donc SolidPing y utilise PostgreSQL
plutôt que son fichier SQLite par défaut. `SP_BASE_URL` est défini pour vous à
l'URL de l'app.

Le service est construit depuis
[`deploy/digitalocean/Dockerfile`](https://github.com/solidping/solidping/blob/main/deploy/digitalocean/Dockerfile),
un `FROM ghcr.io/fclairamb/solidping:0.70` d'une ligne : le bouton n'accepte
qu'une source Git, donc le build tire l'image publiée plutôt que de compiler
SolidPing.

### Déployer avec le bouton {#deploy-with-the-button}

1. Cliquez **Deploy to DigitalOcean** ci-dessus et connectez-vous.
2. Choisissez une région, revoyez les ressources, et cliquez **Create App**.
3. Attendez la fin du premier déploiement, puis ouvrez l'URL de l'app.

### Déployer depuis le tableau de bord, sans le bouton {#deploy-from-the-dashboard-without-the-button}

1. **Create App**, puis choisissez **Container image** comme source.
2. Registre **GitHub Container Registry**, dépôt `solidping/solidping`, tag `0.68`.
3. Définissez le port HTTP sur `4000` et le chemin du health check sur `/api/mgmt/health`.
4. Ajoutez une **Dev Database** (PostgreSQL), nommée `db`.
5. Dans les variables d'environnement du service, ajoutez :

   | Variable | Valeur |
   |---|---|
   | `SP_BASE_URL` | `${APP_URL}` |
   | `SP_DB_TYPE` | `postgres` |
   | `SP_DB_URL` | `${db.DATABASE_URL}` |

### Première connexion {#first-login}

Connectez-vous avec le compte admin semé :

| Courriel | Mot de passe | Org |
|---|---|---|
| `admin@solidping.io` | généré, voir ci-dessous | `default` |

Le mot de passe est généré au premier démarrage et affiché une fois dans les
journaux : ouvrez les **Runtime Logs** de l'app dans DigitalOcean (ou lancez
`doctl apps logs <app-id> --type run | grep "First login"`) et cherchez la
ligne commençant par `First login`. Pour le choisir vous-même, ou récupérer un
mot de passe perdu, ajoutez une variable `SP_ADMIN_PASSWORD` (type
**Encrypted**) et redéployez. Voir
[Mot de passe du premier admin](/configuration/authentication#password-of-the-first-admin).

La première connexion force un changement de mot de passe avant que quoi que ce
soit d'autre dans le tableau de bord soit accessible.

### Conserver les fichiers téléversés {#keep-uploaded-files}

La base survit aux redéploiements, mais pas le disque du conteneur. Les
fichiers téléversés (logos d'organisation, assets de pages de statut, captures
d'écran d'incidents) sont perdus à chaque déploiement, sauf s'ils vont vers du
stockage objet. Créez un bucket [Spaces](https://www.digitalocean.com/products/spaces)
et une clé d'accès Spaces, puis ajoutez ces variables au service :

| Variable | Valeur |
|---|---|
| `SP_FILESTORAGE_TYPE` | `s3` |
| `SP_FILESTORAGE_S3_BUCKET` | le nom de votre bucket |
| `SP_FILESTORAGE_S3_REGION` | la région du bucket, p. ex. `fra1` |
| `SP_FILESTORAGE_S3_ENDPOINT` | `https://fra1.digitaloceanspaces.com` |
| `SP_FILESTORAGE_S3_ACCESS_KEY` | la clé d'accès (type **Encrypted**) |
| `SP_FILESTORAGE_S3_SECRET_KEY` | la clé secrète (type **Encrypted**) |

Voir [Stockage de fichiers](/configuration/file-storage) pour les détails.

### Base de données de production {#production-database}

Une base de type dev suffit pour essayer SolidPing et pour de petites
installations. Pour les sauvegardes, les nœuds de repli et plus de connexions,
créez un cluster PostgreSQL managé, attachez-le à l'app, et faites pointer
`SP_DB_URL` vers lui (`${<cluster-name>.DATABASE_URL}`).

### Mise à niveau {#upgrading}

Avec le bouton, la version est le tag dans `deploy/digitalocean/Dockerfile` de
la branche depuis laquelle l'app a été créée. Pour épingler votre propre
version, changez la source du service vers l'image **Container image**
`ghcr.io/fclairamb/solidping` avec le tag voulu (`0.68` suit les versions
patch de 0.68) et redéployez. Les migrations de base s'exécutent au démarrage.

## Droplet avec SQLite {#droplet-with-sqlite}

Un droplet est une simple machine virtuelle avec son propre disque, donc
SolidPing y conserve sa configuration par défaut : SQLite et fichiers
téléversés sous `/var/lib/solidping`, installés depuis le paquet Ubuntu signé
par le [script d'installation Linux](./linux.md).

1. **Create Droplet**, image **Ubuntu 24.04 (LTS) x64**. La plus petite taille
   (512 Mo) suffit pour quelques centaines de contrôles, voir
   [Consommation de ressources](./resource-usage.md).
2. Sous **Advanced Options**, cochez **Add Initialization scripts (free)** et
   collez :

   ```sh
   #!/bin/sh
   # SolidPing on a DigitalOcean droplet: https://docs.solidping.io/installation/digitalocean
   # Optional: a domain whose A record points at this droplet. With it, Caddy
   # serves SolidPing over HTTPS (Let's Encrypt). Empty: http://<droplet IP>:4000
   DOMAIN=

   set -eu
   curl -fsSL https://solidping.io/install.sh | sh -s -- --no-start --port 4000
   if [ -n "$DOMAIN" ]; then
     url="https://$DOMAIN"
     apt-get install -y caddy
     printf '%s {\n\treverse_proxy localhost:4000\n}\n' "$DOMAIN" >/etc/caddy/Caddyfile
     systemctl restart caddy
   else
     ip="$(curl -fsS http://169.254.169.254/metadata/v1/interfaces/public/0/ipv4/address)"
     url="http://$ip:4000"
   fi
   echo "SP_BASE_URL=$url" >>/var/lib/solidping/config.env
   systemctl enable --now solidping
   ```

   Définissez `DOMAIN` pour servir SolidPing en HTTPS sur votre propre domaine :
   créez son enregistrement `A`, pointant vers l'IP du droplet, dès que le
   droplet en a une. Laissez-le vide pour atteindre SolidPing sur
   `http://<droplet IP>:4000`.
3. Créez le droplet. Le script s'exécute au premier boot et prend environ une
   minute.

La première connexion est la même que sur toute installation Linux : le mot de
passe généré est dans les journaux, `journalctl -u solidping | grep "First
login"` en SSH (ou via la **Console** du droplet).

Avec un domaine, fermez le port 4000 vers l'extérieur avec un
[Cloud Firewall](https://docs.digitalocean.com/products/networking/firewalls/)
qui n'autorise que 22, 80 et 443. Activez les **Backups** du droplet pour
conserver des copies de la base SQLite.

Les mises à niveau viennent avec celles du système : `apt update && apt
upgrade`. Les mises à jour sans surveillance d'Ubuntu n'appliquent par défaut
que les correctifs de sécurité, donc elles laissent SolidPing tranquille.

## Marketplace 1-Click {#marketplace-1-click}

Un droplet SolidPing 1-Click pour le DigitalOcean Marketplace est en
préparation. C'est le droplet ci-dessus, préparé à l'avance :

- SolidPing démarre au premier boot sur `http://<droplet IP>:4000`, avec SQLite.
- La bannière de connexion SSH donne l'adresse et la commande qui affiche le
  mot de passe de première connexion.
- `solidping-set-domain status.acme.com` active HTTPS pour un domaine pointant
  vers le droplet (Caddy, Let's Encrypt) et ferme le port 4000.
- Le pare-feu UFW n'autorise que 22, 80, 443 et 4000.

## Prochaines étapes {#next-steps}

- [Guide de configuration](/configuration) - Toutes les options de configuration
- [Base de données](/configuration/database) - Réglages SQLite et PostgreSQL
