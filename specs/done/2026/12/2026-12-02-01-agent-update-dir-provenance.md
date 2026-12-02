---
model: opus
effort: medium
---

# A self-updating agent runs any `solidping-<version>` file found in its update directory, `/tmp` by default

## Problem

Found by the security scan of 2026-12-02 (finding BD1).

Severity: Low. Who can trigger it: another local account on the host of a self-updating agent whose update directory it can write to. That is the default directory `/tmp` when the agent runs as a bare binary with `SP_AGENT_SELF_UPDATE=true`, outside the shipped systemd unit (that unit sets `PrivateTmp=yes`). Docker and Podman agents (`auto`) are not exposed: their `/tmp` is private to the container unless an operator bind-mounts a shared directory there.

- `server/internal/config/config.go:300`: `DefaultAgentUpdateDir = "/tmp"`, a world-writable directory shared by every local user.
- `server/internal/agentmode/agentmode.go:217` builds the updater, and at every start `SelectAtStartup` (`server/internal/agentupdate/updater.go:356`) lists the directory (`downloadedVersions`, `:439`, any regular file matching `binaryNamePattern`, `:52`) and execs the highest version newer than the running one.
- Nothing ties that file to a download the agent made. The sha256 check of the release checksums only runs in `Download` (`:169`) / `downloadVerified` (`:253`), at download time. At startup the file's owner, mode and content are not checked.
- `Exec` (`:318`) passes the agent's full environment (`execEnv`, `:340`) and arguments to the file. A planted `solidping-99.99.99` therefore runs as the agent's user with the agent's identity, its configuration and any `${env:}` secrets the operator exposes to it. The boot counter only limits each planted name to two starts.
- Secondary effects of the shared directory: `Exec` writes `solidping-<v>.boots` with `os.WriteFile`, and `Cleanup` (`:384`) removes `solidping-*.tmp` and older `solidping-*` entries, in a directory where other users choose the names.

## Proposal

1. Change `DefaultAgentUpdateDir` (`server/internal/config/config.go:300`) to a directory owned by the agent: a `solidping-updates` subdirectory of the agent's state directory (where its identity is kept), or `os.UserCacheDir()/solidping/updates` when there is none. Create it with mode `0700`. Keep `SP_AGENT_UPDATE_DIR` as the override.
2. In `Updater` (`server/internal/agentupdate/updater.go`), before `Download` and `SelectAtStartup` use the directory, refuse it unless it is owned by the agent's uid and not group- or world-writable (`Lstat` + `Stat_t.Uid`, Linux only, like the Windows data-folder check of AH1). When it is refused, log a warning naming the directory and fall back to plain exit-and-restart, as for any other self-update failure.
3. Record provenance at download time. Next to `solidping-<v>`, write `solidping-<v>.sha256` with the sha256 of the uncompressed binary (computed while gunzipping). In `SelectAtStartup`, exec a file only when it is a regular file owned by the agent's uid, not group- or world-writable, and its hash matches the sidecar. Otherwise `drop` it and try the next one.
4. Open the `.tmp` download file with `O_EXCL|O_NOFOLLOW` (remove a stale one first), and write the boot counter with `O_NOFOLLOW`.
5. Update the `SP_AGENT_UPDATE_DIR` rows in `web/docs/docs/features/private-locations.md:185` and `wiki/features/deported-agents.md:312` with the new default and the ownership requirement.

## Tests

- `server/internal/agentupdate`: a `solidping-99.99.99` file planted in the directory without a matching `.sha256` sidecar is not exec'd by `SelectAtStartup` and is dropped. Fails before the fix: the fake `Execer` receives it. Positive control: a binary written by `Download` from a fake `Fetcher` with matching checksums is exec'd at the next `SelectAtStartup`.
- Same package: a binary whose content no longer matches its sidecar (modified after download) is not exec'd.
- Same package (Linux): a directory with mode `0777` is refused by `Download` and `SelectAtStartup`. Positive control: the same directory with mode `0700` is accepted.
- `server/internal/config`: with `SP_AGENT_UPDATE_DIR` unset, `UpdateDir` is no longer `/tmp`. With it set, the value is used as is.

## To verify

- Where the agent keeps its identity on disk (`server/internal/agentmode`), to pick the default directory next to it.
- Whether the container image's `HEALTHCHECK` or docs assume `/tmp` for the downloaded binaries.
