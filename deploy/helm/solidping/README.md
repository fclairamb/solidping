# SolidPing Helm chart

```bash
helm install solidping oci://ghcr.io/fclairamb/charts/solidping \
  --set baseUrl=https://status.example.com \
  --set ingress.enabled=true --set 'ingress.hosts[0].host=status.example.com' \
  --set 'ingress.hosts[0].paths[0].path=/' --set 'ingress.hosts[0].paths[0].pathType=Prefix'
```

The chart is published with each release, at the release version. From a
checkout, use `./deploy/helm/solidping` instead of the OCI reference.

SQLite on a 1 Gi volume by default (single replica, `Recreate` strategy).

For PostgreSQL, either:

- set `database.cnpg.enabled=true`. The chart creates a
  [CloudNativePG](https://cloudnative-pg.io) cluster and connects to it. The
  CNPG operator must be installed. The cluster is kept on `helm uninstall`. On the first install the pod
  restarts a few times until the database is up.
- or create a Secret with the connection string under `url` and set
  `database.type=postgres`, `database.existingSecret=<name>`.

The `/data` volume stays mounted with PostgreSQL, for uploaded files. With
`SP_FILESTORAGE_TYPE=s3` in `extraEnv` you can set `persistence.enabled=false`.

The JWT signing keys live in the database and rotate on their own
(`solidping signing-keys list | rotate | revoke`). Since v0.77.0 the chart no
longer has `auth.existingSecret` nor passes `SP_AUTH_JWT_SECRET`, and an upgrade
deletes the `<release>-auth` Secret an earlier chart version created. If your
release runs a version before v0.73.0, upgrade to v0.76.x first, or every session
and link it signed is lost.

Secrets (check credentials, notification tokens) are encrypted at rest: by
default the server generates the master key in `/data/encryption.key` on first
start, which requires a persistent `/data`. Back that key up apart from the
database — losing it loses the encrypted secrets. To manage the key yourself,
create a Secret holding a base64 32-byte master key and set
`encryption.existingSecret=<name>` (key `master-key` by default); the chart
sets `SP_ENCRYPTION_MASTER_KEY` from it and the explicit key wins over the
generated file. `persistence.enabled=false` therefore requires
`encryption.existingSecret` (the chart fails to render otherwise). Details:
[security docs](https://docs.solidping.io/configuration/security).

Logs are JSON, one object per line (`SP_LOG_FORMAT=json`). Set
`extraEnv.SP_LOG_FORMAT` to change it.

First login is `admin@solidping.io` with a password generated at the first start and printed once in the pod log
(`kubectl logs -l app.kubernetes.io/instance=<release> | grep "First login"`). Set `extraEnv.SP_ADMIN_PASSWORD` to choose it, or to
recover a lost one before the first login. It must be changed at first login.
