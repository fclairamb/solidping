# Web app manifest of a status page

`GET /api/v1/status-pages/{org}/{slug}/manifest.webmanifest`

The web app manifest the status page links, so a page added to a phone's home screen keeps its own name and icon. It has no `start_url`: the browser reopens the page the visitor saved, on whatever host served it. Same visibility gate and caching as the full page view. No authentication required.

## Authentication

None, public endpoint.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `slug` | path | string | yes | Status page slug |

## Responses

### 200

Web app manifest

Content type: `application/manifest+json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `name` | string | no |  |
| `short_name` | string | no |  |
| `description` | string | no |  |
| `display` | string | no |  |
| `background_color` | string | no |  |
| `theme_color` | string | no |  |
| `icons` | array of object | no |  |
| `icons[].src` | string | no |  |
| `icons[].type` | string | no |  |
| `icons[].sizes` | string | no |  |
| `icons[].purpose` | string | no |  |

### 401

The status page is password protected and the request carried no valid unlock cookie. The error `code` is `STATUS_PAGE_LOCKED`, deliberately distinct from a generic UNAUTHORIZED: it means "unlock me", not "log in" — public status pages have no accounts. Obtain the cookie from POST /api/v1/status-pages/{org}/{slug}/unlock and replay it.

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
