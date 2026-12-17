# Support

Instance support inbox — inbound human messages captured from the bot channels, and replies back through them. Super admin only. Threads belong to the INSTANCE, not to an organization: the sender is frequently a phone number with no org to attribute it to, and a message from a stranger must not be dropped for lack of one. organizationUid/userUid on a thread are attribution hints for the operator, never an access boundary.

- [Get one support thread](/docs/api/get-support-thread.md): `GET /api/v1/support/threads/{uid}`
- [List a thread's messages](/docs/api/list-support-messages.md): `GET /api/v1/support/threads/{uid}/messages`
- [List support threads](/docs/api/list-support-threads.md): `GET /api/v1/support/threads`
- [Reply to a support thread](/docs/api/create-support-message.md): `POST /api/v1/support/threads/{uid}/messages`
- [Resend a failed outbound reply](/docs/api/resend-support-message.md): `POST /api/v1/support/threads/{uid}/messages/{messageUid}/resend`
- [Update a support thread](/docs/api/update-support-thread.md): `PATCH /api/v1/support/threads/{uid}`
