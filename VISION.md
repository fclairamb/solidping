# Vision

**SolidPing answers one question: does it work, or not?**

It is a dedicated checking tool, open to everyone, from a hobbyist's home server to a very large company.

## Checks, and nothing more sophisticated

A check looks at a service, from the outside whenever possible, the way its users or its clients do, and gives a verdict. Some checks look from the inside (the disk of a host, a systemd unit) or wait for a signal (a heartbeat). Everything else in SolidPing serves that verdict:

- **Knowing what to check**: discovery suggests checks, the user picks. It creates checks by itself only where the user asked for it. A forgotten service is an outage nobody sees.
- **Reaching it**: many check types, several regions, private agents.
- **Trusting it**: confirmations and retries, so that an alert means something.
- **Acting on it**: incidents, on-call, notifications, status pages.

Dependencies between services help to act: one alert instead of twenty when a shared database goes down, and a view of what is affected. The links are declared or confirmed by the user; SolidPing does not guess the cause of an outage.

Discovery and dependencies are both optional.

"Does it work?" includes "does it work well enough?". A service that answers too slowly, or one time out of three, does not really work for its users: that is why a check can also report a warning or a degraded state. The rule stays explicit and set by the user, never a score to interpret.

A failed check should also show what it saw: the status code, the error, the timing, a screenshot. That is the evidence behind the verdict, not an analysis of the cause.

### What SolidPing is not

- A log, trace or metrics platform.
- An APM that instruments the code of an application.
- A root-cause or anomaly-detection engine.
- A remediation tool. SolidPing does not repair anything today: it hands the incident, with its evidence and context, to the tools and AI agents you plug into it, and they do the repair.

Good tools exist for these. SolidPing tells you that something is broken, then lets you open them.

## For everyone

- **Hobbyists** and people trying things at home
- **Small companies**
- **Medium companies**
- **Large and very large companies**

They all ask the same question, so they get the same product: same code and every feature, on the hosted service or on their own server, where every feature is free. What changes is the scale: the number of checks, of people, of regions. The hosted service has quotas, and checks that look inside a machine (`docker`, `host`, `systemd`) need a private agent there.

Very large, highly regulated companies are a long-term target, not a top priority today.

Serving everyone has a cost, and one rule keeps it under control: **the needs of the largest must never complicate the life of the smallest.**

- The first check runs within minutes, with one binary and no external dependency.
- The architecture stays simple on purpose. Any extra component is optional.
- Advanced features are opt-in: whoever does not use them sees no change.
- The defaults suit someone who will never open the settings.

## Deciding on a feature

1. Does it help to know whether something works, to trust that answer, or to act on it? If not, it does not belong in SolidPing.
2. Can a hobbyist ignore it entirely? If not, it needs another design.
3. Do people actually need it? Every addition slows down the rest, so an idea without demand stays a discussion until there is some.
4. Does it hold with thousands of checks? If not, it is not finished.
