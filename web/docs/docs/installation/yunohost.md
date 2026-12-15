---
sidebar_position: 8
title: YunoHost
---

# YunoHost Installation

[YunoHost](https://yunohost.org/) is a self-hosting distribution that installs apps from
its own catalog, as native packages rather than Docker images. SolidPing is a single
static Go binary with SQLite storage, so it fits that model: the package downloads the
release binary, runs it under systemd, and puts nginx in front of it.

:::info Catalog submission pending
The [`solidping_ynh`](https://github.com/fclairamb/solidping_ynh) package is written and
its addition to the YunoHost catalog is under review
([YunoHost/apps#3767](https://github.com/YunoHost/apps/pull/3767)). Until it is merged,
install it from its repository:

```bash
sudo yunohost app install https://github.com/fclairamb/solidping_ynh
```
:::

## Install from the catalog

```bash
yunohost app install solidping
```

The installer asks for a domain, the email of the SolidPing admin account and its first
password, then sets up the binary, a dedicated system user, a systemd service and the
nginx configuration. Data (the SQLite database and `config.env`) lives in
`/home/yunohost.app/solidping` and is included in YunoHost backups.

## SolidPing needs a full domain

SolidPing serves the dashboard, status pages, documentation and API at fixed prefixes
(`/d`, `/s`, `/docs`, `/api`). There is no base-path setting, so it cannot be installed
under a subpath: `example.org/solidping` does not work. Give it a domain or a subdomain
of its own, for example `status.example.org`, and add that domain in YunoHost before
installing.

The app also brings its own accounts. It does not use YunoHost's LDAP directory or the
SSO login — you sign in with a SolidPing account, and public status pages under `/s`
stay reachable without any login.

## First login

Open `https://<your-domain>/` once the install finishes.

Sign in with the admin email and the password you gave the installer.

Lost that password before your first login? Edit `SP_ADMIN_PASSWORD` in
`/home/yunohost.app/solidping/config.env` and run `sudo systemctl restart solidping`. See
[Password of the first admin](/configuration/authentication#password-of-the-first-admin).

:::warning First login sets a new password
The first password buys you exactly one
login. SolidPing lands you on a "set a new password" screen and the account can do
nothing else until you complete it.
:::

## Limitations

- **Browser checks are not available.** [Browser checks](../features/check-types.md#browser)
  drive a headless Chrome over CDP, and the package installs no browser. Everything else
  — HTTP, TCP, DNS, ICMP, SSH, TLS certificates and the rest — works.
- **No subpath install.** Full domain only, for the reason above.

ICMP checks do work: the systemd unit grants the service `CAP_NET_RAW`, so pings are
sent from the YunoHost server itself with no extra configuration.

## Email alerts

Alert emails go out through the SMTP server you configure in SolidPing. On a YunoHost
server the local Postfix relay on `127.0.0.1:25` is usually the right answer — see the
`email` block in the [configuration reference](../configuration/index.md).
