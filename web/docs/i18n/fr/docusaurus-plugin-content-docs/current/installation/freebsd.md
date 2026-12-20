---
sidebar_position: 4.6
title: Binaire FreeBSD
---

# Installation sur FreeBSD

SolidPing tourne sur FreeBSD (amd64 et arm64) comme binaire autonome, et comme service
rc.d qui démarre au boot et redémarre après un échec. Le binaire des releases est la même
compilation pure-Go que sur Linux : il n'a besoin d'aucun paquet, et SQLite fonctionne
directement.

## Téléchargement {#download}

```sh
# Pick your architecture: freebsd-amd64 or freebsd-arm64
fetch -o solidping.gz https://github.com/solidping/solidping/releases/latest/download/solidping-freebsd-amd64.gz
gunzip -c solidping.gz > solidping
install -o root -m 0755 solidping /usr/local/bin/
solidping version
```

Vérifiez le téléchargement contre `solidping-checksums.txt` de la même release
(`sha256 solidping.gz`).

## Exécution {#running}

```sh
mkdir -p ~/solidping && cd ~/solidping
solidping serve
```

Ouvrez `http://<hôte>:4000`. Le premier démarrage crée la base SQLite et affiche une fois le
mot de passe admin dans le journal.

## Service rc.d {#rcd-service}

En root :

```sh
solidping service install
solidping service start
```

`service install` :

- crée le compte système `solidping` (`pw useradd`) et le dossier de données
  `/var/db/solidping` (mode 700, propriété de `solidping`),
- y écrit `config.env`, un fichier commenté pour les variables `SP_*`,
- écrit le script `/usr/local/etc/rc.d/solidping` et met
  `solidping_enable=YES` dans `/etc/rc.conf`.

Le script exécute `solidping service run` sous `daemon(8)`, qui le redémarre
5 secondes après un échec. `service solidping start|stop|status` fonctionne aussi.

| Variable rc.conf | Défaut | Signification |
|---|---|---|
| `solidping_enable` | `YES` après l'installation | Démarrer au boot |
| `solidping_runas` | `solidping` | Compte sous lequel le serveur tourne |
| `solidping_env_file` | `/var/db/solidping/config.env` | Variables `SP_*` chargées au démarrage |

Options de `service install` : `--name` (le nom du script et le préfixe de ses
variables rc.conf ; lettres, chiffres et `_`) et `--dir` (le dossier de données).

### Contrôles ICMP {#icmp-checks}

FreeBSD n'a pas de sockets ICMP non privilégiés, si bien que les contrôles ping ont besoin
de sockets bruts, que seul root peut ouvrir. Pour les exécuter, faites tourner le service
comme root :

```sh
sysrc solidping_runas=root
service solidping restart
```

Tout autre type de contrôle fonctionne avec le compte `solidping`.

### Journaux {#logs}

Le serveur écrit `logs/solidping.log` dans le dossier de données (avec rotation), et la
sortie de crash Go dans `logs/crash.log`. Tout ce qui est affiché avant l'ouverture du
journal va au syslog avec le tag `solidping`.

### Le retirer {#removing-it}

```sh
solidping service uninstall
```

Cela arrête le service, retire le script et `solidping_enable`. Le dossier de données et le
compte `solidping` sont conservés.

## Base de données {#database}

SQLite (le défaut) ou un PostgreSQL externe : définissez `SP_DB_TYPE=postgres` et
`SP_DB_URL` dans `config.env`. Voir [Base de données](../configuration/database.md).
