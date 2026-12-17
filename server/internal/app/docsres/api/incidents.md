# Incidents

Incident management and tracking

- [Acknowledge an incident](/docs/api/acknowledge-incident.md): `POST /api/v1/orgs/{org}/incidents/{uid}/ack`
- [Add a comment to an incident](/docs/api/add-incident-comment.md): `POST /api/v1/orgs/{org}/incidents/{uid}/comments`
- [Add targets to a declared incident](/docs/api/add-incident-targets.md): `POST /api/v1/orgs/{org}/incidents/{uid}/targets`
- [Clear an incident snooze](/docs/api/unsnooze-incident.md): `POST /api/v1/orgs/{org}/incidents/{uid}/unsnooze`
- [Declare an incident](/docs/api/declare-incident.md): `POST /api/v1/orgs/{org}/incidents`
- [Draft an incident's post-mortem from its timeline](/docs/api/draft-incident-postmortem.md): `POST /api/v1/orgs/{org}/incidents/{uid}/postmortem/draft`
- [Get incident details](/docs/api/get-incident.md): `GET /api/v1/orgs/{org}/incidents/{uid}`
- [Incident insights](/docs/api/get-incident-insights.md): `GET /api/v1/orgs/{org}/incidents/insights`
- [List every status page this incident is published on](/docs/api/list-incident-publications.md): `GET /api/v1/orgs/{org}/incidents/{incidentUid}/publications`
- [List incidents](/docs/api/list-incidents.md): `GET /api/v1/orgs/{org}/incidents`
- [Publish this incident on a status page](/docs/api/publish-incident.md): `POST /api/v1/orgs/{org}/incidents/{incidentUid}/publications`
- [Remove a target from a declared incident](/docs/api/remove-incident-target.md): `DELETE /api/v1/orgs/{org}/incidents/{uid}/targets/{targetUid}`
- [Remove acknowledgement from an incident](/docs/api/unacknowledge-incident.md): `POST /api/v1/orgs/{org}/incidents/{uid}/unack`
- [Resolve an incident](/docs/api/resolve-incident.md): `POST /api/v1/orgs/{org}/incidents/{uid}/resolve`
- [Save an incident's post-mortem](/docs/api/update-incident-postmortem.md): `PUT /api/v1/orgs/{org}/incidents/{uid}/postmortem`
- [Snooze an incident](/docs/api/snooze-incident.md): `POST /api/v1/orgs/{org}/incidents/{uid}/snooze`
- [Unpublish this incident from a status page](/docs/api/unpublish-incident.md): `DELETE /api/v1/orgs/{org}/incidents/{incidentUid}/publications/{uid}`
