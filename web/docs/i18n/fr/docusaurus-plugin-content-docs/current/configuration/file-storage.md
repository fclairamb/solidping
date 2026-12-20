---
sidebar_position: 11
title: Stockage de fichiers
---

# Stockage de fichiers

SolidPing stocke quelques blobs binaires en dehors de la base de données : les
logos des organisations, les ressources de marque de la page de statut (logo et
favicon) et les captures d'écran d'incidents réalisées par les contrôles
navigateur. C'est ce que configure le « stockage de fichiers » — il ne
contient jamais les données des contrôles (hormis l'archive optionnelle des
résultats décrite plus bas), les incidents, ni aucune autre donnée de ligne.
Les métadonnées de chaque blob (nom, taille, type MIME, somme de contrôle)
résident toujours dans la table `files` de la base de données ; seuls les
octets changent de backend.

L'[archive des résultats](/configuration/result-archive), optionnelle, écrit
également ici, sous `<orgUid>/archives/` : ces fichiers Vortex n'ont pas de
ligne dans la table `files`.

## Ce qu'il contient {#what-it-holds}

| Chemin sous la racine | Contenu | Taille |
|---|---|---|
| `<orgUid>/…` | Logos d'organisation, logos et favicons de pages de statut, captures d'écran d'incidents | Généralement quelques Mo |
| `<orgUid>/archives/` | L'[archive des résultats](/configuration/result-archive), optionnelle | Croît avec vos contrôles ; désactivée par défaut |
| `00000000-0000-0000-0000-000000000000/agent-images/` | Une copie de l'image conteneur de SolidPing, servie aux [agents des emplacements privés](/features/private-locations) par le registre propre du serveur, pour qu'ils puissent redémarrer pendant que `ghcr.io` est en panne | Vide jusqu'à ce qu'un agent télécharge depuis le registre. Ensuite quelques centaines de Mo : toutes les plateformes (amd64, arm64) de la version du serveur, plus jusqu'à deux versions récentes téléchargées par des agents |

Le cache d'images d'agent reste vide tant que rien ne télécharge depuis le
registre du serveur. À partir de ce premier téléchargement, le serveur
récupère l'image de sa nouvelle version juste après chaque mise à jour, et
supprime de lui-même les versions plus anciennes (trois versions au plus).
Quand aucun agent n'a téléchargé depuis 30 jours, le serveur vide le cache et
cesse de récupérer les nouvelles versions, jusqu'au téléchargement suivant. Sur
un répertoire local, il ne télécharge jamais une couche qui laisserait sur le
volume moins de 512 Mo libres ou moins d'un dixième du volume (le plus grand
des deux) : il journalise une fois `not caching the agent image: the disk would
run low on free space`, et les agents récupèrent les couches sur `ghcr.io`.
C'est un cache : supprimer le répertoire `agent-images` est sans risque, et le
serveur télécharge l'image à nouveau. Lorsque le répertoire n'est pas
accessible en écriture, le serveur journalise `agent image cache disabled` une
fois au démarrage et le registre relaie alors les requêtes vers `ghcr.io`.

## Permissions {#permissions}

L'image Docker s'exécute avec l'uid/gid `65532`. Le répertoire racine (par défaut
`/data/files`) doit être accessible en écriture par cet utilisateur, **avec
PostgreSQL aussi** : la base de données quitte `/data`, mais pas ce répertoire.
Un répertoire de l'hôte monté en bind conserve ses propriétaires sur l'hôte :
donnez-le donc à cet utilisateur :

```bash
sudo chown -R 65532:65532 /srv/solidping
```

Sinon les envois de fichiers échouent, et le serveur journalise
`agent image cache disabled: the file storage directory is not writable`
(les versions précédentes journalisaient plutôt `could not cache an agent image layer ...
permission denied` pour chaque couche). Plus d'options dans
[Permissions du répertoire de données](/installation/docker#data-directory-permissions).

## Backends {#backends}

Deux backends sont pris en charge, sélectionnés via `SP_FILESTORAGE_TYPE` :

| Type | `SP_FILESTORAGE_TYPE` | Stockage |
|---|---|---|
| Système de fichiers local (défaut) | `local` | Un répertoire sur la machine exécutant SolidPing |
| Stockage objet compatible S3 | `s3` | AWS S3, ou tout magasin compatible S3 — MinIO, OVHcloud, Garage, Ceph/RGW, R2, Backblaze B2, … |

## `local` (défaut) {#local-default}

| Variable | Défaut | Notes |
|---|---|---|
| `SP_FILESTORAGE_TYPE` | `local` | |
| `SP_FILESTORAGE_LOCAL_ROOT` | `./data/files` | Répertoire racine des blobs. **Relatif au répertoire de travail du processus** — voir l'avertissement ci-dessous. |

La valeur par défaut `./data/files` ci-dessus est celle du **binaire nu** —
c'est-à-dire en exécutant `solidping` directement, hors Docker. L'image Docker
publiée redéfinit `SP_FILESTORAGE_LOCAL_ROOT` à `/data/files` et déclare `/data`
comme `VOLUME`, de sorte qu'un simple `docker run -v solidping-data:/data ...`
persiste déjà correctement les téléversements.

:::warning Exécution du binaire nu, ou redéfinition du chemin vous-même : ce doit être un volume monté
`./data/files` (ou ce vers quoi `SP_FILESTORAGE_LOCAL_ROOT` pointe) est relatif
au répertoire de travail du processus. Dans un conteneur, si ce chemin — ou
tout chemin relatif que vous définissez explicitement — n'est pas adossé à un
volume monté, chaque téléversement vit sur la couche inscriptible éphémère du
conteneur et est détruit à la prochaine recréation du conteneur — un redémarrage, un
rollout, un redéploiement — **silencieusement**. Rien n'échoue au moment de
l'écriture : le téléversement réussit et le tableau de bord l'affiche. La perte
ne se manifeste que plus tard, lorsqu'une lecture renvoie
`500 read file: file not found in storage`.

Montez soit un volume sur `SP_FILESTORAGE_LOCAL_ROOT` (définissez-le comme un
chemin absolu, p. ex. `/data/files`, pour lever toute ambiguïté liée au
répertoire de travail), soit utilisez le backend `s3` ci-dessous. Consultez les
configurations de volumes détaillées dans les guides d'installation :
[Kubernetes](/installation/kubernetes#file-storage),
[Docker](/installation/docker) et
[Docker Compose](/installation/docker-compose).
:::

## `s3` {#s3}

| Variable | Requis | Notes |
|---|---|---|
| `SP_FILESTORAGE_S3_BUCKET` | **oui** | Nom du bucket |
| `SP_FILESTORAGE_S3_REGION` | **oui** | Exigée par le SDK AWS même pour les magasins qui l'ignorent (MinIO, Garage, …) — choisissez n'importe quelle valeur si le fournisseur s'en fiche |
| `SP_FILESTORAGE_S3_PREFIX` | non | Préfixe de clé optionnel — permet à plusieurs déploiements SolidPing de partager un même bucket |
| `SP_FILESTORAGE_S3_ENDPOINT` | non | Endpoint personnalisé. Vide = AWS S3. Définissez-le pour MinIO, Garage, Ceph/RGW, R2, Backblaze B2, OVHcloud, etc. |
| `SP_FILESTORAGE_S3_USE_PATH_STYLE` | non | `true` / `false`. L'adressage path-style ne nécessite jamais de DNS par bucket, c'est donc le choix sûr en cas de doute — **requis** par MinIO/Garage/Ceph, optionnel ailleurs |
| `SP_FILESTORAGE_S3_ACCESS_KEY` | non | Clé d'accès statique. **Secrète** — jamais journalisée |
| `SP_FILESTORAGE_S3_SECRET_KEY` | non | Clé secrète statique. **Secrète** — jamais journalisée |

### Identifiants {#credentials}

Laissez `SP_FILESTORAGE_S3_ACCESS_KEY` et `SP_FILESTORAGE_S3_SECRET_KEY`
**toutes deux vides** pour utiliser la chaîne d'identifiants AWS standard
(environnement, rôle IAM, configuration partagée) — c'est ce que vous voulez
sur EKS ou une instance EC2 avec un rôle attaché. Définissez les deux pour
épingler des identifiants statiques, ce dont toute boutique compatible S3 qui
n'est pas AWS elle-même a besoin.

### Exemples détaillés {#worked-examples}

**MinIO** (auto-hébergé, p. ex. aux côtés de SolidPing dans Docker Compose) :

```bash
SP_FILESTORAGE_TYPE=s3
SP_FILESTORAGE_S3_BUCKET=solidping
SP_FILESTORAGE_S3_REGION=us-east-1
SP_FILESTORAGE_S3_ENDPOINT=http://localhost:9000
SP_FILESTORAGE_S3_USE_PATH_STYLE=true
SP_FILESTORAGE_S3_ACCESS_KEY=minioadmin
SP_FILESTORAGE_S3_SECRET_KEY=minioadmin
```

**OVHcloud Object Storage** :

```bash
SP_FILESTORAGE_TYPE=s3
SP_FILESTORAGE_S3_BUCKET=solidping
SP_FILESTORAGE_S3_REGION=gra
SP_FILESTORAGE_S3_ENDPOINT=https://s3.gra.io.cloud.ovh.net
SP_FILESTORAGE_S3_USE_PATH_STYLE=true
SP_FILESTORAGE_S3_ACCESS_KEY=your-access-key
SP_FILESTORAGE_S3_SECRET_KEY=your-secret-key
```

**AWS S3 simple** (rôle IAM, sans identifiants statiques) :

```bash
SP_FILESTORAGE_TYPE=s3
SP_FILESTORAGE_S3_BUCKET=solidping-prod
SP_FILESTORAGE_S3_REGION=eu-west-1
```

## Changement de backend {#switching-backends}

L'URI de chaque blob enregistre le schéma sous lequel il a été écrit (`file://`
pour le backend local, `s3://` pour S3), et une lecture passe toujours par ce
schéma enregistré plutôt que par le `SP_FILESTORAGE_TYPE` actuellement configuré.
Ainsi, basculer `SP_FILESTORAGE_TYPE` de `local` vers `s3` (ou inversement) ne
change que la destination des **nouveaux** téléversements — cela ne rend pas orphelins
ce qui est déjà stocké.

:::note L'ancien backend doit rester joignable
Un blob existant continue de passer par son backend d'origine tant que la
configuration et le stockage de ce backend sont en place. Si vous passez de
`local` à `s3` puis supprimez ultérieurement le volume local (ou cessez de le
monter), chaque blob toujours enregistré en `file://` devient illisible. La
migration des blobs existants vers le nouveau backend n'est pas automatisée à
ce jour — gardez l'ancien backend joignable jusqu'à ce que vous ayez migré (ou
accepté la perte de) tout ce qui a été écrit avant la bascule.
:::

## Prochaines étapes {#next-steps}

- [Installation Kubernetes](/installation/kubernetes#file-storage)
- [Installation Docker](/installation/docker)
- [Installation Docker Compose](/installation/docker-compose)
