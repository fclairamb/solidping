# Owners can hide the public page's subscription widget

Takes over PR #1251 by @matheusfenolio, which added a `show_subscriptions`
column for the same purpose.

## Problem

The public status page always renders the visitor subscription widget
(`web/status0/src/components/shared/subscribe-widget.tsx`: email double opt-in
and the RSS/Atom link). Some owners do not want visitors to sign up on their
page, and there is no way to turn it off.

## Decision

A new `subscriptions` section in the existing `status_pages.settings` JSON,
not a column. The flag is read only while rendering the page, which is the
rule in `wiki/conventions/database.md` ("Column or `settings` JSON?"). No
migration.

- `settings.subscriptions.hidden` (bool, default false). An absent section,
  like `hidden: false`, shows the widget, so every existing page keeps it.
- Same PATCH semantics as `settings.theme`: the section is replaced as a whole,
  `null` resets it, unknown keys are rejected.
- It only hides the widget. The subscribe endpoints, existing subscribers and
  the feeds are unchanged.
- Carried on admin and public payloads (`settings.subscriptions`). status0
  skips the widget when `hidden` is true.
- dash0: a "Show Subscriptions" switch in the page form (create and edit), in
  the five locales.
- MCP: `hideSubscriptions` on `create_status_page` and `update_status_page`.
- OpenAPI: `SubscriptionsSettings` under `StatusPageSettings`. The generated
  client is left to the batch regen (`wiki/conventions/generated-client.md`).

## Acceptance criteria

- A page created without the section shows the widget; its public payload has
  no `settings.subscriptions`.
- `PATCH {"settings":{"subscriptions":{"hidden":true}}}` hides the widget and
  leaves `settings.theme` and `settings.availability` untouched.
- `PATCH {"settings":{"subscriptions":null}}` shows it again.
- Tests: `server/internal/handlers/statuspages/subscriptions_settings_test.go`.
