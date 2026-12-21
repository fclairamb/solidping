---
sidebar_position: 6
title: Migrate from Uptime.com
description: Import your Uptime.com checks into SolidPing with an API token or a pasted JSON export.
---

# Migrate from Uptime.com

*Since v0.74.*

SolidPing converts your Uptime.com checks (REST API v1) into SolidPing checks.
Open **Checks > More actions > Import**, pick **Uptime.com**, and either:

- paste your **API token** (Uptime.com > Settings > API). SolidPing reads your
  checks once, page by page, and **never stores the token**; or
- paste the JSON returned by `GET https://uptime.com/api/v1/checks/` (one page,
  an array of pages, or an array of checks) if you prefer not to share a token:

  ```bash
  curl -s -H "Authorization: Token $UPTIME_TOKEN" \
    'https://uptime.com/api/v1/checks/?page_size=250' > uptime-checks.json
  ```

Review the dry-run preview, then confirm. Re-importing updates the same checks in
place (they carry the `solidping-managed=uptime-com` label).

## What is converted

| Uptime.com | SolidPing |
|---|---|
| HTTP(S) | `http` check (URL and port, expected string as text, regex or inverse regex, expected status codes, POST data, headers; credential-looking headers such as `Authorization` land in the encrypted secret-headers field; the response time threshold becomes the timeout) |
| DNS | `dns` (record type, DNS server, expected IPs or values) |
| ICMP (ping) | `icmp` |
| TCP, UDP | `tcp` (with TLS when encryption is on), `udp`, with the send and expect strings |
| SSH | `ssh` |
| SMTP, POP, IMAP | `smtp`, `pop3`, `imap` (encryption, expected greeting) |
| NTP | `ntp` |
| Blacklist | `dnsbl` |
| SSL certificate | `ssl` (the "days before expiry" threshold) |
| WHOIS, RDAP | `domain` (the "days before expiry" threshold) |
| Heartbeat, webhook | `heartbeat` (the ping URL changes: repoint the job that calls it) |
| Interval, paused state, tags, notes | period, disabled state, labels, description |

## What is not converted

- API (multi-step) and transaction checks: recreate them as
  [JavaScript or browser checks](../javascript-checks.md).
- Group checks: use [check groups](/features/check-groups) and status page
  sections instead.
- Page speed, malware, RUM and cloud status checks have no equivalent.
- Basic-auth credentials and mail server logins are **not** imported (a warning
  lists them): re-enter them on the check.
- Status code rules other than a list of codes (`200,301`) or wildcards (`2XX`),
  the proxy setting, and the WHOIS "expected registration" string.
- Probe locations, the retries and sensitivity settings, contact groups,
  escalations, maintenance windows and SLAs. Pick SolidPing regions on the
  check and set up [integrations](/features/incidents) after the import.
