# Agents report the app that wraps their binary (Android app version)

## Source

Florent, 2026-12-09: the Android agent app (`solidping-android-agent`) should report its own app
version as part of the agent's system properties, in a generic way that only applies when
something wraps the binary, and the dashboard should show it.

## Design

- The system report of spec 2026-12-09-01 (`sysinfo.Info`, `workers.agent_system`) gets a
  `wrapper` block: `{ "name": "android", "version": "0.2.1" }`. Absent for a binary run on its
  own. The JSON column needs no migration.
- The binary never guesses it. The wrapping app passes `SP_AGENT_WRAPPER_NAME` and
  `SP_AGENT_WRAPPER_VERSION`, and optionally `SP_AGENT_OS_NAME` (Android has no `/etc/os-release`,
  so `osName` is empty without it). The values are sanitized like the other fields and capped at
  64 characters; a version without a name is dropped.
- API: `system.wrapper` on the agent views (`{ name, version }`), omitted without a wrapper.
- Dashboard: the system cell reads `android/arm64 · Android app 0.2.1`; the tooltip adds an "App"
  line. Known names have a translated label (`agentSystem.wrappers.<name>`), others show as sent.
- No device model or anything identifying (same rule as spec 2026-12-09-01).

## Rollout

Older binaries ignore the new variables, so the Android app can set them at once; the values show
up once it embeds a SolidPing release that includes this change.
