---
model: opus
effort: medium
---

# Cap the size of the `values` an MQTT check keeps with `outputPaths`

## Problem

Found by the security scan of 2026-12-13 (finding NF1).

- **Severity:** Medium. A memory and storage exhaustion vector on shared workers and API nodes.
- **Who can trigger it:** any org member who can edit a check (`user`, or a team edit right), pointing an MQTT check at a broker they run.
- **Introduced by:** `fdda2db26` (#1415). It is on main but in no release yet. v0.68.0 does not contain it.

The flaw:

- Before #1415, an MQTT subscribe result kept at most 8 KiB of the message (`maxOutputMessage`, `server/internal/checkers/checkmqtt/subscribe.go:15`, applied by `truncate` at `:215-220`).
- With `outputPaths` set, `subscribe.go:134-137` deletes that truncated `message` and stores `extractValues(cfg.OutputPaths, data)` instead.
- `extractValues` (`subscribe.go:170-196`) keeps every match of every path, untruncated:
  - one match is stored as is;
  - several matches are stored as a list of whole subtrees.
- Up to 32 paths are allowed (`MaxOutputPaths`, `config/config.go:50`). `validateOutputPaths` (`:375`) checks only that each path parses.
- The input is capped at 1 MiB (`maxIncomingPacket`, `checker.go:27`), but the output is not:
  - `$` keeps the whole decoded document. 32 such paths keep 32 copies, about 32 MiB per result.
  - A recursive-descent path (`..`) returns every node of the document, so each nested subtree is repeated once per ancestor. A deeply nested message with a large leaf makes the serialized output grow with depth × size. That reaches several GiB for a 1 MiB message, within Go's JSON nesting limit.
- Nothing caps a result's output between the checker and the database. The agent WebSocket path has its own frame cap (`agentws/handler.go:2025`). The built-in workers do not.

Impact:

- Marshalling such a result can OOM-kill the shared worker that runs it, and monitoring stops for every org on that worker.
- `POST /api/v1/orgs/:org/checks/test-run` (`server/internal/app/server.go:1321`) and the MCP probes run the checker on the API node itself.
- Even the bounded case writes tens of MiB into `results.output` on every run, a DB-growth vector on multi-tenant instances.
- This is the class closed for raw messages by `specs/done/2026/12/2026-12-12-03-mqtt-incoming-packet-cap.md`. `outputPaths` reopened it on the output side.

## Proposal

1. In `extractValues` (`subscribe.go:170`), enforce one byte budget for the whole `values` map, for example the existing 8 KiB `maxOutputMessage`. That keeps an MQTT result no larger than before #1415.
   - Marshal each match as it is added and count its bytes against the budget.
   - A match that does not fit is replaced by a short marker, for example `"…(truncated)"`.
   - Stop collecting a path's matches once the budget is spent.
   - Add a `valuesTruncated: true` output key when anything was cut, like the HTTP capture does for bodies.
2. Cap the number of matches per path, for example 100, so recursive descent cannot build a huge slice before the budget check runs. Count matches while walking where the jp API allows it.
3. Keep the user-facing contract:
   - a path with no match stays `null`;
   - one match stays a scalar or an object;
   - several matches stay a list.
4. Update the MQTT check docs (`web/docs/`, `outputPaths` section) with one sentence on the output budget.

## Tests

In `server/internal/checkers/checkmqtt/subscribe_test.go` (or the existing outputPaths tests):

- **Regression (fails before the fix):**
  - A ~900 KiB JSON message with `outputPaths: ["$"]` repeated under 32 distinct spellings (`$`, `$.*`…) gives a result whose marshalled `output` is at most the budget plus a small constant, with `valuesTruncated: true`.
  - A deeply nested message (depth ~2000) with a 100 KiB leaf and the path `$..*` stays under the budget and finishes quickly. Assert the size, and add a timeout guard.
- **Positive control:** a small message, such as `{"temp": 21.5, "hum": 40}` with `outputPaths: ["$.temp", "$.hum"]`, still gives `values: {"$.temp": 21.5, "$.hum": 40}` with no `valuesTruncated` key, and the check is `up`.
- A path with several small matches still returns the full list when it fits the budget.
