# Membership Requests

Requests to join an organization (requester and admin sides)

- [Approve a membership request](/docs/api/approve-membership-request.md): `POST /api/v1/orgs/{org}/membership-requests/{uid}/approve`
- [Cancel one of the caller's membership requests](/docs/api/cancel-membership-request.md): `DELETE /api/v1/auth/membership-requests/{uid}`
- [List an organization's membership requests](/docs/api/list-org-membership-requests.md): `GET /api/v1/orgs/{org}/membership-requests`
- [List the caller's own membership requests](/docs/api/list-my-membership-requests.md): `GET /api/v1/auth/membership-requests`
- [Reject a membership request](/docs/api/reject-membership-request.md): `POST /api/v1/orgs/{org}/membership-requests/{uid}/reject`
- [Request to join an organization](/docs/api/create-membership-request.md): `POST /api/v1/auth/membership-requests`
