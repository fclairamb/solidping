---
sidebar_position: 4
title: Authentication
---

# Authentication

SolidPing supports multiple authentication methods for user sign-in.

## Email/Password

The default authentication method. Users register with an email and password.

### Restricting Registration

Limit who can register by email pattern:

```bash
# Only allow company emails
SP_AUTH_REGISTRATION_EMAIL_PATTERN=@yourcompany\.com$

# Allow multiple domains
SP_AUTH_REGISTRATION_EMAIL_PATTERN=@(yourcompany|partner)\.com$
```

### Confirming a Sign-Up

A sign-up creates the account only once the link in the confirmation email is opened. The link works for 3 days.

- Signing in before that answers `403 EMAIL_NOT_CONFIRMED`, and the sign-in page offers to send the email again. So does the page shown after signing up.
- "Send it again" mails an address at most once a minute and 5 times in 24 hours. The links already sent keep working.
- Signing up mails an address at most 5 times in 24 hours, whether or not it has an account and whatever the per-IP limit below. Past that, the sign-up page answers as usual but no email leaves. "Send it again" has its own count, so it still works.
- Signing up with an address that already has an account shows the same page. The owner receives an email saying so, with links to sign in and to reset the password.

### Limiting Unconfirmed Sign-Ups per IP

Each sign-up sends a confirmation email to the address typed in the form. To stop a bot from using the form to send email to strangers, you can cap the sign-ups that come from one client IP:

```bash
# Unconfirmed sign-ups allowed per client IP over 24 hours (0 turns the limit off)
SP_AUTH_REGISTRATION_MAX_PENDING_PER_IP=10
```

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_AUTH_REGISTRATION_MAX_PENDING_PER_IP` | `0` (`10` in SaaS mode) | Sign-ups from one client IP that may wait for email confirmation, counting those submitted in the last 24 hours. While it is on, one client IP may also sign up at most once a minute. `0` turns both limits off. |

- The limit is off by default on a self-hosted instance and set to `10` in SaaS mode (`SP_DEPLOYMENT_MODE=saas`).
- Past either limit, the sign-up answers `429 RATE_LIMITED` and sends no email. The once-a-minute refusal carries a `Retry-After: 60` header.
- Confirming a sign-up frees its slot, so several colleagues behind one office network get through as long as they confirm.
- Signing up again with an address that is already waiting for confirmation does not take another slot. It sends a new link, at most once a minute and within the 5 emails a day of the address, and the previous links stop working.
- The limit is also the `auth.registration_max_pending_per_ip` system parameter. A stored value applies at the next start, and the environment variable wins over it.
- The client IP follows `SP_SERVER_RATE_LIMITING_TRUSTED_PROXIES`. Behind a reverse proxy, set it, or every visitor shares the proxy's address.
- In test run mode (`SP_RUNMODE=test`) the limit is off unless the variable is set.

### JWT Configuration

*Available from v0.73.0.*

Session tokens, and the signed links SolidPing puts in emails and notifications (acknowledge, unsubscribe, status-page subscribers, signed file URLs), are signed with keys stored in the database, sealed with the [master key](/configuration/security) when one is configured. There are two key rings, each with its own active key: the **session** ring signs session tokens, and the **link** ring signs the links and signed URLs. A leaked session key therefore cannot forge a link, and the reverse. There is nothing to set: the first start generates a key in each ring, and both rotate by themselves.

- A new key is generated in each ring every `SP_AUTH_SIGNING_KEY_ROTATION_INTERVAL` (default `720h`, 30 days; `0` turns the rotation off). New tokens are signed with the newest key of their ring.
- A retired key keeps verifying what it signed until that token or link would have expired anyway, then it is deleted: about an hour for a session key (the access-token lifetime), 365 days for a link key. Nobody is logged out by a rotation.
- Every token carries the identifier of its key (`kid`), so several instances sharing one database always agree on the key in use.

```bash
solidping signing-keys list            # kid, type, state, created, retired, verify until
solidping signing-keys rotate          # retire the active key of both rings and generate new ones
solidping signing-keys rotate --type session   # only one ring (session or link)
solidping signing-keys revoke <kid> --yes   # stop accepting a key now (ends the sessions and links it signed)
```

The same operations are available to super-admins at `GET /api/v1/system/signing-keys`, `POST /api/v1/system/signing-keys/rotate` (`?type=session` or `?type=link` for one ring) and `DELETE /api/v1/system/signing-keys/{kid}`; rotation and revocation are recorded in the audit log (`auth.signing_key_rotated`, `auth.signing_key_revoked`). After a suspected leak of the signing key, run `rotate`, then `revoke` on the old kid.

:::warning Removed in v0.77.0
`SP_AUTH_JWT_SECRET` (and `auth.jwt_secret`) is no longer read. When the variable is set, the server ignores it and logs a warning at startup that names it: remove it from your environment.

v0.73.0 to v0.76.x imported the old secret once, as a legacy key in both rings. An instance that ran one of these versions keeps that key: it verifies what the old secret signed until it expires, up to a year for notification links.

**Upgrading from a version before v0.73.0?** Start v0.76.x once before v0.77.0. If you go straight to v0.77.0, nothing imports the old secret: everyone has to sign in again, and the links already sent (acknowledge, unsubscribe, signed file URLs) stop working. With OVHcloud SMS and no `SP_SMS_OVH_DLR_TOKEN`, the delivery-receipt URL changes too: SolidPing registers the new one at startup when `SP_BASE_URL` is public; if you set the callback by hand, update it.
:::

Unsubscribe links of status-page subscribers now expire after 365 days. Opening an expired one shows a page offering to send a fresh link to the address.

### Password Hashing

You can choose the password-hashing algorithm and its cost parameters. The defaults reproduce SolidPing's historical profile exactly, so upgrading the binary changes nothing until you reconfigure it.

Two algorithms ship:

- **`argon2id`** (default) — memory-hard, the modern recommendation.
- **`bcrypt`** — CPU-hard with a tiny constant memory footprint.

```bash
# Algorithm: "argon2id" (default) or "bcrypt"
SP_AUTH_PASSWORD_ALGORITHM=argon2id

# argon2id cost parameters
# KiB (default 65536 = 64 MiB)
SP_AUTH_PASSWORD_ARGON2_MEMORY=65536
# iterations (default 3)
SP_AUTH_PASSWORD_ARGON2_TIME=3
# parallelism (default 4)
SP_AUTH_PASSWORD_ARGON2_THREADS=4
# output bytes (default 32)
SP_AUTH_PASSWORD_ARGON2_KEY_LENGTH=32
# salt bytes (default 16)
SP_AUTH_PASSWORD_ARGON2_SALT_LENGTH=16
# small-host profile (default true)
SP_AUTH_PASSWORD_ARGON2_AUTO_PROFILE=true

# bcrypt cost (only used when algorithm is "bcrypt")
# range 10–31 (default 12)
SP_AUTH_PASSWORD_BCRYPT_COST=12

# Re-hash existing passwords on next sign-in (default true)
SP_AUTH_PASSWORD_REHASH_ON_LOGIN=true
```

### Small hosts

On a host with 2 GiB of memory or less (the cgroup limit when one is set, else
the host RAM), a single-process install (`SP_NODE_ROLE=all`, the default) uses
the OWASP minimum argon2id profile `m=19456, t=2, p=1` instead of
`m=65536, t=3, p=4`. The rules:

- It applies only when no argon2 cost field (`memory`, `time` or `threads`) is
  set in `config.yml`, an `SP_AUTH_PASSWORD_ARGON2_*` variable or Server
  Settings. An explicit value is never replaced.
- `SP_AUTH_PASSWORD_ARGON2_AUTO_PROFILE=false` (`auth.password.argon2.auto_profile`)
  turns it off and keeps 64 MiB.
- Split-role deployments (`SP_NODE_ROLE` other than `all`) never use it, so
  nodes of different sizes do not rehash a user back and forth.
- The server logs it once at boot. Existing 64 MiB hashes are re-minted at
  19 MiB on the next login, unless `SP_AUTH_PASSWORD_REHASH_ON_LOGIN=false`.

### Editing from the dashboard

Super-admins can change all of the above from **Server Settings → Password
Hashing** (`/orgs/{org}/server/hashing`) instead of editing YAML or environment
variables — pick the algorithm, set its cost parameters (recommended-profile
preset buttons are provided for argon2id), and toggle re-hash on sign-in.
Changes are validated immediately and **take effect after a server restart**,
matching every other credential setting. A field left blank inherits the server
default. Values configured via YAML/env are not shown in the form (only stored
overrides appear). An out-of-range value is rejected at save, and a malformed
stored value can never prevent startup — the policy re-resolve at boot is
non-fatal and keeps the prior policy.

**Transparent rehash-on-login.** Stored hashes are self-identifying, so changing the algorithm or its cost parameters never invalidates existing passwords — old hashes keep verifying. On a user's next successful login, if their stored hash no longer matches the configured policy it is transparently re-hashed and persisted. There is no forced password reset and no background migration: users who never log in keep their old (still-valid) hash. This upgrade is gated by `SP_AUTH_PASSWORD_REHASH_ON_LOGIN` (default `true`); set it to `false` to leave existing hashes untouched so only new passwords (new users, password changes/resets) use the new profile.

**Recommended profiles:**

| Algorithm | Parameters | Memory/login | Note |
|---|---|---|---|
| argon2id (default) | `m=65536, t=3, p=4` | 64 MiB | current; RFC 9106 memory-constrained profile |
| argon2id (lighter) | `m=19456, t=2, p=1` | 19 MiB | OWASP; drops 4-thread CPU contention |
| argon2id (min) | `m=9216, t=4, p=1` | 9 MiB | OWASP floor; still GPU-hostile |
| bcrypt | `cost=12` | ~4 KiB | constant; not memory-hard (weaker vs GPU/ASIC) |

:::note bcrypt and long passwords
The `bcrypt` algorithm pre-hashes passwords as `base64(sha256(password))` before hashing. This sidesteps bcrypt's 72-byte input limit and its truncation at embedded NUL bytes — SolidPing's bcrypt hashes are produced and consumed only by SolidPing, so this is fully self-consistent.
:::

:::warning Validation
The server validates the hashing policy at startup and **fails fast** on a misconfiguration (unknown algorithm; bcrypt cost outside `10–31`; argon2id memory below the `8192` KiB floor). Values below the OWASP-recommended floors are allowed but warn-logged. There is never a silent fallback.
:::

## Sign-up and organizations

Every check, status page and alert lives in an organization. When `auth.auto_personal_org` is on, a user who signs in and belongs to none is placed this way, in order:

1. a pending invitation for their email: they join that organization;
2. an organization whose registration email pattern matches their email: they join it;
3. a membership request they already sent: they wait for its answer on the "no organization" page;
4. otherwise SolidPing creates a personal organization for them ("Alice's organization", in their language) and makes them its owner. They land on its dashboard, with no form to fill.

Steps 1 and 2 trust the email only when it is verified: a confirmed sign-up, an invitation link, or an identity provider that vouches for the address. The same holds when a sign-in through an identity provider starts from an organization's login page: an invitation or an email pattern admits the user only with a verified email.

The "no organization" page then only offers to join an existing organization when the user came through a join link or has a membership request. A user gets one personal organization: if they delete it, the next sign-in shows that page.

With the setting off, such a user lands on the "no organization" page, where they create an organization or ask to join one.

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_AUTH_AUTO_PERSONAL_ORG` | `true` when `SP_DEPLOYMENT_MODE=saas`, `false` otherwise | Create a personal organization for a user who signs in belonging to none. Also the `auth.auto_personal_org` system parameter, applied at startup |

## Signing in with a username

*Since v0.77*, an account can have a username, accepted at sign-in instead of the email address, with the same password. It is optional, and the email address keeps working.

A user sets it from **Account > Profile > Username**, and removes it by saving an empty field. A super admin sees usernames in **Server > Users** but cannot change them there.

- A username has 3 to 32 characters: `a-z`, `0-9`, and `.`, `_` or `-` in the middle. It starts and ends with a letter or a digit. Upper case is accepted and stored as lower case.
- `admin`, `administrator`, `root`, `system`, `support`, `security` and `solidping` are reserved. Only a super admin can take one.
- A username belongs to one account on the whole server. A name already used is refused, and an account can try 10 names per hour.
- Setting, changing or removing it records `auth.username_changed` in the audit log of each organization the user belongs to.

The username only replaces the email address in the sign-in form and in `sp auth login --email`. Password reset, invitations and notifications still use the email address. A passkey sign-in ignores a typed username and shows the browser's passkey picker.

Over the API: `PATCH /api/v1/auth/me` with `{"username": "alice"}`, or `{"username": ""}` to remove it. Personal access tokens, impersonation sessions and the demo account cannot change it. `POST /api/v1/auth/login` takes the username in its `email` field.

If the server uses LDAP, see [how usernames and directory identifiers interact](#usernames-and-directory-identifiers).

## Changing an email address

A user changes their sign-in email from **Account > Profile**: enter the new address and the current password. A super admin changes anyone's email from **Server > Users**, with the pencil icon on the user's row, without the user's password.

When an email changes:

- the new address is marked unverified: until it is verified, it no longer matches an invitation or an organization's email pattern at sign-in (accepting an invitation through its link still works),
- every other session of the user is signed out (the session that made the change stays signed in),
- the previous address gets a notice, when [email sending](/configuration/notifications) is configured,
- `auth.email_changed` is recorded in the audit log of each organization the user belongs to.

An account without a password (it signs in through OAuth, OIDC, SAML or LDAP) cannot change its email in SolidPing. Change it at the identity provider, or ask a super admin. An address already used by another account is refused.

Over the API: `PATCH /api/v1/auth/me` with `{"email": "...", "currentPassword": "..."}`, or, as a super admin, `PATCH /api/v1/system/users/{uid}` with `{"email": "..."}`.

### Email of the first admin

On the first start of an empty database, SolidPing creates a super admin named `admin@solidping.io`. Set `SP_ADMIN_EMAIL` to seed it with your own address instead. It is only read when no organization exists yet. Its password is described below and must be changed at first login.

While that admin still signs in with `admin@solidping.io`, the first-login "set a new password" screen also asks for an email address and its confirmation. Fill both to change the address in the same step as the password, or leave them empty to keep it. The new address is unverified, `auth.email_changed` is recorded, and nothing is sent to `admin@solidping.io` (that address is not yours). Over the API, add `"email"` to the `POST /api/v1/auth/change-password` body; it is refused with `400` once the account has another address.

*Since v0.76*, a self-hosted instance sends no email at all to `admin@solidping.io`, which is a mailbox of the SolidPing project: no alerts, membership requests or password resets. The server logs a warning (`Email not sent to the default admin address`) each time it withholds one, and the dashboard shows a banner to that account until its address is changed under **Account > Profile**.

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_ADMIN_EMAIL` | `admin@solidping.io` | Email of the super admin created on the first start |
| `SP_ADMIN_PASSWORD` | generated | First password of that super admin. See below |

### Password of the first admin

SolidPing generates a random password for that super admin when it creates it, and prints it once in the server log, in a line starting with `First login`:

```
level=WARN msg="First login: generated admin password, shown once, you will be asked to change it. ..." email=admin@solidping.io password=Kx7mPq2RtW9vLz4NcHb3
```

Find it with the log command of your platform:

| Platform | Command |
|----------|---------|
| Docker | `docker logs <container> 2>&1 \| grep "First login"` |
| Docker Compose | `docker compose logs solidping \| grep "First login"` |
| Kubernetes / Helm | `kubectl logs -l app.kubernetes.io/instance=<release> \| grep "First login"` |
| Fly.io | `fly logs \| grep "First login"` |
| systemd | `journalctl -u solidping \| grep "First login"` |

You type that password once, to sign in. The next screen asks only for the new password: a password change forced at sign-in does not ask for the current password again while the sign-in is less than 10 minutes old. Past that (a tab left open), it asks for it.

The password is stored hashed only, so this line is never printed again. Later boots print a `First login` line with the email only, as long as the password has not been changed.

To choose the first password yourself, set `SP_ADMIN_PASSWORD` before the first start. Use it on platforms where you cannot read the logs, or from a deployment template. It is never written to the log. The first login still asks for a new password.

**Lost the generated password?** Restart SolidPing with `SP_ADMIN_PASSWORD` set. As long as the first admin has not changed its password yet, the boot replaces it with that value. It never touches another account, and it does nothing once the password has been changed. Remove the variable afterwards if you like: it is not read again.

If the password was already changed, see [Resetting a password from the command line](#resetting-a-password-from-the-command-line).

The `test` and `demo` run modes (`SP_RUN_MODE`) keep the public development password `solidpass`, so the end-to-end tests and the public demo can sign in.

### Resetting a password from the command line

*Since v0.78.* When nobody can sign in anymore, give the super admin a new password from the server itself. It needs no email and no restart, and it works while the server is running:

```bash
docker exec <container> /app/solidping admin reset-password
```

```
Password reset for a super admin account.

  Email:     alice@acme.com
  Username:  alice
  Password:  Kx7mPq2RtW9vLz4NcHb3

Sign in at https://solidping.acme.com. You will be asked to choose a new password.
```

| Platform | Command |
|----------|---------|
| Docker | `docker exec <container> /app/solidping admin reset-password` |
| Docker Compose | `docker compose exec solidping /app/solidping admin reset-password` |
| Kubernetes / Helm | `kubectl exec <pod> -- /app/solidping admin reset-password` |
| Linux package | see below |

With the Linux packages, run it as the service does, as `solidping`, in its data folder and with its `config.env`:

```sh
su -s /bin/sh -c 'cd /var/lib/solidping; export HOME=/var/lib/solidping; set -a; [ -f config.env ] && . ./config.env; exec solidping admin reset-password' solidping
```

- With one super admin, the command resets that account. With several, it lists their emails and changes nothing: run it again with the one you want.
- `admin reset-password <email or username>` resets any account, super admin or not.
- The password is stored hashed only and shown this once. The next sign-in asks for a new one.
- The account's open sessions end (an access token already issued lasts until it expires). Its API tokens keep working.
- If `SP_ADMIN_PASSWORD` is set and the server restarts before you sign in, the first admin's password becomes that value again.
- Two-factor authentication stays on: the code is still asked after the password.
- An account that only signed in through SSO gets a password next to it. An LDAP account signs in with that password from then on, not with its LDAP one.
- If [local login is off](#turning-local-login-off), the command warns you: the password only works once it is on again.
- `auth.password_reset` is recorded in the audit log of each organization the user belongs to.

Whoever can run this command already has access to the server and its database.

## OAuth Providers

SolidPing supports OAuth2 authentication with major identity providers. Set both `_CLIENT_ID` and `_CLIENT_SECRET` to enable each provider.

### Google

```bash
SP_GOOGLE_CLIENT_ID=your-client-id.apps.googleusercontent.com
SP_GOOGLE_CLIENT_SECRET=your-client-secret
```

**Setup:**
1. Go to [Google Cloud Console](https://console.cloud.google.com/apis/credentials)
2. Create a new OAuth 2.0 Client ID
3. Set authorized redirect URI to `{SP_BASE_URL}/api/v1/auth/google/callback`

### GitHub

```bash
SP_GITHUB_CLIENT_ID=your-github-client-id
SP_GITHUB_CLIENT_SECRET=your-github-client-secret
```

**Setup:**
1. Go to [GitHub Developer Settings](https://github.com/settings/developers)
2. Create a new OAuth App
3. Set authorization callback URL to `{SP_BASE_URL}/api/v1/auth/github/callback`

### GitLab

```bash
SP_GITLAB_CLIENT_ID=your-gitlab-client-id
SP_GITLAB_CLIENT_SECRET=your-gitlab-client-secret
```

**Setup:**
1. Go to GitLab → Preferences → Applications
2. Create a new application
3. Set redirect URI to `{SP_BASE_URL}/api/v1/auth/gitlab/callback`
4. Select scopes: `read_user`, `openid`

**Email checks:**
- SolidPing requires a confirmed GitLab email. The GitLab account must be confirmed, and its primary email must be listed as confirmed in its emails. Otherwise sign-in is refused with `EMAIL_NOT_VERIFIED`. On a self-managed instance whose email confirmation is `off` or `soft`, users must confirm their email first.
- A first GitLab sign-in never links to an existing SolidPing account with the same email: it is refused with `ACCOUNT_EXISTS_SIGN_IN_FIRST`. The owner of that account signs in with the method they already use. A GitLab sign-in whose email matches no account creates a new one.

### Microsoft

```bash
SP_MICROSOFT_CLIENT_ID=your-microsoft-client-id
SP_MICROSOFT_CLIENT_SECRET=your-microsoft-client-secret
SP_MICROSOFT_TENANT_ID=common
```

`SP_MICROSOFT_TENANT_ID` selects the Entra (Azure AD) tenant embedded in the
authorize/token URLs (`https://login.microsoftonline.com/{tenant}/oauth2/v2.0/...`).
Accepted values: your directory (tenant) **GUID**, a **verified domain**
(e.g. `contoso.onmicrosoft.com`), or one of `common` / `organizations` /
`consumers`. Leave it unset (or empty) to default to `common` (multi-tenant).
Set it to your tenant for a single-tenant app registration, which rejects
`common` sign-ins. This is also settable from **Server Settings → Authentication**
and takes effect as soon as it is saved.

**Setup:**
1. Go to [Azure App Registrations](https://portal.azure.com/#blade/Microsoft_AAD_RegisteredApps)
2. Register a new application
3. Add redirect URI: `{SP_BASE_URL}/api/v1/auth/microsoft/callback`
4. Create a client secret under "Certificates & secrets"
5. For a single-tenant app, set `SP_MICROSOFT_TENANT_ID` to your directory (tenant) ID
6. For a multi-tenant app (`common` / `organizations` / `consumers`), open
   **Token configuration → Add optional claim → ID** and add the `email` and
   `xms_edov` claims.

**Which email SolidPing trusts.** Signing in with Microsoft links to an existing
account with the same email, or creates one, only when SolidPing can trust the
address:

- **Pinned tenant** (`SP_MICROSOFT_TENANT_ID` set to a GUID or domain): the
  Microsoft Graph `mail` (or the user principal name) is trusted. Only your own
  directory's users can sign in, and its admins are yours. Nothing else to configure.
- **Multi-tenant** (`common`, `organizations`, `consumers`, or unset): Graph `mail`
  is a directory attribute any tenant admin can set to any address, so it is never
  used. The email comes from the ID token, and only when its `xms_edov` claim
  (email domain owner verified) is `true`. Without the step 6 optional claims, users
  whose Microsoft account is already linked still sign in, but every first sign-in
  is refused with `EMAIL_NOT_VERIFIED`. The server logs a warning with the tenant
  (`tid`) and object (`oid`) IDs.

### Slack

"Sign in with Slack" reuses the same Slack app you configure for [notifications](/configuration/notifications#slack).

```bash
SP_SLACK_CLIENT_ID=1234567890.1234567890123
SP_SLACK_CLIENT_SECRET=your-client-secret
```

**Setup:**
1. In your [Slack app](https://api.slack.com/apps), enable OpenID Connect / "Sign in with Slack"
2. Add redirect URL: `{SP_BASE_URL}/api/v1/auth/slack/callback`

#### Workspace members join their organization automatically

An organization created from a Slack workspace stays linked to that workspace.
Slack only completes the OAuth exchange for a member of the workspace, so
SolidPing treats a successful "Sign in with Slack" (or app install) as proof of
membership: the user joins the linked organization as a regular **user** and
lands straight in the dashboard, without an admin approving a request first.

The link is matched on the workspace ID Slack returns — never on a workspace
name or on the organization named in the login URL — so members of one
workspace can never reach another workspace's organization. Everything else
still applies: an organization at its member limit, or one whose workspace link
was removed, falls back to the normal membership-request flow, and the first
person in an empty organization still becomes its admin.

Single- and multi-channel **guests** of the workspace are admitted as well, as
Slack does not expose guest status during sign-in.

##### What links an organization to a workspace

Only two things make a workspace an organization's home workspace, and so arm
auto-join:

- the organization was **created from Slack** (a Marketplace install or a
  "Sign in with Slack" that found no organization for the workspace);
- an organization **admin or owner** (or a super admin) installed the Slack app
  from the dashboard, and the workspace was not linked to another organization
  yet.

A member with the **user** role can still install the Slack app from the
dashboard to wire notifications: the workspace is connected and alerts reach
it, but the workspace is **not** linked as the home workspace and nobody can
auto-join through it. Later sign-ins from that workspace file a membership
request instead. Recording or moving the link writes an
`org.settings_updated` event naming the workspace ID and the acting user to the
organization's audit log.

##### Turning it off

Auto-join can be disabled per organization with the
`registration.slack_workspace_auto_join` parameter. When it is `false`,
workspace members need an invitation, a matching `registration.email_pattern`,
or an approved membership request, exactly as before.

There is **no API or dashboard control for this parameter yet** — a settings-UI
toggle is a follow-up. Today it is written directly in the database, in the
organization-scoped `parameters` table (`organization_uid` = the organization's
`uid`, `key` = `registration.slack_workspace_auto_join`, `value` = the JSON
object `{"value": false}`):

```sql
-- PostgreSQL; on SQLite replace gen_random_uuid() with any unique UID string.
INSERT INTO parameters (uid, organization_uid, key, value)
VALUES (
  gen_random_uuid(),
  (SELECT uid FROM organizations WHERE slug = 'your-org'),
  'registration.slack_workspace_auto_join',
  '{"value": false}'
);
```

The parameter is read on every Slack sign-in, so the change takes effect
immediately — no restart. If it holds a value SolidPing cannot read as a
boolean (`"off"`, `"no"`, …), auto-join is treated as **disabled** and a
warning naming the organization and the value is logged, so a typo'd switch
never silently lets people in.

### Discord

```bash
SP_DISCORD_CLIENT_ID=your-discord-client-id
SP_DISCORD_CLIENT_SECRET=your-discord-client-secret
```

**Setup:**
1. Go to the [Discord Developer Portal](https://discord.com/developers/applications)
2. Create an application and open **OAuth2**
3. Add redirect URL: `{SP_BASE_URL}/api/v1/auth/discord/callback`

Set `SP_DISCORD_ENABLED=true` too: the login routes are not mounted without it.

If you also want the Discord bot (the **Install Discord bot** button), the same
application needs a second redirect URI and a few more settings. See
[Discord application setup](notifications.md#discord-application-setup).

### Telegram

Sign in with Telegram reuses the [Telegram bot](telegram.md) that sends alerts.
It needs no client ID or secret, only an opt-in:

```bash
# already set for Telegram alerts
SP_TELEGRAM_BOT_TOKEN=123456789:AA...
SP_TELEGRAM_LOGIN_ENABLED=true
```

**Setup:**
1. In Telegram, open [@BotFather](https://t.me/BotFather), send `/setdomain`,
   pick the bot and enter the host of `SP_BASE_URL` (for example
   `solidping.acme.example`). A bot has one domain, so dev and prod each use
   their own bot, as they already do for alerts.
2. Set `SP_TELEGRAM_LOGIN_ENABLED=true` and restart. The **Telegram** button
   then appears on the login page.

Telegram returns no email address, so it never creates an account. It signs
in only a user who already connected the same Telegram account under
**Account → Notifications** (pressing **Start** in the bot chat proves the
account is theirs). Anyone else gets "This Telegram account is not linked to a
SolidPing account" and signs in another way first. The button is not shown on
the registration page.

SolidPing checks the signature Telegram puts on the result (HMAC-SHA256 keyed
by the bot token) and refuses a result older than 5 minutes. The login is
recorded with the method `telegram`. When the account is connected in several
organizations, signing in from an organization's login page lands in that
organization; otherwise it lands where the account was connected first.

### After the provider sends you back

Whatever the provider, the callback never puts your session in the URL. It
stores the session server-side under a one-time code and sends the browser to
`{SP_BASE_URL}/d/auth/complete?code=…`. The dashboard trades that code for the
session with `POST /api/v1/auth/handoff/exchange`, then continues to the page
you started from.

The code works once and expires after 60 seconds. Only its SHA-256 is stored.
So a sign-in URL that ends up in browser history, a proxy log or a screenshot
cannot be replayed. If you reverse-proxy SolidPing, nothing needs to change:
`/d/auth/complete` is an ordinary dashboard page.

### Provider switches

Each provider also has an `_ENABLED` switch. The login routes of a provider answer only when it is on and its client ID is set (for OIDC: issuer URL, client ID and client secret); otherwise they answer `404`.

A provider saved from **Server Settings → Authentication** takes effect as soon as it is saved, with no restart: the login page shows its button, its login routes answer, and local login can be switched off. On a deployment with several instances, the instance that saved the change applies it at once and the others within 30 seconds. Environment variables still take precedence over what is saved in the dashboard.

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_GOOGLE_ENABLED` | `false` | Turns on Google sign-in |
| `SP_GITHUB_ENABLED` | `false` | Turns on GitHub sign-in |
| `SP_GITLAB_ENABLED` | `false` | Turns on GitLab sign-in |
| `SP_MICROSOFT_ENABLED` | `false` | Turns on Microsoft sign-in |
| `SP_SLACK_ENABLED` | `false` | Turns on Sign in with Slack |
| `SP_TELEGRAM_LOGIN_ENABLED` | `false` | Turns on Sign in with Telegram (needs the Telegram bot and `/setdomain`, see [Telegram](#telegram)) |
| `SP_SLACK_SOCKET_MODE_ENABLED` | `false` | Receive Slack events over Socket Mode instead of HTTPS webhooks (needs `SP_SLACK_ENABLED`). See [notifications](notifications.md) |
| `SP_SLACK_APP_TOKEN` | empty | Slack app-level token (`xapp-...`) used by Socket Mode. Secret |

## OpenID Connect (OIDC)

Any OpenID Connect identity provider (Keycloak, Authentik, Okta, Auth0, Azure
AD, ...) can sign users in. SolidPing finds the endpoints through
`{SP_OIDC_ISSUER_URL}/.well-known/openid-configuration`. Register
`{SP_BASE_URL}/api/v1/auth/oidc/callback` as the redirect URI at the provider.
A user is created on their first sign-in, and only if the provider says their
email is verified (`email_verified: true`).

Set `SP_OIDC_ISSUER_URL` to the `issuer` value of that discovery document.
A trailing slash is optional: providers disagree on it (Authentik adds one,
Keycloak does not), and SolidPing uses the form the provider advertises.

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_OIDC_ENABLED` | `false` | Turns on OIDC sign-in |
| `SP_OIDC_DISPLAY_NAME` | `SSO` | Label of the login button |
| `SP_OIDC_ISSUER_URL` | empty | Issuer, e.g. `https://idp.acme.com/realms/acme` |
| `SP_OIDC_CLIENT_ID` | empty | Client ID |
| `SP_OIDC_CLIENT_SECRET` | empty | Client secret. Secret |
| `SP_OIDC_SCOPES` | `openid email profile` | Space-separated scopes. Add the one that makes your provider send groups (often `groups`) |
| `SP_OIDC_EMAIL_CLAIM` | `email` | Claim holding the email |
| `SP_OIDC_NAME_CLAIM` | `name` | Claim holding the display name |
| `SP_OIDC_AVATAR_CLAIM` | `picture` | Claim holding the avatar URL |
| `SP_OIDC_GROUPS_CLAIM` | `groups` | Claim holding the user's groups: an array of strings, a string, or a space-separated string |
| `SP_OIDC_SUPER_ADMIN_GROUPS` | empty | Comma-separated groups whose members are super admins of the instance. Empty turns it off |
| `SP_OIDC_ORG_ADMIN_GROUPS` | empty | Comma-separated groups whose members get the `admin` role in the organization they sign in to, joining it if needed. Empty turns it off |

### Admins from IdP groups

The groups are read from the signed ID token, and from the userinfo endpoint
when the provider only puts them there. They are applied on every sign-in:

- A member of a `SP_OIDC_SUPER_ADMIN_GROUPS` group becomes a super admin. When
  they leave the group, the next sign-in removes it. A super admin made by
  hand (the first admin, or one set from the user directory) is never removed
  by a group. The last super admin of the instance is never removed.
- A member of a `SP_OIDC_ORG_ADMIN_GROUPS` group becomes `admin` of the
  organization they sign in to. When they leave the group, the next sign-in to
  that organization makes them `user` again. A role given by hand (an invite,
  or a change from the members page) is never changed by a group, an `owner`
  stays `owner`, and the last owner or admin of an organization is never
  demoted.

Each change is logged, recorded in the audit log (`auth.super_admin_changed`,
`member.joined`, `member.role_changed`) and returned in the sign-in response
as `roleChanges` (`super_admin_granted`, `super_admin_revoked`,
`org_admin_granted`, `org_admin_revoked`, `org_owner_granted`, and
`super_admin_kept_last` / `org_admin_kept_last` when a removal was skipped to
keep the last admin).

Groups never grant `owner` on an organization that already has members. See
[Making an SSO account owner](#making-an-sso-account-owner).

## Turning local login off

Set `SP_LOCAL_LOGIN_ENABLED=false` (or the `auth.local_login.enabled` system
parameter) to stop password sign-in. The login page then shows only the SSO
buttons, and password login, LDAP login, sign-up, password reset and password
change answer `403 LOCAL_LOGIN_DISABLED`. Accepting an invitation by
creating a password account is refused too; an invited user signs in with SSO
first, then accepts. Passkeys, OAuth, OIDC, SAML, API
tokens and the device flow keep working. The system parameter takes effect
without a restart.

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_LOCAL_LOGIN_ENABLED` | `true` | Allows password (and LDAP) sign-in, sign-up and password reset |

It only applies while at least one SSO provider is configured and enabled.
Without one, local login stays on and the server logs a warning at boot, so a
typo cannot lock everyone out. For the same reason, the API refuses to set the
parameter to `false` while no SSO provider is enabled. To keep LDAP but not
local passwords, use `SP_LDAP_ENABLED` instead.

### OIDC only, from the first start

With local login off and `SP_OIDC_SUPER_ADMIN_GROUPS` set before the first
start, SolidPing seeds no password admin. It creates the default organization
with no member and logs `waiting for the first SSO login from a super-admin
group`. The first user of one of those groups to sign in becomes super admin
and `owner` of the organization. Until then, nobody else can take it over.

```yaml
services:
  solidping:
    image: ghcr.io/fclairamb/solidping:latest
    environment:
      SP_BASE_URL: https://solidping.acme.com
      SP_LOCAL_LOGIN_ENABLED: "false"
      SP_OIDC_ENABLED: "true"
      SP_OIDC_DISPLAY_NAME: Acme SSO
      SP_OIDC_ISSUER_URL: https://idp.acme.com/realms/acme
      SP_OIDC_CLIENT_ID: solidping
      SP_OIDC_CLIENT_SECRET: ${OIDC_CLIENT_SECRET}
      SP_OIDC_SCOPES: openid email profile groups
      SP_OIDC_SUPER_ADMIN_GROUPS: solidping-admins
      SP_OIDC_ORG_ADMIN_GROUPS: solidping-team-leads
```

**Locked out?** Restart with `SP_LOCAL_LOGIN_ENABLED=true` and
`SP_ADMIN_PASSWORD` set. On an instance started OIDC-only, that boot creates
the first admin (`SP_ADMIN_EMAIL`, default `admin@solidping.io`) as a super
admin with that password, to change at first login. On an instance whose first
admin was seeded, it resets that admin's password while it has not been
changed yet. If it was changed,
turn local login on and [reset it from the command line](#resetting-a-password-from-the-command-line).

## Session lifetime

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_AUTH_SESSION_MAX_DURATION` | `0` (unlimited) | Hard cap on a session's lifetime, in seconds, counted from login. An organization can override it |

## LDAP / Active Directory

SolidPing can check passwords against an LDAP directory: lldap, OpenLDAP, FreeIPA or Active Directory. There is one global connector for the whole server.

**How it works.** There is no separate LDAP button: users type their identifier and password in the normal sign-in form.

- `POST /api/v1/auth/login` checks the local password first. It falls back to LDAP only for a user who has no local password, or who typed a [username](#usernames-and-directory-identifiers) rather than an email address.
- SolidPing searches the directory with the service account (`bind_dn`; an anonymous search when it is blank), then binds as the entry it found with the submitted password. An empty password is never sent.
- A successful bind creates the user on first sign-in. If an account with the same email already exists and has no local password (it came from OIDC, SAML or an earlier LDAP sign-in), the directory identity is linked to it.
- An account that has a local password keeps signing in with it. When it signs in with its email address, LDAP is never tried, even after a wrong password.
- Every failure (directory unreachable, unknown user, wrong password, ambiguous filter) answers the same `401`, so the form does not reveal who exists in the directory.

### Configuring it

Three places, with this precedence: **environment variable > dashboard (database) > `config.yml`**.

- Environment variables, in the table below.
- The dashboard: **Server settings > Authentication > LDAP** (`/orgs/{org}/server/auth`, super admin only). The page flags a setting that an environment variable overrides.
- The `ldap:` block of `config.yml`, shown at the end of this page.

A change takes effect after a server restart.

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_LDAP_ENABLED` | `false` | Turns LDAP sign-in on |
| `SP_LDAP_SERVER_URL` | empty | Directory address, e.g. `ldaps://dc.acme.com:636` or `ldap://lldap:3890` |
| `SP_LDAP_START_TLS` | `false` | Upgrade a plain `ldap://` connection to TLS before binding. Ignored for `ldaps://` |
| `SP_LDAP_INSECURE_SKIP_VERIFY` | `false` | Skip TLS certificate verification. Local testing only |
| `SP_LDAP_BIND_DN` | empty | Service account used to search for the user. Blank means an anonymous search |
| `SP_LDAP_BIND_PASSWORD` | empty | Password of the service account. **Secret** |
| `SP_LDAP_BASE_DN` | empty | Where the search starts, e.g. `ou=people,dc=acme,dc=com` |
| `SP_LDAP_USER_FILTER` | `(mail=%s)` | Search filter, with exactly one `%s` for the submitted identifier |
| `SP_LDAP_EMAIL_ATTRIBUTE` | `mail` | Attribute read as the user's email |
| `SP_LDAP_NAME_ATTRIBUTE` | `cn` | Attribute read as the user's display name |

### TLS

Credentials cross the wire in clear text over plain `ldap://`. Use `ldaps://` (usually port 636), or `ldap://` with `SP_LDAP_START_TLS=true`. `SP_LDAP_INSECURE_SKIP_VERIFY=true` accepts any certificate and is meant for testing against a self-signed directory only.

### The user filter

`user_filter` must contain exactly one `%s`. SolidPing escapes the submitted identifier (RFC 4515) before substituting it, so a user cannot inject filter syntax. Composite filters are fine:

```text
(&(objectClass=person)(mail=%s))
```

The filter has to match one entry. If it matches several, sign-in fails. Whatever it matches on is what the user types in the form: `(mail=%s)` means an email address, `(uid=%s)` a username.

### Usernames and directory identifiers

*Since v0.77*, a user can set a [username](#signing-in-with-a-username) in SolidPing. It is separate from the directory's `uid` or `sAMAccountName`, and both can be typed in the same field. An email address always wins over a username.

| What was typed | The account it names | What happens |
|---|---|---|
| Its email | has a local password | Only the local password is checked |
| Its username | has a local password | The local password is checked, then the directory with what was typed |
| Its email | has no local password | The directory is searched with what was typed |
| Its username | has no local password | The directory is searched with what was typed, then with the account's email if it found no entry |
| Anything else | none | The directory is searched with what was typed |

- With `(mail=%s)`, a directory user who set a username in SolidPing can sign in with it: the second search uses their email address.
- With `(uid=%s)`, a SolidPing username never blocks the directory user who has the same `uid`: their directory password signs in their own account.
- The directory decides which account signs in. If the entry it found belongs to another account than the username, the entry wins.
- A user whose SolidPing username equals their `uid` and who mistypes their local password causes one failed bind in the directory, which can count towards its lockout policy.

### Example: lldap

```bash
SP_LDAP_ENABLED=true
SP_LDAP_SERVER_URL=ldap://lldap:3890
SP_LDAP_BIND_DN=uid=admin,ou=people,dc=acme,dc=com
SP_LDAP_BIND_PASSWORD=the-lldap-admin-password
SP_LDAP_BASE_DN=ou=people,dc=acme,dc=com
# or (uid=%s) to sign in with the username
SP_LDAP_USER_FILTER=(mail=%s)
```

lldap exposes `mail` and `cn`, so the attribute defaults work. When you use `(uid=%s)`, the user still needs a `mail` value in lldap, because that is what SolidPing stores.

### Example: Active Directory

```bash
SP_LDAP_ENABLED=true
SP_LDAP_SERVER_URL=ldaps://dc.acme.com:636
SP_LDAP_BIND_DN=CN=solidping,OU=Service Accounts,DC=acme,DC=com
SP_LDAP_BIND_PASSWORD=the-service-account-password
SP_LDAP_BASE_DN=DC=acme,DC=com
SP_LDAP_USER_FILTER=(sAMAccountName=%s)
SP_LDAP_NAME_ATTRIBUTE=displayName
```

The service account only needs read access to the users. Users then sign in with their `sAMAccountName`; the `mail` attribute must be filled in.

### Troubleshooting

Every failure is a `401` on purpose, so the browser tells you nothing. Set `SP_LOG_LEVEL=debug`: the server then logs `LDAP authentication failed` with the cause (dial error, service account bind refused, no entry found, user bind refused).

Check the directory side with `ldapsearch`, using the same values:

```bash
# 1. Can the service account bind and find the user?
ldapsearch -H ldap://lldap:3890 -D "uid=admin,ou=people,dc=acme,dc=com" -w "$BIND_PASSWORD" \
  -b "ou=people,dc=acme,dc=com" "(mail=alice@acme.com)" mail cn

# 2. Does the user's own password bind? (use the DN returned by step 1)
ldapwhoami -H ldap://lldap:3890 -D "uid=alice,ou=people,dc=acme,dc=com" -w "alice-password"
```

Typical causes: the filter matches no entry or several, the base DN is too narrow, the email attribute is empty, a certificate the server does not trust (see TLS), or the user already has a local password (they must then use it).

## Member roles

Every member of an organization holds one of four roles, ordered
**owner > admin > user > viewer**. They are hierarchical: an owner can do
everything an admin can, an admin everything a user can, and so on.

| Role | What it can do |
|---|---|
| `owner` | Everything an admin can, **plus** deleting the organization, renaming it, and granting or revoking ownership |
| `admin` | Full read/write on the organization's resources, plus member management and integrations (notification channels and data sources) |
| `user` | Read/write on monitoring resources — checks, incidents, status pages. Reads integrations and sends test notifications, but cannot create, edit, disable or delete one |
| `viewer` | Read everything, change nothing — except their own notification settings and their own API tokens |

`viewer` is genuinely read-only: every state-changing API call is refused with
`403 FORBIDDEN`, including acknowledging or resolving an incident, which changes
what the whole team is paged about. A viewer may still choose where *they*
personally get notified, and mint their own API token — that token inherits
their role, so it can automate reading and nothing more.

The rule is enforced from the member's current role, not from the token they are
holding: demote someone to `viewer` and their very next request stops writing,
without waiting for a sign-out or a token refresh. It applies to the REST API,
personal access tokens and the [MCP server](../features/mcp.md) alike.

If you want someone to acknowledge incidents, give them `user`.

Integrations are admin-owned: a member who could edit a notification channel
could point the organization's alerts at a destination they control, or switch
alerting off. Creating, editing, disabling or deleting an integration, rotating
a webhook signing secret and pairing a Freebox answer `403 FORBIDDEN` below
`admin`, over the REST API and the MCP `create_integration` tool alike. Members
still see every integration (secret settings masked) and can send a test
notification.

### Making an SSO account owner

Only an owner of the organization or a super admin can make someone an owner,
and nobody can change their own role from the members page. On a self-hosted
instance the first owner is the [first admin](#email-of-the-first-admin)
(`admin@solidping.io`, or your `SP_ADMIN_EMAIL`), even when everybody signs in
through SSO. An SSO account that is only `admin` therefore does not see the
**Owner** role. To give it ownership:

1. Sign in once as the first admin. If you do not have its password,
   [reset it from the command line](#resetting-a-password-from-the-command-line).
   If local login is off, set `SP_LOCAL_LOGIN_ENABLED=true` while you do this.
2. Choose a new password when asked.
3. Open **Organization > Members** and set the SSO account to **Owner**. The
   account must have signed in at least once to be listed.
4. Sign out, then sign in again with SSO.

An organization can have several owners. Keep the first admin, with its new
password stored safely: it is the way in when the identity provider is down.

An instance started [OIDC only](#oidc-only-from-the-first-start) has no such
admin: the first member of a super admin group to sign in is the owner.

## Two-Factor Authentication (2FA)

Users can secure their accounts with **TOTP** two-factor authentication (compatible with Google Authenticator, Authy, 1Password, etc.). 2FA is enabled per user from account settings — no server configuration is required.

- Enrollment generates a TOTP secret (shown as a QR code) that the user confirms with a one-time code.
- On confirmation, SolidPing issues **recovery codes** to use if the authenticator device is lost.
- At login, users with 2FA enabled provide a code from their authenticator app (or a recovery code).
- Recovery codes are 128-bit values (32 hex characters), each usable once, and are stored only as **password hashes** (Argon2id by default): the plaintext codes are shown once when 2FA is confirmed and never stored on the server.
- With a [master key](/configuration/security) configured, the TOTP seed itself is **encrypted at rest** with the system data key. Without one it is stored in plaintext, like the other secrets covered by the master key.
- The code is asked on every sign-in: password, LDAP, and every SSO / OAuth connector (Google, GitHub, GitLab, Microsoft, Discord, Slack, OIDC, SAML, and the Slack app install). After the identity provider sends the user back, the dashboard shows the code step, and no session exists until the code is accepted.
- Passkeys are the only sign-in that skips it, because a passkey already is a second factor.
- SolidPing does not rely on the identity provider's own MFA (OIDC `amr`, SAML `AuthnContextClassRef`): a user who enabled 2FA is always asked.
- Each code works once (RFC 6238 §5.2). After a code is accepted, at sign-in or when turning 2FA on or off, that code and earlier ones are refused like a wrong code, and the refusal counts as a failed attempt. To do a second operation right away, wait for the next code.
- Turning 2FA on or off sends a notice email to the account's address.

### Requiring two-factor authentication

An owner or admin can require a second factor from every member of an organization: **Organization → Settings → Require two-factor authentication**. A second factor is an authenticator app (TOTP) or a passkey. The setting shows how many members have neither.

- You can only turn it on once your own account has a second factor (otherwise `409 TWO_FACTOR_REQUIRED_FOR_ACTOR`), so you cannot lock yourself out.
- Turning it on emails every member who has no second factor yet, with a link to their security page. There is no grace period: they are blocked at once.
- Turning it on or off is recorded in the organization's audit log (`org.two_factor_requirement.enabled` / `.disabled`).

What a member without a second factor sees:

- Signing in still works (password, SSO or LDAP). The dashboard then opens the account security page with a banner naming the organization, where they can set up an authenticator app or a passkey, or sign out. Once enrolled, they go back to where they were.
- Every other endpoint of that organization answers `403` with code `TWO_FACTOR_REQUIRED`, including the MCP server and the live updates socket. What stays reachable: `GET /auth/me`, signing out, TOTP setup, passkey registration, changing the password, and switching to another organization.
- The block is per organization: the same member keeps full access to their other organizations that do not require it.
- Personal access tokens and OAuth (MCP) tokens of such a member are refused on that organization too. Agent, heartbeat and status-page tokens are not user credentials and keep working.
- A sign-in through an identity provider (OIDC, SAML, LDAP, OAuth) still needs a SolidPing second factor: the identity provider's own MFA is not trusted for this yet.

What a member whose only second factor is a passkey sees (since v0.73.0):

- Having a passkey is not enough: the session must prove it. A sign-in with the passkey does. A sign-in with the password, LDAP or an identity provider does not, so the member is asked for the passkey before reaching the organization: the dashboard opens the account security page with a **Confirm with my passkey** button, then goes back to where they were.
- Until then, the organization's endpoints answer `403` with code `TWO_FACTOR_STEP_UP_REQUIRED`, and `GET /auth/me` carries `twoFactorStepUpRequired: true`. `POST /auth/passkeys/step-up/begin` and `/finish` verify the passkey of the signed-in user and answer a new session that proved it; the previous one is signed out. Each step-up challenge works once.
- Refreshing a session or switching organization keeps what its sign-in proved: it never turns a password session into one that proved a second factor.
- Members with an authenticator app are asked for its code at every sign-in, so their sessions always prove it.
- Personal access tokens and OAuth (MCP) tokens are not interactive sign-ins: they keep working for a member who has a passkey, as before.

Self-hosters can require it in every organization of the instance:

```yaml
auth:
  require_two_factor: true # env: SP_AUTH_REQUIRE_TWO_FACTOR=true
```

Each organization then behaves as if its setting were on, the switch is shown locked in the settings, and turning it off answers `409 TWO_FACTOR_ENFORCED_BY_SERVER`.

## Configuration File

```yaml
auth:
  signing_key_rotation_interval: 720h  # 0 turns the key rotation off
  registration_email_pattern: "@yourcompany\\.com$"
  registration_max_pending_per_ip: 10 # 0 turns the limit off (default: 10 in SaaS mode, else 0)
  password:
    algorithm: argon2id # or "bcrypt"
    argon2:
      memory: 65536 # KiB
      time: 3
      threads: 4
      key_length: 32
      salt_length: 16
      auto_profile: true # small-host profile, see "Small hosts"
    bcrypt:
      cost: 12

google:
  client_id: your-google-client-id
  client_secret: your-google-client-secret

github:
  client_id: your-github-client-id
  client_secret: your-github-client-secret

gitlab:
  client_id: your-gitlab-client-id
  client_secret: your-gitlab-client-secret

microsoft:
  client_id: your-microsoft-client-id
  client_secret: your-microsoft-client-secret

slack:
  client_id: your-slack-client-id
  client_secret: your-slack-client-secret

discord:
  client_id: your-discord-client-id
  client_secret: your-discord-client-secret

ldap:
  enabled: true
  server_url: ldaps://dc.acme.com:636
  start_tls: false
  insecure_skip_verify: false
  bind_dn: CN=solidping,OU=Service Accounts,DC=acme,DC=com
  bind_password: the-service-account-password
  base_dn: DC=acme,DC=com
  user_filter: "(sAMAccountName=%s)"
  email_attribute: mail
  name_attribute: displayName
```
