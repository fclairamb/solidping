---
sidebar_position: 11
title: File Storage
---

# File Storage

SolidPing stores a handful of binary blobs outside the database: organization
logos, status-page brand assets (logo and favicon), and incident screenshots
captured by browser checks. This is what "file storage" configures — it never
holds check data (except the optional result archive below), incidents, or any
other row data. Metadata for each blob
(name, size, MIME type, checksum) always lives in the database `files` table;
only the bytes move between backends.

The optional [result archive](/configuration/result-archive) also writes here,
under `<orgUid>/archives/`: those Vortex files have no row in the `files` table.

## What it holds

| Path under the root | What | Size |
|---|---|---|
| `<orgUid>/…` | Organization logos, status-page logos and favicons, incident screenshots | Usually a few MB |
| `<orgUid>/archives/` | The optional [result archive](/configuration/result-archive) | Grows with your checks; off by default |
| `00000000-0000-0000-0000-000000000000/agent-images/` | A copy of the SolidPing container image, served to [private-location agents](/features/private-locations) by the server's own registry, so they can restart while `ghcr.io` is down | Empty until an agent pulls from the registry. Then a few hundred MB: every platform (amd64, arm64) of the server's version, plus up to two recent versions that agents pulled |

The agent image cache stays empty until something pulls from the server's
registry. From that first pull on, the server downloads the image of its new
version right after each upgrade, and drops older versions on its own (three
versions at most). When no agent has pulled for 30 days, the server empties the
cache and stops downloading new versions, until the next pull. On a local
directory, it never downloads a layer that would leave less free space on the
volume than 512 MB or a tenth of the volume, whichever is larger: it logs
`not caching the agent image: the disk would run low on free space` once, and
agents get the layers from `ghcr.io`. It is a cache: deleting the `agent-images` directory is safe, and the server
downloads the image again. When the directory cannot be written, the server
logs `agent image cache disabled` once at startup and the registry passes
requests through to `ghcr.io` instead.

## Permissions

The Docker image runs as uid/gid `65532`. The root directory (by default
`/data/files`) must be writable by that user, **with PostgreSQL too**: the
database moves out of `/data`, but this directory does not. A bind-mounted
host directory keeps its host ownership, so give it to that user:

```bash
sudo chown -R 65532:65532 /srv/solidping
```

Otherwise uploads fail, and the server logs
`agent image cache disabled: the file storage directory is not writable`
(earlier versions logged `could not cache an agent image layer ...
permission denied` for every layer instead). More options in
[Data directory permissions](/installation/docker#data-directory-permissions).

## Backends

Two backends are supported, selected by `SP_FILESTORAGE_TYPE`:

| Type | `SP_FILESTORAGE_TYPE` | Storage |
|---|---|---|
| Local filesystem (default) | `local` | A directory on the machine running SolidPing |
| S3-compatible object storage | `s3` | AWS S3, or any S3-compatible store — MinIO, OVHcloud, Garage, Ceph/RGW, R2, Backblaze B2, … |

## `local` (default)

| Variable | Default | Notes |
|---|---|---|
| `SP_FILESTORAGE_TYPE` | `local` | |
| `SP_FILESTORAGE_LOCAL_ROOT` | `./data/files` | Root directory for blobs. **Relative to the process's working directory** — see the warning below. |

The `./data/files` default above is the **bare-binary** default — running
`solidping` directly, outside Docker. The published Docker image overrides
`SP_FILESTORAGE_LOCAL_ROOT` to `/data/files` and declares `/data` as a
`VOLUME`, so a plain `docker run -v solidping-data:/data ...` already
persists uploads correctly.

:::warning Running the bare binary, or overriding the path yourself: this must be a mounted volume
`./data/files` (or whatever `SP_FILESTORAGE_LOCAL_ROOT` resolves to) is
relative to the process's working directory. In a container, if that path —
or any relative path you set explicitly — is not backed by a mounted volume,
every upload lives on the container's ephemeral writable layer and is
destroyed the next time the container is recreated — a restart, a rollout, a
redeploy — **silently**. Nothing fails at write time: the upload succeeds and
the dashboard shows it. The loss only surfaces later, when a read returns
`500 read file: file not found in storage`.

Either mount a volume at `SP_FILESTORAGE_LOCAL_ROOT` (set it to an absolute
path, e.g. `/data/files`, to remove any working-directory ambiguity), or use
the `s3` backend below. See the worked volume setups in the installation
guides: [Kubernetes](/installation/kubernetes#file-storage),
[Docker](/installation/docker), and
[Docker Compose](/installation/docker-compose).
:::

## `s3`

| Variable | Required | Notes |
|---|---|---|
| `SP_FILESTORAGE_S3_BUCKET` | **yes** | Bucket name |
| `SP_FILESTORAGE_S3_REGION` | **yes** | Required by the AWS SDK even for stores that ignore it (MinIO, Garage, …) — pick any value if the provider doesn't care |
| `SP_FILESTORAGE_S3_PREFIX` | no | Optional key prefix — lets several SolidPing deployments share one bucket |
| `SP_FILESTORAGE_S3_ENDPOINT` | no | Custom endpoint. Empty = AWS S3. Set it for MinIO, Garage, Ceph/RGW, R2, Backblaze B2, OVHcloud, etc. |
| `SP_FILESTORAGE_S3_USE_PATH_STYLE` | no | `true` / `false`. Path-style addressing never needs per-bucket DNS, so it's the safe choice when unsure — **required** by MinIO/Garage/Ceph, optional elsewhere |
| `SP_FILESTORAGE_S3_ACCESS_KEY` | no | Static access key. **Secret** — never logged |
| `SP_FILESTORAGE_S3_SECRET_KEY` | no | Static secret key. **Secret** — never logged |

### Credentials

Leave `SP_FILESTORAGE_S3_ACCESS_KEY` and `SP_FILESTORAGE_S3_SECRET_KEY` **both
empty** to use the standard AWS credential chain (environment, IAM role,
shared config) — this is what you want on EKS or an EC2 instance with an
attached role. Set both to pin static credentials, which is what any
S3-compatible store that isn't AWS itself needs.

### Worked examples

**MinIO** (self-hosted, e.g. alongside SolidPing in Docker Compose):

```bash
SP_FILESTORAGE_TYPE=s3
SP_FILESTORAGE_S3_BUCKET=solidping
SP_FILESTORAGE_S3_REGION=us-east-1
SP_FILESTORAGE_S3_ENDPOINT=http://localhost:9000
SP_FILESTORAGE_S3_USE_PATH_STYLE=true
SP_FILESTORAGE_S3_ACCESS_KEY=minioadmin
SP_FILESTORAGE_S3_SECRET_KEY=minioadmin
```

**OVHcloud Object Storage**:

```bash
SP_FILESTORAGE_TYPE=s3
SP_FILESTORAGE_S3_BUCKET=solidping
SP_FILESTORAGE_S3_REGION=gra
SP_FILESTORAGE_S3_ENDPOINT=https://s3.gra.io.cloud.ovh.net
SP_FILESTORAGE_S3_USE_PATH_STYLE=true
SP_FILESTORAGE_S3_ACCESS_KEY=your-access-key
SP_FILESTORAGE_S3_SECRET_KEY=your-secret-key
```

**Plain AWS S3** (IAM role, no static credentials):

```bash
SP_FILESTORAGE_TYPE=s3
SP_FILESTORAGE_S3_BUCKET=solidping-prod
SP_FILESTORAGE_S3_REGION=eu-west-1
```

## Switching backends

Each blob's URI records the scheme it was written under (`file://` for the
local backend, `s3://` for S3), and a read always resolves through that
recorded scheme rather than through the currently configured
`SP_FILESTORAGE_TYPE`. So flipping `SP_FILESTORAGE_TYPE` from `local` to `s3`
(or back) only changes where **new** uploads land — it does not orphan what
is already stored.

:::note The old backend must stay reachable
An existing blob keeps resolving through its original backend for as long as
that backend's configuration and storage remain in place. If you switch from
`local` to `s3` and later remove the local volume (or stop mounting it),
every blob still recorded as `file://` becomes unreadable. Migrating existing
blobs to the new backend is not automated today — keep the old backend
reachable until you've migrated (or accepted the loss of) anything written
before the switch.
:::

## Next steps

- [Kubernetes installation](/installation/kubernetes#file-storage)
- [Docker installation](/installation/docker)
- [Docker Compose installation](/installation/docker-compose)
