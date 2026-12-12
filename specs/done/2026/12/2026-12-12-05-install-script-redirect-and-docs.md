---
model: sonnet
effort: medium
---

# `solidping.io/install.sh`: redirect to the installer of pkg.solidping.io, and document it

## Problem

A user asked for a `curl <link> | sh` installer. The script itself is specified in fclairamb/solidping-packages (`specs/todos/2026-12-12-01-install-script.md`): it adds the signed repository of the distribution and installs the package, and it is served at `https://pkg.solidping.io/install.sh`, from the repository that already holds the signing keys and the per-distribution install tests.

The address people will type is `https://solidping.io/install.sh`. The apex host is the SolidPing server (it serves `/docs`, `/llms.txt`, `/robots.txt`), not the marketing site, so the redirect belongs here.

## Decisions

- The server answers `GET /install.sh` with a `302` to `https://pkg.solidping.io/install.sh`. It never serves the script body: the script changes without a SolidPing release.
- The route exists on every instance, self-hosted included: the redirect is harmless there and keeps the code free of a host check. It is not served on customer custom domains (status pages).
- This spec ships after the script is live on pkg.solidping.io. Do not merge before `curl -fsSI https://pkg.solidping.io/install.sh` answers 200.

## Proposal

1. `server/internal/app/`: a `serveInstallScript` handler next to `serveDemoShortcut`, registered on `mainGroup` (`GET` and `HEAD` `/install.sh`), with the target in a package constant. `302 Found`, `Cache-Control: public, max-age=300`.
2. Make sure neither the SPA catch-all nor the legacy SPA redirect nor the custom-domain routing (`custom_domain_routing.go`) takes the path first. On a custom domain the path answers what any unknown path answers there.
3. Docs (`web/docs/docs/installation/linux.md`): a "Quick install" section at the top with the one-line command, the download-then-read variant, the flags (`--client`, `--no-start`, `--port`, `--admin-email`, `--uninstall`, `--purge`, `--method binary`) and one paragraph on what it does and how it is verified. The manual sections stay below as the reference. Link it from `intro.md` if the intro lists install methods.
4. `README.md`: first row of the install table, `curl -fsSL https://solidping.io/install.sh | sh`, linked to the Linux guide.
5. `CHANGELOG.md` entry, per `wiki/conventions/changelog.md`.

## Tests

- `server/internal/app/install_script_test.go`, in the style of `demo_shortcut_test.go`: `GET /install.sh` gives 302 with the exact `Location`; `HEAD` too; the same path on a custom-domain request does not redirect to pkg.solidping.io (positive control: the main host does, in the same test).
- A router-level test that the SPA catch-all does not answer `/install.sh` with the dashboard HTML.

## Acceptance criteria

- [ ] `curl -fsSL http://localhost:4000/install.sh | head -1` prints the shebang of the script published on pkg.solidping.io (manual check, needs network).
- [ ] The Linux guide and the README show the one-line install first.
- [ ] After the release that carries it is deployed: `curl -fsSI https://solidping.io/install.sh` shows the 302, and the daily smoke test of solidping-packages (its layer d) is green.

## Out of scope

- `www.solidping.io`: GitHub Pages cannot redirect, and the documented address is the apex. A mention on the marketing site's install section is a change in fclairamb/solidping-website, once this is live.
- `solidping update` for binary installs, and signing release binaries (artifact attestations): separate specs if wanted.
