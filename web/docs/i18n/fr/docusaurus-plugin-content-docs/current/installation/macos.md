---
sidebar_position: 4.5
title: Binaire MacOS
---

# Installation sur macOS

SolidPing fonctionne sur macOS (Apple Silicon et Intel) comme un binaire
autonome, et comme un service launchd qui démarre au boot et redémarre après
un échec.

## Homebrew {#homebrew}

La manière la plus simple :

```bash
brew install solidping/tap/solidping
```

Lancez-le comme service en arrière-plan avec `brew services` :

```bash
brew services start solidping        # starts at login, restarted if it crashes
sudo brew services start solidping   # or: starts at boot, runs as root
```

Le service exécute `solidping serve` depuis `$(brew --prefix)/var/solidping`,
donc placez-y votre `config.yml` ; la base SQLite atterrit là aussi. Sa sortie
va dans `$(brew --prefix)/var/log/solidping.log`, qui n'est pas soumis à
rotation.

```bash
brew services info solidping
brew services restart solidping      # after a config.yml change
brew services stop solidping
brew upgrade solidping && brew services restart solidping
```

## Téléchargement du binaire {#binary-download}

Chaque version publie un binaire compressé pour chaque architecture :

```bash
# Apple Silicon (M1 and later)
curl -L -o solidping-darwin-arm64.gz https://github.com/solidping/solidping/releases/latest/download/solidping-darwin-arm64.gz
gunzip -c solidping-darwin-arm64.gz > solidping

# Intel
curl -L -o solidping-darwin-amd64.gz https://github.com/solidping/solidping/releases/latest/download/solidping-darwin-amd64.gz
gunzip -c solidping-darwin-amd64.gz > solidping

chmod +x solidping
```

`uname -m` affiche `arm64` sur Apple Silicon et `x86_64` sur Intel.

### Gatekeeper {#gatekeeper}

Le binaire n'est ni signé ni notarié, donc macOS Gatekeeper le met en
quarantaine au téléchargement et refuse de l'exécuter. Levez l'attribut de
quarantaine une fois, puis installez-le, propriété de root, dans un emplacement
stable (un service l'y exécute) :

```bash
xattr -d com.apple.quarantine solidping
sudo install -o root -m 0755 solidping /usr/local/bin/
```

### Vérifier la somme de contrôle (recommandé) {#verify-the-checksum-recommended}

Vérifiez le fichier `.gz` téléchargé contre `solidping-checksums.txt`. macOS
fournit `shasum` plutôt que `sha256sum` :

```bash
curl -L -o solidping-checksums.txt https://github.com/solidping/solidping/releases/latest/download/solidping-checksums.txt
shasum -a 256 -c --ignore-missing solidping-checksums.txt
```

## Exécution {#running}

```bash
# SQLite, data stored in the current directory
solidping serve
```

Ouvrez http://localhost:4000. Au premier démarrage, macOS peut demander si
SolidPing peut accepter des connexions réseau entrantes : autorisez-le si
d'autres machines doivent atteindre le tableau de bord.

`solidping --version` affiche la version installée. PostgreSQL et les autres
options de base de données fonctionnent comme sur Linux, voir le
[guide Linux](./linux.md#with-postgresql).

## Service launchd {#launchd-service}

Le binaire téléchargé s'enregistre lui-même auprès de launchd, aucun plist à
écrire à la main :

```bash
sudo solidping service install
sudo solidping service start
```

`install` écrit `/Library/LaunchDaemons/io.solidping.plist` : un daemon qui
démarre au boot, tourne en root et est redémarré 5 secondes après une
exécution en échec (pas après un arrêt de votre part). Il crée aussi le
dossier de données `/Library/Application Support/SolidPing`, lisible par root
seulement, puisqu'il contient votre configuration et votre base. Le service
s'exécute depuis ce dossier, donc la base SQLite et les journaux y atterrissent :

```
/Library/Application Support/SolidPing/
├── config.yml        (your configuration)
├── solidping.db      (the SQLite database, if you use SQLite)
├── data/files/       (file storage)
└── logs/
    ├── solidping.log (rotated at 20 MB, 2 backups kept)
    ├── crash.log     (Go runtime crash output, if any)
    └── launchd.log   (errors before the server starts, if any)
```

Configurez-le dans le `config.yml` de ce dossier (voir
[Fichier de configuration](#configuration-file) plus bas), par exemple avec
`sudo nano "/Library/Application Support/SolidPing/config.yml"`.

Gérez-le :

```bash
sudo launchctl print system/io.solidping | head -20    # status
sudo solidping service stop                             # waits until it has stopped
sudo launchctl kickstart -k system/io.solidping         # restart, after a config.yml change
sudo solidping service uninstall                        # stops and removes it, keeps the data folder
```

Un service arrêté redémarre au prochain boot, tant qu'il est installé.

### En tant qu'agent utilisateur {#as-a-user-agent}

Sans `sudo`, les mêmes commandes installent un agent launchd de l'utilisateur
courant à la place : `~/Library/LaunchAgents/io.solidping.plist`, données dans
`~/Library/Application Support/SolidPing`. Il démarre à votre connexion, pas au
boot, et tourne sous votre identité. Utilisez `gui/$(id -u)/io.solidping` à la
place de `system/io.solidping` dans les commandes `launchctl` ci-dessus. Les
contrôles réseau, ping ICMP compris, fonctionnent pareil dans les deux cas.

### Options {#options}

`service install` accepte `--dir` pour utiliser un autre dossier de données et
`--name` pour choisir un autre label launchd (pour exécuter deux instances, par
exemple). Passez le même `--name` à `start`, `stop` et `uninstall`.

Le service exécute le `solidping` qui l'a installé, à son chemin absolu. Si
vous déplacez ce fichier, relancez `service uninstall` puis `service install`.

Un daemon tourne en root, donc `sudo solidping service install` refuse un
binaire qu'un autre compte pourrait remplacer : le fichier et chaque dossier au
dessus doivent appartenir à root, et aucun ne doit être inscriptible par son
groupe ou par les autres. `sudo install -o root -m 0755 solidping
/usr/local/bin/` fait les choses correctement ; `sudo mv` conserve votre
propriété. Un binaire Homebrew appartient à l'utilisateur qui a installé
Homebrew, il ne peut donc pas soutenir un daemon root : installez plutôt une
copie, propriété de root, du binaire téléchargé. Un agent utilisateur accepte
aussi les fichiers qui vous appartiennent. Certains outils donnent
`/usr/local/bin` lui-même à votre utilisateur : si `stat -f %Su
/usr/local/bin` n'affiche pas `root`, installez le binaire dans un autre
dossier propriété de root, par exemple `sudo install -d -o root -m 0755
/Library/SolidPing`.

Si le dossier de données existe déjà, `service install` ne le réutilise que
s'il est encore tel qu'un installateur précédent l'a laissé : un vrai dossier
(pas un lien), propriété de root (de vous, pour un agent), non inscriptible par
son groupe ni par les autres, sans lien à l'intérieur et rien qui appartienne à
un autre compte. Ses parents doivent appartenir à root (ou à vous) et ne pas
être inscriptibles par les autres. Sinon il s'arrête avec une erreur nommant le
problème : supprimez le dossier (après en avoir sauvegardé ce dont vous avez
besoin) ou choisissez-en un autre avec `--dir`. Le service revérifie le
binaire, le dossier de données et ses parents à chaque démarrage ; la raison
d'une vérification en échec va dans `logs/launchd.log` du dossier de données.

Le mode agent fonctionne aussi comme service : définissez `node.role: agent`
dans `config.yml` (l'équivalent de `SP_NODE_ROLE=agent` ; voir
[Nœuds agents](/configuration#agent-nodes)).

### En venant d'un plist écrit à la main {#coming-from-a-hand-written-plist}

Les versions antérieures de cette page vous faisaient écrire
`/Library/LaunchDaemons/io.solidping.plist` vous-même. `service install`
refuse de l'écraser, donc déchargez-le et retirez-le d'abord :

```bash
sudo launchctl bootout system/io.solidping
sudo rm /Library/LaunchDaemons/io.solidping.plist
sudo solidping service install
```

Déplacez ensuite `solidping.db` (et `data/files/`, le cas échéant) depuis
`/usr/local/var/solidping` vers `/Library/Application Support/SolidPing`,
transformez les `EnvironmentVariables` de l'ancien plist en entrées
`config.yml`, puis lancez `sudo solidping service start`.

## Fichier de configuration {#configuration-file}

Au lieu des variables d'environnement, vous pouvez utiliser un fichier de
configuration. Pour le service, créez `config.yml` dans son dossier de données ;
quand vous lancez `solidping serve` à la main, placez-le dans le répertoire
courant :

```yaml
db:
  type: postgres
  url: postgresql://user:password@localhost:5432/solidping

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

Sans `config.yml`, il utilise SQLite et écoute sur le port 4000. Chaque
variable `SP_*` a un équivalent `config.yml`, voir le
[Guide de configuration](/configuration).

## Journaux {#logs}

```bash
# Follow the server log
sudo tail -f "/Library/Application Support/SolidPing/logs/solidping.log"

# Crash output and launchd errors, if any
sudo cat "/Library/Application Support/SolidPing/logs/crash.log" \
         "/Library/Application Support/SolidPing/logs/launchd.log"
```

## Mise à jour {#updating}

Remplacez le binaire sur place : le service pointe vers son chemin absolu.

```bash
sudo solidping service stop
curl -L https://github.com/solidping/solidping/releases/latest/download/solidping-darwin-arm64.gz | gunzip > solidping
chmod +x solidping
sudo install -o root -m 0755 solidping /usr/local/bin/solidping
sudo solidping service start
```

Le dossier de données n'est pas touché par une mise à jour.

## Dépannage {#troubleshooting}

### Le service ne démarre pas {#service-wont-start}

1. Vérifiez `logs/solidping.log`, `logs/crash.log` et `logs/launchd.log` dans le dossier de données
2. Vérifiez `config.yml` dans le dossier de données
3. Lancez `sudo launchctl print system/io.solidping` et regardez `last exit code`
4. Vérifiez que le port 4000 n'est pas occupé : `lsof -nP -iTCP:4000 -sTCP:LISTEN`
5. Vérifiez que le binaire n'est pas en quarantaine : `xattr /usr/local/bin/solidping` ne doit pas lister `com.apple.quarantine`

`solidping service run` est ce que launchd lance ; exécuté depuis un terminal,
il refuse de démarrer. Pour déboguer dans un terminal, arrêtez le service et
lancez `sudo solidping serve` depuis le dossier de données à la place.

macOS peut afficher une notification « Background Items Added » après
`install` : elle liste le nouveau job launchd sous Réglages Système →
Général → Items d'ouverture & Extensions, où il peut aussi être désactivé.

## Prochaines étapes {#next-steps}

- [Guide de configuration](/configuration) - Toutes les options de configuration
- [Types de contrôles](/features/check-types) - Configurez vos premiers contrôles
