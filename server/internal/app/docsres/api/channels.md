# Channels

Notification channels / integrations and per-check bindings

- [Bind a single channel to a check](/docs/api/add-check-channel.md): `POST /api/v1/orgs/{org}/checks/{check}/channels/{connection}`
- [Clear a member's identity on an integration](/docs/api/delete-integration-identity.md): `DELETE /api/v1/orgs/{org}/integrations/{uid}/identities/{userUid}`
- [Create a notification channel](/docs/api/create-channel.md): `POST /api/v1/orgs/{org}/channels`
- [Delete a notification channel](/docs/api/delete-channel.md): `DELETE /api/v1/orgs/{org}/channels/{uid}`
- [Get a notification channel](/docs/api/get-channel.md): `GET /api/v1/orgs/{org}/channels/{uid}`
- [List channels bound to a check](/docs/api/list-check-channels.md): `GET /api/v1/orgs/{org}/checks/{check}/channels`
- [List member identity mappings for an integration](/docs/api/list-integration-identities.md): `GET /api/v1/orgs/{org}/integrations/{uid}/identities`
- [List notification channels](/docs/api/list-channels.md): `GET /api/v1/orgs/{org}/channels`
- [Re-run the member identity auto-match](/docs/api/sync-integration-identities.md): `POST /api/v1/orgs/{org}/integrations/{uid}/identities/sync`
- [Replace the full set of channels bound to a check](/docs/api/set-check-channels.md): `PUT /api/v1/orgs/{org}/checks/{check}/channels`
- [Resolve an AI agent (A2A) Agent Card](/docs/api/resolve-a-2-a-agent-card.md): `POST /api/v1/orgs/{org}/integrations/a2a/resolve-card`
- [Rotate a webhook channel's signing secret](/docs/api/rotate-channel-secret.md): `POST /api/v1/orgs/{org}/channels/{uid}/rotate-secret`
- [Send a sample notification through a channel](/docs/api/test-channel.md): `POST /api/v1/orgs/{org}/channels/{uid}/test`
- [Set a member's identity on an integration](/docs/api/set-integration-identity.md): `PUT /api/v1/orgs/{org}/integrations/{uid}/identities/{userUid}`
- [Unbind a single channel from a check](/docs/api/remove-check-channel.md): `DELETE /api/v1/orgs/{org}/checks/{check}/channels/{connection}`
- [Update a notification channel](/docs/api/update-channel.md): `PATCH /api/v1/orgs/{org}/channels/{uid}`
