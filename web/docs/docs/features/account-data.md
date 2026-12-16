---
sidebar_position: 19
title: Your account data
---

# Your account data

Every user can download or delete their own account from
**Account > Profile**, without asking an administrator.

## Download your data

**Download my data** saves a JSON file with the personal data held about the
account: profile, organizations and roles, notification contacts, linked sign-in
providers, passkeys, sessions and tokens (dates only), signup attribution and
preferences. Password hashes, two-factor secrets and token values are never
included.

The same file is available from the API:

```bash
curl -H "Authorization: Bearer $TOKEN" https://solidping.acme.com/api/v1/auth/me/export
```

`$TOKEN` is a session token (from the dashboard or `sp auth login`). A personal
access token is bound to one organization while the export covers all of them,
so it gets `403 PAT_FORBIDDEN`.

Checks, incidents and results belong to the organization, not to the person:
export them from the organization.

## Delete your account

**Delete my account** asks you to type your email address, then:

- deletes your notification contacts, sign-in providers, passkeys, sessions and
  tokens, and your memberships;
- erases your name, email, avatar, password and two-factor settings from the
  user record, which is kept only as an anonymous placeholder so that the
  history of each organization (incidents you acknowledged, for example) stays
  consistent.

If you are the only owner of an organization, the deletion is refused and names
the organization: delete it or make someone else owner first.

API: `DELETE /api/v1/auth/me` with `{"email": "<your email>"}`. A personal
access token or an impersonation session cannot delete an account.

## Deleted organizations

A deleted organization is kept for 30 days, then purged with everything it owns
(checks, results, incidents, status pages, subscribers, agents). Its stored
files go with it: screenshots, reports, logos, favicons, attachments and result
archives are deleted from file storage (local directory or S3 bucket) before
the rows. The purge runs by the cleanup job, which runs every two hours. If the
file storage cannot be reached, the organization is kept and the next run tries
again.
