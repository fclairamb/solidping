# Entitlements

Per-organization entitlement limits and audit log

- [Get one organization's entitlements and audit trail (super admin)](/docs/api/get-admin-entitlements.md): `GET /api/v1/system/entitlements/{org}`
- [Get resolved entitlements for an organization](/docs/api/get-entitlements.md): `GET /api/v1/orgs/{org}/entitlements`
- [List entitlement change audits](/docs/api/list-entitlements-audits.md): `GET /api/v1/orgs/{org}/entitlements/audits`
- [List organizations with their resolved entitlements (super admin)](/docs/api/list-admin-entitlements.md): `GET /api/v1/system/entitlements`
- [Partially update an organization's entitlements](/docs/api/patch-entitlements.md): `PATCH /api/v1/orgs/{org}/entitlements`
- [Release an organization back to billing (super admin)](/docs/api/release-admin-entitlements.md): `DELETE /api/v1/system/entitlements/{org}`
- [Replace an organization's entitlements](/docs/api/set-entitlements.md): `PUT /api/v1/orgs/{org}/entitlements`
- [Write an organization's entitlements as an admin override (super admin)](/docs/api/set-admin-entitlements.md): `PUT /api/v1/system/entitlements/{org}`
