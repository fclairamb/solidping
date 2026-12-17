# Notifications

Per-incident/user/org notification delivery audit and per-user notification routes and contacts

- [Add a notification contact (and its route) for the caller](/docs/api/add-my-notification-contact.md): `POST /api/v1/orgs/{org}/users/me/notification-contacts`
- [Confirm a phone contact with its verification code](/docs/api/confirm-my-notification-contact.md): `POST /api/v1/orgs/{org}/users/me/notification-contacts/{contactUid}/verify/confirm`
- [Get a notification delivery by UID](/docs/api/get-notification.md): `GET /api/v1/orgs/{org}/notifications/{notifUid}`
- [Get an incident notification delivery by UID](/docs/api/get-incident-notification.md): `GET /api/v1/orgs/{org}/incidents/{uid}/notifications/{notifUid}`
- [List a user's notification deliveries](/docs/api/list-user-notifications.md): `GET /api/v1/orgs/{org}/users/{uid}/notifications`
- [List notification deliveries by connection](/docs/api/list-notifications.md): `GET /api/v1/orgs/{org}/notifications`
- [List notification deliveries for an incident](/docs/api/list-incident-notifications.md): `GET /api/v1/orgs/{org}/incidents/{uid}/notifications`
- [List the caller's notification deliveries](/docs/api/list-my-notifications.md): `GET /api/v1/orgs/{org}/me/notifications`
- [List the caller's notification routes](/docs/api/list-my-notification-routes.md): `GET /api/v1/orgs/{org}/users/me/notification-routes`
- [Mint a single-use Telegram connect link for the caller](/docs/api/create-my-telegram-link.md): `POST /api/v1/orgs/{org}/users/me/telegram/link`
- [Remove one of the caller's notification contacts](/docs/api/remove-my-notification-contact.md): `DELETE /api/v1/orgs/{org}/users/me/notification-contacts/{contactUid}`
- [Send a test notification through one of the caller's routes](/docs/api/test-my-notification-route.md): `POST /api/v1/orgs/{org}/users/me/notification-routes/{routeUid}/test`
- [Send a verification code to a phone contact](/docs/api/verify-my-notification-contact.md): `POST /api/v1/orgs/{org}/users/me/notification-contacts/{contactUid}/verify`
- [Start linking a Discord account to the caller](/docs/api/create-my-discord-link.md): `POST /api/v1/orgs/{org}/users/me/discord/link-start`
- [Update one of the caller's notification routes](/docs/api/update-my-notification-route.md): `PATCH /api/v1/orgs/{org}/users/me/notification-routes/{routeUid}`
