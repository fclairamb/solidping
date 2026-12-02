# Security Policy

## Supported Versions

SolidPing is pre-1.0 and ships continuously from `main` via release-please.
Only the latest minor release is supported with security fixes.

| Version | Supported |
| --- | --- |
| latest | :white_check_mark: |
| anything older | :x: |

## Reporting a Vulnerability

**Please do not open a public GitHub issue for a security vulnerability.**

The preferred way to report a vulnerability is GitHub's private advisory
form:

**https://github.com/fclairamb/solidping/security/advisories/new**

This lets us discuss and fix the issue before it's public. If you'd rather
not use GitHub, you can instead email:

**security@solidping.io**

### What to expect

This is a single-maintainer project, so reports are acknowledged and
triaged as quickly as the maintainer can manage — we don't commit to a fixed
response time or SLA. Once a fix is ready, we coordinate disclosure with the
reporter and are happy to credit you in the release notes if you'd like.

### Response targets

We aim to acknowledge a report within 14 days (usually within a day or two)
and to ship a fix for any confirmed vulnerability of medium or higher
severity within 60 days of it becoming known, critical ones as fast as
possible.

### Scope

- The SolidPing codebase is shared between the hosted SaaS
  (`solidping.io`) and self-hosted deployments — a report against either
  applies to both.
- Private agents (`sp agent`) and the browser-check CDP sidecar are in
  scope.
- Third-party services SolidPing integrates with (Slack, Telegram, OVH,
  Cloudflare, and so on) are not in scope — please report issues in those
  services to their own maintainers.

## Published advisories

Every vulnerability fixed in SolidPing is published as a GitHub Security
Advisory, listed at
**https://github.com/fclairamb/solidping/security/advisories**, and named in
the notes of the release that fixes it.

| Advisory | Severity | Fixed in |
| --- | --- | --- |
| [GHSA-f2m3-h32r-f999](https://github.com/fclairamb/solidping/security/advisories/GHSA-f2m3-h32r-f999): Slack connection `team_id` writable by PATCH | medium | 0.61.0 |
| [GHSA-88fc-w4jm-9fcx](https://github.com/fclairamb/solidping/security/advisories/GHSA-88fc-w4jm-9fcx): PostgreSQL check with an absolute-path host connects over a Unix socket | high | 0.55.0 |
| [GHSA-38m7-jhhr-79xx](https://github.com/fclairamb/solidping/security/advisories/GHSA-38m7-jhhr-79xx): MongoDB check builds its URI from unescaped values | high | 0.55.0 |
| [GHSA-c7jr-53g7-65q8](https://github.com/fclairamb/solidping/security/advisories/GHSA-c7jr-53g7-65q8): GitLab sign-in trusts an unverified GitLab email | high | 0.48.0 |
| [GHSA-c9qq-4m99-c7f6](https://github.com/fclairamb/solidping/security/advisories/GHSA-c9qq-4m99-c7f6): dash0 session replay records a shared region private key | high | 0.48.0 |
| [GHSA-whpj-cqmv-p38g](https://github.com/fclairamb/solidping/security/advisories/GHSA-whpj-cqmv-p38g): self-service email change without proof of ownership | high | 0.45.0 |
| [GHSA-rh8v-28gv-2q57](https://github.com/fclairamb/solidping/security/advisories/GHSA-rh8v-28gv-2q57): on-call override deleted by UID alone | medium | 0.42.1 |
