# Phare - Complete Analysis

Facts read from phare.io, docs.phare.io and the public GitHub org on **2026-12-09**.
Prices are in euros, excluding taxes. Re-read the sources before quoting: the pricing
model changed on 2026-12-01 and the product ships something new almost every week.

## Overview

Phare is a hosted uptime-monitoring service: HTTP, TCP and ICMP checks, cron heartbeats,
certificate monitoring, incident management, status pages, maintenance windows and
alerting. It is the closest hosted competitor to SolidPing Cloud on three axes at once:
**European and sovereign** (Hetzner, Bunny, Scaleway, Mistral), **€5 entry price**, and
**developer surface** (REST API, first-party Terraform provider, remote MCP server).

Two things make it worth a full page:

1. **It publishes its numbers.** `phare.io/open` shows users, revenue and costs. It is the
   only real data point we have on what a €5 European uptime SaaS earns after almost four
   years.
2. **It wins on infrastructure-as-code.** A self-hoster told us on a public thread that
   he went to Phare because everything he runs is declared as code (solidping#958, since
   shipped). Phare has a community around that: Ansible and NixOS modules written by users.

**Website**: https://phare.io · **Docs**: https://docs.phare.io · **App**: https://app.phare.io

**Owner**: independent, one founder (Nicolas Beauvais), "proudly incorporated in the
European Union". The homepage tagline is "Never applied to Y Combinator". Support is the
founder himself ("most questions get a same-day answer").

**Age**: the changelog starts in March 2023; a 2025 blog post is titled "The 3-Year
Journey to an Actually Good Monitoring Stack", so development started around 2022.

**Self-hosted**: ❌ hosted only, closed source. The Terraform provider (MIT), the docs and
a Cursor plugin are public; the product is not.

## Public numbers (phare.io/open, 2026-12-09)

| Metric | Value |
|---|---|
| Paying customers | **92**, all on the €5 Scale plan |
| Revenue, base subscriptions | €460.00 / month |
| Revenue, additional usage | €140.04 / month |
| Monthly revenue after fees, before taxes | **€526.34** |
| Monthly costs | **€112.63** — finance €83.16, hosting €22.64, domain €5.00, third parties €1.83 |
| New users, 30 days | 215 |
| New monitors, 30 days | 874 |
| Active monitors | 4,691 |
| Status pages hosted | 811 |
| Checks run, 30 days / all time | 89.4M / 723M |
| Alerts sent, 30 days | 14,262 |
| Homepage claim | "Trusted by 1,000+ teams" |

Reading: roughly €6.50 of revenue per paying customer. Usage-based billing adds 30% on
top of the base price. Hosting the whole platform costs €22.64 a month.

## Key Features

### Monitor Types

| Type | Notes |
|---|---|
| HTTP(S) | Methods, custom headers (encrypted when secret), follow redirects, skip TLS verification, custom user agent |
| TCP | Connect to any port |
| ICMP | Added 2026-09-30 |
| Heartbeat (cron) | Added 2026-11-22. GET/HEAD/POST ping URL, grace period, start and finish pings to time a run, error message in the ping |
| Certificates | Discovered automatically from HTTP monitors; alert on new certificate and before expiry |

Not offered: DNS, domain expiry, keyword-only monitors as a type (body assertions cover
it), browser or scripted checks, databases, queues, mail, SSH, SNMP, gRPC, WebSocket.

### Monitoring Configuration

- **Interval**: 30 seconds to 1 hour, default 1 minute.
- **Timeout**: 1 to 30 seconds, default 20.
- **Success assertions** (HTTP): status code (`200`, `2xx`, `200,3xx`), response header,
  response body text or pattern. Case-insensitive. No JSONPath.
- **Confirmations**: 1 to 5 consecutive failures before an incident (default 3), same for
  recovery. **Region threshold**: how many of the selected regions must fail together.
- **Suggestions**: the product proposes better settings for a monitor (more regions, etc.).
- **Statistics**: uptime, response time (quantile charts), SLA targets, per region, 90 days.
- **Tags** on monitors (2026-10-06).

### Probe Locations

12 regions, run as containers on Bunny.net's edge ("without proxies"):
Frankfurt, Paris, London, Stockholm, Ashburn, Seattle, Mexico City, São Paulo, Tokyo,
Singapore, Bangkok, Sydney. Region codes look like `eu-deu-fra`.

- **No fixed IPs**: traffic leaves from Bunny's shared ranges, so IP allowlisting is not
  possible. Phare offers Web Bot Auth (signed requests) and a secret token in the
  user agent or a header instead.
- **Private monitoring agent**: exists only as "contact us". Not self-serve.

### Incident Management

- Incidents created automatically, or manually for what monitors cannot see.
- Timeline with events, team comments and public updates.
- "Smart incident merging": several monitors failing together become one incident.
- **Incident AI**: summaries and postmortems written by Mistral, with personal data
  removed from the payload. 10 a month on Hobby, 100 on Scale, then €0.01 each.
- No on-call schedules, no escalation policies. The ilert integration is the answer for
  teams that need them. "Postpone alerts at night" is listed as still in the lab.

### Alerting

Channels: email, SMS, voice, Slack, Discord, Telegram, Pushover, ilert, ntfy, outgoing
webhook. Nine destinations plus the webhook.

- Alert rules scoped to the organization or a project, with per-event selection.
- Rate limiting of notifications.
- Email goes through three SMTP providers in turn (Scaleway, Brevo, Lettermint).
- Notification log: what triggered each one, where it went, whether it arrived.

### Status Pages

- **Unlimited public pages on the free plan, each with a custom domain and TLS.**
- Logo, favicon, colors, light and dark themes, component groups, ordering, timezone,
  display names, option to hide response times, 30/60/90-day history.
- Subscriptions: RSS, Atom, and Slack through the feed. **No email subscribers.**
- Private pages (IP allowlist, access token, password, or "login with Phare") on Scale.
- Maintenance windows shown on the page; unmonitored components are "still in the lab".
- Marketed as the status page with an A+ carbon rating.

### Maintenance Windows

Added 2026-08-30. Pause checks or only mute notifications, publish on status pages,
excluded from SLA reports.

### Platform

- Unlimited users and projects on every plan. Roles: Viewer, Responder, Member, Admin,
  Owner, with per-project access (Viewer and Responder added 2026-11-05).
- **SSO (OIDC)** on Scale: Okta, Entra ID, Google Workspace, JumpCloud, OneLogin, Keycloak
  documented. The owner keeps a password so an identity-provider outage does not lock the
  organization.
- 2FA with recovery codes. A data processing agreement is published.

## Pricing

Changed on **2026-12-01**: usage is now computed from configuration, not from checks that
actually ran. Every month counts as 730 hours.

| | Hobby | Scale | Custom |
|---|---|---|---|
| Price | Free | **€5 / month** + usage | Scale with commitments and SLAs |
| Monitoring events | 100,000, no extra | 500,000, then **€0.00001 per event** | Volume discounts |
| AI generations | 10 | 100, then €0.01 | |
| SMS / voice alerts | None | 20, then €0.10 | |
| Public status pages, custom domains | Unlimited | Unlimited | |
| Private status pages | No | Unlimited | |
| SSO | No | Yes | |
| Users, projects, integrations, alerts | Unlimited | Unlimited | |
| API and MCP | 100 req/min each | 100 req/min each | |
| Support | Email | Priority email | Dedicated channel |

**How events are counted**: one event per region per check. A monitor checked every
minute from two regions uses 60 × 2 × 730 = 87,600 events. A heartbeat uses one event per
expected ping, two when its run time is measured. Minimum 5,000 events per monitor or
heartbeat per month. 10% free overage; past it a new monitor cannot be saved.

**What that buys**:

| Setup | Events / month | Cost on Scale |
|---|---|---|
| 1 monitor, 1 min, 1 region | 43,800 | €0.44 of quota |
| 1 monitor, 1 min, 2 regions | 87,600 | €0.88 of quota |
| 1 monitor, 30 s, 3 regions | 262,800 | €2.63 of quota |
| Free plan | 100,000 | about 1 monitor at 1 min from 2 regions (the pricing page says "~5 monitors") |
| Scale, included | 500,000 | about 5 monitors at 1 min from 2 regions |
| 50 monitors, 1 min, 2 regions | 4,380,000 | €5 + €38.80 = **€43.80** |
| 100 monitors, 1 min, 3 regions | 13,140,000 | €5 + €126.40 = **€131.40** |

30-day refund policy. Payments through Paddle (per their blog post on metered billing).
"Phare for Good": free monitoring for open-source projects, nonprofits and social-impact
projects, on request (Zen Browser is a named user).

## API and automation

- REST API with OpenAPI reference: monitors, heartbeats, incidents and their updates,
  maintenance windows, status pages, reports, projects, alert rules, integrations, users.
  Pause and resume endpoints. Partial updates.
- API keys with granular permissions (2026-11-05) and expiration (2026-11-26).
- **Terraform provider, first-party**, MIT: `phare/phare` on the registry, repo
  `phare/terraform-provider-phare` (4 stars). The homepage hero is a Terraform file.
- Community Ansible collection `tealk.phare_uptime` and a community NixOS module
  `phare-nix`, both documented on docs.phare.io.
- **MCP server** (2026-11-15): remote, Streamable HTTP with OAuth, `https://mcp.phare.io/mcp`,
  no API key to paste, included in every plan. Setup documented for Mistral Vibe, Claude,
  Claude Code, ChatGPT, Codex, Cursor, VS Code, Zed, Gemini CLI, OpenCode. Listed in the
  Claude directory. A Cursor plugin followed on 2026-12-07.
- Outgoing webhooks, shown on the homepage feeding an n8n workflow.

## Infrastructure and privacy

- Application and database: Hetzner, Germany. Probes, CDN, DNS, WAF: Bunny, Slovenia.
  Backups and transactional email: Scaleway, France. AI: Mistral. Analytics: Vemetric,
  Austria. No tracking cookies, no ad trackers.
- "100% hydraulic energy" guarantee of origin, A+ carbon rating on every page.

## Marketing surface

- 15 "alternative to" pages (Better Stack, Datadog, Freshping, HetrixTools, Hyperping,
  Monspark, Pingdom, Pulsetic, Sematext, Site24x7, StatusCake, Uptime.com, Uptime Kuma,
  UptimeRobot, Uptimia). **No page about SolidPing.**
- Pages per cloud provider (AWS, GCP, Azure): "monitor your cloud from outside your cloud".
- **Lookout**: a public status aggregator for 28 European providers (Hetzner, Scaleway,
  OVHcloud, Mollie, Brevo...), read from their official status pages every 10 minutes.
- SLA calculator pages, a blog, and the open metrics page.
- Named testimonials: Cloud Posse, Anny, LLMBase, Vemetric, Wizards Technologies, Zen Browser.
- Tone: dry humor everywhere, including the pricing page and the FAQ.
- Hacker News: a handful of blog submissions at 1 to 5 points, no comment mentions.
  Their other repo, `phare/sloggo` (syslog viewer on DuckDB), has 467 stars.

## Strengths

- Free plan with unlimited custom-domain status pages, unlimited users and no feature gate.
- SSO and private status pages at €5.
- 12 regions, with multi-region confirmation as a first-class setting.
- First-party Terraform provider, and a community around IaC (Ansible, NixOS).
- OAuth MCP server with a one-click path in the main AI assistants.
- Transparency (open metrics) and a sharp, consistent brand.
- Shipping pace: SSO, roles, ICMP, tags, MCP, heartbeats and a redesign in ten weeks.
- Runs at about €23 a month of hosting.

## Weaknesses

- Five monitor types. Heartbeats and ICMP are weeks old.
- No on-call, no escalation, no quiet hours yet.
- No email subscribers on status pages.
- No self-serve private agent, no fixed IPs: internal services are out of reach.
- Not open source, not self-hostable.
- Per-event billing gets expensive with many monitors or short intervals; their own
  Uptime Kuma page says so.
- One person. €526 a month after almost four years.
- 90 days of statistics.

## Comparison with SolidPing

Hosted against hosted: SolidPing Cloud (numbers from the pricing page, 2026-12-09).

| | **SolidPing Cloud** | **Phare** |
|---|---|---|
| Model | Hosted; the same AGPL-3.0 build self-hosts for free | Hosted only, closed source |
| Free plan | 100 monitors, 6 checks/min, 5 seats, 1 private agent | 100,000 events (about 1 to 5 monitors), unlimited seats |
| Entry paid | €5: 1,000 monitors, 20 checks/min, 10 seats | €5: 500,000 events, unlimited seats, SSO, private pages |
| Ladder | €0 → €5 → €15 → €45, flat | €5 + €0.00001 per event, linear |
| Check volume for the money | €5 → 876,000 executions/month · €15 → 4.38M · €45 → 21.9M | €5 → 500,000 · 4.38M → €43.80 · 21.9M → €219 |
| Minimum interval | 10 s on every plan | 30 s |
| Check types | 46 | HTTP, TCP, ICMP, heartbeat (+ certificates) |
| Shared regions | 6 (4 in France and Germany, Kansas City, Tokyo) | 12 on four continents |
| Body assertions | String, regex, JSONPath | Text or pattern, status, header |
| Private-network checks | Self-serve agents (1 / 2 / 3 / 5 by plan) | "Contact us" |
| On-call and escalation | Rotations, overrides, multi-step escalation, every plan | None (ilert integration) |
| Notification channels | 16, with SMS, voice and WhatsApp allowances | 9 plus webhook; SMS and voice on Scale |
| Status pages | Public or members-only, email subscribers, custom domains 0 / 1 / 3 / 10 by plan | Unlimited custom domains free; private on Scale; RSS, Atom, Slack |
| Seats | 5 / 10 / 50 / 250 | Unlimited |
| SSO | Google, GitHub, GitLab, Microsoft, Slack, Discord, own OIDC, SAML or LDAP | OIDC on Scale |
| AI | MCP server, A2A to an agent on incident | OAuth MCP server, Mistral summaries and postmortems |
| Config as code | YAML apply, `sp` CLI, Terraform / OpenTofu provider (Nov 2026), Ansible collection | Terraform provider, community Ansible and NixOS |
| Importers | Uptime Kuma, UptimeRobot, Better Stack, Gatus | None documented |
| Interface languages | English, French, German, Spanish, Chinese | English |
| Data location | France (OVHcloud) | Germany (Hetzner), edge on Bunny |

The executions figures assume a check run from N regions counts N times on both sides.
SolidPing's rate is "aggregate across your org"; confirm before publishing the row.

### Phare advantages

- Custom-domain status pages and unlimited seats on the free plan. Ours start at €5 for
  one domain and cap seats on every plan.
- Twice the regions, with South America, Oceania and South-East Asia.
- MCP sign-in by OAuth and a listing in the Claude directory.
- AI summaries and postmortems inside the incident.
- Region threshold as an explicit per-monitor setting.
- A public metrics page, and Lookout, which earns links without talking about the product.

### SolidPing advantages

- Scope: 46 check types against 5.
- Price at volume: flat plans are 3 to 5 times cheaper per check from Pro upwards.
- Self-hosting and open source, which Phare concedes on its own Uptime Kuma page.
- On-call and escalation built in.
- Private agents that the customer installs alone.
- 10-second checks.
- Email subscribers on status pages.
- Importers, five interface languages.

### What SolidPing should learn

1. **Free custom domain on the status page.** It is their headline for the free plan and
   the one row where the free user gets more from Phare.
2. **OAuth on the MCP server** and a listing in the assistants' directories.
3. **An open metrics page.** It costs nothing and is quoted by others.
4. **A "status of European providers" page** as a link magnet.
5. **Region threshold** as a visible setting, if ours is implicit.

## Use Cases

### Best for

- A small team with a handful of HTTP endpoints that wants a branded status page on its
  own domain for free, and SSO for €5.
- Teams that insist on European providers end to end and never self-host.
- Terraform-first teams with few monitors.

### Not ideal for

- Anything that is not HTTP, TCP or ping.
- More than about 30 monitors at one-minute intervals from two regions (past €25 a month).
- Internal services, on-call rotations, or a need to read the source.

## Sources

- https://phare.io/ , /pricing , /open , /mcp , /lookout , /for-good , /cloud-providers
- https://phare.io/products/uptime/{website-monitoring,cron-job-monitoring,incident-management,status-pages,maintenance-windows,alerting}
- https://phare.io/alternatives/uptime/uptimekuma
- https://phare.io/legal/sub-processors (last updated 2026-12-03)
- https://docs.phare.io/uptime/monitors , /uptime/status-pages , /user-management ,
  /billing-quotas , /changelog , /changelog/2023 , /integrations/{terraform,ansible,nixos,mcp}
- https://github.com/phare (public repos and star counts)
- Hacker News search (Algolia) for `phare.io`
