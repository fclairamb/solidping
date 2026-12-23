# Business Vision

> **Updated 2026-12-23.** Two decisions changed: SSO is available to everyone, self-hosted included, and the license is the AGPL-3.0, not a fair-code license. The published policy is the [pricing philosophy](../../web/docs/docs/pricing.md) page; it wins over this document wherever the two differ.

This document records the business posture of SolidPing — what we charge for, what we don't, and why. It exists to constrain product, license, and architecture decisions: if a future change is in tension with one of these principles, the change requires re-opening this document, not a quiet one-off feature gate.

## The four principles

### 1. The product is fully featured for everyone — with one narrow, named exception
We do not gate features behind a paid tier *for the purpose of pushing people to pay*. Self-hosters and free SaaS users get the same checks, the same alerting, the same status pages, the same retention, the same integrations, the same dashboards.

SSO (OIDC, SAML, LDAP) follows the same rule: it is in the same binary, for everyone. Security is not a luxury kept for the top plan.

The only exception:

- **Plan quotas are SaaS-only.** The hosted service runs on infrastructure we pay for, so its plans carry quotas. Self-hosted SolidPing has no limit on what is monitored.

Everything else lives in the open codebase, available to everyone, with no flags or feature gates whose purpose is to push payment.

### 2. Self-hosting is free, unrestricted, and strategic
Anyone may run SolidPing on their own infrastructure, with every feature and no limit on what they monitor. Self-hosting is not a degraded entry point we tolerate — it is a deliberate distribution channel.

Organizations with more than 30 users are asked to buy a license. It is a request based on trust, with no license key and nothing locked: see the [pricing philosophy](../../web/docs/docs/pricing.md).

The strategy: an engineer self-hosts SolidPing for their team, finds it useful, recommends it to peers, the tool spreads inside the company, and over time the company adopts the SaaS for the operational reasons in Principle 3. Free self-hosting is the on-ramp; SaaS is the destination for organisations that grow into it.

### 3. SaaS hosting is paid, and recommended
We charge for SolidPing.io. We also actively recommend it over self-hosting, on architectural grounds: **monitoring should not run on the same infrastructure it monitors**.

The pitch (Principle 5 below sharpens this further):

- **If your app and your monitor share an outage, your monitor failed at its only job.** That single sentence is the most honest version of why monitoring SaaS exists.
- **Multi-region probing**, hard to recreate with self-hosted workers in one DC.
- **Status pages that stay up when your stack goes down.** A status page on the same infrastructure as the thing it reports is the most-mocked outage trope in our industry.
- **Zero ops.** No Postgres to manage, no migrations, no version upgrades, no on-call rotation for the thing that's supposed to wake you up.
- **Meta-monitoring** (TLS expiry, certificate transparency, DNS reachability) — annoying to do for yourself, trivial for us.

Pricing tiers are defined in `2026-01-03-saas-pricing.md` and calibrated to make SaaS the easy default for most customers.

### 4. SolidPing is open source, under the AGPL-3.0
The AGPL is an OSI-approved license, which makes SolidPing easier to adopt, package and recommend. Anyone who offers a modified SolidPing over a network must publish their changes.

We accept the consequence: a third party may legally sell a hosted SolidPing. Our answer is not the license but the service: solidping.io is the canonical option, and we own the brand, the docs and the pace of releases.

An earlier version of this document recommended the FSL, a source-available license with a two-year non-compete clause. That is dropped: it would have cost the open source status.

## What this implies for self-hosting

- Self-hosters get **the same binary** as the SaaS, full featured, SSO included.
- No license keys and no paid features for self-host.
- Optional, opt-out telemetry for product analytics — anonymous version, OS, rough volume bucket. Documented clearly with a single env var to disable. The point is to learn what users do, not to gate.
- Organisations that cannot use a SaaS (defence, certain healthcare, high-regulation finance) can self-host with SSO. They are a long-term target, not a top priority.

## What this implies for SaaS

The pitch is **not** "more features than self-hosted" — that's untrue. The pitch is *operational and architectural*:

1. **Independent failure domain** is the headline. Lead with it. The status page that stays up when your stack goes down is a concrete, memorable proof of the abstract principle.
2. **Multi-region probes from machines you don't run.** Geographic diversity, latency views, uptime SLOs that mean something globally.
3. **Zero ops, zero on-call for the monitor itself.** The monitor must outlive the things it watches; that means *someone else* must operate it.
4. **Meta-monitoring** that's tedious to wire up by hand: TLS/certificate expiry, DNS reachability, certificate transparency log changes.
5. **Cheaper than the people-time to maintain a self-hosted monitor at scale.** Past trivial volume the engineering hours to maintain Postgres, workers, runbooks, and upgrades exceed the SaaS subscription cost. State this with numbers.

AI / LLM features (anomaly summarisation, log correlation, runbook suggestions) would join the exception in Principle 1 *if and when we ship them*: SaaS-only because per-token inference cost makes "free for everyone" impossible. Adding such features requires updating this document.

## What this implies for the codebase

- One codebase and one binary for self-hosters and the hosted service, which runs it in SaaS mode (`SP_DEPLOYMENT_MODE=saas`). Billing lives in a separate service.
- No feature flags whose purpose is "OSS user can't do this." Feature flags are for genuine A/B tests or rollout staging.

## Honest opinion: tensions and risks

1. **Revenue depends mostly on SaaS conversion.** Every feature is free when self-hosted, and the license asked above 30 users relies on trust. If SaaS conversion is weaker than projected, there is little else to fall back on. Validate it early.

2. **SSO no longer pushes anyone to the SaaS.** It was the usual enterprise conversion lever, and we give it up on purpose. The hosted service has to win on operations alone (Principle 3).

3. **The viral / bottom-up adoption bet is real but slower for monitoring than for collaboration tools.** Slack, Notion, Figma spread bottom-up because every additional user multiplies the value. Monitoring spreads more slowly: an engineer adds a check for their service, but the check doesn't gain value when their colleague also adds one — the network effect is weaker. Bottom-up still works for monitoring (PagerDuty, Datadog, New Relic all have stories) but the timeline is "quarters" not "weeks." Plan funding accordingly.

4. **A reseller can undercut us.** The AGPL allows it. The mitigation is brand and ergonomics: we ship faster than any reseller could, and we own the docs, the integrations, and the community.

5. **Exception creep is the Principle 1 risk.** Someone will regularly propose keeping audit logs, RBAC, or compliance reports for the SaaS. The discipline: each addition requires updating *this document*.

6. **The free-forever self-host means we lose product signals unless telemetry exists.** If we can't see how features are used, we'll over-prioritise what SaaS users do (a non-representative sample). Build optional telemetry from day one, with a clear opt-out, and use it to drive roadmap rather than billing.

7. **"Cannibalisation" is now strategy, not risk.** Easy self-hosting is the funnel. The risk is not that self-hosters cannibalise SaaS revenue — it's that they *never* convert. Mitigate by making the operational argument (Principle 3) genuinely compelling. If it is weak, conversion stalls.

## Open questions

- Do we ship telemetry on by default? Recommend: yes, anonymous, version + rough volume bucket + feature-use counters, opt-out via a single env var, documented prominently in the README.
- How does the SaaS free tier interact with self-hosting? Today the pricing doc lists a SaaS Free tier (30 endpoints, 10 checks/min). If self-hosting is genuinely friction-free, the SaaS Free tier exists mostly as a try-before-buy funnel — should we keep it, or push everyone to either self-host or pay? Recommend: keep it; it is the friction-free way to evaluate the SaaS pitch (multi-region, zero-ops) without commitment.
- Where does compliance reporting (SOC 2 attestations, audit-log streaming destinations) sit? It is a feature of the SaaS by virtue of where the data lives, but the *code* should remain in the open core. Self-hosters can stream audit logs anywhere they like.
- AI / LLM features: when we ship the first one, this doc must be updated to add it as an exception under Principle 1.

## Related
- `2026-01-03-saas-pricing.md` — current pricing tiers.
- `2026-05-03-oss-vs-paid-code-separation.md` — research on how peer products implement open-core vs fair-code separation.
