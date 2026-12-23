---
sidebar_position: 4
title: Binaire Linux
---

# Installation en binaire Linux

SolidPing peut être exécuté directement en binaire sur des systèmes Linux. C'est
utile pour les environnements où Docker n'est pas disponible, ou quand vous voulez un
contrôle maximal sur le déploiement.

## Installation rapide {#quick-install}

Une ligne, sur Debian, Ubuntu, Fedora, RHEL, openSUSE, Alpine et Arch :

```bash
curl -fsSL https://solidping.io/install.sh | sh
```

Sans curl (l'image `alpine` n'a que le `wget` de BusyBox) :

```sh
wget -qO- https://solidping.io/install.sh | sh
```

Pour lire le script avant de l'exécuter :

```bash
curl -fsSLo install.sh https://solidping.io/install.sh
less install.sh
sh install.sh
```

Options (à passer après `sh -s --` quand vous poussez par un tube) :

| Drapeau | Effet |
|---|---|
| `--client` | Installer uniquement le client, pas le serveur |
| `--no-start` | Installer sans démarrer le service |
| `--port <port>` | Port d'écoute du service |
| `--admin-email <email>` | E-mail du compte admin initial |
| `--method binary` | Installer le binaire de version plutôt que le paquet de la distribution |
| `--uninstall` | Supprimer SolidPing |
| `--purge` | Avec `--uninstall`, supprimer aussi ses données et sa configuration |

```bash
curl -fsSL https://solidping.io/install.sh | sh -s -- --port 8080 --no-start
```

`solidping.io/install.sh` redirige vers le script publié sur `pkg.solidping.io`, à
côté des dépôts de paquets signés. Le script détecte votre distribution, y ajoute son
dépôt signé, installe le paquet avec le gestionnaire de paquets système (qui vérifie
les signatures) et démarre le service. Les sections ci-dessous sont les étapes
manuelles et la référence.

## Téléchargement {#download}

Téléchargez la dernière version depuis GitHub :

```bash
# Download the latest release
curl -L -o solidping-linux-amd64.gz https://github.com/solidping/solidping/releases/latest/download/solidping-linux-amd64.gz

# Decompress and make it executable
gunzip -c solidping-linux-amd64.gz > solidping
chmod +x solidping

# Install it root-owned in a system location (needed for a service)
sudo install -o root -m 0755 solidping /usr/local/bin/
```

Pour les systèmes ARM64 :

```bash
curl -L -o solidping-linux-arm64.gz https://github.com/solidping/solidping/releases/latest/download/solidping-linux-arm64.gz
gunzip -c solidping-linux-arm64.gz > solidping
chmod +x solidping
```

Pour les systèmes RISC-V 64, utilisez `solidping-linux-riscv64.gz` de la même
façon.

### Vérifier la somme de contrôle (recommandé) {#verify-the-checksum-recommended}

Chaque version publie aussi `solidping-checksums.txt`, couvrant les six archives
`.gz`/`.zip` publiées. Vérifiez-le contre le fichier `.gz` téléchargé lui-même —
le `gunzip -c` ci-dessus laisse ce fichier en place, donc cela fonctionne que vous
l'exécutiez avant ou après la décompression :

```bash
curl -L -o solidping-checksums.txt https://github.com/solidping/solidping/releases/latest/download/solidping-checksums.txt
sha256sum -c --ignore-missing solidping-checksums.txt
```

`--ignore-missing` saute les lignes de somme de contrôle des archives que vous
n'avez pas téléchargées, donc cela fonctionne quel que soit le fichier de
plateforme que vous avez récupéré.

## Debian, Ubuntu, Fedora, RHEL, openSUSE, Alpine {#debian-ubuntu-fedora-rhel-opensuse-alpine}

SolidPing publie des dépôts de paquets signés sur `pkg.solidping.io`
([solidping/packages](https://github.com/solidping/packages)),
pour amd64, arm64 et riscv64. Les métadonnées APT et RPM sont signées avec la clé
`9426 5728 EAFC A6B5 DF73  EC44 4C41 56A6 E8CD FEA4`.

### Debian, Ubuntu {#debian-ubuntu}

```bash
sudo install -d -m 0755 /etc/apt/keyrings
sudo curl -fsSL -o /etc/apt/keyrings/solidping.gpg https://pkg.solidping.io/solidping.gpg
echo "deb [signed-by=/etc/apt/keyrings/solidping.gpg] https://pkg.solidping.io/deb stable main" | sudo tee /etc/apt/sources.list.d/solidping.list
sudo apt update
sudo apt install solidping
sudo systemctl enable --now solidping
```

### Fedora, RHEL, Rocky Linux, AlmaLinux {#fedora-rhel-rocky-linux-almalinux}

```bash
sudo curl -fsSL -o /etc/yum.repos.d/solidping.repo https://pkg.solidping.io/solidping.repo
sudo dnf install solidping
sudo systemctl enable --now solidping
```

dnf demande d'importer la clé à la première installation : vérifiez l'empreinte
ci-dessus.

### openSUSE {#opensuse}

```bash
sudo rpm --import https://pkg.solidping.io/solidping.asc
sudo zypper addrepo https://pkg.solidping.io/solidping.repo
sudo zypper install solidping
sudo systemctl enable --now solidping
```

### Alpine Linux {#alpine-linux}

```sh
sudo wget -O /etc/apk/keys/solidping-packages.rsa.pub https://pkg.solidping.io/solidping-packages.rsa.pub
echo "https://pkg.solidping.io/apk" | sudo tee -a /etc/apk/repositories
sudo apk update
sudo apk add solidping
sudo rc-update add solidping
sudo rc-service solidping start
```

Alpine n'installe pas de `sudo` par défaut : exécutez ces commandes en root, ou avec
`doas`. Le service est un script OpenRC, `/etc/init.d/solidping`. L'image de
conteneur `alpine` n'a pas d'OpenRC, donc le script ne peut pas y tourner (le shell
le rapporte comme `not found`, faute de `/sbin/openrc-run`) : faites plutôt tourner
le serveur au premier plan, comme montré ci-dessous.

### Après l'installation {#after-installing}

SolidPing écoute sur http://localhost:4000. Ses données (`config.yml`, `config.env`,
la base SQLite) vivent dans `/var/lib/solidping`, et la première connexion est
affichée dans `sudo journalctl -u solidping` (`/var/log/solidping.log` sur Alpine).
La mise à niveau système habituelle (`apt upgrade`, `dnf upgrade`, `zypper up`,
`apk upgrade`) le déplace vers les nouvelles versions ; redémarrez le service
ensuite. N'exécutez pas `solidping service install` : le paquet embarque déjà le
service. Supprimer le paquet arrête le service et conserve les données et le compte.

Mot de passe admin perdu ? Depuis la v0.78, `solidping admin reset-password` en donne un
nouveau, avec la commande donnée dans
[Réinitialiser un mot de passe en ligne de commande](/configuration/authentication#resetting-a-password-from-the-command-line).

Dans un conteneur, sans systemd ni OpenRC en marche, le service ne peut pas
démarrer. Faites tourner le serveur au premier plan, comme le ferait le service (en
`solidping`, dans son dossier de données, avec `config.env`) :

```sh
su -s /bin/sh -c 'cd /var/lib/solidping; export HOME=/var/lib/solidping; set -a; [ -f config.env ] && . ./config.env; exec solidping serve' solidping
```

Sans `su` (l'image `fedora`), `sudo -u solidping sh -c '...'` avec la même commande
entre guillemets. Le paquet et `install.sh` affichent la variante qui fonctionne sur
le système.

## Arch Linux {#arch-linux}

Sur Arch Linux et ses dérivées (CachyOS, EndeavourOS, Manjaro, Arch Linux ARM),
installez le paquet `solidping-bin` depuis le dépôt pacman de SolidPing à
`pkg.solidping.io/arch`
([solidping/packages](https://github.com/solidping/packages)). Il
embarque le binaire de version, une unité systemd et un utilisateur système
`solidping`, pour `x86_64`, `aarch64` et `riscv64`. Les paquets et la base du dépôt
sont signés.

Faites confiance à la clé de signature (empreinte
`5750 3231 B9BC 8463 C99B  C310 87F4 C87E 4672 3C31`) :

```bash
curl -fsSL https://pkg.solidping.io/solidping-arch.gpg | sudo pacman-key --add -
sudo pacman-key --lsign-key 57503231B9BC8463C99BC31087F4C87E46723C31
```

Ajoutez le dépôt à `/etc/pacman.conf` :

```ini
[solidping]
Server = https://pkg.solidping.io/arch/$arch
```

Installez et démarrez :

```bash
sudo pacman -Sy solidping-bin
sudo systemctl enable --now solidping
```

Les données vivent dans `/var/lib/solidping`, et la première connexion est affichée
dans `sudo journalctl -u solidping`. `sudo pacman -Syu` met à niveau SolidPing avec
le reste du système. Le paquet installe déjà l'unité : sautez
`solidping service install` et la section [Service systemd](#systemd-service)
ci-dessous.

Vous utilisez déjà `Server = https://arch.solidping.io/$arch` ? Il continue de
fonctionner avec la même clé et le même paquet. Pour passer au dépôt canonique,
remplacez cette ligne par celle ci-dessus et lancez `sudo pacman -Sy`.

## macOS {#macos}

Voir le [guide macOS](./macos.md) (Homebrew, téléchargement du binaire,
Gatekeeper, launchd).

## Vérifier la version installée {#checking-the-installed-version}

`solidping --version` affiche la version du binaire, quel que soit le mode
d'installation. `solidping version` ajoute le commit et l'heure de construction
(`-o json` pour un script). Ni l'un ni l'autre ne démarre le serveur ni ne lit sa
configuration :

```bash
$ solidping --version
solidping version 0.44.0
$ solidping version
Version:    0.44.0
Commit:     1a2b3c4d
Git Time:   2026-11-01T10:00:00Z
```

Un serveur en marche rapporte les mêmes champs à `GET /api/mgmt/version`.

## Exécution {#running}

### Démarrage rapide avec SQLite {#quick-start-with-sqlite}

```bash
# Run with SQLite (data stored in current directory)
./solidping serve
```

### Avec PostgreSQL {#with-postgresql}

```bash
# Set environment variables
export SP_DB_TYPE=postgres
export SP_DB_URL="postgresql://user:password@localhost:5432/solidping"

# Run the server
./solidping serve
```

### Lancer les migrations de base de données {#run-database-migrations}

```bash
./solidping migrate
```

## Service systemd {#systemd-service}

Le binaire téléchargé s'enregistre lui-même auprès de systemd, aucune unité à écrire
à la main. Mettez-le d'abord dans un emplacement système, possédé par root, puisque
le service l'exécute depuis là :

```bash
sudo install -o root -m 0755 solidping /usr/local/bin/
sudo solidping service install
sudo solidping service start
```

`install` écrit `/etc/systemd/system/solidping.service` et l'active, pour qu'il
démarre au boot. Au besoin, il crée l'utilisateur système `solidping` (pas de
connexion, pas de home) qui fait tourner le serveur. Le service est redémarré
5 secondes après une exécution en échec (pas après un arrêt que vous avez demandé).
`install` crée aussi le dossier de données `/var/lib/solidping`, possédé par
`solidping` et lisible par lui seul, puisqu'il contient votre configuration et votre
base de données. Le service tourne depuis ce dossier, donc la base SQLite y atterrit :

```
/var/lib/solidping/
├── config.yml        (your configuration)
├── config.env        (SP_* environment variables, loaded by the unit)
├── solidping.db      (the SQLite database, if you use SQLite)
└── data/files/       (file storage)
```

Les logs vont dans le journal (voir [Logs](#logs)).

Configurez-le dans le `config.yml` de ce dossier (voir
[Fichier de configuration](#configuration-file) plus bas), par exemple avec
`sudo -u solidping nano /var/lib/solidping/config.yml`.

`install` écrit aussi `config.env`, et l'unité le charge avec
`EnvironmentFile=`. Chaque variable `SP_*` surcharge la clé `config.yml`
correspondante (`SP_DB_URL` est `db.url`), donc vous pouvez préparer le premier
démarrage avec des variables d'environnement seules — aucun YAML à éditer :

```bash
sudo -u solidping nano /var/lib/solidping/config.env
```

```ini
SP_ADMIN_EMAIL=admin@example.com
SP_DB_TYPE=postgres
SP_DB_URL=postgres://user:password@localhost:5432/solidping?sslmode=disable
```

Le fichier est créé en `0600`, possédé par l'utilisateur du service : il peut
contenir des secrets. Un `config.env` existant n'est jamais écrasé. Redémarrez le
service après un changement (`sudo systemctl restart solidping`).

L'unité est durcie : tout le système est en lecture seule pour le serveur sauf son
dossier de données, et il reçoit un `/tmp` privé. Il ne reçoit que deux
capacités : `CAP_NET_RAW` pour les contrôles ICMP, et `CAP_NET_BIND_SERVICE` pour
écouter sur un port inférieur à 1024.

Gérez-le :

```bash
systemctl status solidping                # status
sudo solidping service stop               # waits until it has stopped
sudo systemctl restart solidping          # restart, after a config.yml change
sudo solidping service uninstall          # stops and removes it, keeps the data folder
```

Un service arrêté redémarre au prochain boot, tant qu'il est installé. `install`
nécessite un hôte démarré avec systemd. Sur un autre système d'init (OpenRC, runit,
un conteneur), lancez plutôt `solidping serve` depuis celui-ci.

### En unité utilisateur {#as-a-user-unit}

Sans `sudo`, les mêmes commandes installent une unité systemd de l'utilisateur
courant à la place : `~/.config/systemd/user/solidping.service`, données dans
`~/.local/share/solidping`. Elle tourne comme vous, sans le durcissement ci-dessus,
et démarre quand vous vous connectez. Pour la démarrer au boot, lancez
`loginctl enable-linger`. Ajoutez `--user` aux commandes `systemctl` et `journalctl`
de cette page.

### Options {#options}

`service install` prend `--dir` pour utiliser un autre dossier de données et `--name`
pour choisir un autre nom d'unité (pour faire tourner deux instances, par exemple).
Passez le même `--name` à `start`, `stop` et `uninstall`. Le chemin du dossier de
données ne peut pas contenir d'espaces, de guillemets ni d'antislashs.

Le service exécute le `solidping` qui l'a installé, à son chemin absolu. Si vous
déplacez ce fichier, relancez `service uninstall` puis `service install`.

`service install` refuse un binaire qu'un autre compte pourrait remplacer : le
fichier et chaque dossier au-dessus de lui doivent être possédés par root, et aucun
d'eux ne doit être inscriptible par son groupe ni par les autres. Un binaire dans
votre dossier home, dans `/tmp` ou dans un dossier inscriptible par le groupe
permettrait à cet utilisateur ou groupe d'exécuter du code comme le service.
`sudo install -o root -m 0755 solidping /usr/local/bin/` fait ce qu'il faut ;
`sudo mv` conserve votre propriété. Une unité utilisateur accepte aussi les fichiers
que vous possédez.

Si le dossier de données existe déjà, `service install` ne le réutilise que s'il est
encore tel qu'une installation précédente l'avait laissé : un vrai dossier (pas un
lien), possédé par `solidping` ou root (vous, pour une unité utilisateur), non
inscriptible par son groupe ni par les autres, sans lien à l'intérieur et rien de
possédé par un autre compte. Ses parents doivent être possédés par root (ou vous) et
non inscriptibles par les autres. Sinon il s'arrête avec une erreur nommant le
problème : supprimez le dossier (après avoir sauvé ce dont vous avez besoin) ou
choisissez-en un autre avec `--dir`. Le service revérifie le binaire, le dossier de
données et ses parents à chaque démarrage, et journalise la raison dans le journal si
une vérification échoue.

Le mode agent fonctionne aussi comme service : définissez `node.role: agent` dans
`config.yml` (l'équivalent de `SP_NODE_ROLE=agent` ; voir
[Nœuds agents](/configuration#agent-nodes)).

### Personnaliser l'unité {#customizing-the-unit}

Modifiez l'unité avec un drop-in, que `install` et `uninstall` laissent tranquille :

```bash
sudo systemctl edit solidping
```

```ini
[Service]
# The unit already loads config.env from the data folder; add another file
# only if you need one (keep it private: chmod 600)
EnvironmentFile=/var/lib/solidping/extra.env
# Order the start after a local service
After=docker.service
```

Puis `sudo systemctl restart solidping`. Ne mettez jamais de secrets dans une ligne
`Environment=` : les fichiers d'unité sont lisibles par tous les utilisateurs.

### Venant d'une unité écrite à la main {#coming-from-a-hand-written-unit}

Des versions antérieures de cette page vous faisaient écrire
`/etc/systemd/system/solidping.service` vous-même. `service install` refuse de
l'écraser, donc arrêtez et supprimez-le d'abord :

```bash
sudo systemctl disable --now solidping
sudo rm /etc/systemd/system/solidping.service
sudo systemctl daemon-reload
sudo solidping service install --dir /opt/solidping
```

`--dir /opt/solidping` conserve votre dossier de données existant, toujours possédé
par l'utilisateur `solidping`. Transformez les lignes `Environment=` de l'ancienne
unité en entrées `config.yml` ou variables `config.env` (voir plus haut), puis
lancez `sudo solidping service start`.

## Fichier de configuration {#configuration-file}

À la place des variables d'environnement, vous pouvez utiliser un fichier de
configuration. Pour le service, créez `config.yml` dans son dossier de données ; en
exécutant `solidping serve` à la main, mettez-le dans le répertoire courant :

```yaml
db:
  type: postgres
  url: postgresql://solidping:password@localhost:5432/solidping

server:
  listen: ":4000"

email:
  enabled: true
  host: smtp.example.com
  port: 587
  username: noreply@example.com
  password: smtp-password
  from: noreply@example.com
```

Sans `config.yml`, il utilise SQLite et écoute sur le port 4000. Chaque variable
`SP_*` a un équivalent `config.yml`, voir le
[Guide de configuration](/configuration).

## Reverse proxy Nginx {#nginx-reverse-proxy}

Configurez Nginx comme reverse proxy :

```nginx
server {
    listen 80;
    server_name monitoring.example.com;
    return 301 https://$server_name$request_uri;
}

server {
    listen 443 ssl http2;
    server_name monitoring.example.com;

    ssl_certificate /etc/letsencrypt/live/monitoring.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/monitoring.example.com/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:4000;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection 'upgrade';
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_cache_bypass $http_upgrade;
    }
}
```

## Pare-feu {#firewall}

Autorisez le trafic sur le port 4000 (ou votre port configuré) :

```bash
# UFW
sudo ufw allow 4000/tcp

# firewalld
sudo firewall-cmd --permanent --add-port=4000/tcp
sudo firewall-cmd --reload

# iptables
sudo iptables -A INPUT -p tcp --dport 4000 -j ACCEPT
```

## Logs {#logs}

Le service journalise dans le journal (ajoutez `--user` pour une unité
utilisateur) :

```bash
# Follow logs
sudo journalctl -u solidping -f

# View last 100 lines
sudo journalctl -u solidping -n 100

# View logs since today
sudo journalctl -u solidping --since today
```

Au niveau `info` par défaut, le démarrage se termine par une ligne
`SolidPing is ready` qui donne l'URL à ouvrir, la version et la base de données. Sur
une installation neuve, une seconde ligne donne la première connexion. Ensuite, une
exécution de contrôle n'est journalisée que lorsque son contrôle change de statut,
par exemple `Check down name="Local Redis" slug=redis-localhost previous=validating
error="connection refused"` une fois la période de confirmation passée. Définissez
`LOG_LEVEL=debug` pour voir chaque exécution de contrôle et chaque tâche.

## Mise à jour {#updating}

```bash
# Stop the service
sudo solidping service stop

# Download new version
curl -L -o /tmp/solidping.gz https://github.com/solidping/solidping/releases/latest/download/solidping-linux-amd64.gz
gunzip -c /tmp/solidping.gz > /tmp/solidping
chmod +x /tmp/solidping

# Replace binary
sudo mv /tmp/solidping /usr/local/bin/solidping

# Start the service
sudo solidping service start
```

L'unité continue de pointer vers `/usr/local/bin/solidping`, donc il n'y a rien à
réinstaller. La nouvelle version exécute ses migrations de base de données au
démarrage.

## Stockage de fichiers {#file-storage}

À côté de la base de données, SolidPing écrit une poignée de blobs — logos
d'organisation, ressources des pages de statut, captures d'écran d'incidents — sous
`SP_FILESTORAGE_LOCAL_ROOT` (défaut `./data/files`, relatif au répertoire de
travail). Pour le service systemd, cela se résout sous son dossier de données
(`/var/lib/solidping/data/files`), le seul dossier que l'unité peut écrire, donc il
n'y a rien à configurer ici. Si vous le pointez ailleurs, ajoutez ce dossier à
`ReadWritePaths=` avec un drop-in (voir
[Personnaliser l'unité](#customizing-the-unit)). Voir
[Stockage de fichiers](/configuration/file-storage) pour le backend S3, utile dès
que vous faites tourner plus d'un nœud.

## Petits hôtes (1 Go et moins) {#small-hosts-1-gb-and-less}

SolidPing tourne sur un Raspberry Pi de 1 Go ou un petit VPS. Une instance neuve
tourne au ralenti avec environ 40 Mo de sa propre mémoire. Les connexions sont les
seuls pics : chaque vérification de mot de passe alloue la mémoire argon2id et la
rend environ une seconde plus tard. Sur un hôte avec 2 Gio de mémoire ou moins, cela
fait 19 Mio par connexion par défaut (64 Mio sur un hôte plus grand, voir plus bas).

**Lisez le bon nombre.** `ps` et `top` rapportent le RSS, qui inclut 70-85 Mo de
pages du binaire. Ces pages sont partagées avec le cache de pages et récupérables. Le
nombre qui compte est `RssAnon` dans `/proc/<pid>/status` :

```bash
grep -E 'VmRSS|RssAnon|RssFile|VmHWM' /proc/$(pidof solidping)/status
```

Ces réglages aident, avec ce que chacun a été mesuré pour faire :

| Réglage | Effet |
|---|---|
| `SP_RUNTIME_MEMORY_LIMIT=128MiB` (ou le natif `GOMEMLIMIT=128MiB`) | Plafond souple du tas Go. À 96 Mio, le pic du premier boot (VmHWM) est passé de 229-245 Mo à 169 Mo. C'est un plafond souple : le runtime collecte plus souvent près de lui, il ne refuse jamais la mémoire. |
| Rien (défaut) | Sans limite de cgroup ni plafond défini, un hôte Linux avec au plus 2 Gio de RAM reçoit la moitié de celle-ci comme plafond souple (512 Mio sur un Pi de 1 Go). `SP_RUNTIME_AUTO_MEMORY_LIMIT=false` désactive cela. |
| `SP_SERVER_CHECK_WORKER_NB` | Ne vaut la peine d'être abaissé que si l'hôte exécute beaucoup de contrôles lents à la fois. Les runners au repos ne coûtent presque rien (tous les goroutines ensemble utilisent environ 3 Mo de pile). |
| Rien (défaut) | Sur un hôte avec 2 Gio ou moins (la limite du cgroup quand elle est définie, sinon la RAM de l'hôte), une installation à processus unique (`SP_NODE_ROLE=all`, le défaut) hache les mots de passe avec le profil argon2id minimal OWASP `m=19456 t=2 p=1`. Le pic transitoire de chaque connexion passe de 64 Mio à 19 Mio, et quatre connexions concurrentes culminent à environ 76 Mio au lieu de 256 Mio. Le serveur journalise `password hashing: argon2id small-host profile` une fois au boot quand il s'applique. |
| `SP_AUTH_PASSWORD_ARGON2_AUTO_PROFILE=false` | Conserve le profil de 64 Mio sur un petit hôte. Définir l'un des paramètres `SP_AUTH_PASSWORD_ARGON2_MEMORY`, `_TIME` ou `_THREADS` (ou les mêmes clés dans `config.yml` ou dans les réglages du serveur) conserve aussi vos valeurs. |

:::caution Compromis de sécurité
Le profil argon2id plus petit rend chaque hachage de mot de passe volé moins cher à
casser par force brute. Il reste le minimum OWASP et toujours coûteux en mémoire. Si
la mémoire n'est pas la contrainte sur votre petit hôte, forcez le retour au profil
de 64 Mio avec `SP_AUTH_PASSWORD_ARGON2_AUTO_PROFILE=false`. Les hachages existants
sont mis à niveau vers le profil actif à la prochaine connexion. Voir
[Authentification](/configuration/authentication#password-hashing).
:::

Une installation neuve ne pré-remplit aucun contrôle navigateur. Chaque exécution de
contrôle navigateur démarre un Chrome headless (40-120 Mo). Les exemples navigateur
(`browser-example-com` et `js-browser-login`) restent disponibles dans le sélecteur
d'exemples à la création de contrôle. Le mode test les pré-remplit désactivés.

Voir [Mémoire du runtime](/configuration#runtime-memory) pour tous les réglages
`SP_RUNTIME_*`.

## Étapes suivantes {#next-steps}

- [Guide de configuration](/configuration) - Toutes les options de configuration
- [Types de contrôles](/features/check-types) - Configurez vos premiers contrôles
