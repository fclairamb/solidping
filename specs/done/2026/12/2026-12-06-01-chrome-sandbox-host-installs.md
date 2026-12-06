---
model: opus
effort: medium
---

# Keep Chrome's sandbox on for browser checks outside the -chrome image

## Problem
Found by the security scan of 2026-12-06 (finding BG1). Severity: Medium.

**Who can trigger it:** anyone who controls content that a browser check loads, and who also has a working Chrome renderer exploit:
- a check author (an org member, which on SaaS means anyone);
- the operator of a monitored site, or a compromised third-party script on it;
- on a private agent, any member of the agent's org, against the agent operator's machine.

**Code:**
- Since a8503700 (#1256), `allocator()` appends `containerExecFlags()` to every Chrome the process starts (`server/internal/checkers/checkbrowser/checker.go:573-578`).
- `containerExecFlags()` returns `no-sandbox: true` and `disable-dev-shm-usage: true` (`checker.go:600-607`). No condition applies: no `SP_RUNS_IN_IMAGE` check, no container detection, no setting.
- `chromedp.DefaultExecAllocatorOptions` has no `no-sandbox`, and already has `disable-dev-shm-usage`. So before #1256, a Chrome started by the server or by a private agent (`agentmode` runs the same checker through `checkworker`) on a host install ran sandboxed. It now never does.
- The flag is redundant where it is needed. The `-chrome` image's `/usr/local/bin/chrome` wrapper already passes `--no-sandbox --disable-dev-shm-usage` (`Dockerfile.chrome:36-44`, 41b151f5), and that image points `SP_CHECKERS_BROWSER_CHROME_PATH` at the wrapper.
- `TestContainerExecFlags` (`checker_test.go:364-371`) pins the current behaviour.
- This contradicts the project's own rule in `session_live_test.go:33-36`: launching with `--no-sandbox` "is refused on purpose: the exec path is PRODUCTION code, and a browser check navigates to arbitrary customer URLs".

**Impact:**
- Chrome's sandbox is the boundary between a compromised renderer and the process's user.
- Without it, a renderer exploit served by a checked page runs code directly as the solidping user on a host install, or as the agent's user on an agent machine.
- In the `-chrome` image, Chrome shares uid 65532 and `/data` with the server (`Dockerfile.chrome:28-29, 48-58`). `/data` holds the SQLite database and, since #1259, the generated `/data/encryption.key`. One renderer exploit therefore yields every stored secret and the JWT signing key.
- Spec 2026-08-19-03 rejected bundling Chrome into the server image for this reason. The `-chrome` image docs (`web/docs/docs/installation/docker.md:194-210`) do not mention the trade-off.

**Not affected:** deployments that use a remote Chrome through `SP_CHECKERS_BROWSER_CDP_URL` (the compose `browser` profile, the dev devloop). `allocator()` returns before the flags are added (`checker.go:565-567`).

## Proposal
1. In `server/internal/checkers/checkbrowser/checker.go`, stop adding `no-sandbox` by default:
   - Remove `containerExecFlags()`, or reduce it to an explicit opt-in.
   - Add `--no-sandbox` only when the operator asks for it, through a new `SP_CHECKERS_BROWSER_NO_SANDBOX` setting (default false). Add it to `config.go` next to `ChromePath`, to `envvars.go`, and to the docs/defaults test.
   - Keep `disable-dev-shm-usage`. chromedp's defaults already set it.
2. Leave the `-chrome` image as is: its wrapper owns `--no-sandbox`, so it needs no setting.
3. When the exec Chrome fails to start with Chrome's "No usable sandbox" message, return a check error that names `SP_CHECKERS_BROWSER_NO_SANDBOX` and the `-chrome` image. A custom container that relied on #1256 then learns the fix instead of seeing a bare start failure.
4. Docs:
   - `web/docs/docs/installation/docker.md#browser-checks`: say that the `-chrome` image runs Chrome without its sandbox, in the same container and as the same user as the server, the database and the encryption key. Recommend the separate `browser` container (compose profile or `SP_CHECKERS_BROWSER_CDP_URL`) when check authors are not fully trusted.
   - Document the new variable on the configuration page that lists the `SP_CHECKERS_BROWSER_*` variables.
5. Add a CHANGELOG entry under Security.

## Tests
- `server/internal/checkers/checkbrowser/checker_test.go`:
  - Replace `TestContainerExecFlags` with a test that builds the exec allocator's flag set with default settings and asserts there is no `no-sandbox`. It must fail before the fix: today the flag is always there.
  - Positive control: with `SP_CHECKERS_BROWSER_NO_SANDBOX=true`, the flag set contains `no-sandbox`.
  - If `allocator()` gives no access to its options, extract the flag building into a pure function and test that.
- The error mapping from step 3: a start failure that mentions "No usable sandbox" yields the message naming the setting. Any other start failure keeps its current message.
- `scripts/chrome-image-smoke.sh` (run by `chrome-image.yml` on a PR that touches `Dockerfile.chrome`, and on release): still passes a real browser check in the `-chrome` image, because the wrapper supplies the flag. Run it locally when Docker is available, and list it in the PR's test plan.

## To verify
- Where the browser settings are read: `config.go:2961-2972` reads `SP_CHECKERS_BROWSER_CHROME_PATH` by hand. Wire the new variable the same way.
- Whether the live browser tests (`session_live_test.go`) start Chrome through `allocator()`. If they do, check they still pass or skip honestly once the default flag is gone.
