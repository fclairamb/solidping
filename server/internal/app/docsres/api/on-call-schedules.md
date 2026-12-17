# On-Call Schedules

On-call schedules, overrides, rotation preview, and iCal feeds

- [Create an on-call schedule](/docs/api/create-oncall-schedule.md): `POST /api/v1/orgs/{org}/on-call-schedules`
- [Create an override on an on-call schedule](/docs/api/create-oncall-override.md): `POST /api/v1/orgs/{org}/on-call-schedules/{uid}/overrides`
- [Delete an on-call schedule](/docs/api/delete-oncall-schedule.md): `DELETE /api/v1/orgs/{org}/on-call-schedules/{uid}`
- [Delete an override](/docs/api/delete-oncall-override.md): `DELETE /api/v1/orgs/{org}/on-call-schedules/{uid}/overrides/{overrideUid}`
- [Disable the iCal feed for an on-call schedule](/docs/api/disable-oncall-ical-feed.md): `POST /api/v1/orgs/{org}/on-call-schedules/{uid}/ical-feed/disable`
- [Enable the iCal feed for an on-call schedule](/docs/api/enable-oncall-ical-feed.md): `POST /api/v1/orgs/{org}/on-call-schedules/{uid}/ical-feed/enable`
- [Get an on-call schedule](/docs/api/get-oncall-schedule.md): `GET /api/v1/orgs/{org}/on-call-schedules/{uid}`
- [List on-call schedules](/docs/api/list-oncall-schedules.md): `GET /api/v1/orgs/{org}/on-call-schedules`
- [List overrides on an on-call schedule](/docs/api/list-oncall-overrides.md): `GET /api/v1/orgs/{org}/on-call-schedules/{uid}/overrides`
- [Preview the on-call rotation over a window](/docs/api/preview-oncall-schedule.md): `GET /api/v1/orgs/{org}/on-call-schedules/{uid}/preview`
- [Rotate the iCal feed secret for an on-call schedule](/docs/api/rotate-oncall-ical-feed.md): `POST /api/v1/orgs/{org}/on-call-schedules/{uid}/ical-feed/rotate`
- [Update an on-call schedule](/docs/api/update-oncall-schedule.md): `PATCH /api/v1/orgs/{org}/on-call-schedules/{uid}`
