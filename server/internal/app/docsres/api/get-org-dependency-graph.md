# Org-wide check dependency graph

`GET /api/v1/orgs/{org}/dependencies`

Returns every check (node) and every dependency edge in the organization.

With `format=mermaid` the graph comes back as a Mermaid flowchart (`text/plain`), ready
to paste in a README, a wiki or an AI agent's prompt: each check sits below the checks it
depends on, hard dependencies are solid arrows (`-->`) and soft ones dotted (`-.->`).

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `includeIsolated` | query | boolean | no | When true, checks with no dependency edges are included as edge-less nodes. Default false. Default: `false`. |
| `format` | query | string | no | Response format. `json` (default) or `mermaid` (a Mermaid flowchart as `text/plain`). One of: `json`, `mermaid`. Default: `"json"`. |
| `status` | query | boolean | no | With `format=mermaid`, adds Mermaid classes for down, degraded, open-incident and disabled checks. Default false: pasted text is a snapshot, and a status in it goes stale. Default: `false`. |

## Responses

### 200

Dependency graph

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | object | no |  |
| `data.nodes` | array of DependencyGraphNode | no |  |
| `data.nodes[].uid` | string (uuid) | yes |  |
| `data.nodes[].slug` | string | yes |  |
| `data.nodes[].name` | string | yes |  |
| `data.nodes[].status` | string | yes | The check's current health status. One of: `up`, `down`, `warning`, `degraded`, `stale`, `validating`, `created`, `unknown`. |
| `data.nodes[].statusChangedAt` | string (date-time) | no | When the check last changed status (unset when never reported). |
| `data.nodes[].type` | string | yes | Check type (http, tcp, ...). |
| `data.nodes[].checkGroupUid` | string (uuid) | no | The check's group, when it belongs to one. |
| `data.nodes[].enabled` | boolean | yes | Always present, even when false. |
| `data.nodes[].openIncident` | boolean | yes | An active (open, not deleted) incident exists for this check. |
| `data.nodes[].incidentRolledUp` | boolean | yes | That incident is a rollup child or paging-suppressed (down, but paging under another node's root cause). |
| `data.edges` | array of DependencyGraphEdge | no |  |
| `data.edges[].uid` | string (uuid) | yes |  |
| `data.edges[].parentCheckUid` | string (uuid) | yes |  |
| `data.edges[].childCheckUid` | string (uuid) | yes |  |
| `data.edges[].kind` | string | yes | One of: `hard`, `soft`. |

Content type: `text/plain`

Type: `string`. Example: `"flowchart TD\\n c_db[\\"Postgres\\"]\\n c_api[\\"API\\"]\\n c_db --> c_api\\n"`.

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).
