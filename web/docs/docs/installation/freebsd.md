---
sidebar_position: 4.6
title: FreeBSD Binary
---

# FreeBSD Installation

SolidPing runs on FreeBSD (amd64 and arm64) as a standalone binary, and as an
rc.d service that starts at boot and restarts after a failure. The release
binary is the same pure-Go build as on Linux: it needs no package, and SQLite
works out of the box.

## Download

```sh
# Pick your architecture: freebsd-amd64 or freebsd-arm64
fetch -o solidping.gz https://github.com/fclairamb/solidping/releases/latest/download/solidping-freebsd-amd64.gz
gunzip -c solidping.gz > solidping
install -o root -m 0755 solidping /usr/local/bin/
solidping version
```

Check the download against `solidping-checksums.txt` from the same release
(`sha256 solidping.gz`).

## Running

```sh
mkdir -p ~/solidping && cd ~/solidping
solidping serve
```

Open `http://<host>:4000`. The first start creates the SQLite database and
prints the admin password once in the log.

## rc.d service

As root:

```sh
solidping service install
solidping service start
```

`service install`:

- creates the `solidping` system account (`pw useradd`) and the data folder
  `/var/db/solidping` (mode 700, owned by `solidping`),
- writes `config.env` there, a commented file for `SP_*` variables,
- writes the script `/usr/local/etc/rc.d/solidping` and sets
  `solidping_enable=YES` in `/etc/rc.conf`.

The script runs `solidping service run` under `daemon(8)`, which restarts it
5 seconds after a failure. `service solidping start|stop|status` works too.

| rc.conf variable | Default | Meaning |
|---|---|---|
| `solidping_enable` | `YES` after install | Start at boot |
| `solidping_runas` | `solidping` | Account the server runs as |
| `solidping_env_file` | `/var/db/solidping/config.env` | `SP_*` variables loaded at start |

Options of `service install`: `--name` (the script name and the prefix of its
rc.conf variables; letters, digits and `_`) and `--dir` (the data folder).

### ICMP checks

FreeBSD has no unprivileged ICMP sockets, so ping checks need raw sockets,
which only root may open. To run them, run the service as root:

```sh
sysrc solidping_runas=root
service solidping restart
```

Every other check type works as the `solidping` account.

### Logs

The server writes `logs/solidping.log` in the data folder (rotated), and Go
crash output to `logs/crash.log`. Anything printed before the log is open
goes to syslog with the tag `solidping`.

### Removing it

```sh
solidping service uninstall
```

It stops the service, removes the script and `solidping_enable`. The data
folder and the `solidping` account are kept.

## Database

SQLite (the default) or an external PostgreSQL: set `SP_DB_TYPE=postgres` and
`SP_DB_URL` in `config.env`. See [Database](../configuration/database.md).
