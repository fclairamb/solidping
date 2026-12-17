# Private Atom feed of an organization's incidents and events

`GET /api/v1/org-feeds/{secret}/feed.xml`

No authentication: the secret in the URL is the credential. The newest 100 events of the last 30 days in the feed's scope, newest first, from the same query as the Events page, so incidents never published to a status page are included. Titles follow Accept-Language. An unknown, rotated or revoked secret answers 410 Gone. Rate limited per secret. Cache-Control: private, max-age=60; X-Robots-Tag: noindex.

## Authentication

None, public endpoint.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `secret` | path | string | yes | Feed secret (`spf_` followed by 43 base64url characters) |

## Responses

### 200

Atom feed XML

Content type: `application/atom+xml`

Type: `string`

### 410

Unknown, rotated or revoked feed

Content type: `text/plain`

Type: `string`

### 429

Too many reads of this feed
