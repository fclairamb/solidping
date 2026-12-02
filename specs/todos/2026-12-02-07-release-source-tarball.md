---
model: sonnet
effort: medium
pr: own
automerge: false
---

# Releases ship no source tarball that a distribution can build offline

## Problem

Florent wants SolidPing installable the way age is (https://github.com/filosottile/age#installation): Homebrew, MacPorts, Alpine, Arch, Debian/Ubuntu, Fedora, Gentoo, Guix, Nix, openSUSE, Void, FreeBSD, OpenBSD, winget, Chocolatey, Scoop. Binary channels are covered or in progress from outside this repo (Homebrew tap, Scoop bucket, winget, solidping-arch, a deb/rpm/apk repository being set up in a separate repo). The official distribution repositories (nixpkgs, MacPorts, Alpine aports, Void, FreeBSD ports, Gentoo GURU, openSUSE, Fedora, Debian) build **from source**, offline, in a sandbox. Today that means each packager would have to run bun for three web apps (dash0, status0, docs) before `go build`, because the server embeds their dists (`server/internal/app/{dash0res,status0res,docsres}`). Packagers refuse that, or each reinvents it differently.

Gitea solves the same problem with a `gitea-src-<ver>.tar.gz` release asset that already holds the built frontend and vendored Go modules. We need the same.

## Proposal

1. In `server-release` (`.github/workflows/ci.yml`, after "Place web dists where the server embeds them"), build `solidping-<version>-src.tar.gz`: the repository at the tag (`git archive`, no `.git`), plus the three web dists already copied into `server/internal/app/*res/`, plus `server/vendor/` from `go mod vendor` (run in `server/`). Top-level directory `solidping-<version>/`. Reproducible: `--sort=name --owner=0 --group=0 --numeric-owner --mtime=@$SOURCE_DATE_EPOCH` (tag commit time), `gzip -n`.
2. Attach it to the release and add its line to `solidping-checksums.txt` (same `sha256sum` call). Check that the AUR `update.sh` asset map, the Homebrew tap, Scoop bucket and solidping-arch, which parse that file, still find their lines (they match on names, but verify).
3. **Keep it light (Florent, 2026-12-02: "if the logic is too complex or will slow down the main repo, do it in other repos").** Only the tag-time `server-release` job changes: it reuses the dists it already builds, so the cost is `go mod vendor` + one tar, about a minute. No new PR job and no step in `release-guards`. Checking that the tarball builds offline (`GOFLAGS=-mod=vendor GOPROXY=off go build ...`) and every distro recipe lives in the separate packaging repos (`fclairamb/solidping-packages` and the like), which run against each release.
4. Document it in `wiki/distribution/source-tarball.md`: what the tarball holds, the exact build command, the version ldflags, and which variables a packager sets (version, commit, build date). Link it from `wiki/distribution/` index files if there is one.
5. If a web dist is in `.gitignore` under `server/internal/app/*res`, make sure `git archive` excluding it does not matter (the step adds the built files after archiving).

## To verify

- The exact `-X` ldflags variable paths used by `server-release` (around `.github/workflows/ci.yml:1001`).
- Whether `go mod vendor` works with every module in `server/go.mod` (replace directives, `third_party/`).
- Tarball size; if over ~150 MB, say so in the PR body.
