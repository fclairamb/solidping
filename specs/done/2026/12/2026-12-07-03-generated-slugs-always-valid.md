---
model: opus
effort: high
---

# A generated slug can break its own database constraint, and the dialogs hide the suffix

GitHub Issue: https://github.com/fclairamb/solidping/issues/1282

## Problem

Creating a check group with a name such as `DE`, `A`, `1`, `Été` or one with no
Latin letters (`日本`, an emoji) and no slug returned a 500:
`check_groups_slug_check` rejected the slug the server derived from the name
(`sanitizeSlug` in `checkgroups/service.go` never enforced the 3-character
minimum), and the driver error fell through `handleCreateError` to
`WriteInternalError`.

From the dashboard, only names with no ASCII letter or digit reached that path:
both New Group dialogs pre-filled the slug field from the name, so a short name
was caught by the client-side regex. That pre-fill had its own cost: the server
treats a pre-filled slug as one the user chose, so a taken slug came back as
"slug already exists" instead of the `-2` suffix the server applies to slugs it
generates.

Each resource carried its own copy of the derivation, with different gaps:

- check groups: no minimum length (this issue);
- groups auto-created by a check import: same derivation, no uniqueness check
  either, so two names deriving the same slug (`EU West`, `eu-west`) hit the
  unique index;
- checks: no minimum length after sanitizing;
- SLOs: a name with nothing usable was refused, and a second SLO with the same
  name was refused instead of suffixed;
- status pages and sections: already total since the earlier fix, with their
  own copy of the code.

The issue also listed slugs of 41-100 characters and suffix overflow past 40.
Those do not apply: migration 009 raised the constraint to 3-100 characters. The
400 message still said "3-40", which is fixed here.

## Decisions

- The 3-character minimum stays. Lowering it does not remove the need for a
  fallback (a name can normalize to nothing), and raising it again later would
  break every short slug created in between.
- A slug the caller typed is never renamed: taken is a 400 conflict, out of
  rule is a 400 validation error. Only a slug the server generates is suffixed.

## Proposal

- New package `server/internal/slugs`: `Rule{Min, Max, DigitFirst}`, with
  `Entity` (3-100, leading letter) shared by checks, groups, status pages and
  sections.
  - `Normalize` lowercases, folds accents (`Été` -> `ete`), collapses
    separators.
  - `Generate(name, fallback)` is total: empty -> fallback, too short ->
    `<slug>-<fallback>` (`DE` -> `de-group`), leading digits dropped.
  - `Suffix` and `Resolve` walk `-2` ... `-99` within the maximum length.
- Check groups, status pages, SLOs (2-64, digit first allowed) and import-created
  groups use it. Check slugs keep their `x` prefix for a leading digit (they
  derive from targets such as IP addresses) and get the minimum length.
- `POST /api/v1/orgs/:org/check-groups/slug-suggestion` `{name}` answers
  `{slug, base, taken}`: the slug a create with no slug would store now. A POST
  so it never shadows `GET /check-groups/:uid` for a group slugged like it.
- Both New Group dialogs stop pre-filling the slug. The field shows the
  suggestion as placeholder, and the help line says "This group will be created
  as `x`" or "`x` is already taken, so this group will be created as `x-2`".

## Acceptance Criteria

- [x] Creating a group named `DE`, `A`, `1`, `日本`, `🚀`, `Été` with no slug
      succeeds with a valid slug (SQLite enforces the same length window).
- [x] The same name twice gives `<slug>` then `<slug>-2`; a 100+ character name
      twice stays within 100.
- [x] A typed slug that is taken is a conflict; a typed slug of 2 characters is
      a validation error.
- [x] An import creating groups `DE`, `日本`, `EU West`, `eu-west` succeeds with
      four distinct valid slugs.
- [x] Two SLOs with the same name get `<slug>` and `<slug>-2`.
- [x] The suggestion endpoint matches what the following create stores.
- [x] Both dialogs show the suggested slug, including the suffix, before Create.

## Follow-up

The status page, SLO and check forms still pre-fill their slug field from the
name on the client, so they report "taken" where the server would suffix. Same
fix as the group dialogs, one form at a time.
