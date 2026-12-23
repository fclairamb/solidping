# Stage 1a: Dash0 Build
#
# Pinned to --platform=$BUILDPLATFORM: this stage only produces static
# assets (no native code), so it must run natively on the build host rather
# than under QEMU emulation for the target platform (see backend-builder
# below for the stage that actually varies per target).
FROM --platform=$BUILDPLATFORM node:26-alpine AS dash0-builder

# Install bun
RUN apk add --no-cache curl unzip bash && \
    curl -fsSL https://bun.sh/install | bash && \
    ln -s /root/.bun/bin/bun /usr/local/bin/bun

WORKDIR /build/dash0

# Copy dash0 package files
COPY web/dash0/package.json web/dash0/bun.lock ./

# Install dependencies
RUN bun install --frozen-lockfile

# Copy dash0 source
COPY web/dash0/ ./

# Build dash0
RUN bun run build

# Stage 1b: Status0 Build (static assets — see dash0-builder above)
FROM --platform=$BUILDPLATFORM node:26-alpine AS status0-builder

# Install bun
RUN apk add --no-cache curl unzip bash && \
    curl -fsSL https://bun.sh/install | bash && \
    ln -s /root/.bun/bin/bun /usr/local/bin/bun

WORKDIR /build/status0

# Copy status0 package files
COPY web/status0/package.json web/status0/bun.lock ./

# Install dependencies
RUN bun install --frozen-lockfile

# Copy status0 source
COPY web/status0/ ./

# Build status0
RUN bun run build

# Stage 2: Backend Build
#
# Pinned to --platform=$BUILDPLATFORM: the Go toolchain itself always runs
# natively on the build host, and cross-compiles the OUTPUT binary for
# TARGETOS/TARGETARCH via the CGO_ENABLED=0 build below (no QEMU emulation
# needed for the compiler, unlike a CGO build would require).
#
# The dependency layer is its own stage so CI can build it on every PR
# (`docker build --target backend-deps .`); the image itself is only built on
# tags. Every local `replace` target in server/go.mod needs its go.mod/go.sum
# copied here, or `go mod download` fails before the source is copied in.
FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS backend-deps

WORKDIR /build

COPY server/go.mod server/go.sum ./server/
COPY server/third_party/grdp/go.mod server/third_party/grdp/go.sum ./server/third_party/grdp/

WORKDIR /build/server
RUN go mod download

FROM backend-deps AS backend-builder

# Build arguments for version information
ARG VERSION=dev
ARG COMMIT=unknown
ARG GIT_TIME=unknown

# Set by buildx to the platform requested via `--platform` on the final
# image (e.g. "linux" / "arm64"), independent of the build host.
ARG TARGETOS
ARG TARGETARCH

# Copy backend source
COPY server/ ./

# Copy SPA build artifacts to embed locations
COPY --from=dash0-builder /build/dash0/dist ./internal/app/dash0res
COPY --from=status0-builder /build/status0/dist ./internal/app/status0res

# Build the backend binary with version information. CGO is NOT needed: the
# shipped SQLite driver is pure-Go modernc
# (internal/db/sqlitedriver/sqlitedriver.go), so this cross-compiles cleanly
# for GOOS/GOARCH without a C toolchain or QEMU emulation — the same way the
# release binaries (ci.yml) and the sp CLI image already build.
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build \
    -ldflags "\
      -X 'github.com/fclairamb/solidping/server/internal/version.Version=${VERSION}' \
      -X 'github.com/fclairamb/solidping/server/internal/version.Commit=${COMMIT}' \
      -X 'github.com/fclairamb/solidping/server/internal/version.GitTime=${GIT_TIME}'" \
    -o /solidping .

# CAP_NET_RAW in the binary's permitted set only (no effective bit): the non-root
# process raises it at start (internal/caps) for raw ICMP sockets, and a
# container that dropped NET_RAW still starts (an effective bit would make
# execve fail with EPERM). libcap2-bin stays in this stage, never in the
# distroless runtime image.
RUN apt-get update && apt-get install -y --no-install-recommends libcap2-bin \
    && setcap cap_net_raw+p /solidping && getcap /solidping \
    && rm -rf /var/lib/apt/lists/*

# The final stage is distroless and has no shell, so /data/files can't be
# created there. Create it here and copy it across with the right ownership
# (see the final stage) so a fresh named volume seeds correctly.
RUN mkdir -p /data/files

# Stage 3: Final Runtime Image
#
# distroless/static, not base: the server is built CGO_ENABLED=0 (static binary,
# pure-Go DNS and SQLite), so base-debian13's glibc is never loaded at runtime.
# Shipping it only grew the image and pulled every libc6 CVE in with it
# (CVE-2026-146838, unfixed in trixie). static-debian13 still carries what the
# server needs: CA certs, tzdata, /etc/passwd and the nonroot user.
#
# Pinned by digest: Renovate bumps it as soon as the base image is rebuilt
# (.github/renovate.json), as a `fix` commit so that the bump gets released.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

WORKDIR /app

# Copy the compiled binary
COPY --from=backend-builder /solidping /app/solidping

# Seed /data (database + uploads) owned by the nonroot user (65532:65532) so
# a fresh named volume, which Docker populates from the image directory's
# content and ownership, is writable on first run.
COPY --from=backend-builder --chown=65532:65532 /data /data

# The image is self-contained by default: SQLite database and uploads live
# under /data, so `docker run -v solidping-data:/data ...` is enough. Every
# value can still be overridden with -e (SP_DB_TYPE=postgres + SP_DB_URL for
# Postgres, for example).
#
# SP_RUNS_IN_IMAGE tells an agent that a restart can bring it onto a new
# version (its supervisor starts the image again), so it may follow the
# server's upgrade requests. A binary agent has no such marker and ignores
# them: restarting it runs the same binary (issue #1110).
# Secret encryption is on by default: the server generates a random master
# key in /data on first start (SP_ENCRYPTION_GENERATE_KEY). It sits in the
# same volume as the SQLite DB, so a DB dump or backup reveals no secrets,
# but theft of the whole volume contains both. Where volume theft is in
# scope, supply SP_ENCRYPTION_MASTER_KEY (or an external key file via
# SP_ENCRYPTION_MASTER_KEY_FILE) instead. To opt out, set BOTH
# SP_ENCRYPTION_GENERATE_KEY=false and SP_ENCRYPTION_MASTER_KEY_FILE=
# (empty).
ENV SP_DB_TYPE=sqlite \
    SP_DB_DIR=/data \
    SP_FILESTORAGE_LOCAL_ROOT=/data/files \
    SP_ENCRYPTION_MASTER_KEY_FILE=/data/encryption.key \
    SP_ENCRYPTION_GENERATE_KEY=true \
    SP_RUNS_IN_IMAGE=true
VOLUME /data

# Expose default port
EXPOSE 4000

# The image has no shell/curl (distroless), so the probe is the binary
# itself calling its own /api/mgmt/health over loopback
# (internal/healthcheck). 503 during the graceful-shutdown window makes the
# container report unhealthy before it stops, which is the wanted signal.
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD ["/app/solidping", "healthcheck"]

# Set entrypoint
# The nonroot user of the distroless base, stated so the image's user is
# explicit (and scanners do not read the missing USER as root).
USER 65532:65532

ENTRYPOINT ["/app/solidping", "serve"]
