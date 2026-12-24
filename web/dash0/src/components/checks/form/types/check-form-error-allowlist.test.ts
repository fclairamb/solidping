// Allowlist completeness test (remediation correction #10): the check-form
// field-error wiring cannot be proven complete by one e2e pass over two
// fields, so this test fixes the list of fields that MUST expose the
// aria-invalid / aria-describedby error contract and asserts the source of
// each module actually wires it:
//
//   1. the control carries `fieldErrorProps(errors, "<field>")` (which emits
//      aria-invalid + aria-describedby) or, for the shared check-form itself,
//      an explicit `aria-invalid` attribute;
//   2. the visible error paragraph carries the stable
//      `id={fieldErrorId("<field>")}` (or the shared form's fixed error id).
//
// When you add a new validation error site to check-form or a type module,
// wire it with the same pattern and add it to ALLOWLIST below. The shared
// helper lives in ./field-error.tsx; its runtime behavior is covered by
// field-error.test.tsx.
//
// Known residuals deliberately not in the control-wiring allowlist (they
// render an error paragraph with an id but their control is a non-focusable
// composite/editor or does not carry aria-invalid yet):
//   dns: expected_values, on_change, baseline; mail: delivery_to;
//   misc: screenshot, aiContract, script, status; socket-target's dynamic
//   `${prefix}-socket-error` id (wired to its control but keyed by prefix);
//   PortInput (port fields) carries aria-invalid but not aria-describedby;
//   plugin-config-errors is a list for a CodeMirror editor.
import { readFileSync } from "node:fs";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

import { fieldErrorId } from "./field-error";

const DIR = import.meta.dirname;
const read = (file: string) => readFileSync(join(DIR, file), "utf8");

interface Entry {
  /** Source file, relative to this directory ("../.." reaches shared/). */
  file: string;
  /** The validation field name the error is reported under. */
  field: string;
  /**
   * For the shared check-form (which does not use the shared helper), the
   * fixed id of the visible error paragraph instead of fieldErrorId().
   */
  errorId?: string;
}

const ALLOWLIST: Entry[] = [
  // ── shared check-form.tsx (explicit wiring, hint/error composition) ──
  { file: "../../../shared/check-form.tsx", field: "slug", errorId: "check-slug-error" },
  { file: "../../../shared/check-form.tsx", field: "regionSpread", errorId: "region-spread-error" },
  { file: "../../../shared/check-form.tsx", field: "failQuorumCount", errorId: "check-fail-quorum-error" },
  { file: "../../../shared/check-form.tsx", field: "timeout", errorId: "check-timeout-error" },
  { file: "../../../shared/check-form.tsx", field: "tunnelCheckUid", errorId: "check-tunnel-error" },
  { file: "../../../shared/check-form.tsx", field: "ipVersion", errorId: "check-ip-version-error" },

  // ── per-type field modules (shared fieldErrorProps helper) ──
  { file: "http.tsx", field: "url" },
  { file: "http.tsx", field: "expected_status_codes" },
  { file: "http.tsx", field: "expectedFinalUrl" },
  { file: "http.tsx", field: "unix_socket" },
  { file: "web.tsx", field: "url" },
  { file: "network.tsx", field: "host" },
  { file: "network.tsx", field: "socket" },
  { file: "network.tsx", field: "testTarget" },
  { file: "network.tsx", field: "count" },
  { file: "network.tsx", field: "interval" },
  { file: "network.tsx", field: "packet_size" },
  { file: "network.tsx", field: "ttl" },
  { file: "network.tsx", field: "max_packet_loss_percent" },
  { file: "network.tsx", field: "max_avg_rtt_ms" },
  { file: "dns.tsx", field: "host" },
  { file: "dns.tsx", field: "nameserver" },
  { file: "dns.tsx", field: "domain" },
  { file: "dns.tsx", field: "target" },
  { file: "dns.tsx", field: "expected_ips" },
  { file: "clickhouse.tsx", field: "host" },
  { file: "misc.tsx", field: "host" },
  { file: "misc.tsx", field: "port" },
  { file: "misc.tsx", field: "username" },
  { file: "misc.tsx", field: "password" },
  { file: "misc.tsx", field: "sleep_ms" },
  { file: "misc.tsx", field: "jitter_ms" },
  { file: "infra.tsx", field: "host" },
  { file: "infra.tsx", field: "port" },
  { file: "infra.tsx", field: "oid" },
  { file: "infra.tsx", field: "containerName" },
  { file: "infra.tsx", field: "url" },
  { file: "infra.tsx", field: "query" },
  { file: "infra.tsx", field: "metric" },
  { file: "infra.tsx", field: "criticalValue" },
  { file: "mail.tsx", field: "mail_from" },
  { file: "mail.tsx", field: "host" },
  { file: "mail.tsx", field: "port" },
  { file: "messaging.tsx", field: "host" },
  { file: "messaging.tsx", field: "port" },
  { file: "messaging.tsx", field: "topic" },
  { file: "messaging.tsx", field: "shareConnection" },
  { file: "mqtt-listen.tsx", field: "topic" },
  { file: "crawl.tsx", field: "url" },
  { file: "crawl.tsx", field: "maxPages" },
  { file: "crawl.tsx", field: "maxRunDuration" },
  { file: "host.tsx", field: "diskPath" },
  { file: "health.tsx", field: "maxAge" },
  { file: "systemd.tsx", field: "unit" },
  { file: "lan-scan.tsx", field: "cidrs" },
  { file: "lan-scan.tsx", field: "ports" },
  { file: "vendor-status.tsx", field: "url" },
];

describe("check-form field-error allowlist (aria-invalid + describedby wiring)", () => {
  for (const { file, field, errorId } of ALLOWLIST) {
    it(`wires "${field}" in ${file}`, () => {
      const src = read(file);
      const expectedId = errorId ?? fieldErrorId(field);
      // The visible error paragraph carries the stable id (directly, or via
      // a shared per-module error component that emits fieldErrorId(name)).
      expect(
        src.includes(errorId ? `id="${expectedId}"` : `fieldErrorId("${field}")`) ||
          src.includes("fieldErrorId(name)"),
        `error paragraph id (${expectedId}) must exist in ${file}`,
      ).toBe(true);
      if (errorId) {
        // Shared check-form: the error paragraph carries id="${expectedId}"
        // AND the control side references that same id (aria-describedby or
        // an errorId prop passed to a child control), so the literal quoted id
        // must occur at least twice. Removing the control wiring drops the
        // count to one and fails this assertion.
        const occurrences = src.split(`"${expectedId}"`).length - 1;
        expect(
          occurrences,
          `"${expectedId}" must appear on both the error paragraph and the control wiring in ${file}`,
        ).toBeGreaterThanOrEqual(2);
        expect(src, `aria-invalid must be set in ${file}`).toContain(
          "aria-invalid",
        );
      } else {
        // Type modules: either the control spreads the shared helper for this
        // field, or it composes fieldErrorId("<field>") directly inside an
        // aria-describedby expression (custom controls like TokenChipsInput /
        // Switch that cannot take a plain spread). Merely having an error
        // paragraph with the id is NOT enough: the control side must reference
        // it through aria-describedby.
        const viaSpread = `fieldErrorProps(errors, "${field}")`;
        const escaped = field.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
        const viaExplicit = new RegExp(
          `aria-describedby[\\s\\S]{0,220}?fieldErrorId\\(\"${escaped}\"\\)`,
        ).test(src);
        expect(
          src.includes(viaSpread) || viaExplicit,
          `fieldErrorProps(errors, "${field}") or an aria-describedby referencing fieldErrorId("${field}") must be wired on the control in ${file}`,
        ).toBe(true);
      }
    });
  }
describe("socket-target dynamic error wiring", () => {
  it("wires aria-invalid and aria-describedby to ${prefix}-socket-error", () => {
    const src = read("socket-target.tsx");
    expect(src).toContain("aria-invalid={error ? true : undefined}");
    expect(src).toContain("aria-describedby={error ? `${prefix}-socket-error` : undefined}");
    expect(src).toContain("id={`${prefix}-socket-error`}");
  });
});

});
