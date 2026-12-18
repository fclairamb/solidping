# Teams

> A team is a named list of members of the organization. An admin links a team to a
> [check group](https://solidping.io/docs/features/check-groups.md) with a right, and the members of the team get
> that right on the group, on top of their role.

Teams are opt-in. An organization that never creates one works exactly as before,
and members with the **user** role or above see no change: they already edit
everything.

## What a team gives

The organization role stays the base, and **a team only adds rights**. Nothing is
ever taken away by a team.

A **viewer** in a team with the **edit** right on a group can:

- edit, clone and delete the checks of that group and of its sub-groups, and
  create new checks inside them;
- create, rename, move and delete the sub-groups of that group;
- edit the group itself (its name, description and escalation policy).

A sub-group inherits the teams of its parents, so a team linked to *Platform*
also edits *Platform → Payments → Card API*.

What a team right does not give:

- a new top-level group: it needs the user role (then an admin links the team);
- moving a check or a group out of the team's groups, or in from outside: a move
  needs the edit right on the source and on the destination;
- deleting or moving the linked group itself when it is a top-level group;
- linking or unlinking teams, which stays an admin task;
- anything else in the organization (integrations, status pages, members...).

The **view** right is accepted but changes nothing today: every member already
reads every check. It will matter with the guest role.

A personal access token has the rights of its owner, so a token owned by a viewer
in a team is a token scoped to that team's groups, for Terraform or a CI job.

## Managing teams

Admins manage teams under **Organization → Teams**: create a team, add members of
the organization to it, then give it a right on a check group. The edit page of a
check group lists the teams with a right on it, its own and the inherited ones.

Every change is recorded in the [audit log](https://solidping.io/docs/features/audit-log.md) as a `team.*` event:
`team.created`, `team.updated`, `team.deleted`, `team.members_changed` and
`team.links_changed`.

Deleting a team removes its members and its rights at once. Deleting a check group
removes the rights teams had on it.

## In the API

Checks and check groups carry `canEdit`, which says whether the caller may change
them. The dashboard uses it to hide the edit buttons, and a write outside the
caller's teams answers `403 FORBIDDEN`.

| Method | Path | Purpose |
|---|---|---|
| `GET` / `POST` | `/api/v1/orgs/{org}/teams` | List or create teams (admin) |
| `GET` / `PATCH` / `DELETE` | `/api/v1/orgs/{org}/teams/{team}` | Read, update or delete a team, by UID or slug (admin) |
| `PUT` / `DELETE` | `/api/v1/orgs/{org}/teams/{team}/members/{userUid}` | Add or remove a member (admin) |
| `PUT` | `/api/v1/orgs/{org}/teams/{team}/links` | Give a right: `{"entityType":"check_group","entityUid":"payments","access":"edit"}` (admin) |
| `DELETE` | `/api/v1/orgs/{org}/teams/{team}/links/check_group/{groupUid}` | Remove a right (admin) |
| `GET` | `/api/v1/orgs/{org}/check-groups/{uid}/teams` | The teams with a right on a group, inherited ones included (any member) |

The full reference is in the [API documentation](/docs/api).
