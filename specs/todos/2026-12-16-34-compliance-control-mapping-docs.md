---
model: fable
effort: high
---

# The docs do not say which ISO 27001 and SOC 2 controls SolidPing helps with

GitHub Issues: https://github.com/fclairamb/solidping/issues/1432 and
https://github.com/fclairamb/solidping/issues/1444 (§4)

Part 5 of five (see the table in `2026-12-16-30-monitoring-coverage-report.md`).
Docs only, no code. **Implement it last of the parts that are scheduled** (it has the
highest number, so `/implement-todos` reaches it last): it links the features the other
parts deliver.

## Source

- Issue #1432: a page "Using SolidPing for ISO 27001" with a control mapping table, recipes,
  SolidPing as a supplier, and what SolidPing does not do.
- Issue #1444 §4: "Extend the #1432 page so one table maps both ISO 27001 Annex A and the
  SOC 2 Trust Services Criteria. Explain the subservice organization point (CC9.2)."

#1432 has no spec and no page yet, so this spec delivers both at once: writing the ISO page
first and reworking its table a week later would be two passes over the same content.

## Problem

A customer preparing ISO 27001 or SOC 2 has to show their auditor which controls their
tooling supports. SolidPing supports several, and the docs say so in one line of
`web/docs/docs/features/audit-log.md` and in a column of the evidence pack table
(`web/docs/docs/features/evidence-pack.md`, Annex A only). Somebody searching "ISO 27001
monitoring" or "SOC 2 uptime monitoring evidence" finds nothing from us, and a customer
has to build the mapping alone.

## Why a spec

A page whose every line is a claim an auditor may read. Each row must point at a feature
that exists in the released product, and the wording must not promise compliance.

## Proposal

### 1. The page

`web/docs/docs/guides/iso-27001-soc-2.md`, title "Using SolidPing for ISO 27001 and SOC 2",
in the Guides category, with a `description` that carries both names. One page, not two:
the features and the evidence are the same, only the control identifiers differ.

Sections, in this order:

1. **What this page is.** Three sentences: SolidPing gives evidence for monitoring,
   incident handling, change tracking and access to the monitoring tool itself. Using it
   does not make anyone compliant. The control owner and the auditor decide what is enough.
2. **Control mapping** (§2 below).
3. **Where the evidence comes from**: the evidence pack per period, the audit log and its
   export, the access review, and, when they are merged, the monitoring coverage report
   (part 1), the evidence API and token (part 4), SIEM streaming (#1431). One short
   paragraph each with a link. For SOC 2 Type II, one paragraph on the observation window:
   generate a pack per quarter, and raise the audit retention at the start of the window
   (part 3, when merged; otherwise the server setting `SP_AUDIT_RETENTION_DAYS`).
4. **Recipes** (§3).
5. **SolidPing as your supplier** (§4).
6. **What SolidPing does not do** (§5).

### 2. Control mapping

One table. Columns: what you need to show, SolidPing feature (linked), ISO 27001:2022
Annex A, SOC 2 Trust Services Criteria, what to hand to the auditor.

Starting rows. Verify each against the code and the docs before writing it, drop a row
whose feature is not in a released version, and link every feature page:

| What you need to show | Feature | Annex A | SOC 2 | Evidence |
|---|---|---|---|---|
| Systems are monitored for anomalies | Checks, regions, private locations | 8.16 | CC7.2, A1.1 | `inventory.csv`, `availability.html` |
| Every alert reaches someone | Escalation policies, on-call, monitoring coverage report (part 1) | 5.24, 8.16 | CC7.2, CC7.3 | `coverage.csv` |
| Incidents are handled and reviewed | Incidents, acknowledgement, post-mortems, incident insights | 5.24 to 5.27 | CC7.3, CC7.4, CC7.5 | `incidents.csv`, `incidents.html`, post-mortems |
| Availability objectives are met | SLOs, error budgets, uptime reports | 5.30 | A1.1, A1.2 | `availability.html` |
| Changes are tracked | Check version history, config as code, maintenance windows | 8.32 | CC8.1 | `changes.csv` |
| Activity is logged and kept | Audit log, export, retention, SIEM streaming (#1431) | 8.15 | CC7.2, CC4.1 | `audit-log.csv` |
| Access is controlled and reviewed | Roles, teams, access review | 5.15, 5.18 | CC6.1, CC6.2, CC6.3 | `access-review.csv` |
| Authentication is strong | OIDC, SAML, LDAP, TOTP, passkeys, 2FA requirement | 8.5 | CC6.1, CC6.6 | `access-review.csv` (2FA column) |
| Suppliers are monitored | Vendor status page checks | 5.22 | CC9.2 | check results, incidents |
| Certificates and domains do not expire | TLS certificate and domain expiry checks | 8.24 | CC6.7 | check results |
| Backups run | Heartbeat checks on backup jobs | 8.13 | A1.2 | check results, incidents |
| Customers are told about incidents | Status pages, subscribers | 5.14 | CC2.3 | status page history |

The control identifiers above are a starting point written from memory of the two
frameworks. Check each against the published texts (ISO/IEC 27001:2022 Annex A, the AICPA
2017 Trust Services Criteria with the 2022 points of focus) and correct them. A wrong
identifier on this page is worse than a missing one.

Under the table, one sentence: the same table, file by file, is in the evidence pack page.
Then add a "SOC 2" column to the table of `features/evidence-pack.md` so that both pages
agree, and add the criteria to the `README.html` of the pack only if that is a small change
in `server/internal/handlers/evidencepack/html.go` (it lists the Annex A controls per file
today). If it is not small, leave the README and say so in the PR.

### 3. Recipes

Four short how-tos, each five to ten lines with the check type, the settings that matter
and what lands in the evidence pack:

- "Prove your backups run": a heartbeat check per backup job.
- "Certificate and domain hygiene": certificate and domain expiry checks.
- "Monitor your suppliers": vendor status page checks.
- "Evidence for availability objectives": an SLO and the quarterly pack.

Link the existing feature pages rather than repeating them.

### 4. SolidPing as your supplier

- **Hosted**: SolidPing is a supplier in your ISO 27001 scope (Annex A 5.19 to 5.23) and,
  for SOC 2, a vendor under CC9.2. If you rely on it for a control of your own report, your
  auditor may treat it as a subservice organization, and will ask for its assurance report.
  State plainly what the security page of the website states about certifications and
  reports at the time of writing (`https://www.solidping.io/legal/security`, source in the
  `solidping-website` repo, `src/pages/legal/security.md`). The issue says SolidPing holds
  no SOC 2 report today: write that only if the security page says the same, and if the two
  disagree, stop and ask. Link the security page, the DPA (`/legal/dpa`) and the
  sub-processors (`/legal/subprocessors`).
- **Self-hosted**: the software runs in your own infrastructure, under your own controls.
  No monitoring data leaves it unless you configure it to. SolidPing is then software you
  operate, not a service provider in your report.

### 5. What SolidPing does not do

A short list: no certification or attestation of the customer's systems, no policy
documents, no risk register, no vulnerability scanning, no log collection from the
customer's own systems. It monitors availability and behaviour from outside and from
private locations, and keeps the record of how incidents were handled.

### 6. Rules for the wording

- Never "compliant", "certified" or "guarantees" about the customer. Use "supports",
  "gives evidence for", "helps you show".
- Name no compliance vendor, auditor or customer (`AGENTS.md`: use `acme`). No competitor
  comparison.
- Every feature is named with the version that introduced it when it is recent
  (`Since vX.Y`), and nothing unreleased is described as available. A row whose feature is
  merged but not yet released at the time of the PR carries the version of the release that
  will contain it only if that release is being cut; otherwise leave the row out and list it
  in the PR body.

### 7. Around the page

- Link it from `features/evidence-pack.md`, `features/audit-log.md`,
  `features/access-review.md` and the security configuration page.
- French translation (`web/docs/i18n/README.md`), manifest updated.
- `llms.txt` picks the page up by itself: check that it is listed after a docs build.

## Out of scope

- SolidPing's own SOC 2 or ISO 27001 certification: a business decision.
- A pre-filled security questionnaire: it belongs to the `solidping-website` repo and to
  the business side. Note it in the PR as a follow-up, do not write it here.
- Marketing pages on `www.solidping.io`.
- Other frameworks (HIPAA, PCI DSS, DORA, NIS 2).

## Tests

- `make build-docs DOCS_LOCALES=en,fr` passes, no broken link.
- Every link in the mapping table resolves to an existing docs page.
- `make lint-docs-media` if an image is added.
- A reviewer check, written in the PR body: for each row, the file and line (or docs page)
  that proves the feature exists.

## Open questions

1. **One page or two?** Recommended: one page with both names in its title. Two pages would
   repeat the table, and a team often prepares both frameworks.
2. **Guides or Features?** Recommended: Guides, as #1432 proposed. It combines features for
   a job; it is not a feature.
3. **The statement about SolidPing's own reports.** Recommended: mirror the website's
   security page word for word and link it, so that there is one source to update when it
   changes.

## Resolved open questions

1. **One page or two?** one page with both names in its title. Two pages would repeat the table, and a team often prepares both frameworks. (autopilot: recommended answer)
2. **Guides or Features?** Guides, as #1432 proposed. It combines features for a job; it is not a feature. (autopilot: recommended answer)
3. **The statement about SolidPing's own reports.** mirror the website's security page word for word and link it, so that there is one source to update when it changes. (autopilot: recommended answer)

## Closing the issues

The implementing PR body carries `Closes #1432` and `Part of #1444`. It does not close
#1444: the connectors of its §1 step 2 are not specified yet.
