# System

System-wide configuration (super admin only)

- [Anonymous usage ping](/docs/api/get-usage.md): `GET /api/v1/system/usage`
- [Delete a system parameter](/docs/api/delete-system-parameter.md): `DELETE /api/v1/system/parameters/{key}`
- [Discord application setup values](/docs/api/get-discord-setup.md): `GET /api/v1/system/discord-setup`
- [Get a background job (all orgs)](/docs/api/get-system-job.md): `GET /api/v1/system/jobs/{uid}`
- [Get a check-schedule job (all orgs)](/docs/api/get-system-check-job.md): `GET /api/v1/system/check-jobs/{uid}`
- [Get a job's retry chain (all orgs)](/docs/api/get-system-job-chain.md): `GET /api/v1/system/jobs/{uid}/chain`
- [Get a system parameter](/docs/api/get-system-parameter.md): `GET /api/v1/system/parameters/{key}`
- [Get one user of the global directory (super admin)](/docs/api/get-admin-user.md): `GET /api/v1/system/users/{uid}`
- [Get the email-inbox (JMAP) configuration](/docs/api/get-email-inbox-config.md): `GET /api/v1/system/email-inbox/config`
- [Get the email-inbox connection status](/docs/api/get-email-inbox-status.md): `GET /api/v1/system/email-inbox/status`
- [Ghost-region detection report](/docs/api/get-region-health.md): `GET /api/v1/system/regions/health`
- [Job & check-schedule stats (all orgs)](/docs/api/get-system-job-stats.md): `GET /api/v1/system/jobs/stats`
- [List all system parameters](/docs/api/list-system-parameters.md): `GET /api/v1/system/parameters`
- [List background jobs (all orgs)](/docs/api/list-system-jobs.md): `GET /api/v1/system/jobs`
- [List check-schedule jobs (all orgs)](/docs/api/list-system-check-jobs.md): `GET /api/v1/system/check-jobs`
- [Migrate every reference to a region slug](/docs/api/migrate-region.md): `POST /api/v1/system/regions/migrate`
- [Organization activation funnel](/docs/api/get-activation-funnel.md): `GET /api/v1/system/activation`
- [Per-worker check-lane load statistics](/docs/api/get-scheduling-lane-load.md): `GET /api/v1/system/scheduling/lane-load`
- [Public browser-safe configuration](/docs/api/get-public-config.md): `GET /api/v1/config`
- [Search and page the global user directory (super admin)](/docs/api/list-admin-users.md): `GET /api/v1/system/users`
- [Send a test email](/docs/api/send-test-email.md): `POST /api/v1/system/test-email`
- [Set a system parameter](/docs/api/set-system-parameter.md): `PUT /api/v1/system/parameters/{key}`
- [Sign in as another user (super admin)](/docs/api/impersonate-user.md): `POST /api/v1/system/users/{uid}/impersonate`
- [Test the email-inbox connection](/docs/api/test-email-inbox.md): `POST /api/v1/system/email-inbox/test`
- [Trigger an email-inbox sync](/docs/api/sync-email-inbox.md): `POST /api/v1/system/email-inbox/sync`
- [Update a user account (super admin)](/docs/api/update-admin-user.md): `PATCH /api/v1/system/users/{uid}`
