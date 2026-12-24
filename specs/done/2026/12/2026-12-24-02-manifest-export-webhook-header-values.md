---
model: opus
effort: medium
---

# The organization export returns the webhook header values in clear

## Problem

Found by the security scan of 2026-12-24 (finding N1).

Severity: Low. Who can trigger it: an org admin who exports the organization as a manifest and shares or commits the file. The values then reach anybody who can read that file. Nobody gains access through the API: an admin may already read these values.

- A generic `webhook` integration has two header maps: `secretHeaders`, sealed at rest, and the plain `headers`, stored in the public settings. The plain one can carry an `Authorization` value set before `secretHeaders` existed. `connectionCredentialHeaderFields` (`server/internal/crypto/credentials/conn_secrets.go`) declares it a credential for that reason, and nothing refuses such a header there today: `validateSecretHeaders` (`server/internal/handlers/integrations/audit_stream.go:627`) only checks that a name is not in both maps.
- The API hides these values from everybody below admin: `MaskCredentials` (`server/internal/handlers/integrations/credential_mask.go:54`) keeps the header names and masks the values.
- The export does not. `exportChannels` (`server/internal/handlers/manifestapply/export.go:92-108`) drops the declared secret keys and, since #1789, masks the credential URLs. It never reads `ConnectionCredentialHeaderFields`, so `settings.headers` leaves as stored, in a document marked `"secrets": "stripped"`.
- The plan of an apply has the same gap: `maskedKeys` (`server/internal/handlers/manifestapply/channels.go:279`) does not list the header maps, so a changed `headers` prints its old and new values. A plan often ends up in a CI log.
- A manifest is made to be committed to git, so a leaked value stays in the history.

## Proposal

1. In `exportChannels`, mask the values of each key of `credentials.ConnectionCredentialHeaderFields(row.Type)`: keep the names, replace every value by `notifications.CredentialURLMask`. Share `maskHeaderValues` with `credential_mask.go` instead of copying it.
2. In `planChannel`, make an applied export a no-op, as for the URLs: a header whose value is exactly the mask stands for the stored value of the same name. Match the names without regard to case. Work per header, so a manifest can change one header and keep the others masked.
3. Never store the mask. A masked header with no stored value is refused, on create and on update, with an error that names the header and says to give a real value or to move it to `secretHeaders`.
4. In `maskedKeys`, add the header keys, so that a plan never prints them.
5. Keep refusing a `${param:}` / `${env:}` reference under `headers` (`channelRefKeys`): `secretHeaders` is the place for one. The error should say so.
6. Say in the docs of the manifest that header values are masked in an export, and that `secretHeaders` is where a credential belongs.

## Tests

- `server/internal/handlers/manifestapply/service_test.go`:
  - regression: the export of a webhook with a plain `Authorization` header contains the header name and not its value, checked on the whole JSON document. It fails before the fix.
  - regression: a dry-run apply that changes this header shows `***` for both values. It fails before the fix.
  - applying the export back changes nothing, and the stored value is intact.
  - a manifest that changes one header and leaves another masked updates the first and keeps the second.
  - a masked header is refused on create, and on update when the stored channel lacks it. Nothing is written.
  - positive control: a setting that is not a credential is still exported as stored, and a real header value in a manifest is still applied.
- `server/internal/handlers/integrations`: the masking for non-admins is unchanged after sharing the helper.

## To verify

- Whether the Terraform provider, the Ansible collection or `sp` read `settings.headers` from the export rather than from the integrations API.
