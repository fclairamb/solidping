---
sidebar_position: 18
title: Audit log
---

# Audit log

SolidPing records who did what, when, and from where — sign-ins, membership
changes, API tokens, and every configuration change — in one org-scoped,
append-only trail. It is the answer to the questions an ISO 27001 or SOC 2
reviewer asks, and to the more urgent ones you ask at 3am ("who changed this
escalation policy?"). [Using SolidPing for ISO 27001 and SOC 2](../guides/iso-27001-soc-2.md)
lists the controls it gives evidence for.

Find it in the dashboard under **Organization → Audit**. It is visible to org
**admins and owners** only.

## What is recorded

| Category | Events |
|---|---|
| Authentication | sign-in succeeded / failed, sign-out |
| Credentials | API token, agent enrollment key, and OAuth/MCP grant created / revoked |
| Membership | invited, joined, removed, role changed |
| Integrations | created, updated, deleted; audit stream enabled, updated, disabled, skipped, failing, recovered (see [Streaming to a SIEM](#streaming-to-a-siem)) |
| Escalation policies | created, updated, deleted |
| On-call schedules | created, updated, deleted; overrides added / removed (as an update of the schedule) |
| Status pages | created, updated, deleted |
| Maintenance windows | created, updated, deleted |
| Config as code | apply, with created/updated/deleted counts |
| Organization | settings updated; audit log exported (`org.audit_log.exported`); audit log retention changed (`org.audit_retention.changed`, with the days before and after) |
| Private-location agents | connected, disconnected (with the reason: ping timeout, revoked, server shutdown, error) |
| Checks & incidents | the pre-existing check and incident lifecycle events, history resets (`check.history_reset`, with the requested and effective dates), and check template visibility changes (`check.template_visibility_changed`, with the old and the new value) |

Each entry carries the acting user (or "system" / an API token), the time, the
object acted on, and — unless you turn it off — the client IP address and user
agent.

Events are recorded by the service that performs the change, not by a request
log sitting in front of it. That means a change made through the API, the CLI,
the MCP server or a config-as-code apply is recorded identically, and each
entry says what actually changed rather than which URL was called.

## What is never recorded

The audit log is readable by every org admin, so it is designed on the
assumption that whatever it stores is disclosed to all of them:

- **No secrets.** Passwords, password hashes, API token values, bot tokens,
  webhook URLs, signing secrets and provider credentials are stripped before an
  entry is written.
- **No config payloads.** A config-as-code apply records the manifest name and
  how many checks were created, updated and deleted — never the manifest, which
  routinely carries secret references.
- **Changed field names, not always values.** An update entry lists the fields
  that moved, and shows before → after only for non-sensitive scalar values.
  Rotating a webhook secret shows up as "the secret changed", and nothing more.

Two more absences are worth knowing about, because they are things you might
reasonably go looking for:

- **Token refreshes are not entries.** When an app connected through OAuth (for
  example an MCP client) trades its refresh token for a new one — which it does
  automatically, over and over, for as long as the connection lasts — nothing
  is written. You get one entry when the app was **granted** access and one
  when that access was **revoked**; the routine renewals in between would run
  to thousands of entries a month and tell you nothing the grant did not
  already say.
- **Revoking a token that was already gone is not an entry.** Asking to revoke
  an unknown or already-revoked token succeeds quietly, by design — the
  endpoint answers the same way either way so that nobody can use it to test
  whether a stolen token is still live. Writing an entry for it would give away
  exactly what that silence protects. A revocation you actually see in the log
  is one that really happened.

  A **mismatched** revoke is different and **is** recorded: if an app presents
  a token that belongs to a different app, that is a security signal, and it
  appears as a "token misuse" entry naming both apps.

## Failed sign-ins

Failed sign-ins are the one event a stranger can trigger at will, so they get
special handling — otherwise a credential-stuffing run would bury your real
audit trail under its own noise:

- Repeated failures for the same account from the same address, within a short
  window, collapse into **one entry with a counter** ("47 attempts between
  09:02 and 09:11"), which is also easier to read than 47 rows.
- An hourly per-organization ceiling caps how many failed-sign-in entries can
  be created. The counter lives in each server process's memory, so a
  multi-replica deployment enforces the ceiling **per replica** — still a hard
  bound, just N times the configured one.

A sign-in attempt that cannot be matched to an organization is not recorded —
there is no shared bucket a stranger can write into.

## Privacy and retention

| Setting | Environment variable | Default |
|---|---|---|
| Capture client IP addresses | `SP_AUDIT_CAPTURE_IP` | `true` |
| Retention window, in days | `SP_AUDIT_RETENTION_DAYS` | `365` |
| Highest retention an organization may set, in days | `SP_AUDIT_RETENTION_MAX_DAYS` | `1095` |
| Failed sign-in fold window, in minutes | `SP_AUDIT_FAILED_LOGIN_FOLD_WINDOW_MINUTES` | `10` |
| Failed sign-ins recorded per org per hour | `SP_AUDIT_FAILED_LOGIN_MAX_PER_ORG_PER_HOUR` | `60` |

Set `SP_AUDIT_CAPTURE_IP=false` and no IP address is **stored** at all — not
merely hidden from the UI. This is the switch for deployments where client
addresses are personal data you would rather not hold.

A daily cleanup job removes entries older than the retention window. Setting
`SP_AUDIT_RETENTION_DAYS=0` (or any negative value) keeps everything forever,
which is what you want under a legal hold. The same works for the global
`audit.retention_days` system parameter. A value that is not an integer is
ignored with a warning.

### Keeping your organization's audit log longer

*Since v0.70.*

An owner can keep their organization's audit events longer than the server
window: **Organization → Settings → Audit log retention**, or `PATCH
/api/v1/orgs/:org/settings` with `auditRetentionDays`. The value must be above
the server window and at most the server maximum (`SP_AUDIT_RETENTION_MAX_DAYS`,
or the `audit.retention_max_days` system parameter, 1095 days by default; a
maximum below the window means nothing can be raised). `0` goes back to the
server window. Admins see the value but cannot change it, and the organization
parameters API cannot reach it either.

- A retention can only be **raised** above the server window, never shortened
  below it.
- Raising it does **not** bring back events already deleted: it only stops the
  next deletions.
- Lowering it again makes older events eligible at the next daily cleanup,
  which cannot be undone. The dashboard asks for confirmation and shows the date
  before which events will be deleted.
- When the server keeps everything (`SP_AUDIT_RETENTION_DAYS=0`) the setting is
  not offered. If the operator lowers the maximum later, a stored value above it
  is read as the maximum.
- Every change is recorded as `org.audit_retention.changed`.

The Audit page says how long your events are kept.

**Preparing a SOC 2 Type II or ISO 27001 audit:** raise the retention at the
start of the observation window, not at the end. An observation window of
twelve months audited a few months later needs more than the default 365 days;
raised once the window has closed, the first months are already gone. The
[evidence pack](./evidence-pack.md) states the retention in its manifest and
warns when part of the period has already been deleted.

## Reading it through the API

The audit log is the organization events endpoint:

```bash
curl -H "Authorization: Bearer $TOKEN" \
  'https://solidping.io/api/v1/orgs/acme/events?type=auth,member&since=2026-08-01T00:00:00Z&limit=100'
```

- `type` filters by category (`auth`, `member`, `integration`, …)
- `eventType` filters by exact type (`member.role_changed`)
- `actorUserUid` filters to one person's actions
- `targetType` filters to a kind of object; `targetUid` to one exact object;
  `target` is free text (a UID, or part of the object's name)
- `sourceIp` filters to one client address (admins and owners only)
- `since` / `until` bound the window (RFC3339)
- `cursor` pages through the result; hand `pagination.cursor` back verbatim

Authentication events, IP addresses and user agents are returned to org admins
and owners only — the same rule the dashboard follows, enforced server-side.

A compliance collector can read the audit log and its export with a read-only
[evidence token](./evidence-api.md), which reaches nothing else.

## Exporting for an audit

Auditors usually want a file, not an API. On **Organization → Audit**, the
**Export** button downloads what the current filters show as a CSV or an NDJSON
file. The period is the one selected on the page ("All time" exports the last 366
days).

The same export is available over the API, streamed so a full year never sits in
memory, oldest first:

```bash
curl -H "Authorization: Bearer $TOKEN" -o audit.csv \
  'https://solidping.io/api/v1/orgs/acme/events/export?format=csv&since=2026-01-01T00:00:00Z&until=2026-12-31T23:59:59Z'
```

- `format=csv` or `format=ndjson` (or an `Accept: text/csv` /
  `application/x-ndjson` header); the filters are those of the event list
- `since` is required, `until` defaults to now, and the window cannot exceed 366
  days: export a longer period as several files
- CSV columns: `time` (UTC, RFC 3339), `event_type`, `category`, `actor_type`,
  `actor_uid`, `actor_name`, `actor_email`, `target_type`, `target_uid`,
  `target_name`, `changed_fields`, `source_ip`, `user_agent`, `event_uid`,
  `incident_uid`, `check_uid`, `payload`. Cells a spreadsheet would read as a
  formula get a leading `'`.
- NDJSON: one event per line, in the shape of the event list plus `category`
- `payload` carries the before and after values only where the log already
  records them; redaction is unchanged

The export follows the same visibility rules as the API: members who are not
admins or owners get no authentication events, IP addresses or user agents.

Every export is itself recorded as an `org.audit_log.exported` event, with who
exported which period and filters.

The audit log is also one of the files of the [evidence pack](./evidence-pack.md).

## Streaming to a SIEM

*Since v0.70.*

A **stream** sends every new audit event of the organization to a receiver as it
happens: a SIEM, a log pipeline, or any HTTPS endpoint. It is set up on a
[webhook integration](../configuration/notifications.md#audit-events): open
**Integrations**, create or edit a webhook, and turn on **Send audit events**. Only
admins and owners see that option. **Organization → Audit** links to it. A log
platform that takes OpenTelemetry gets the same stream through an
[OpenTelemetry (OTLP logs)](#opentelemetry-otlp-logs) integration instead, and an
on-prem SIEM that takes syslog through a [Syslog (TCP / TLS)](#syslog-tcp--tls)
integration.

- **At least once, in order.** Events are sent oldest first, and an event is never
  sent before every earlier one was accepted. After a crash an event can be sent
  twice: deduplicate on its `uid`.
- **It starts when you turn it on.** A new stream sends the events recorded from
  that moment. For the past, use the [export](#exporting-for-an-audit). Turning a
  stream off and on again starts from the new time.
- **Categories.** A stream carries the families you check. A new stream starts with
  the security and configuration ones: authentication, membership, integrations,
  escalation policies, on-call schedules, status pages, maintenance windows, teams,
  config as code, organization, private-location agents and private region keys.
  The operational ones are off until you check them: checks, incidents, status page
  publications, status updates, regions and discovery. Whatever the selection, a
  stream always carries the events about its own integration (updated, deleted, and
  the `integration.audit_stream.*` events below).
- **Never sent:** the onboarding milestones (`org.activation.*`) and the AI usage
  records (`check.ai_usage`).
- **Failed sign-ins.** A [failed sign-in](#failed-sign-ins) entry grows its counter
  after it was written. The stream sends it again, with the same `uid` and a higher
  `payload.count`, while its fold window is open. Keep the highest count.
- **Outages.** When the receiver fails (an error status, a timeout, a refused
  connection), nothing is dropped: the stream retries the same event, waiting
  30 seconds, then 1, 2, 5, 15 and 30 minutes, then every hour, and honours a
  `Retry-After`. The integration page shows **Failing**, the error and the number of
  events waiting; **Retry now** tries again at once. While the integration is
  disabled the stream is paused, and the waiting events are sent when it is enabled
  again. The only limit is the [retention window](#privacy-and-retention): events
  deleted before they could be sent are skipped, and that skip is recorded.
- **Skip.** **Skip waiting events** moves the stream past what is waiting, when a
  backlog is no longer worth sending. The skip is recorded
  (`integration.audit_stream.skipped`) and is the next event the receiver gets.
- **The last word.** Turning a stream off, disabling its integration or deleting it
  is recorded first, and the stream delivers up to and including that event before
  it stops. Someone who turns the stream off cannot hide it from the receiver. If
  the receiver stays down for more than an hour, the change is applied anyway.

| Event | When |
|---|---|
| `integration.audit_stream.enabled` | a stream is turned on, with its categories |
| `integration.audit_stream.updated` | its categories change (`categories_added`, `categories_removed`) |
| `integration.audit_stream.disabled` | it is turned off |
| `integration.audit_stream.skipped` | events were not delivered: `reason` is `admin` (Skip, with `skipped_count`) or `retention` |
| `integration.audit_stream.failing` | the admins were told the stream is failing (`reminder` is 0 for the first notice) |
| `integration.audit_stream.recovered` | the first delivery after that notice (`outage_seconds`) |

### When a stream has been failing for an hour

A receiver that restarts or is redeployed is not worth a mail: the stream simply
retries. Once it has failed for **one hour** (the seventh attempt), every owner
and admin of the organization gets an email, in their language, and
`integration.audit_stream.failing` is recorded:

| Moment | What happens |
|---|---|
| failing for 1 hour | first email: the integration, since when, the last error and its HTTP status, how many events are waiting, and whether anything can be lost |
| 24 hours after that | reminder ("Still failing after …") |
| every 7 days after that | reminder |
| first successful delivery after an email | recovery email: how long it lasted, how many events arrive late, whether any were lost to the retention window; `integration.audit_stream.recovered` is recorded |

Nothing is lost while the outage is shorter than the
[audit retention](#privacy-and-retention). The emails never contain an event, a
header or the query string of the receiver URL. A stream paused by a disabled
integration, or being turned off, sends none, and turning a stream off ends the
outage without a recovery email.

These notices are not incidents: no on-call escalation, no chat message. To be
paged when your collector goes down, monitor it with a check. The receiver gets
both events once it works again, whatever the selected categories, so the SIEM
keeps the record of its own blind window.

The body of a delivery, its headers and a receiver example are in the
[webhook documentation](../configuration/notifications.md#audit-events).

Due streams are looked for every 30 seconds. `SP_JOBS_AUDIT_STREAM_SWEEP_INTERVAL`
(a Go duration such as `5s`) changes that cadence; it is mostly useful in tests.

### OpenTelemetry (OTLP logs)

*Since v0.70.*

Grafana (Loki), Datadog, Elastic, Splunk, Honeycomb and every OpenTelemetry
Collector accept OTLP logs. An **OpenTelemetry (OTLP logs)** integration sends the
audit stream there as OpenTelemetry log records, with the same categories,
ordering, retries, notices and **Skip** as a webhook stream. Open **Integrations →
New**, pick it in the **Audit log destinations** group, enter the endpoint and
save: its stream is on from creation, with the default categories. It is not a
notification channel: it is never offered for a check, a severity or an escalation
step, and it cannot be a default for new checks.

| Setting | Meaning |
|---|---|
| Endpoint URL (`url`) | The logs endpoint, used as is (`http` or `https`). It usually ends with `/v1/logs`; no path is appended |
| Headers (`headers`, `secretHeaders`) | Sent with every request. Put the vendor API key in a **secret** header: it is stored encrypted and never shown again. `Content-Type`, `Content-Encoding`, `Content-Length` and `User-Agent` are set by SolidPing and refused |
| Compression (`compression`) | `gzip` (default) or `none`, under **Advanced** |
| Service name (`serviceName`) | The `service.name` of the records, under **Advanced**. Default `solidping-audit`, so the audit records do not mix with the server's own logs |

Requests are OTLP/HTTP with the binary protobuf encoding
(`Content-Type: application/x-protobuf`), up to 100 records each. gRPC and the JSON
encoding are not offered. A `2xx` answer accepts the batch. When its
`partial_success` reports rejected records, nothing is taken as delivered: OTLP does
not say which record was refused, so the stream sends the batch again one record at
a time and stops on the refused one until the receiver is fixed or you use
**Skip**. Records sent twice carry the same `solidping.event.uid`: deduplicate on it.

**Resource and scope.** `service.name` is the service name above and
`service.version` the SolidPing version. The scope is `solidping.audit`, with the
same version.

**One log record per event:**

| Field | Value |
|---|---|
| `time_unix_nano` | when the event was recorded (`createdAt`) |
| `observed_time_unix_nano` | when it was sent |
| `event_name` | `solidping.audit.` + the event type, for example `solidping.audit.member.role_changed` |
| `severity_number` / `severity_text` | `WARN` (13) for `auth.login_failed`, `auth.token_misuse`, `integration.audit_stream.disabled`, `integration.audit_stream.skipped` and `integration.audit_stream.failing`; `INFO` (9) for every other event |
| `body` | a string: the event as compact JSON, exactly the `data` object of a [webhook delivery](../configuration/notifications.md#audit-events) |

**Attributes**, omitted when the event has no value for them:

| Attribute | From |
|---|---|
| `solidping.event.uid`, `solidping.event.type`, `solidping.event.category` | `uid`, `eventType`, `category` |
| `solidping.organization.uid`, `solidping.organization.slug` | `organization` |
| `solidping.actor.type` | `actorType` |
| `user.id`, `user.full_name`, `user.email` | `actorUid`, `actorName`, `actorEmail` |
| `client.address`, `user_agent.original` | `sourceIp`, `userAgent` (absent when the organization does not capture IPs) |
| `solidping.target.type`, `solidping.target.uid`, `solidping.target.name` | `payload.target_type`, `payload.target_uid`, `payload.target_name` |
| `solidping.changed_fields` | `payload.changed_fields` (a string array) |
| `solidping.incident.uid`, `solidping.check.uid` | `incidentUid`, `checkUid` |
| `solidping.login_failed.count` | `payload.count` of an `auth.login_failed` (an integer) |

A [failed sign-in](#failed-sign-ins) whose counter grows is sent again as a second
record with the same `solidping.event.uid` and a higher
`solidping.login_failed.count`: keep the highest.

#### Example: an OpenTelemetry Collector

The Collector's `otlp` receiver takes OTLP/HTTP on port 4318, at `/v1/logs`. This
configuration prints each record (`debug`) and appends them to a file (`file`, in
the contrib distribution):

```yaml
receivers:
  otlp:
    protocols:
      http:
        endpoint: 0.0.0.0:4318

exporters:
  debug:
    verbosity: detailed
  file:
    path: /var/log/otel/solidping-audit.jsonl

service:
  pipelines:
    logs:
      receivers: [otlp]
      exporters: [debug, file]
```

Enter `https://otel-collector.acme.com:4318/v1/logs` as the endpoint (the
Collector's public name). The Collector must be reachable from SolidPing over a
public address: the same [outbound rules](../configuration/notifications.md) apply
as for a webhook.

#### Example: Grafana Cloud

Grafana Cloud's OTLP gateway takes logs at
`https://otlp-gateway-<region>.grafana.net/otlp/v1/logs`: take the exact host from
the **OpenTelemetry** tile of your stack. The same tile generates a token and the
value of the `Authorization` header (`Basic …`): add it as a **secret** header named
`Authorization`. Loki indexes `service.name` as the `service_name` label and keeps
the other attributes as structured metadata, with dots turned into underscores.
To list the audit events, then only the warnings:

```logql
{service_name="solidping-audit"}
{service_name="solidping-audit"} | severity_text="WARN"
```

and one type: `{service_name="solidping-audit"} | solidping_event_type="member.role_changed"`.


### Syslog (TCP / TLS)

*Since v0.70.*

On-prem SIEMs and log stacks (Wazuh, Graylog, rsyslog, syslog-ng, QRadar,
ArcSight) take syslog. A **Syslog (TCP / TLS)** integration writes the audit stream
to them as RFC 5424 messages, over TLS (RFC 5425) or plain TCP, with the same
categories, ordering, retries, notices and **Skip** as a webhook stream. Open
**Integrations → New**, pick it in the **Audit log destinations** group, enter the
receiver's host and save: its stream is on from creation, with the default
categories. Like OTLP logs, it is not a notification channel. UDP is not offered:
it gives no delivery guarantee.

| Setting | Meaning |
|---|---|
| Host (`host`) | Host name or IP of the receiver. Required. The same [outbound rules](../configuration/notifications.md) apply as for a webhook |
| Port (`port`) | `6514` with TLS, `514` without, by default |
| Transport (`transport`) | `tls` (default) or `tcp`. Plain TCP sends the events in clear: keep it for a private network |
| CA certificate (`caCertificate`) | PEM. When set, it replaces the system roots for this destination: this is how a receiver with a self-signed or internal certificate is trusted. There is no option to skip the verification |
| Client certificate and key (`clientCertificate`, `clientKey`) | PEM, for mutual TLS. The key is stored encrypted and never shown again; leave it blank to keep it |
| Server name (`serverName`) | The name verified in the receiver's certificate, under **Advanced**. Default: the host |
| Framing (`framing`) | `octet-counting` (default, RFC 6587, the only framing RFC 5425 allows) or `newline` (one message per line, for TCP inputs that expect it), under **Advanced** |
| Facility (`facility`) | A name (`kern`, `auth`, `authpriv`, `local0` to `local7`…) or a number from 0 to 23. Default `logaudit` (13), the facility RFC 5424 reserves for audit logs |
| App name (`appName`) | The APP-NAME, default `solidping`. 1 to 48 printable ASCII characters, no space |
| Hostname (`hostname`) | The HOSTNAME, default the host of the server's public URL |

The settings are checked when you save: a certificate that does not parse, a key
that does not match its certificate, an expired certificate (its expiry date is
in the message) or a TLS setting with plain TCP is refused. The form previews the
line the receiver gets.

**One message per event:**

```
<109>1 2026-12-16T09:12:44.512000Z solidping.acme.com solidping - member.role_changed - {"uid":"0b0c6f8e-...","eventType":"member.role_changed",...}
```

| Part | Value |
|---|---|
| PRI | facility × 8 + severity. The severity is `warning` (4) for `auth.login_failed`, `auth.token_misuse`, `integration.audit_stream.disabled`, `integration.audit_stream.skipped` and `integration.audit_stream.failing`, `notice` (5) for every other event. `<109>` is `logaudit` and `notice` |
| TIMESTAMP | when the event was recorded (`createdAt`), UTC, six fractional digits |
| HOSTNAME, APP-NAME | the settings above |
| PROCID, STRUCTURED-DATA | `-` |
| MSGID | the event type, cut at 32 characters (the full type is in the JSON) |
| MSG | the event as compact JSON, exactly the `data` object of a [webhook delivery](../configuration/notifications.md#audit-events), UTF-8, on one line |

With octet counting, each message is preceded by its length in bytes and a space;
with `newline` it is followed by a line feed. An event is usually under 2 KB, but
messages are never cut: raise the maximum message size of the receiver (64 KB is
plenty). An event whose message would exceed 32 KB has its `payload` replaced by
`{"truncated": true}`; its `uid` is kept, so you can read it in full
[through the API](#reading-it-through-the-api). A [failed sign-in](#failed-sign-ins)
whose counter grows is sent again as a second message with the same `uid` and a
higher `payload.count`.

**What is guaranteed.** Messages are written in order, and nothing is lost while the
receiver is unreachable: the stream keeps its place and retries, as for a webhook.
SolidPing keeps one connection open per stream and checks, after each batch, that
the receiver did not close it; if it did, the batch is sent again on a new
connection, so a message can arrive twice: deduplicate on `uid`. **What is not:**
syslog has no acknowledgment. A message written just before the receiver crashes
can be lost without SolidPing knowing. If you need an acknowledged delivery, use a
webhook or OTLP logs.

**Send a test event** on the integration page opens a new connection, sends one
`integration.audit_stream.test` message and closes it: it proves the host, the
port, TLS and the framing. A TLS failure is shown as is, for example
`x509: certificate signed by unknown authority`.

#### Example: rsyslog

rsyslog's `imtcp` input takes TLS through its `gtls` driver and detects octet-counted
framing by itself. This configuration listens on 6514 and writes each audit event,
as JSON, on its own line of a file:

```
global(
  DefaultNetstreamDriver="gtls"
  DefaultNetstreamDriverCAFile="/etc/rsyslog.d/tls/ca.pem"
  DefaultNetstreamDriverCertFile="/etc/rsyslog.d/tls/server.pem"
  DefaultNetstreamDriverKeyFile="/etc/rsyslog.d/tls/server-key.pem"
  maxMessageSize="64k"
)

module(load="imtcp" StreamDriver.Name="gtls" StreamDriver.Mode="1" StreamDriver.AuthMode="anon")
input(type="imtcp" port="6514" ruleset="solidping")

template(name="solidping-json" type="string" string="%msg%\n")

ruleset(name="solidping") {
  if $app-name == "solidping" then {
    action(type="omfile" file="/var/log/solidping-audit.jsonl" template="solidping-json")
  }
}
```

If the server certificate is signed by an internal CA, paste that CA in **CA
certificate**. For mutual TLS, set `StreamDriver.AuthMode="x509/certvalid"` and give
SolidPing a client certificate signed by the CA rsyslog trusts.

#### Example: Wazuh

The Wazuh manager takes syslog over TCP on its own input, so SolidPing can send
the stream straight to it, without rsyslog in between. In the manager's
`/var/ossec/etc/ossec.conf`, open a syslog `remote` and list the addresses that
may send to it:

```xml
<remote>
  <connection>syslog</connection>
  <port>514</port>
  <protocol>tcp</protocol>
  <allowed-ips>203.0.113.10</allowed-ips>
</remote>
```

Then create a SolidPing destination of type **Syslog** with the manager as host,
the same port, transport `tcp` and framing `newline` (Wazuh's syslog input reads
one message per line).

**No TLS.** Wazuh's syslog input has no TLS: the events travel in clear. Use
transport `tcp` only inside a private network, or put a TLS-terminating relay in
front of the manager (stunnel, HAProxy, or the rsyslog receiver above, which
forwards in clear on the local host) and point SolidPing at the relay with
transport `tls`.

The manager receives each line as it is written (`... solidping - member.role_changed - {...}`).
A decoder in `/var/ossec/etc/decoders/local_decoder.xml` recognises the app name
and the MSGID, then hands the JSON body to Wazuh's JSON decoder:

```xml
<decoder name="solidping-audit">
  <prematch>solidping - \S+ - \{</prematch>
</decoder>

<decoder name="solidping-audit-json">
  <parent>solidping-audit</parent>
  <prematch offset="after_parent">solidping - \S+ - </prematch>
  <plugin_decoder offset="after_prematch">JSON_Decoder</plugin_decoder>
</decoder>
```

If you changed the **App name**, put it in both prematches. Each field of the
event (`eventType`, `actorEmail`, `sourceIp`, `payload.*`…) is then a field of the
alert. Rules in `/var/ossec/etc/rules/local_rules.xml` record every audit event
and raise the failed sign-ins and misused tokens:

```xml
<group name="solidping,audit,">
  <rule id="100200" level="3">
    <decoded_as>solidping-audit</decoded_as>
    <description>SolidPing audit: $(eventType)</description>
  </rule>
  <rule id="100201" level="8">
    <if_sid>100200</if_sid>
    <field name="eventType">^auth.login_failed$|^auth.token_misuse$</field>
    <description>SolidPing audit: $(eventType) from $(sourceIp)</description>
  </rule>
</group>
```

Restart the manager (`systemctl restart wazuh-manager`) and check a line with
`/var/ossec/bin/wazuh-logtest`.

### For the whole server (self-hosted)

*Since v0.70.*

The streams above belong to one organization, and its admins set them up. An
operator who runs SolidPing for many organizations can instead send **every
organization's** audit events to one collector, set up by environment variables.
It covers every organization, including the ones created later, and needs no
setting in any of them. It is off by default.

Two sinks, which can run together and next to the organizations' own streams (an
event can then reach both an organization's SIEM and your collector):

- **OpenTelemetry**, through the server's own [OpenTelemetry
  configuration](./observability.md#opentelemetry): same collector, protocol
  (`http` or `grpc`) and `SP_OTEL_INSECURE` setting.

  | Variable | Default | Effect |
  |---|---|---|
  | `SP_OTEL_AUDIT_ENABLED` | `false` | Sends audit events as OTLP log records. Needs `SP_OTEL_ENABLED=true`: the server refuses to start without it |
  | `SP_OTEL_AUDIT_CATEGORIES` | the default set | Comma-separated [categories](#streaming-to-a-siem) |

  It does not need `SP_OTEL_LOGS`: you can export the audit events without the
  application logs, and the reverse. The records carry the
  [OTLP mapping](#opentelemetry-otlp-logs) of the integration, under the
  instrumentation scope `solidping.audit`, with an `event_name` starting with
  `solidping.audit.`, and the server's resource (`service.name = solidping`).
  Filter on either to tell them apart from the application logs.

- **Syslog over TCP or TLS**, with the message, framing and guarantee of the
  [Syslog integration](#syslog-tcp--tls). Setting the host turns it on.

  | Variable | Default | Effect |
  |---|---|---|
  | `SP_AUDIT_SYSLOG_HOST` | - | The receiver. Setting it turns the stream on |
  | `SP_AUDIT_SYSLOG_PORT` | 6514 with TLS, 514 without | |
  | `SP_AUDIT_SYSLOG_TRANSPORT` | tls | `tls` or `tcp` |
  | `SP_AUDIT_SYSLOG_CA_FILE` | system roots | PEM file of the CA certificates |
  | `SP_AUDIT_SYSLOG_CLIENT_CERT_FILE`, `SP_AUDIT_SYSLOG_CLIENT_KEY_FILE` | - | PEM files, for mutual TLS |
  | `SP_AUDIT_SYSLOG_SERVER_NAME` | the host | Name verified in the receiver's certificate |
  | `SP_AUDIT_SYSLOG_FRAMING` | octet-counting | or `newline` |
  | `SP_AUDIT_SYSLOG_FACILITY` | logaudit | A facility name or a number from 0 to 23 |
  | `SP_AUDIT_SYSLOG_APP_NAME` | solidping | |
  | `SP_AUDIT_SYSLOG_HOSTNAME` | host of the base URL | |
  | `SP_AUDIT_SYSLOG_CATEGORIES` | the default set | Comma-separated [categories](#streaming-to-a-siem) |

  The certificates are files, mounted from a secret: their content never appears
  in the environment. They are read again at each connection, so a renewed
  certificate needs no restart. The JSON of each message carries `organization`
  (`uid`, `slug`): that is how the collector tells the organizations apart. The
  collector is your own configuration, like the SMTP server: it is reached
  directly, without the [egress policy](../configuration/egress-policy.md), so a
  collector on a private network works.

A wrong value (an unknown category, `SP_OTEL_AUDIT_ENABLED` without
`SP_OTEL_ENABLED`, a transport other than `tls` or `tcp`, a certificate file that
cannot be read) stops the server at startup with a message naming the variable.

**Delivery.** It is the same engine as the organizations' streams: at least once,
in order, with the same retries. The OTLP sink flushes each batch to the collector
and moves on only once the export succeeded, so a collector outage loses nothing.
A stream starts when it is first turned on, with no backfill, and resumes where it
stopped after a restart or an upgrade. Turned off, it stops; turned on again
later, it starts from that moment. Turning it on or off is logged at `WARN`.

**Status.** The **Audit streams** tab of the server settings (super admins) shows
each configured stream: its state, the last delivered event, how many events
wait, the last error, and **Retry now** while it fails. The same is served by
`GET /api/v1/system/audit-streams`.

**When it fails.** After one hour of failures, then 24 hours later, then weekly,
and once when it delivers again, the operators subscribed to **Server-wide audit
stream failing** on the server's [operator notifications](../configuration/operator-notifications.md)
page are told, through their own notification routes. They are also told when
events were deleted by the [retention window](#privacy-and-retention) before they
could be delivered. With nobody subscribed, each notice is a `WARN` line in the
server's logs.

**Privacy.** This sends the member names, email addresses and, unless
`SP_AUDIT_CAPTURE_IP=false`, the IP addresses of every organization of the server
to your collector.
