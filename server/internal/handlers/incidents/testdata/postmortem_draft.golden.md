# Post-mortem: #42 Payments are slow

- **Severity:** critical
- **Started:** 2026-11-29 09:58 UTC
- **Resolved:** 2026-11-29 11:30 UTC
- **Duration:** 1h 32m
- **Affected:** check Checkout API

## Summary

Checkout takes 30 s; customers complain on the support line.

## Timeline

- **2026-11-29 09:58 UTC** — Incident declared by @bob (via slack)
- **2026-11-29 10:01 UTC** — Acknowledged by @alice (via slack)
- **2026-11-29 10:08 UTC** — Escalated
- **2026-11-29 10:18 UTC** — Comment by @bob: Update (identified): the payment provider is rate limiting us
- **2026-11-29 10:28 UTC** — Published to a status page
- **2026-11-29 10:38 UTC** — Comment by Bob Martin: web note
- **2026-11-29 11:30 UTC** — Resolved by Bob Martin: provider lifted the limit

## Root cause

_To be written._

## Impact

_To be written._

## Action items

- [ ] _To be written._
