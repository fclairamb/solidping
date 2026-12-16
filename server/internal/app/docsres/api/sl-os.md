# SLOs

Service-level objectives, error budgets, and scheduled uptime reports

- [Create a scheduled uptime report](/docs/api/create-report-schedule.md): `POST /api/v1/orgs/{org}/report-schedules`
- [Create a service-level objective](/docs/api/create-slo.md): `POST /api/v1/orgs/{org}/slos`
- [Delete a scheduled uptime report](/docs/api/delete-report-schedule.md): `DELETE /api/v1/orgs/{org}/report-schedules/{uid}`
- [Delete a service-level objective](/docs/api/delete-slo.md): `DELETE /api/v1/orgs/{org}/slos/{uid}`
- [Error-budget burn-down for the current window](/docs/api/get-slo-burndown.md): `GET /api/v1/orgs/{org}/slos/{uid}/burndown`
- [Evaluate an objective over the current calendar window](/docs/api/get-slo-status.md): `GET /api/v1/orgs/{org}/slos/{uid}/status`
- [Get a scheduled uptime report](/docs/api/get-report-schedule.md): `GET /api/v1/orgs/{org}/report-schedules/{uid}`
- [Get a service-level objective](/docs/api/get-slo.md): `GET /api/v1/orgs/{org}/slos/{uid}`
- [Get one burn-rate alert policy](/docs/api/get-slo-alert-policy.md): `GET /api/v1/orgs/{org}/slos/{uid}/alert-policies/{policyUid}`
- [List an objective's burn-rate alert policies](/docs/api/list-slo-alert-policies.md): `GET /api/v1/orgs/{org}/slos/{uid}/alert-policies`
- [List scheduled uptime reports](/docs/api/list-report-schedules.md): `GET /api/v1/orgs/{org}/report-schedules`
- [List service-level objectives](/docs/api/list-slos.md): `GET /api/v1/orgs/{org}/slos`
- [Past monthly windows for an objective](/docs/api/get-slo-history.md): `GET /api/v1/orgs/{org}/slos/{uid}/history`
- [Queue a test report for the caller](/docs/api/test-report-schedule.md): `POST /api/v1/orgs/{org}/report-schedules/{uid}/test`
- [Tune a burn-rate alert policy](/docs/api/update-slo-alert-policy.md): `PATCH /api/v1/orgs/{org}/slos/{uid}/alert-policies/{policyUid}`
- [Update a scheduled uptime report](/docs/api/update-report-schedule.md): `PATCH /api/v1/orgs/{org}/report-schedules/{uid}`
- [Update a service-level objective](/docs/api/update-slo.md): `PATCH /api/v1/orgs/{org}/slos/{uid}`
