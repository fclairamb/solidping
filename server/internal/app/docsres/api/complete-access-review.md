# Mark the access review done

`POST /api/v1/orgs/{org}/access-review/complete`

Records an `org.access_review.completed` audit event (reviewer, member count, members without a second factor, active tokens, optional note) and returns it as `lastReview`. Admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Request body

Optional.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `note` | string | no |  |

## Responses

### 201

The recorded review

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `lastReview` | AccessReviewLast | yes |  |
| `lastReview.completedAt` | string (date-time) | yes |  |
| `lastReview.completedBy` | object, nullable | yes |  |
| `lastReview.completedBy.uid` | string | yes |  |
| `lastReview.completedBy.email` | string | yes |  |

### 400

Invalid body, or a note over 2000 characters (`VALIDATION_ERROR`)

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
