---
sidebar_position: 5
title: Security & Encryption
---

# Security & Encryption

For the ISO 27001 and SOC 2 controls SolidPing gives evidence for (access, authentication, logging, monitoring), see [Using SolidPing for ISO 27001 and SOC 2](../guides/iso-27001-soc-2.md).

Check secrets for private locations can be sealed in the browser, so the server never receives them: see [browser-sealed secrets](../features/browser-sealed-secrets.md).

SolidPing stores sensitive data two ways, depending on whether the server ever needs to read it back:

- **Encrypted at rest** — notification connection secrets, check credentials, integration tokens: AES-256-GCM under an out-of-band master key you provide.
- **Hashed at rest** — session refresh tokens, API tokens, invitation, registration and password-reset links: only a one-way digest is stored, so a stolen database yields nothing that can be replayed.

Encryption uses an **envelope scheme** anchored by an out-of-band master key that you provide.

## How It Works

```mermaid
flowchart LR
    KEK["Master Key (KEK)<br/>(from env)"] -->|encrypts| DEK["Per-org Data Key (DEK)<br/>(generated per org)"]
    DEK -->|encrypts| Secrets["Stored secrets<br/>(AES-256-GCM)"]
```

1. You supply a 32-byte **master key** (the Key Encryption Key) via the environment.
2. SolidPing generates a random **data encryption key** per organization and stores it encrypted with the master key.
3. Individual secrets are encrypted with their organization's data key using **AES-256-GCM**.

A separate **system data key**, wrapped by the same master key, encrypts the secret server settings stored in the database.

### What the envelope covers

With a master key set, these values are stored encrypted:

- check configuration secrets (passwords, tokens, private keys);
- integration and notification channel credentials;
- the secret server settings: the signing key ring (`signing_keys` table, v0.73.0+), the SMTP password, the SSO client secrets (Google, GitHub, GitLab, Microsoft, Slack, Discord, OIDC), the Slack signing secret and app token, the Discord bot token, the MS Teams app secret, the LDAP bind password, the PostHog personal API key, the metrics scrape token, and the email inbox configuration (`email.inbox`, which holds its password);
- secret organization parameters (`${param:…}` values). A parameter saved as not secret stays in plaintext, since the API returns its value anyway;
- the private keys SolidPing generates for itself: the SAML service provider key (`saml.sp_private_key_pem`) and the Web Push VAPID key (`webpush.vapid_private_key`). Their public halves, the SP certificate and the VAPID public key, stay in plaintext;
- the pending API token of an approved device-authorization request (`device_auth_requests.token_value`) until the device collects it; the row is deleted on first delivery;
- the TLS assets in-server ACME keeps in the database: issued certificates, their private keys and the ACME account keys certmagic generates;
- the TOTP seed of every user's two-factor authentication (the authenticator-app enrollment secret).

Because the master key lives outside the database, a dump of a database encrypted this way does not reveal these secrets.

On startup, `SP_ENCRYPTION_AUTO_MIGRATE` also encrypts the server settings, the two private keys, the secret organization parameters and the TLS assets that are still stored in plaintext. The values stay the same, so signed-in users stay signed in, checks that use `${param:…}` keep running, existing Web Push subscriptions keep receiving notifications, the IdP's copy of the SP certificate stays valid, and issued certificates keep renewing without re-issuance.

The TLS asset migration waits for the fleet, too: while a live monitoring worker on a build that predates this encryption is up, the assets are sealed on the next startup or retry tick after it has been upgraded. Workers on older builds read `tls_storage` directly through certmagic and would treat a sealed row as a corrupt asset and re-issue over it, so sealing stays deferred — with a startup warning — until none is live. Assets written in the meantime stay plaintext and are sealed by the same retry.

A server that finds an encrypted setting it cannot open, because the master key is missing or different, refuses to start and names the variable to fix. It never replaces the signing key, the SAML SP key or the VAPID key with a new one: an unreadable SAML SP key fails SAML sign-in and the metadata endpoint, and an unreadable VAPID key leaves Web Push disabled, with an error naming the variable.

Losing the master key also loses the TLS assets: sealed certificates and private keys cannot be opened, and certmagic treats them as missing — certificates are re-issued and ACME account keys regenerated on the next issuance. That costs rate-limit budget at the ACME provider, not data. With encryption disabled after having been enabled (the key removed), the same applies: sealed rows fail to load and the certificates they hold are re-issued in plaintext once the server can write again. A startup warning names the encrypted rows that are present but unreadable.

### The signing key

From v0.73.0 the signing keys live in two key rings in the database, one for sessions and one for links (see [JWT Configuration](/configuration/authentication#jwt-configuration)): encrypted with the master key when one is configured, in plaintext without one, and re-wrapped by a master key rotation like every other sealed value. Anyone who can read a key can sign a valid session token for any user. `SP_AUTH_JWT_SECRET` is ignored since v0.77.0. The SMS delivery-report token of OVH is a separate sealed value (`sms.ovh_dlr_token`), no longer derived from the signing key.

Without a master key, the server logs a warning at startup that lists the secret settings stored in plaintext and counts the secret organization parameters and the TLS private keys in the same state.

## Configuration

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_ENCRYPTION_MASTER_KEY` | - | Base64-encoded 32-byte master key (KEK) |
| `SP_ENCRYPTION_MASTER_KEY_FILE` | - | Path to a file containing the base64 master key (wins over `SP_ENCRYPTION_MASTER_KEY` when both are set) |
| `SP_ENCRYPTION_MASTER_KEY_PREVIOUS` | - | Comma-separated base64 former master keys, kept only to open data keys wrapped before a [rotation](#rotating-the-master-key) |
| `SP_ENCRYPTION_MASTER_KEY_PREVIOUS_FILE` | - | Path to a file with one base64 former master key per line (wins over `SP_ENCRYPTION_MASTER_KEY_PREVIOUS` when both are set) |
| `SP_ENCRYPTION_AUTO_MIGRATE` | `true` | Encrypt any existing plaintext credentials on startup |
| `SP_ENCRYPTION_GENERATE_KEY` | `false` | Create `SP_ENCRYPTION_MASTER_KEY_FILE` with a random key when it does not exist. `SP_ENCRYPTION_MASTER_KEY` still wins when set. The official container images set this to `true` with `SP_ENCRYPTION_MASTER_KEY_FILE=/data/encryption.key` |

Generate a key with:

```bash
openssl rand -base64 32
```

```bash
SP_ENCRYPTION_MASTER_KEY=$(openssl rand -base64 32)
```

For Kubernetes, mount the key as a secret file and point `SP_ENCRYPTION_MASTER_KEY_FILE` at it.

To let the server create the key itself, set `SP_ENCRYPTION_GENERATE_KEY=true` and point `SP_ENCRYPTION_MASTER_KEY_FILE` at a path on a persistent volume (the [Docker Compose example](/installation/docker-compose) uses `/data/encryption.key`). On the first start with no file, the server writes a random key there (mode `0600`) and logs its path. It refuses to start instead if the database already holds secrets encrypted with a master key: restore the lost file rather than lose those secrets. The key then sits on the same host as the database, but not in it: a dump or a database backup still reveals none of the secrets.

### The official container images generate the key by default

The published Docker images (including the `-chrome` variant) set
`SP_ENCRYPTION_MASTER_KEY_FILE=/data/encryption.key` and
`SP_ENCRYPTION_GENERATE_KEY=true`, so encryption at rest is on out of the box:

- On the first start the server writes a random master key into `/data`
  (mode `0600`) and encrypts every credential still stored in plaintext in
  place. **Back the key file up apart from the database** — losing it loses
  the encrypted secrets.
- The key lives in the same volume as the SQLite database, so this protects a
  dump or backup of the database, not the theft of the whole volume. Where
  volume theft is in scope, supply the key out of band instead:
  `SP_ENCRYPTION_MASTER_KEY` or `SP_ENCRYPTION_MASTER_KEY_FILE` pointed at an
  externally mounted secret file (an explicit `SP_ENCRYPTION_MASTER_KEY`
  wins over the generated file, and the server then skips generating one).
- A Postgres install still needs a persistent `/data` for the generated key,
  or an explicit key.
- To opt out of the image default, set **both** `SP_ENCRYPTION_GENERATE_KEY=false`
  and `SP_ENCRYPTION_MASTER_KEY_FILE=` (empty) — clearing one of the two is
  not enough.

On Kubernetes, the [Helm chart](/installation/kubernetes#with-helm) keeps the
image default and renders a guard: `persistence.enabled=false` requires
`encryption.existingSecret` (a Secret holding the base64 32-byte key under
`master-key`), which it passes to the pod as `SP_ENCRYPTION_MASTER_KEY`.

Without a master key, a super admin also sees a banner at the top of the dashboard saying that secrets are stored in plaintext.

:::warning Keep the master key safe
The master key is required to decrypt stored secrets. **Back it up** and keep it stable — losing it means losing access to every encrypted credential. To change it, follow [Rotating the master key](#rotating-the-master-key).
:::

## Rotating the master key

*Available from v0.73.0.*

The master key only wraps **data keys**: one per organization and one for the system scope. Every secret is encrypted with a data key, never with the master key itself. Rotating the master key therefore re-wraps a handful of rows and re-encrypts nothing.

### What rotation fixes, and what it does not

| What leaked | Effect | Remedy |
|---|---|---|
| The master key only | Someone who later gets a database dump could open it | **Rotate the master key** (below): afterwards the leaked key opens nothing in the current database |
| The master key and a database dump | The attacker can unwrap the data keys of that dump, so every secret in it | Rotate the master key **and** the data keys, **and** change the real credentials at their source (check passwords, tokens, SSO secrets..., and the signing keys: `solidping signing-keys rotate` then `revoke`): no re-encryption makes a stolen plaintext secret unknown again |

Database backups taken before a rotation still need the old key. Rotation does not reach into backups: keep the old key next to them, or destroy them.

### How keys are identified

Each key has a **fingerprint**: the first 8 bytes, hex, of `HMAC-SHA256(key, "solidping-kek-fingerprint-v1")`. It identifies a key in logs, in the API and in the wrapped data keys (`kid`) without revealing it. At startup the server logs the fingerprint of every loaded key and how many data keys each one wraps. A data key that no loaded key opens stops the start and names the fingerprint it needs.

A super admin can read the same facts from `GET /api/mgmt/encryption`: the fingerprints, the data keys per fingerprint, and whether a re-wrap is pending or deferred (and by which workers).

### Procedure 1: a key you supply (environment variable or mounted file)

1. Generate a key (`openssl rand -base64 32`) and store it in your secret store, next to the current one.
2. Restart every server and direct-DB worker with the new key as `SP_ENCRYPTION_MASTER_KEY` (or `_FILE`) and the old one in `SP_ENCRYPTION_MASTER_KEY_PREVIOUS` (or `_FILE`). A malformed new key fails this restart while the old key is still configured: fix the value and restart, nothing is lost.
3. The server re-wraps the data keys once every live direct-DB worker holds the new key (workers report the fingerprints they hold; one on an older build counts as not holding it, and the re-wrap is retried every few minutes). You can also run `solidping rotate-master-key` (`--force` skips the wait).
4. When `GET /api/mgmt/encryption` (or the startup log) shows 0 data keys under the old fingerprint, remove the previous key from the configuration and restart. Keep a copy of the old key only alongside backups taken before step 3.

Removing a previous key while a data key still needs it stops the start and names the missing fingerprint.

### Procedure 2: a key file the server generated (`SP_ENCRYPTION_GENERATE_KEY`)

The official container images write `/data/encryption.key` themselves. Run `solidping rotate-master-key --generate` (only valid with `SP_ENCRYPTION_GENERATE_KEY=true` and the key in `SP_ENCRYPTION_MASTER_KEY_FILE`):

1. It writes the new key to `encryption.key.new` (mode `0600`), syncs the file and the directory and reads it back.
2. It re-wraps every data key with the new key in one transaction, and reads each row back with the new key alone.
3. It renames `encryption.key` to `encryption.key.previous`, then `encryption.key.new` to `encryption.key`.

The order makes a crash at any point safe: every key some data key needs is on disk. At the next start the server finishes or undoes an interrupted rotation by itself, and deletes `encryption.key.previous` once no data key is wrapped by it. **Before that, copy `encryption.key.previous` next to the older database backups, and back up the new `encryption.key`.**

Replicas sharing the volume pick the new file up when they restart; only one rotation runs at a time (a database lock on PostgreSQL), and the same wait for the fleet applies.

### Rotating the data keys

*Available from v0.73.0.*

If both the master key and a database dump leaked, rotating the master key is not enough: the attacker already holds the data keys of that dump, unwrapped. `solidping rotate-data-keys` generates a **new data key** and re-encrypts every sealed value under it:

```bash
solidping rotate-data-keys --org acme      # one organization (slug)
solidping rotate-data-keys --system        # the system data key
solidping rotate-data-keys --all           # the system key and every organization
```

It runs against the configured database and needs the master key (and the previous ones, if some data key is still wrapped by one). Each sealed envelope carries `dkid`, the id of the data key that sealed it: reads open it with that key, and an envelope written before `dkid` existed is tried against the current key, then the previous one.

What a run does, per scope:

1. In one transaction it stores the old data key, wrapped by the master key, as the scope's previous key (`encryption.dek.previous`, or `encryption.system_dek.previous`) and the new one as the current key.
2. It re-encrypts the sealed values of the scope, in batches of one transaction each. Nothing is unreadable at any moment: a value is opened by whichever of the two keys sealed it.
3. It waits a minute (the time the other processes need to reload their data keys), re-encrypts what they sealed under the old key in the meantime, and verifies that no sealed value still needs the previous key.
4. Only then does it delete the previous key. If a value still uses it, the key is kept and the command says so: run it again.

A run killed in the middle (a crash, a `Ctrl-C`, a lost connection) is resumed by running the same command again: it finds the previous key and continues with the same new key, skipping what is already re-encrypted. Running it on a finished scope starts a new rotation.

The locations it walks are the ones listed in [What the envelope covers](#what-the-envelope-covers): the organization data key seals `checks.config_private`, `check_jobs.config_private`, `integrations.settings_private`, `status_page_subscriber.endpoint_private`, `organization_providers.metadata_private`, `user_contacts.value_private` and the sealed values of the organization's queued `jobs.config`; the system data key seals `parameters.value` (the secret server settings and the secret organization parameters), `app_settings.value`, `signing_keys.secret`, `users.totp_secret`, `device_auth_requests.token_value`, `tls_storage.value` and the `jobs.config` of jobs without an organization. A test lists every place of the code that seals a value, so a new one cannot be forgotten.

**Fleet gate.** A direct-DB worker opens sealed values itself. Workers report a `dkid` capability when their build understands data key ids, and the command refuses to start while a live direct-DB worker on an older build is up (`--force` skips the wait). A master key rotation in the middle of a data key rotation also re-wraps the previous data key.

**What this does not do.** It only stops the old dump's data keys from opening the *current* database. The secrets that were in the leaked dump (check passwords, tokens, SSO secrets, the signing keys...) are still known to whoever holds it: change them at their source. Backups taken before the rotation keep their old data keys, and need the old master key.

## Secrets Are Never Echoed Back

Secret fields (passwords, tokens, webhook secrets) are **never returned to the dashboard or API** after they're saved. Responses mask them with a placeholder and list which fields are secret, so the UI can show "a value is set" without exposing it. Secrets are decrypted server-side only when actually needed to perform a check or send a notification.

## Tokens Are Stored Hashed

Encryption protects secrets the server must read again. A credential that is only ever *presented* — the server only checks whether the value it was given is the right one — is stored differently: as a **SHA-256 hash of the value**, never as the value itself.

| Stored as a hash | What it authenticates |
|---|---|
| Session refresh token | keeping a signed-in session alive |
| API token (`pat_…`) | CLI and API access |
| MCP / OAuth refresh grant | long-lived OAuth access |
| Invitation link | joining an organization |
| Registration confirmation link | activating a new account |
| Password reset link | account recovery |
| 2FA recovery code | one-time sign-in when the authenticator is lost |
| SSO handoff code | the one-time exchange after an SSO round-trip |
| Status page kiosk token | TV / wallboard mode |
| Private-location agent enrollment token | pairing an agent |
| Status-page subscriber confirm link | double opt-in of an email subscription |
| Status-page subscriber unsubscribe link | one-click unsubscribe of an email subscription |
| On-call schedule iCal feed secret | subscribing to the public iCal feed |
| OAuth authorization code | exchanging for an OAuth access token |
| Device authorization code (`device_code`) | device sign-in polling |

**A database dump alone is useless against this.** There is no plaintext column to read: a backup, a replica or a SQL-injection read yields digests that cannot be replayed as a session, an API token or an invite link. That is the difference from the encryption above — encryption is reversible by anyone holding the master key, a hash is not reversible by anyone.

Lookups work the same way everywhere in the table: the value that was presented is hashed on the spot and matched against what is stored. For a single-use link the digest *is* the row's key, so the plaintext token from the link never lands on disk, and a digest on its own never authenticates anything.

The status-page subscriber unsubscribe token is a signed link token over the page and subscriber IDs and an expiry (365 days, from v0.73.0), and only its hash is stored; it no longer rotates when an address re-subscribes, and it is signed by the link key ring, so revoking the key that signed a link invalidates it. Unsubscribe links sent before the upgrade keep working through the stored hash (or the legacy plaintext fallback until the startup hash sweep runs). The on-call iCal feed secret is a one-time reveal: its URL is returned when the feed is enabled or rotated, and only its hash is kept.

The device-authorization pending token is the exception that is sealed rather than hashed: the client must receive the PAT itself, so `device_auth_requests.token_value` holds it sealed with the system DEK until the first poll or code exchange deletes the row. Without a master key it sits in the plaintext envelope fallback (not encrypted) for at most the 15-minute request TTL. In a rolling upgrade, an older node may not find a hash-only device request or may hand back an unreadable pending token; neither leaks a secret and both resolve within the request TTL.

**Why SHA-256 and not argon2id:** every value in that table is CSPRNG output of at least 192 bits — there is no dictionary to attack — and tokens are verified on hot paths where a memory-hard hash would cost a great deal and buy nothing. Passwords and OAuth client secrets are the opposite case (short, low-entropy, human-adjacent) and use argon2id — see [Password Hashing](/configuration/authentication#password-hashing). The 2FA recovery codes in the table use the configured **password hash** too (Argon2id by default): they are shorter, user-handled values, so the memory-hard hash is worth the cost.

**2FA material is migrated in place.** On startup (with `SP_ENCRYPTION_AUTO_MIGRATE`, on by default) the server also hashes 2FA recovery codes that are still stored in plaintext, in place: codes issued before that release keep working. The TOTP seeds of users who enrolled 2FA earlier are encrypted the same way once a master key is set.

:::warning Lost master key means resetting 2FA
If the master key is lost, a sealed TOTP seed can no longer be decrypted: those users must have their 2FA reset by an operator (clearing the account's stored secret in the database) and re-enroll. Recovery codes are unaffected — they are hashes, not encrypted values — and remain the way back in.
:::

**Upgrades are transparent.** Existing rows are hashed in place and the plaintext column is dropped in the same transaction, so sessions, API tokens and outstanding invitations keep working across an upgrade. Registration links still pending at upgrade time fail their confirmation once and must be requested again.

:::warning Downgrading deletes every stored token
An earlier version expects plaintext tokens, finds only hashes and degrades by deleting them: every user is signed out and every API token and OAuth grant is revoked. Upgrade again and sign back in.
:::

**Not everything can be hashed.** Notification connection secrets, webhook signing secrets, check credentials and integration tokens have to be re-read to be used — a hash cannot be turned back into a Slack token — so those are the encrypted ones described above. Hashing covers what the server only ever *verifies*.

## Optional, with a Plaintext Fallback

If no master key is configured, encryption is disabled and credentials are stored as-is (the original behavior). Setting a master key enables encryption and — with `SP_ENCRYPTION_AUTO_MIGRATE` — transparently migrates existing data. Configuring the master key is strongly recommended for any production deployment.

Token hashing has no such fallback and no configuration: it is not keyed off the master key, and it never stores a token in plaintext.

## API Tokens Are Bound to One Organization

An API token (`pat_…`) belongs to the organization it was created in, with your role there. It reads and writes that organization only: a request for another organization answers `403`, even when you are a member of it.

A token is meant for a script, a CI job or the CLI, so it cannot change how your account signs in or open a session. These requests answer `403 PAT_FORBIDDEN`:

- switching organization, creating an organization or accepting an invitation (each would open a session);
- approving a device sign-in (it would mint a token for another organization);
- changing your password or your sign-in email, setting up or removing 2FA, adding or removing a passkey;
- linking a Discord account, or a Discord or Telegram chat for paging.

To do any of that, sign in to the dashboard, or with `sp auth login`. A token can still create another token in its own organization, so a CI job can rotate its own token, but never one that outlives it: when the calling token expires, the new token must have an expiry no later than the caller's. A request with no `expiresAt`, or a later one, answers `403 PAT_FORBIDDEN`. Revoking a token, or letting it expire, therefore leaves no longer-lived copy behind. A token that never expires is not limited, and the dashboard can always create a token without expiry.

Listing and revoking your sessions and tokens stays in that organization too (since v0.73.0). With a token, `GET /api/v1/auth/tokens` returns only the sessions, tokens and grants of the token's organization, and `DELETE /api/v1/auth/tokens/{uid}` revokes the token itself or another credential of that organization; one of another organization answers `404`, as an unknown token does. Signed in to the dashboard, you still see and revoke them all.

Adding a passkey sends you an email, with a link to your account security page: a passkey signs in to every organization of the account and survives a password reset, so one you did not add must not go unnoticed. Turning on 2FA sends one too.

## Connecting the Browser Extension

*Since v0.71 for Chrome; Firefox from the release after v0.71.* The SolidPing browser extension signs in with **Connect**: it opens a SolidPing window, you pick the organization and click **Approve**, and the window closes. It uses the device sign-in of `sp auth login` with a redirect: the server sends a one-time code to an address only the extension can receive (`https://<extension-id>.chromiumapp.org/` in Chrome, `https://<hash>.extensions.allizom.org/` in Firefox), and the extension exchanges it with a PKCE verifier for an API token of the organization you picked, valid 90 days or for the duration you choose on that page (since v0.74). You get the same email as for any device sign-in.

That is why this page asks for no code to compare and no "I started this sign-in myself" tick: a link someone sends you gives them nothing, since the code goes to your browser and is useless without their verifier, and such a request cannot be completed by polling.

Any browser extension can connect this way: a development build, a fork, or the same extension from another store. Only the ones published on the Chrome Web Store and on addons.mozilla.org have a name SolidPing vouches for. Any other shows its extension ID and an "Unverified extension" warning, since its name is the one it gave itself: approve only if you just clicked **Connect** in an extension you trust. To vouch for another build, register its callback:

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_AUTH_APP_REDIRECT_URIS` | (none) | Extra callbacks shown as the official app, comma separated, as `solidping-chrome=https://<extension-id>.chromiumapp.org/` |

## Connecting Home Assistant

*Since v0.74.* The [Home Assistant integration](../features/home-assistant.md) connects the same way, except for the address that receives the one-time code: `https://my.home-assistant.io/redirect/oauth`, the callback Home Assistant uses for every service. That page sends the browser on to the Home Assistant you set there, which only accepts an answer to a request it made itself.

## Adding a Sign-In Factor Asks Who You Are

Being signed in is not enough to add a way to sign in. Setting up 2FA, adding a passkey or setting a first password asks you to prove it is you again, so someone who got hold of a signed-in session cannot lock you out with their own authenticator, or keep a way in after you reset your password:

- **An account with a password** types its current password. A wrong password answers `401 INVALID_CURRENT_PASSWORD`; the attempts share the budget of the password change form, and past it the answer is `429`.
- **An account without a password** (it signs in through an identity provider or a passkey) must have signed in within the last 10 minutes. Otherwise the answer is `403 REAUTHENTICATION_REQUIRED` and the dashboard asks you to sign in again. Refreshing a session does not count as signing in.

Over the API, send `currentPassword` in the body of `POST /api/v1/auth/2fa/setup` and `POST /api/v1/auth/passkeys/register/begin`. The setup returns a `setupToken`, valid 10 minutes, that `POST /api/v1/auth/2fa/confirm` needs with the code.

## Status-Page Subscriptions Are Budgeted

Anyone can subscribe an email address to a public status page, with no account. The address then receives a confirm link (double opt-in). To keep that form from flooding a third party's mailbox from your mail domain, the confirm email has three hourly budgets:

| Variable | Default | Counts |
|---|---|---|
| `SP_STATUS_SUBSCRIBERS_CONFIRM_PER_RECIPIENT_PER_HOUR` | `3` | emails to one address, across every status page |
| `SP_STATUS_SUBSCRIBERS_CONFIRM_PER_PAGE_PER_HOUR` | `100` | emails sent by one status page |
| `SP_STATUS_SUBSCRIBERS_CONFIRM_PER_IP_PER_HOUR` | `20` | emails one client IP can trigger |

`0` turns a budget off. The client IP follows `SP_SERVER_RATE_LIMITING_TRUSTED_PROXIES`, like the rate limiter.

Over budget, the form still answers `202` but sends nothing. Subscribing an address that is already confirmed changes nothing and sends nothing either, with the same `202`. So the form tells nobody whether an address is subscribed, and nobody can cancel someone else's subscription through it.

A confirm link expires after 7 days. The cleanup job then deletes the unconfirmed subscription.

### Fresh Unsubscribe Links

*Since v0.73.*

An unsubscribe link expires. Its landing page then offers to mail a new one to the subscriber's own address. That mail has three hourly budgets of its own:

| Variable | Default | Counts |
|---|---|---|
| `SP_STATUS_SUBSCRIBERS_FRESH_LINK_PER_SUBSCRIBER_PER_HOUR` | `1` | new links mailed to one subscriber |
| `SP_STATUS_SUBSCRIBERS_FRESH_LINK_PER_PAGE_PER_HOUR` | `100` | new links sent by one status page |
| `SP_STATUS_SUBSCRIBERS_FRESH_LINK_PER_IP_PER_HOUR` | `20` | new links one client IP can trigger |

`0` turns a budget off. Only an expired link gets a new one: a link that still works can unsubscribe already, so it gets no mail. Over budget, or for a link that still works, the page answers "Check your inbox" all the same and sends nothing.

## Super-Admin Impersonation

A super admin can sign in as another user to see exactly what they see: **Server → Users**, then the eye icon on the user's row. It is meant for support and debugging, and it is built so it cannot become an account takeover:

- The session acts as the user, with **their** role in **their** organization. The admin's super-admin rights do not travel with it.
- It lasts **30 minutes** and has **no refresh token**. When it ends, or when the admin clicks **Exit** in the banner, the dashboard goes back to the admin's own session.
- The user's own sessions are untouched: nothing is added to their session list and they are not signed out.
- It **cannot** change the user's password, email, profile, 2FA or passkeys, create API tokens or sessions in their name, revoke their sessions, or start another impersonation. Those requests answer `403 IMPERSONATION_FORBIDDEN`.
- Super admins, the shared demo account and yourself cannot be impersonated. A user with 2FA can be: the admin's own sign-in is what gates it.
- Every start is recorded as `auth.impersonation_started` in the user's organization audit log, and every event written during the session carries `impersonated_by` with the admin's user ID.

The user is not notified by email. The audit log is the record.

To turn the feature off entirely:

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_AUTH_IMPERSONATION_ENABLED` | `true` | When `false`, `POST /api/v1/system/users/:uid/impersonate` answers `404` |
