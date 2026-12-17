# Jobs

Background job management

- [Cancel a pending job](/docs/api/cancel-job.md): `DELETE /api/v1/orgs/{org}/jobs/{uid}`
- [Create a job (org admin, allowlisted types only)](/docs/api/create-job.md): `POST /api/v1/orgs/{org}/jobs`
- [Get a background job (admin)](/docs/api/get-admin-job.md): `GET /api/v1/orgs/{org}/admin/jobs/{uid}`
- [Get a check-schedule job (admin)](/docs/api/get-check-job.md): `GET /api/v1/orgs/{org}/check-jobs/{uid}`
- [Get a job's retry chain (admin)](/docs/api/get-admin-job-chain.md): `GET /api/v1/orgs/{org}/admin/jobs/{uid}/chain`
- [Get job details](/docs/api/get-job.md): `GET /api/v1/orgs/{org}/jobs/{uid}`
- [Job & check-schedule stats](/docs/api/get-job-stats.md): `GET /api/v1/orgs/{org}/jobs/stats`
- [List background jobs (admin)](/docs/api/list-admin-jobs.md): `GET /api/v1/orgs/{org}/admin/jobs`
- [List check-schedule jobs (admin)](/docs/api/list-check-jobs.md): `GET /api/v1/orgs/{org}/check-jobs`
- [List jobs](/docs/api/list-jobs.md): `GET /api/v1/orgs/{org}/jobs`
