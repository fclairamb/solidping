---
sidebar_position: 6.5
title: Usage Ping
---

# Anonymous Usage Ping

:::info On by default, one variable to turn it off

A release build of SolidPing sends one small JSON document a day to
`https://usage.solidping.io/v1/solidping/pings`. Set
`SP_I_USE_BUT_DONT_WANT_TO_HELP=true` to stop it. There is no UI switch.

:::

## Why

SolidPing is self-hosted, so without a signal nobody knows how many installs
exist, which versions they run or which check types and integrations are used.
That signal decides what gets built and what gets kept.

## What is sent

```json
{
  "schemaVersion": 1,
  "installUid": "8c1f0e0e-5d0b-4e55-9c0a-2f6f1f0c7a11",
  "date": "2026-12-04T10:00:00Z",
  "version": "0.65.0",
  "context": {
    "commit": "0ae8a29ba",
    "firstVersion": "0.65.0", "firstInstalledAt": "2026-12-03T22:00:00Z",
    "deploymentMode": "self-hosted", "dbType": "sqlite", "runtime": "docker",
    "os": "linux", "arch": "amd64", "cpus": 4, "cpuModel": "...",
    "kernel": "6.8.0-45-generic",
    "memoryTotalBytes": 8323432448, "memoryUsedBytes": 123456789
  },
  "metrics": {
    "users": 3, "orgs": 1, "statusPages": 2,
    "checks": 14, "checksByType": { "http": 10, "tcp": 4 },
    "integrations": 3, "integrationsByType": { "slack": 1, "email": 2 },
    "archiveEnabled": false
  }
}
```

- `schemaVersion`: version of the payload, bumped only when a field changes meaning.
- `installUid`: a random identifier generated at first start and kept forever.
  It is not derived from anything on your machine.
- `date`: when the ping was built.
- `version`: the running SolidPing version.
- `context`: facts about the install and its host. The build `commit`;
  `firstVersion` and `firstInstalledAt` (an install that predates this feature
  reports the date of its oldest organization and no first version); the
  deployment mode, the database type (`sqlite` or `postgres`), where it runs
  (`binary`, `docker`, `podman`, `kubernetes`); operating system, architecture,
  CPU count and model, kernel version, the memory the process may use and the
  memory it uses. A fact that cannot be read is left out.
- `metrics`: how many users, organizations, status pages, checks and
  integrations exist (deleted ones are not counted), and how many checks and
  integrations of each built-in type. A type that is not built in (a plugin can
  name its own) is summed under `other`. `archiveEnabled` tells whether the
  result archive is on.

## What is never sent

Nothing a user typed: no name, slug, URL, hostname, email address, label, check
configuration or integration setting, and no check result. Only counts, versions
and host facts leave the instance.

## JSON Schema

The payload is described by a
[JSON Schema](https://github.com/fclairamb/solidping/blob/main/server/internal/usage/schema/usage-ping.v1.schema.json),
with a
[sample](https://github.com/fclairamb/solidping/blob/main/server/internal/usage/schema/usage-ping.v1.sample.json)
that validates against it. Its objects are closed: a field that is not in the
schema is not sent. A test builds a real report and validates it against the
schema, so the two cannot drift apart.

## What the receiver does

The receiver is open source:
[github.com/fclairamb/install-pings](https://github.com/fclairamb/install-pings).
It hashes the sender's IP address with a key that changes every day and never
stores the address itself.

If the receiver is unreachable or refuses the ping, SolidPing stays silent: no
retry, no alert, the next attempt is 24 hours later.

## Read your own payload

A super admin can read the exact document that would be sent, with the schedule
and the outcome of the last ping:

```bash
curl -H "Authorization: Bearer $TOKEN" https://your-solidping/api/v1/system/usage
```

The answer holds `enabled`, `disabledReason`, `endpoint`, `nextPingAt`,
`lastSentAt`, `lastStatus` and `payload`. The payload is returned even when the
ping is off, so you can see what you are refusing.

The first ping goes out 12 hours after the install identifier is created, then
every 24 hours.

## Opt out

```bash
SP_I_USE_BUT_DONT_WANT_TO_HELP=true
```

Accepted values follow Go's boolean syntax (`true`, `1`, ...). A value that is
not a boolean also turns the ping off. The ping is also off in the `test` and
`demo` run modes and in development builds. `SP_USAGE_URL` changes the
receiver, for instance to point at your own.
