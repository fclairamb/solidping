# Indie / OSS competitor watch — refresh log

Dated refreshes of [indie-watch.md](indie-watch.md) (the catalog): what was
re-checked, what changed, and what it means for SolidPing. Newest first. Split
out of the catalog on 2026-11-29 to keep both files under the wiki size limit.
An entry is a record of its date: later corrections are marked in place, not
rewritten.

### 2026-12-09 — Statusfield added (r/sysadmin thread)

New SaaS entrant: **Statusfield** (statusfield.com, Cuadrolabs LLC, US,
proprietary, launched 2026). Third-party vendor status monitoring over a
7,000+ service catalog, plus uptime/SSL/domain/heartbeat monitors and status
pages, $5 to $150 a month for 5 to 90 monitors, no free plan for new customers.
Its founder pitched it in an r/sysadmin thread on internal IT status pages
where SolidPing had also answered. Logged `track: true` in the catalog. The
one dimension where it is clearly ahead is vendor catalog breadth (7,000+
services against 48 catalog entries for SolidPing's `vendor-status` check).
Facts from statusfield.com/pricing and its AlternativeTo page.

### 2026-12-05 — Uptime Herald added (Mastodon #selfhosted scan)

New indie entrant surfaced by the replies run's Mastodon tag scan:
**Uptime Herald** (uptimeherald.org, herald-stack/uptime-herald, AGPL-3.0, 3★,
Python + vanilla JS, MariaDB/PostgreSQL, YAML-only config with no management UI
and no accounts, ntfy/CallMeBot among 8+ channels). v1.0.1 released, 1.0.2
announced for 2026-12-06 by the solo author (zero@fedi.nulldivision.org).
Logged `track: false` in the catalog: the config-in-git niche (Gatus crowd),
no multi-region / status pages / on-call surfaced, minimal traction. Facts
from the project's own site, license page and the GitHub API.

### 2026-11-29 — corrections after the website comparison refresh

Facts re-checked on each project's own repo or site. Several lines below were
wrong, not just stale. Each is corrected in place and dated.

| Project | Was | Is (2026-11-29) |
|---|---|---|
| Uptime Kuma | 14 monitor types, 92.5k★, 2.5.6 | **34** selector entries (31 in the Docker image), 95.0k★, 2.5.12. Derivation in [uptime-kuma.md](uptime-kuma.md) |
| SolidPing | 43 check types | **46** (`systemd` and `host` among the additions). Ratio 46:34, not 43:14 |
| OpenStatus | 8k+★, "ICMP + gRPC" | 9.3k★, six monitor types, incident management in all plans. See its entry |
| Gatus | v5.37.0, 12.3k★, "no heartbeat" | v5.38.0, 13.0k★. Has heartbeats (external endpoints) and a hosted Gatus.io. See [gatus/README.md](gatus/README.md) |
| Kuvasz | 4.5.0, 639★ | 4.9.0 (2026-11-29), 752★, 7 check types, 5 s minimum interval |
| Maintenant | AGPL-3.0, v1.3.2 | core **Apache-2.0** since 2026-09-29, v1.13.1, 556★. See [maintenant.md](maintenant.md) |
| StatusCake | "75 free SMS" in two tables | no SMS credits on Free (75 Superior, 400 Business) |

What it changes: protocol breadth against Kuma is a 12-type lead, not a 3x gap.
Kuma covers databases, message queues, SNMP, gRPC and a real browser. The claims
that hold against it are distributed workers, multi-tenancy and on-call
([positioning.md](positioning.md)).

### 2026-10-15 — competition scan (52 sources since=41d, GitHub, pricing pages)

First full scan since 2026-09-05. New entrants are logged above (Uptimy under
"Tracked closely", the rest at the bottom). SaaS pricing changes are in
[comparison/pricing.md](comparison/pricing.md). Open-source release deltas:

| Project | Then → now | What matters |
|---|---|---|
| Uptime Kuma | 2.5.3, 90.5k★ → 2.5.6, 92.5k★ | **SFTP** monitor (2.5.4). The "13 → 14 types" written here was an undercount: 34, see 2026-11-29 |
| Gatus | v5.34 → v5.37.0, 11.7k★ → 12.3k★ | DNS TXT, Zulip topics. Three releases in nine months |
| Kuvasz | 4.2.0, 571★ → 4.5.0, 639★ | Docker monitors, outbound proxy, self-connectivity check |
| Peekaping | 0.0.46, 1,165★ → same, 1,200★ | no commit since 2026-05-24 |
| Checkmate | v3.10 → v3.12.0, ~10k★ → 10.9k★ | outbound proxy, domain expiry, Docker monitor with logs |
| Kener | v4.1.6 → v4.1.7 | fixes only |
| Tianji | → v1.33.9, 3.1k★ | 32 releases, one about monitoring; drifting to AI gateway + analytics |
| OneUptime | 14.0.14 → 14.0.59 (45 releases in 11 days), 7.7k★ | **importers** for 6 monitoring tools + 5 on-call tools; NTP, VMware, Wi-Fi; still 1-min floor (#2937 open) |
| OpenStatus | 8k+★ → 9.2k★ | ICMP + gRPC, OAuth MCP, **Helm chart**, incident management with a Slack agent drafting postmortems |
| Beszel | → v0.21.0, 26.2k★ | agents run ICMP/TCP/HTTP/DNS probes (v0.20.0) |
| Healthchecks | v4.1 → v4.4 | nothing on our axes |
| Temps | 563★ → 845★ | rebuilt as an MCP server, Temps Cloud hosted offer |

What it changes for SolidPing:

- **Importers are no longer ours to claim.** OneUptime imports from six tools,
  OpenStatus from four. Our Gatus importer is the only unique one. See
  [comparison/features.md](comparison/features.md#migration-importers-added-2026-08-01).
- **MCP is table stakes on both sides**: five SaaS pricing pages, plus
  OpenStatus (OAuth, incident tools), Kuvasz and Temps. Feature list, not pitch.
- **AI incident work is the new pricing-page item** (Better Stack, Hyperping,
  Checkly, Pulsetic, OpenStatus's postmortem drafts). SolidPing has
  AI-authored checks but no answer on incident analysis.
- **The 10 s floor still holds, the gap narrowed**: UptimeRobot 15 s (Scale,
  €77), Checkly 10 s (Team, $64). OneUptime still 1 min, OpenStatus 30 s.
- **Every new check type this window already exists in SolidPing** (SFTP,
  Docker, NTP, gRPC, ICMP). Breadth was 43 vs Kuma's 34 (corrected 2026-11-29,
  this line said 14).
- **Slowing down**: Peekaping (dead), Gatus (slow), Tianji (leaving uptime).

### 2026-08-23 — routine poll (52 sources, since=11d)

Thin on entrants, useful on facts. No net-new competitor: everything the scorer
flagged was a re-detection (URLGuardian, PostHog/marketing#69) or dev.to SEO
filler, and every name in the hand-scanned `low` pile — Vigilmon, Watchpost,
LitePing, Crontinel — was already registered.

Facts recorded this round:

- **Uptime Kuma 2.5.1 → 2.5.3** (latest 2026-08-22). Three releases, **no new
  monitor types**: notification providers, a broken bare-metal install in 2.5.1,
  and two patch releases to fix it. The count did not move (it was written as
  13 here, an undercount: see 2026-11-29). Stars 90,490, forks
  8,276 (GitHub API, 2026-08-23). Details in `uptime-kuma.md`.
- **SolidPing's own count re-derived from source: 40**, not the 38 this wiki and
  the marketing drafts were carrying. The "38:13 → 40:13" ratio noted here used
  the wrong Kuma number. Derivation command is now pinned in
  `comparison/monitor-types.md`.
- **Two open, unanswered Kuma requests for things SolidPing ships** — UDP
  monitoring (#5777) and a first-party status-page monitor (#7688). Tabled in
  `uptime-kuma.md`. Recorded as evidence of gaps, not as an outreach list.

Method note worth keeping: for the third consecutive poll the scorer's flags
produced nothing and every real find came out of the hand-scanned `low` pile.
The flags are not wrong so much as tuned for buying intent, which this market
does not emit; the finds are release notes and issue trackers. Worth considering
whether release/issue sources deserve their own scoring path rather than being
graded on intent they will never show.

### 2026-07-12 — web re-verification of the tracked set

Facts re-checked against live pricing/product pages (sources inline in each
entry). Deltas since the 2026-05/06 capture:

- **Status Harbor — prices ~doubled.** Starter $5 → **$10/mo**, Pro $12 → **$24/mo**
  (Pro now 25 monitors / 3 Lighthouse agents / 6 seats). Free tier is 5-min and
  HTTP/TCP/UDP only (SSL/DNS gated behind Starter+).
- **exit1.dev now advertises an MCP server** (AI-assistant access — the same
  category as SolidPing's MCP surface) plus WebSocket + ICMP checks; free tier is
  10 monitors, paid scales to 1,000 monitors @15s. Exact cheap-tier € figure
  unverified on the current site.
- **OpenStatus added a Scale tier at $500/mo** above Pro, and raised monitor
  allotments ("same pricing, more monitors"). Starter $30 / Pro $100 headline
  unchanged; free interval 10-min, Starter 1-min, Pro 30-sec.
- **failover.io** added an **ntfy** channel (now 10 channels) and **blockchain /
  RPC node monitoring with stall detection**; Free/$19 Pro/$79 Team prices
  unchanged.
- **HarborScale pivoted** from "monitor everything" uptime toward a telemetry /
  observability platform (Linux + Docker + ESP32/IoT metrics, managed Grafana
  built-in) — lower direct-uptime overlap now.
- **Peekaping** stable at v0.0.46 (2026-04-10), ~1.1k★, MIT, ~14 monitor types /
  20+ alert channels — momentum roughly flat. *(2026-07-26: still v0.0.46 — the
  flat momentum is now a ~3.5-month release gap; see the per-vendor entry.)*
- **OneUptime** pricing captured: Free / **Growth $22/mo** / **Scale $99/mo**
  (SSO) / Enterprise, plus PAYG **$1/active-monitor/mo**.
- **Updu** confirmed live (single Go binary, ~19 monitor types, GitOps config).
- **SolidUptime — no live product found; presumed inactive/parked.** The
  name-collision concern with "solidping" is therefore lower priority for now.
- **StatusDrift** still Cloudflare-blocks its pricing page (paid tiers
  unverified); positioning has shifted toward DevOps/SRE (Terraform provider,
  SLO/error-budget/burn-rate, on-call) rather than ITSM.
- **PulsorUp** live (blog active); pricing unverified.
- New self-hosted entrants worth watching added below: **EasyMonitor**,
  **Tianji**, **Kener** (see the new-entrants block at the end of the tracked
  section). Context: Uptime Kuma is now ~89k★ and the top features pushing its
  users to alternatives — REST API, distributed multi-location probing,
  multi-user/SSO, PostgreSQL — are exactly SolidPing's differentiators.
