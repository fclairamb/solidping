---
model: sonnet
effort: medium
pr: check-templates
---

# Check templates: the PR carries real screenshots, not the mockup drawings

GitHub Issue: https://github.com/fclairamb/solidping/issues/1592

Last of five specs for #1592 (`pr: check-templates`). Do it after `2026-12-17-30` to
`2026-12-17-33` are implemented: it needs the screens to exist.

## Source

The specs were reviewed with nine drawings of the screens, made in a design tool before any
code existed. They were committed under `specs/assets/2026-12-17-check-templates/`, linked from
a `## Mockups` section in each of the four specs, and shown in the PR description. They did their
job for the review. They must not ship: a drawing is not evidence that a screen works, and the
repository does not keep images of screens that were never built.

## Rule

The PR that delivers `pr: check-templates` must not contain any of the mockup drawings, and
must show screenshots of the screens as they were actually built.

### 1. Remove the drawings

- Delete the directory `specs/assets/2026-12-17-check-templates/` and its nine PNG files. If
  `specs/assets/` is then empty, delete it too.
- Remove the `## Mockups` section from `2026-12-17-30`, `-31`, `-32` and `-33` (the heading, the
  note under it, the captions and the image lines), before the specs move to `specs/done/`.
- Remove the `## Mockups` section from the PR description.
- No image made in a design tool stays anywhere in the tree or in the PR description.

### 2. Add real screenshots

Take them with Playwright against a server built from the PR branch (a side-car server in test
mode, never the `:4000` devloop: `wiki/testing/local-e2e.md`). One screenshot per screen that
the drawings covered:

| # | Screen | Spec |
|---|---|---|
| 1 | The checks list with the row menu open on "Save as template…" | `-30` |
| 2 | The "Save as template" form | `-30` |
| 3 | The template page (address, definition, allowed hosts, linked checks) | `-30`, `-31`, `-33` |
| 4 | A new check from a template, with its inputs to fill in | `-30` |
| 5 | "Update linked checks": the plan, before it is applied | `-31` |
| 6 | The share page (visibility, link, button snippet, download) | `-32` |
| 7 | `/d/add` on a desktop (1280 px wide) | `-32` |
| 8 | `/d/add` on a phone (390 px wide) | `-32` |
| 9 | The review of a template that comes from a URL, with the allowed-hosts warning | `-32`, `-33` |

- A screenshot shows what was built. It does not have to match the drawing: where the two
  differ, the implementation and the spec text are right, and the drawing is forgotten.
- A screen that the implementation merged into another, renamed or dropped is shown as it is
  now, with one line in the PR description saying what changed.
- Sample data follows the repository rule: `acme`, `acmetech`, `alice`, never a real company,
  user or organization.
- The images go on the orphan `pr-media` branch, under the number of the PR, as for every other
  PR. They are not committed to the PR branch.
- The PR description shows them in a `## Screenshots` section, in the order of the table above.

## Acceptance

- `git diff --stat origin/main...HEAD` lists no image file, and no path under `specs/assets/`.
- `grep -rn "specs/assets/2026-12-17-check-templates" .` finds nothing.
- None of the five specs contains a `## Mockups` section.
- The PR description has a `## Screenshots` section with the nine screens (or the documented
  equivalent), every image served from the `pr-media` branch, and no `## Mockups` section.

## Open questions

None.
