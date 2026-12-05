---
model: sonnet
effort: high
pr: own
automerge: false
---

# Browser checks out of the box: a `-chrome` image, a one-flag compose profile, a clear dashboard warning

GitHub Issue: https://github.com/fclairamb/solidping/issues/1237

## Source

Filed by the maintainer after an independent review (fossfeed.com) listed "the image has no Chrome" as the first thing a new user has to work around. The issue carries a full plan: a `-chrome` image variant built by its own workflow, a compose file where `--profile browser` is the only step, a dashboard warning that says "this server has no Chrome" and links to the fix, one Renovate-managed Chrome pin everywhere, and docs. It explicitly rules out Chrome in the default image and a separate repository.

The report is right on the gap. Two details in it are off, corrected below: the `browser` profile lives in `docker-compose.dev.yml`, not in the production `docker-compose.yml`; and the Renovate manager matches `docker-compose.dev.yml`, not `docker-compose.yml`.

## Problem

- **No image ships Chrome.** `Dockerfile:141` is `gcr.io/distroless/base-debian13:nonroot`. The release job builds it for `linux/amd64,linux/arm64,linux/riscv64` (`.github/workflows/ci.yml:1572-1576` and `:1830-1835`). The local-binary path exists already: `SP_CHECKERS_BROWSER_CHROME_PATH` (`server/internal/config/config.go:2966`) feeds `allocator()` (`server/internal/checkers/checkbrowser/checker.go:561-591`), and the capability probe for that path is a binary lookup (`server/internal/checkers/checkbrowser/availability.go:155-161`).
- **Chrome flags for a default container.** `allocator()` starts from `chromedp.DefaultExecAllocatorOptions` and adds only the exec path, egress flags and proxy flags (`checker.go:569-589`). Neither `--no-sandbox` nor `--disable-dev-shm-usage` is passed, so headless-shell as user 65532 without `SYS_ADMIN` and with the default 64 MB `/dev/shm` will fail to start or crash tabs.
- **Production compose has no browser.** `docker-compose.yml` (root, the documented production file) has only `db` and `solidping`. The `browser` service with `profiles: ["browser"]` is in `docker-compose.dev.yml:28-62`. The install page asks the user to paste a `browser` service and an env var (`web/docs/docs/installation/docker-compose.md:215-245`), with `depends_on: browser`, which compose rejects when the profile is off.
- **Warning wording.** `browserRegionWarningMessage` (`server/internal/handlers/checks/browsercap.go:172-195`) always speaks per region ("region X reports no headless Chrome on its live workers"), even on a single-server install where no region has Chrome, and never points at the fix. The check form renders field warnings for `regions` and the rate limit (`web/dash0/src/components/shared/check-form.tsx:2153-2166`, `:2378-2382`); whether the `REGION_NO_BROWSER` warning (field `browserWarningField`) shows before the first run is unverified and untested.
- **Pins drift.** The only Renovate custom manager for `chromedp/headless-shell` matches `docker-compose.dev.yml` (`.github/renovate.json`, `customManagers[0]`), which is on `160.0.8195.7`; the doc snippets are on `159.0.8154.34` (`web/docs/docs/installation/docker-compose.md:224`, `web/docs/docs/installation/kubernetes.md:374`). The package rule's description says the pin is "never a shipped artifact", which becomes false.

## Why a spec

- A new CI workflow and a new published artifact (release pipeline change).
- Several subsystems: Docker/CI, Renovate, Go checker flags, the check API's warning text, dash0, docs. Well over 4 files and 150 lines.
- A product decision on the warning wording and the docs link.

## Proposal

### 1. `Dockerfile.chrome` and its workflow

- `Dockerfile.chrome`, no source build:
  - `ARG SOLIDPING_VERSION` and `FROM ghcr.io/fclairamb/solidping:${SOLIDPING_VERSION} AS app`.
  - `FROM chromedp/headless-shell:<pinned numbered tag>` (the same tag as `docker-compose.dev.yml`).
  - `COPY --from=app` `/app/solidping` and `/data` (owned by 65532), plus anything else the main image's final stage copies (CA certs are in headless-shell already; check timezone data).
  - The same `ENV`, `VOLUME /data`, `EXPOSE 4000`, `HEALTHCHECK` and `ENTRYPOINT` as `Dockerfile:162-179`, `USER 65532:65532`, plus `SP_CHECKERS_BROWSER_CHROME_PATH=/headless-shell/headless-shell` and no CDP URL. Reset the base image's `ENTRYPOINT`/`CMD` (headless-shell's `run.sh`).
- `.github/workflows/chrome-image.yml`, separate from `ci.yml` and `release-please.yml`:
  - `on: workflow_run` of the CI workflow, completed with success, for a `v*` tag (the run that pushed the release image); plus `push` to `main` with `paths: [Dockerfile.chrome]` (a Renovate Chrome bump), which rebuilds the tags of the latest release (`gh release view --json tagName`); plus `workflow_dispatch` with an optional version.
  - Tags with `docker/metadata-action`: `<version>-chrome`, `<major>.<minor>-chrome`, `latest-chrome`. On the Chrome-bump path, only retag when the version is the latest release (no `latest-chrome` regression).
  - `platforms: linux/amd64,linux/arm64` (headless-shell has no riscv64).
  - A smoke step before push: run the amd64 image, wait for `/api/v1/health` (or the healthcheck command), and assert the worker advertises the `browser` capability (e.g. the server log line, or the regions API in test mode).
  - It can fail without touching the release: no `needs:` from release jobs, no required status.
- Go: in `allocator()` exec path (`checker.go:569`), add `chromedp.NoSandbox` and `chromedp.Flag("disable-dev-shm-usage", true)` so the default container works without `--shm-size` or extra capabilities. Unit-test the option list (or the flags map) so a refactor cannot drop them. Measure that a check runs with `docker run` and no flag.
- Measure the compressed size of `latest-chrome` per arch and write it in the docs (issue estimate: ~280 MB vs 125 MB).

### 2. Compose: one flag

- Root `docker-compose.yml`: add a `browser` service (pinned headless-shell, `profiles: ["browser"]`, no published port, `shm_size: 1gb`, the entrypoint of `docker-compose.dev.yml:51-58` minus the dev-only `--host-resolver-rules`), and set `SP_CHECKERS_BROWSER_CDP_URL: ws://browser:9222` on `solidping` unconditionally. No `depends_on` on `browser` (it would break the profile-off case). With the profile off, the probe fails (`availability.go:155-158`) and `browser` is not advertised.
- Check the probe/cache re-probes so starting the profile later is picked up without restarting SolidPing; if it is not, document the restart.
- Header comment of the file: `docker compose --profile browser up -d` to enable browser checks.

### 3. Dashboard warning

- `browsercap.go`: when no region of the index advertises a browser (`browserCapableRegions` empty), return a server-wide message: "this server has no headless Chrome, so browser checks cannot run. Use the `-chrome` image or start the compose `browser` profile." Keep the per-region wording when some region has Chrome. Go test for both messages.
- Carry the docs link: add it to the message as a URL, or (preferred, see Open questions) let dash0 map `code === "REGION_NO_BROWSER"` to a translated text with a link to `/docs/features/check-types#browser`.
- dash0: make sure the check form renders the `browserWarningField` warning from the validation endpoint before the first save/run (as `check-regions-warning` does), with `data-testid="check-browser-warning"` and `data-testid="check-browser-warning-link"`; translations in `src/locales/{en,fr,de,es,zh}/checks.json`.
- E2E (`web/dash0/e2e/`): on the test server (no Chrome), creating a browser check shows `check-browser-warning` with the link, before saving.

### 4. One Chrome pin

- `.github/renovate.json` custom manager: extend `managerFilePatterns` to `docker-compose.yml`, `Dockerfile.chrome`, `web/docs/docs/installation/docker-compose.md`, `web/docs/docs/installation/kubernetes.md`, and add a `matchStrings` entry for `FROM chromedp/headless-shell:<version>`. Bump all pins to the current one in the same change.
- Rewrite the package rule's description: the pin now ships in the `-chrome` image; the E2E job tests it on every PR, and a merge to `main` republishes the `-chrome` tags.

### 5. Docs

- `installation/docker.md`: a "Browser checks" section with `docker run ghcr.io/fclairamb/solidping:latest-chrome`, the archs, the measured size.
- `installation/docker-compose.md`: replace the paste-this snippet (`:215-245`) by "the compose file carries it, run `docker compose --profile browser up -d`", keeping the egress-policy and proxy notes.
- `features/check-types.md#browser`: list the `-chrome` image as a third way to get Chrome.
- Single-container platform pages (Railway, Fly, CasaOS) can mention the tag in one line each.

## Open questions

1. **Where does the docs link live?** Recommended: dash0 maps the `REGION_NO_BROWSER` code to a translated message with a link, and the API message stays plain text. Trade-off: the API text and the UI text can diverge slightly, but the UI gets i18n and a real link instead of a URL in a sentence.
2. **Chrome-bump rebuild scope.** Recommended: rebuild only the latest release's tags. Trade-off: older `<x.y>-chrome` tags keep their old Chrome, which is acceptable since users on an old pin chose it.

## Closing the issue

This spec closes #1237. The implementing PR body **must** carry a `Closes #1237` line so the squash-merge closes it. When the spec is archived to `specs/done/`, verify the issue is closed and, if the merge did not close it, close it by hand:

    gh issue close 1237 --comment "Implemented by <PR or commit>; spec: <archived spec path>"

## Resolved open questions

1. **Docs link:** dash0 maps the `REGION_NO_BROWSER` code to a translated message with a link to the install docs; the API message stays plain text. (autopilot: recommended answer)
2. **Chrome-bump rebuild scope:** a Chrome bump on `main` rebuilds only the latest release's `-chrome` tags. (autopilot: recommended answer)
