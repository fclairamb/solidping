# Source tarball (`solidping-<version>-src.tar.gz`)

Distributions that build from source, offline, in a sandbox (nixpkgs, Alpine aports,
MacPorts, Void, FreeBSD ports, Gentoo, openSUSE, Fedora, Debian) cannot run bun for three
web apps and then fetch Go modules. Every release therefore ships a self-contained source
tarball, the same idea as Gitea's `gitea-src-<ver>.tar.gz`.

It is built by the tag-only `server-release` job in `.github/workflows/ci.yml` (step
"Build the source tarball"), reusing the web dists that job already built. No PR CI job
builds it (it would slow every PR down). Checking that it builds offline, and the
per-distro recipes, belong in the separate packaging repositories that run against each
release.

## Contents

Top-level directory `solidping-<version>/` (no leading `v`), holding:

- the repository at the tag (`git archive`, no `.git`);
- the built web dists in `server/internal/app/{dash0res,status0res,docsres}/` (gitignored
  in the repo, so absent from `git archive`; the step copies them in);
- `server/vendor/` from `go mod vendor`, which also covers the `third_party/grdp`
  `replace` directive.

Reproducible: `tar --sort=name --owner=0 --group=0 --numeric-owner
--mtime=@<tag commit time>`, then `gzip -9 -n`. Its sha256 line is in
`solidping-checksums.txt` (same `sha256sum solidping-*.gz` call as the binaries). The AUR
`update.sh` and the other consumers match asset names exactly, so the extra line is
ignored by them.

Size: about 100 MB measured with placeholder dists (vendor is ~310 MB unpacked); the real
dists add a few tens of MB. Check the release asset if it grows past ~150 MB.

## Building

```bash
tar xzf solidping-<version>-src.tar.gz
cd solidping-<version>/server
CGO_ENABLED=0 GOFLAGS=-mod=vendor GOPROXY=off go build -trimpath \
  -ldflags "-s -w \
    -X 'github.com/fclairamb/solidping/server/internal/version.Version=<version>' \
    -X 'github.com/fclairamb/solidping/server/internal/version.Commit=<short sha>' \
    -X 'github.com/fclairamb/solidping/server/internal/version.GitTime=<RFC 3339 UTC, e.g. 2026-12-02T08:00:00Z>'" \
  -o solidping .
```

Variables a packager sets: `Version` (release without the `v`), `Commit` (short commit
hash; the tarball has no `.git`, so take it from the tag), `GitTime` (commit time, UTC).
They are the same `-X` paths `server-release` uses. Without them the binary reports
`dev`. `CGO_ENABLED=0` matches the published binaries.

Verified locally (2026-12-02): extraction plus the offline vendored build above succeeds.
