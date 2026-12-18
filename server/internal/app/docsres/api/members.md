# Members

Organization member management

- [Access review report](/docs/api/get-access-review.md): `GET /api/v1/orgs/{org}/access-review`
- [Add member to organization](/docs/api/add-member.md): `POST /api/v1/orgs/{org}/members`
- [Email a member asking them to set up their paging](/docs/api/send-member-paging-nudge.md): `POST /api/v1/orgs/{org}/members/{uid}/paging-nudge`
- [Get member details](/docs/api/get-member.md): `GET /api/v1/orgs/{org}/members/{uid}`
- [List organization members](/docs/api/list-members.md): `GET /api/v1/orgs/{org}/members`
- [List per-member paging coverage](/docs/api/list-member-coverage.md): `GET /api/v1/orgs/{org}/members/coverage`
- [Mark the access review done](/docs/api/complete-access-review.md): `POST /api/v1/orgs/{org}/access-review/complete`
- [Pre-provision an unverified paging contact for a member](/docs/api/add-member-contact.md): `POST /api/v1/orgs/{org}/members/{uid}/contacts`
- [Remove member from organization](/docs/api/remove-member.md): `DELETE /api/v1/orgs/{org}/members/{uid}`
- [Update member role](/docs/api/update-member.md): `PATCH /api/v1/orgs/{org}/members/{uid}`
