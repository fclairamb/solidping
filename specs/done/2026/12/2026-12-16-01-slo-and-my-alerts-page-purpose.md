---
model: sonnet
effort: medium
---

# SLOs and My alerts say what they are for

GitHub Issue: https://github.com/fclairamb/solidping/issues/1514

## Source

A German video tutorial of SolidPing (recorded on v0.43, read from auto-translated captions)
toured every tab. The reviewer hesitated on two pages:

- **SLOs**: "probably goals you can set for yourself and then have reports generated... this
  gives you an ID here".
- **My alerts** ("Meine Benachrichtigungen"): described as listing "all alerts that concern me",
  then a second page, "notifications and alerts", as "basically the overview page". The
  difference between the two was not clear.

Done when a first-time visitor can tell, from each page alone, what it is and when to use it,
and the German UI no longer gives one feature two names or two features one name.

## Problem

### SLOs

- The subtitle (`slos:layout.subtitle`, "Track availability targets and error budgets") is
  jargon for someone who does not already know what an SLO is. The form reuses it.
- The empty state (`slos:list.emptyHint`) gives no concrete example.
- The create form (`web/dash0/src/components/slos/slo-form.tsx`) asks for **Name**, then
  **Slug** ("URL-safe identifier"), then Scope, then Target. The slug is the "ID" the reviewer
  stumbled on: it comes second, before what the objective measures, though it is generated from
  the name and almost nobody needs to touch it.

### My alerts vs notification settings

- Two distinct pages: `/orgs/$org/me/notifications` (sidebar "My alerts", the history of every
  time you were paged) and `/orgs/$org/account/notifications` (Account › Notifications, how you
  get paged: email, push, Slack DM...).
- In German the sidebar item is "Meine Benachrichtigungen" (`nav:myAlerts`), its page title is
  "Meine Alarmierungen" (`common:myNotifications.title`), and the settings tab is
  "Benachrichtigungen" (`nav:notifications`). So one page has two names and two pages share
  the word "Benachrichtigungen". Check the other locales for the same collision.
- My alerts links to the settings page (a "Notification settings" button), but neither page
  says in words what the other one is for. My alerts has no docs link.

## Proposal

Copy and form-order changes in dash0 only. No route, API or navigation change.

1. **SLO page subtitle**: one sentence saying what an objective is and when to use it, e.g.
   "Set how available a check or group must be (99.9 % over a month) and see how much downtime
   you can still afford." Keep the existing docs link.
2. **SLO empty state**: a concrete example ("API up 99.9 % over the month: about 43 minutes of
   downtime allowed") and the "New objective" button inside the empty state.
3. **SLO form**: order the fields as what the objective measures first: Scope, Target (with a
   live sentence under it, "Check X must be up 99.9 % of the month, about 43 min of downtime
   allowed"), then Name. Move Slug into a collapsed "Advanced" section (still editable,
   still auto-derived). Edit mode keeps the same order.
4. **My alerts subtitle**: say what it is and how it differs from settings, e.g. "Every time
   SolidPing paged you for an incident, and whether it reached you. To change how you are
   paged, open Notification settings." Add a docs link if a docs page covers it, otherwise add
   a short section to `web/docs/docs/features/incidents.md` and link it.
5. **Account › Notifications subtitle**: a sentence pointing back: "To see past pages, open My
   alerts."
6. **One name per page, in every locale**: the sidebar label and the page title of My alerts
   match (DE e.g. "Meine Alarme"), and the settings tab uses a word that does not collide (DE
   e.g. "Benachrichtigungsmethoden" or "Alarmierungswege"). Apply to all dash0 locales (en,
   fr, de, es, zh, pt-BR, pt-PT); pt-BR follows the existing dashboard terms.

### Open option, not in scope unless decided before implementation

Merge My alerts into Account › Notifications as a "History" tab and drop it from the sidebar.
It removes the two-pages confusion for good and lightens the sidebar (#1515), but it moves a
page people may have bookmarked (keep a redirect from `/me/notifications`). Decide it together
with #1515.

## Acceptance Criteria

- [ ] SLO list subtitle and empty state rewritten as above, in every locale.
- [ ] SLO form shows Scope and Target first with the plain-words sentence; Slug sits under a
      collapsed "Advanced" section and is still auto-derived from the name on create.
- [ ] My alerts and Account › Notifications each say in one sentence what the other is for,
      with a link to it.
- [ ] Sidebar label and page title of My alerts are the same in every locale, and no locale
      uses the same word for My alerts and the notification settings tab.
- [ ] Locale parity and untranslated-value tests pass (`web/dash0/src/locales/*.test.ts`).
- [ ] Playwright: the SLO create flow still works with the new field order and the slug under
      Advanced; existing SLO and My alerts specs updated.
- [ ] Docs: `web/docs/docs/features/slos.md` matches the new form order; My alerts is
      documented where its subtitle links.
- [ ] Mobile layout checked for the SLO form and both notification pages.
