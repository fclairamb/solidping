# Teams: rights on status pages

Discussion #1257. Follows `2026-12-08-03` (teams).

## Problem
A team that owns its checks also owns the status page that shows them. With
rights on check groups only, it cannot edit that page.

## Proposal
- The team link (`2026-12-08-03`) gets a second entity type, `status_page`. A
  page does not belong to a check group: its sections can show several, so it
  gets its own link.
- Edit on a page: settings, appearance, sections, components, incident
  publications and status updates of that page, subscribers.
- Creating a page stays with the user role; an admin then links the team.
  Custom domains and kiosk tokens stay with admins, as today.
- A component a team adds to its page can only show checks and groups it can
  read (with guests, `2026-12-08-05`, that is not every check).
