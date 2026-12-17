# Discovery

Network discovery scans and suggested checks

- [Cancel a discovery scan](/docs/api/cancel-discovery-scan.md): `POST /api/v1/orgs/{org}/discovery/scans/{jobUid}/cancel`
- [Dismiss a single discovered check](/docs/api/dismiss-discovered-check.md): `DELETE /api/v1/orgs/{org}/discovery/checks/{uid}`
- [Dismiss a whole group of discovered checks](/docs/api/dismiss-discovered-group.md): `DELETE /api/v1/orgs/{org}/discovery/checks`
- [Get a discovery scan with progress](/docs/api/get-discovery-scan.md): `GET /api/v1/orgs/{org}/discovery/scans/{jobUid}`
- [List discovered (suggested) checks](/docs/api/list-discovered-checks.md): `GET /api/v1/orgs/{org}/discovery/checks`
- [List discovery scans](/docs/api/list-discovery-scans.md): `GET /api/v1/orgs/{org}/discovery/scans`
- [List registered discovery types](/docs/api/list-discovery-types.md): `GET /api/v1/orgs/{org}/discovery/types`
- [Promote discovered checks into real checks](/docs/api/promote-discovered-checks.md): `POST /api/v1/orgs/{org}/discovery/checks/promote`
- [Start a discovery scan](/docs/api/start-discovery-scan.md): `POST /api/v1/orgs/{org}/discovery/scans`
