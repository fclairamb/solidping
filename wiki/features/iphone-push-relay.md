# iPhone push relay

The [iPhone app](https://github.com/solidping/apple) registers as an ordinary `webpush` contact,
like a browser. Its endpoint is `POST /api/v1/push/apns/{production|sandbox}/{device token}` on
`https://solidping.io`.

1. A SolidPing server, hosted or self-hosted, encrypts an alert for the phone (RFC 8291) and posts
   it to the endpoint. It needs outbound HTTPS to `solidping.io`, and no Apple account.
2. The relay forwards the encrypted body to Apple's push service (APNs), with the neutral text
   « New alert. Open the app to see it. »
3. An extension of the app decrypts the alert on the phone before iOS shows it.

Neither the relay nor Apple can read an alert. The relay stores nothing.

## Limits

- APNs takes 4096 bytes. The relay accepts bodies up to 2900 bytes, so the sender must pad to a
  record of 2816 bytes (`webpush.Send` does) and not to the 4096 bytes of the library's default.
- 120 requests a minute per IP address.
- The answers are the ones of a Web Push service: 201 when Apple accepted the notification, and
  410 when the app was removed, so that the sender drops the contact. A problem with our own push
  key is a 502, never a 410.

## Configuration

Only the instance that runs the relay sets these. Without a key, the routes answer 404.

| Variable | Value |
|---|---|
| `SP_APNS_PRIVATE_KEY` | The `.p8` key, as PEM text or as that text base64-encoded |
| `SP_APNS_KEY_ID` | Key ID shown by Apple |
| `SP_APNS_TEAM_ID` | Apple Developer team ID |

The same instance serves `/.well-known/apple-app-site-association`, which lets the app use the
passkeys of the domain.

Code: `server/internal/handlers/apnsrelay`.
