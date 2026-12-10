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
    "internalChecksByType": { "checkworker": 1, "jobworker": 1 },
    "integrations": 3, "integrationsByType": { "slack": 1, "email": 2 },
    "archiveEnabled": false,
    "usersByLanguage": { "en": 2, "unset": 1 },
    "activeUsers7d": 2, "activeUsers30d": 3,
    "identitiesByProvider": { "password": 2, "google": 1 },
    "workers": { "total": 2, "active24h": 2, "regions": 2,
      "byKind": { "server": 1, "agent": 1 }, "stale7d": 0,
      "capabilities24h": { "ipv4": 2, "ipv6": 1, "icmp": 2 } },
    "agents": { "byKind": { "org": 1 }, "byStatus": { "active": 1 }, "seen24h": 1,
      "byRuntime24h": { "docker": 1 }, "byWrapper24h": { "none": 1 },
      "byVersion24h": { "current": 1 } },
    "checksEnabled": 13, "checksByPeriod": { "le1m": 10, "le5m": 4 },
    "multiRegionChecks": 2, "checkRunsPerDay": 21600,
    "checksByStatus": { "up": 12, "down": 1, "created": 1 },
    "checksByPlacement": { "pinned": 12, "auto": 2 },
    "checksByOrigin": { "user": 9, "seeded": 5 }, "checksWithoutNotification": 3,
    "incidents7d": 4, "notificationsSent7dByType": { "slack": 6, "email": 3 },
    "notificationsFailed7dByType": { "email": 1 },
    "features": { "checkGroups": 2, "labels": 5, "apiTokens": 1, "...": 0 },
    "overdueJobs": 0, "processUptimeSeconds": 86400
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
  name its own) is summed under `other`. Each worker process creates internal
  checks to record its own stats: they are not in `checks` but in
  `internalChecksByType` (`checkworker`, `jobworker`). `archiveEnabled` tells whether the
  result archive is on. The rest are counts too:
  - Users by the language they picked (`unset` when they never picked one),
    users active in the last 7 and 30 days, and how they sign in: `password`
    for a local password, then linked identities by provider type (`google`,
    `oidc`, `ldap`...).
  - Workers: how many, how many were seen in the last 24 hours, how many were
    not seen for 7 days, how many distinct regions they cover, how many belong
    to a server process or to a deported agent, and how many of those seen in
    the last 24 hours can use IPv4, IPv6, ICMP, a browser or LAN discovery.
    Region and worker names are not sent.
  - Agents by kind (`org`, `system`) and status (`active`, `revoked`), and how
    many were seen in the last 24 hours. For those, the runtime they reported
    (`docker`, `kubernetes`...), whether an app wraps their binary (`android`,
    `none`, `other`), and whether they run the server's version (`current`,
    `other`, `unknown`). The version itself is not sent.
  - Enabled checks, checks by period (up to 30 seconds, 1 minute, 5 minutes,
    longer), checks running from more than one region, and the expected number
    of check runs per day.
  - Checks by status (`up`, `down`, `stale`...), by placement (`pinned`,
    `auto`), by origin (`user` when a user created them, `seeded` for the
    sample checks of a new install and checks older than that information), and
    the enabled checks that would notify nobody.
  - Incidents started in the last 7 days, and notifications sent and failed in
    the last 7 days by channel type.
  - How many check groups, labels, maintenance windows, escalation policies,
    on-call schedules, SLOs, check dependencies, status page subscribers,
    verified custom domains and personal access tokens exist.
  - Pending jobs more than 5 minutes late, and the server's uptime in seconds.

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
