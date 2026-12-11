---
model: opus
effort: medium
---

# Gatus export: a check config key with a carriage return escapes the header comment into live YAML

## Problem

Found by the security scan of 2026-12-11 (finding N1).

Severity: Low. An org member who can edit a check (role `user` or above, or a team editor) plants the payload. It fires when an org admin runs `sp checks export --format gatus` (new in cd4e4973, #1351) and loads the file into Gatus.

- `RenderGatusYAML` (`server/internal/handlers/checks/exporters/gatus.go:154-160`) writes every warning as a `#   - ...` comment line. It only replaces `\n` with a space.
- YAML treats CR, NEL (U+0085), LS (U+2028) and PS (U+2029) as line breaks too (`yaml.v3`, the parser Gatus uses). A comment ends at the first one, so whatever follows becomes a document-level YAML node.
- Several warnings interpolate check data without quoting it:
  - `warnUnmapped` joins the names of the config keys it drops as-is (`gatus.go:298`).
  - `body_pattern*` puts the key name unquoted (`gatus.go:359`).
  - The JSONPath warning puts the operator unquoted (`gatus.go:459`).
- Check configs keep unknown keys: `normalizeCheckConfig` / `HTTPConfig.NormalizeConfig` (`server/internal/handlers/checks/service.go:5828`, `server/internal/checkers/checkhttp/config/config.go:851`) copy the map. The export document only strips secret and private keys. So a config key whose name holds `\r` reaches the warning verbatim.
- Checked with a throwaway test on `ToGatus` + `RenderGatusYAML`: a config key carrying a `\r` followed by `key: value` decodes as an extra root key of the generated config.
- Impact:
  - The injected block is hidden from a reviewer: a lone `\r` rewinds the line in most terminals.
  - It can add any Gatus root section the exporter does not write itself, for example a `maintenance:` window that silences every alert, or an `alerting:` webhook that sends every endpoint result to a host the member controls.
  - The endpoints the export does write are still emitted through the YAML encoder and stay correct. The flaw is limited to the free-text header.

## Proposal

1. In `RenderGatusYAML`, sanitize each warning before writing it. Replace every rune that is a YAML line break (`\r`, `\n`, U+0085, U+2028, U+2029) and every other control or format rune (`unicode.IsControl`, `unicode.Is(unicode.Cf, r)`) with a space. Put it in a small `commentSafe(string) string` helper, used for every line written outside the encoder.
2. Quote the user-controlled values interpolated into warnings, like the slug already is:
   - the dropped key names at `gatus.go:298` (`strconv.Quote` each one before the join);
   - the key at `gatus.go:359` (`%q`);
   - the operator at `gatus.go:459` (`%q`).

   The helper from step 1 is the real guard. Quoting keeps the comment readable.
3. Do not change the encoder path: `yaml.v3` already quotes scalars that hold line breaks.

## Tests

- `server/internal/handlers/checks/exporters/gatus_test.go`:
  - **Regression:** an `http` check whose config holds an unknown key containing `\r` followed by `injected: true` (one case per line-break rune: `\r`, U+0085, U+2028, U+2029). Render it, `yaml.Unmarshal` the output into a `map[string]any`, and assert there is no `injected` root key and the root keys are exactly the ones the exporter writes. It fails before the fix: `injected` is present for `\r`.
  - **Positive control:** the same check with an ordinary unknown key (`fooBar`) still produces the "settings with no Gatus equivalent were dropped" warning naming `"fooBar"`, and the endpoint is still exported.
  - The rendered file holds no rune from step 1 before the first non-comment line.
