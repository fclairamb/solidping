import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import {
  DEFAULT_AUDIT_STREAM_CATEGORIES,
  OPT_IN_AUDIT_STREAM_CATEGORIES,
  auditStreamFormValue,
  auditStreamRequest,
  canStreamAudit,
  enableAuditStream,
  formatPendingCount,
  isAuditDestination,
  isAuditStreamValid,
} from "./audit-stream";
import { canNotify } from "@/api/hooks";

// The server's lists (spec 2026-12-16-02 §5). A family added there must reach
// the panel's checkboxes.
function serverList(fn: string): string[] {
  const src = readFileSync(
    fileURLToPath(
      new URL("../../../../server/internal/db/models/event_category.go", import.meta.url),
    ),
    "utf8",
  );
  const start = src.indexOf(`func ${fn}() []string {`);
  expect(start).toBeGreaterThanOrEqual(0);
  const body = src.slice(start, src.indexOf("\n}", start));
  return [...body.matchAll(/"([a-z_]+)"/g)].map((m) => m[1]);
}

describe("audit stream categories", () => {
  it("mirror the server's default and opt-in lists", () => {
    expect([...DEFAULT_AUDIT_STREAM_CATEGORIES]).toEqual(serverList("DefaultAuditStreamCategories"));
    expect([...OPT_IN_AUDIT_STREAM_CATEGORIES]).toEqual(serverList("OptInAuditStreamCategories"));
  });

  it("are offered for webhooks and OTLP logs only", () => {
    expect(canStreamAudit("webhook")).toBe(true);
    expect(canStreamAudit("otlp-logs")).toBe(true);
    expect(canStreamAudit("slack")).toBe(false);
  });

  it("an OTLP logs integration is an audit log destination, never a channel", () => {
    expect(isAuditDestination("otlp-logs")).toBe(true);
    expect(isAuditDestination("webhook")).toBe(false);
    expect(canNotify("otlp-logs")).toBe(false);
  });

  it("a syslog integration is an audit log destination, never a channel", () => {
    expect(canStreamAudit("syslog")).toBe(true);
    expect(isAuditDestination("syslog")).toBe(true);
    expect(canNotify("syslog")).toBe(false);
  });
});

describe("audit stream form value", () => {
  it("starts off with nothing selected", () => {
    expect(auditStreamFormValue(undefined)).toEqual({ enabled: false, categories: [] });
    expect(auditStreamFormValue({ enabled: true, categories: ["auth"] })).toEqual({
      enabled: true,
      categories: ["auth"],
    });
  });

  it("pre-checks the default set on first enable, keeps a previous selection", () => {
    expect(enableAuditStream({ enabled: false, categories: [] }).categories).toEqual([
      ...DEFAULT_AUDIT_STREAM_CATEGORIES,
    ]);
    expect(enableAuditStream({ enabled: false, categories: ["check"] })).toEqual({
      enabled: true,
      categories: ["check"],
    });
  });

  it("refuses an enabled stream with no category", () => {
    expect(isAuditStreamValid({ enabled: true, categories: [] })).toBe(false);
    expect(isAuditStreamValid({ enabled: false, categories: [] })).toBe(true);
    expect(isAuditStreamValid({ enabled: true, categories: ["auth"] })).toBe(true);
  });
});

describe("auditStreamRequest", () => {
  it("sends nothing when the stream stays off or nothing changed", () => {
    expect(auditStreamRequest(undefined, undefined)).toBeUndefined();
    expect(auditStreamRequest({ enabled: false, categories: [] }, undefined)).toBeUndefined();
    expect(
      auditStreamRequest(
        { enabled: true, categories: ["member", "auth"] },
        { enabled: true, categories: ["auth", "member"] },
      ),
    ).toBeUndefined();
  });

  it("sends an enable, a category change and a disable", () => {
    expect(auditStreamRequest({ enabled: true, categories: ["auth"] }, undefined)).toEqual({
      enabled: true,
      categories: ["auth"],
    });
    expect(
      auditStreamRequest(
        { enabled: true, categories: ["auth", "check"] },
        { enabled: true, categories: ["auth"] },
      ),
    ).toEqual({ enabled: true, categories: ["auth", "check"] });
    expect(
      auditStreamRequest(
        { enabled: false, categories: ["auth"] },
        { enabled: true, categories: ["auth"] },
      ),
    ).toEqual({ enabled: false, categories: ["auth"] });
  });
});

describe("formatPendingCount", () => {
  it("shows the cap as 1000+", () => {
    expect(formatPendingCount(0)).toBe("0");
    expect(formatPendingCount(312)).toBe("312");
    expect(formatPendingCount(1000)).toBe("1000+");
  });
});
