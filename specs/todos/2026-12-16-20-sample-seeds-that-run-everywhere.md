---
model: fable
effort: high
pr: sample-checks
---

# The first-boot samples avoid 1.1.1.1 and skip what this server cannot run

GitHub Issue: https://github.com/fclairamb/solidping/issues/1513

First of three specs for #1513, delivered in one PR (`pr: sample-checks`):

1. this one: which samples a fresh install seeds;
2. `2026-12-16-21`: a sample that never worked opens no incident, it is paused;
3. `2026-12-16-22`: the dashboard labels the samples and removes them in one click.

This one stands alone: it needs neither of the two others.

## Source

A German video tutorial ("Monitoring einfach gemacht: SolidPing - Unraid Tutorial", published
2026-11-02, https://www.youtube.com/watch?v=w2e5QZSYV7U) installs SolidPing on Unraid and logs
in for the first time. The issue was written from the auto-translated captions and asked to
check the screen before acting. Checked on 2026-12-16, frame by frame:

- The instance runs **v0.43.0** (version shown in the sidebar).
- At 1:20, on the first visit of the dashboard, it already reads "Probleme erkannt, 1 aktiver
  Vorfall", availability 24 h **78.26 %** in red, 11 checks.
- Around 6:55 the incidents list holds two open incidents, both on seeded samples:
  - `#1` **`http-cloudflare-dns` is down** ("Cloudflare DNS", `https://one.one.one.one`), 8
    failures;
  - `#2` **`icmp-cloudflare` is down** ("Cloudflare DNS (1.1.1.1)"), 1 failure.
- The events page right after shows the order: the samples created and the first login 10
  minutes before, incident `#1` created 2 minutes later, incident `#2` 3 minutes after that. No
  other sample has an incident.

So the two samples that failed are the two that target **Cloudflare's public resolver**. The
video does not show the error of either result, so the cause is not established. Both can have
one cause (this network cannot reach `1.1.1.1`), or two (no ICMP socket in the container for
the ping, and a DNS filter that refuses the name `one.one.one.one` for the HTTP check).

Done when a fresh install does not seed a sample that targets a public DNS resolver, and does
not seed a sample whose capability this server reports missing.

## Problem

- `checkerdef.SamplesToSeed` (`server/internal/checkers/checkerdef/interface.go:106-125`) seeds
  the `Default` samples marked `SeedOnInstall: true`. Today that is 11 checks. Three of them
  target a public DNS resolver:
  - `icmp-cloudflare`, host `1.1.1.1` (`server/internal/checkers/checkicmp/samples.go:48-58`);
  - `http-cloudflare-dns`, `https://one.one.one.one`
    (`server/internal/checkers/checkhttp/samples.go:196-206`);
  - `http-google-dns-json`, `https://dns.google/resolve?...` (`checkhttp/samples.go:218-237`,
    added after v0.43).
- A resolver address is the worst public target for a home network, which is where most fresh
  installs run (Unraid, a NAS, a Raspberry Pi):
  - DNS filters (Pi-hole, AdGuard Home and their blocklists) commonly refuse the DNS-over-HTTPS
    hostnames (`one.one.one.one`, `cloudflare-dns.com`, `dns.google`), so that a device cannot
    bypass them;
  - some routers and captive portals answer for `1.1.1.1` themselves.
  These are the likely causes, not verified ones (see Source). What is verified is that the two
  failures of the video are on the resolver targets and nowhere else.
- `server/internal/checkers/registry/seed_samples_test.go` enforces the seed list (types, 10 to
  15 checks, public IPv4 targets), but says nothing about resolvers.
- A seed is created whatever the server can do. `createSampleCheck`
  (`server/internal/jobs/jobtypes/job_startup.go:595-648`) inserts the row directly, without
  the placement step of the API, so the `icmp` capability is never looked at. Since
  v0.69 a worker that cannot open an ICMP socket no longer claims ICMP jobs
  (`server/internal/checkworker/checkjobsvc/plugin_scope.go:60-90`): on such a server the
  seeded ping never runs and turns to "No data" after 15 minutes
  (`models.StaleThreshold`). Since the image carries `CAP_NET_RAW` as a file capability (#1501,
  not released yet) this is rarer on Docker, but it still happens with `--cap-drop`,
  `no-new-privileges`, a restricted Kubernetes pod, or a native install run as a plain user.

## Why a spec

- It changes what every new install shows first, and which third parties a new install
  contacts (documented in `web/docs/docs/configuration/index.md:344`).
- The capability rule already exists for the API (`requiredCapabilities`,
  `server/internal/handlers/checks/placement.go:250-282`). The seed must reuse it, not grow a
  second copy.

## Proposal

### 1. No seed targets a public DNS resolver

- Remove `SeedOnInstall` from `icmp-cloudflare`, `http-cloudflare-dns` and
  `http-google-dns-json`. They stay in the create-check sample picker, unchanged.
- Seed these instead, so the dashboard keeps one ping and two HTTP checks (10 seeds in all):

  | Slug | Name | Target | Period |
  |---|---|---|---|
  | `icmp-solidping` | Ping solidping.io | `solidping.io` (the host the demo catalog already pings, `checkicmp/samples.go:14`) | 5 min |
  | `http-solidping` | solidping.io website | `https://www.solidping.io`, 2xx | 1 min |

  `http-github` stays. Do not add a new third party to the list: every install would probe it
  every minute. Before marking a target, run the sample once from a clean container
  (`docker run` of the image, default network) and check it answers: `solidping.io` must answer
  ICMP echo over IPv4. If it does not, seed `github.com` for the ping instead and say so in the
  PR.
- The JSONPath showcase (`http-google-dns-json`) is no longer seeded: no public JSON endpoint
  is both stable and not a resolver. It remains one click away in the sample picker.
- Add to `seed_samples_test.go` a test that fails when a seeded sample's config names a public
  resolver, as a whole string, a URL host or a `host:port`: `1.1.1.1`, `1.0.0.1`,
  `one.one.one.one`, `cloudflare-dns.com`, `8.8.8.8`, `8.8.4.4`, `dns.google`, `9.9.9.9`,
  `dns.quad9.net`. Reuse `configStrings`. It must fail on today's list (positive control: run
  it before changing the samples).
- The seed total stays between 10 and 15 (`TestSeededDefaultSamplesAreAFewPublicTypes`).

### 2. A seed whose capability this server lacks is not created

- Move the rule of `requiredCapabilities` to a place both callers can import without a cycle
  (for example `regions.RequiredCapabilities(checkType, config)`), and call it from
  `handlers/checks/placement.go` and from the startup job. One rule, two callers.
- In the startup job, `Default` seed only (`loadSamplesForChecker`,
  `job_startup.go:553-592`):
  - when this process runs checks (`jctx.AppConfig.NodeRoles().Runs(config.NodeRoleChecks)`),
    read its own capability report once with `egressreport.Current(ctx)`
    (`server/internal/checkworker/egressreport/egressreport.go:42`), the same value the worker
    row gets;
  - a `nil` report means "unknown": seed everything, as today (`egressreport.From` documents
    why nil is never read as "none");
  - otherwise skip a seed that requires a capability absent from the report, and log one INFO
    line per skipped seed with the slug, the missing capability and, for `icmp`, the remedy
    text `checkicmp.Fix` and `checkicmp.DocsURL`;
  - when this process does not run checks (a `jobs` or `api` node of a split deployment), the
    capability is unknown: seed everything. A ping that no worker can run then reads "No
    data", with no incident, as today.
- `samples.loaded` is still set (`job_startup.go:544-547`): a skipped seed is not retried at
  the next boot. The user who fixes ICMP later creates the ping from the sample picker.
- `Test` and `Demo` run modes are untouched: they seed everything they are given.

### 3. Docs

- `web/docs/docs/configuration/index.md:344` (`SP_SAMPLE_CHECKS`): the hosts a fresh install
  contacts stay Google, Cloudflare (now only the DNS record of `cloudflare.com`), GitHub and
  solidping.io. Update the sentence to exactly what the seed list targets.
- `server/internal/checkers/AGENTS.md:38-43`: add "not a public DNS resolver" to the rule for
  marking a sample `SeedOnInstall`, with the reason in one line.

## Tests

- `seed_samples_test.go`: the resolver test above, and the existing three still pass.
- Startup job (`server/internal/jobs/jobtypes/job_startup_test.go` or a file next to it), with
  an injected capability report:
  - report without `icmp`: every seed but the ICMP one is created, and `samples.loaded` is set;
  - report with `icmp`: the ICMP seed is created (positive control for the test above);
  - `nil` report: the ICMP seed is created;
  - process without the `checks` role: the ICMP seed is created.
- The moved capability helper keeps its existing tests
  (`server/internal/handlers/checks/placement_test.go` and friends) green.

## Acceptance Criteria

- [ ] A fresh install in normal run mode seeds no check whose config names a public DNS
      resolver, and a test enforces it.
- [ ] The seed list still counts 10 to 15 checks over the same five types, each verified to
      answer from a clean container of the image.
- [ ] On a server whose own capability report lacks `icmp`, the ICMP seed is not created and
      one log line says why and how to fix it.
- [ ] With an unknown report, or on a node that does not run checks, every seed is created.
- [ ] One capability rule serves the API placement and the seed.
- [ ] The `SP_SAMPLE_CHECKS` doc row lists the hosts actually contacted.
- [ ] `make lint` and `make test` pass.

## Open questions

1. **Which hosts replace the resolver targets?** Recommended: the table above, our own host for
   the ping and for one HTTP check. Trade-off: two more seeds reach solidping.io from every
   install (one already does, `tcp-solidping-https`), which a self-hoster may read as phoning
   home; it is documented and `SP_SAMPLE_CHECKS=false` turns every sample off. The alternative
   is only third parties (`github.com` for the ping, `https://www.google.com` for HTTP), which
   puts eight of the ten samples on two vendors.
2. **Keep a JSONPath sample in the seed?** Recommended: no, until we serve a small JSON
   document ourselves. Trade-off: the first dashboard no longer shows an assertion example.

## Resolved open questions

1. Replace the resolver targets with the table above: our own host for the ping and for one HTTP check; `SP_SAMPLE_CHECKS=false` turns every sample off, and the docs say so. (autopilot: recommended answer)
2. Do not keep a JSONPath sample in the seed until we serve a small JSON document ourselves. (autopilot: recommended answer)

## Closing the issue

This spec does not close #1513 on its own. The implementing PR delivers the three
`pr: sample-checks` specs and its body **must** carry one `Closes #1513` line.
