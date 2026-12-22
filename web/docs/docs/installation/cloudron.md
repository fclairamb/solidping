---
sidebar_position: 8.5
title: Cloudron
---

# Cloudron Installation

[Cloudron](https://www.cloudron.io/) installs and updates apps on a server of yours, with
backups, certificates, email and user accounts. SolidPing is a Cloudron community app: its
package lives in [solidping/cloudron](https://github.com/solidping/cloudron)
and runs the released SolidPing binary with Cloudron's PostgreSQL.

## Install

Community apps need Cloudron 9.1 or later. In the Cloudron dashboard, open **App Store**, choose
**Community apps** and give this URL:

```
https://raw.githubusercontent.com/solidping/cloudron/main/CloudronVersions.json
```

Or with the [Cloudron CLI](https://docs.cloudron.io/packaging/cli/):

```bash
cloudron install \
  --versions-url https://raw.githubusercontent.com/solidping/cloudron/main/CloudronVersions.json \
  --location status
```

Cloudron checks the same URL for new versions and updates the app like any other.

SolidPing needs a domain or subdomain of its own (`status.example.org`): it cannot run under a
path.

## First login

Sign in as `admin@solidping.io`. The password is random and printed once in the app's logs
(**Logs** in the app's menu), on the line that starts with `First login`. SolidPing then asks you
for a new password, and for your own email address. Fill it in: SolidPing sends no email to
`admin@solidping.io`, so that account gets no alerts and no membership requests until its address is
changed. See [Email of the first admin](/configuration/authentication#email-of-the-first-admin).

Lost it before signing in? Add `export SP_ADMIN_PASSWORD=...` to `/app/data/env.sh` (File
manager, or `cloudron exec`), then restart the app. See
[Password of the first admin](/configuration/authentication#password-of-the-first-admin).

## What Cloudron provides

| Cloudron | SolidPing |
|---|---|
| PostgreSQL addon | the database |
| `/app/data` | uploaded files, the key that encrypts the secrets stored in the database, `env.sh` |
| Email | alert, invitation and password emails, sent from the app's mail address |
| User management | a **Cloudron** sign-in button (OpenID Connect), when the app is installed with Cloudron users |
| `ping` capability | ICMP checks |

All of it is in Cloudron's backups. Other settings (Telegram, Slack, SMS...) go in
`/app/data/env.sh`, sourced at each start, or `cloudron env set`. The
[configuration reference](/configuration) lists them.

## Cloudron users

When the app uses Cloudron user management, a Cloudron user signs in with the **Cloudron**
button, and SolidPing creates their account at the first sign-in. To give them access to an
organization, invite their email address from **Organization > Members**: the invitation is
accepted when they sign in. The `admin@solidping.io` account keeps its password login.

## Limitations

- **Browser checks are not available**: the package ships no headless Chrome. To run them, point
  `SP_CHECKERS_BROWSER_CDP_URL` at a Chrome you run elsewhere (see
  [Docker](/installation/docker#browser-checks)).
- **No subpath install.** Full domain only.
