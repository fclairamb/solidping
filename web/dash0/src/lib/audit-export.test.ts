import { describe, expect, it } from "vitest";
import { buildAuditExportQuery } from "./audit-export";

const NOW = new Date("2026-06-01T12:00:00Z");

describe("buildAuditExportQuery", () => {
  it("maps the page filters and the range to since/until", () => {
    const params = new URLSearchParams(
      buildAuditExportQuery(
        "csv",
        { family: "auth", actorUserUid: "u1", targetType: "check", target: "api", sourceIp: "10.0.0.1", sinceHours: 24 },
        NOW,
      ),
    );
    expect(params.get("format")).toBe("csv");
    expect(params.get("type")).toBe("auth");
    expect(params.get("actorUserUid")).toBe("u1");
    expect(params.get("targetType")).toBe("check");
    expect(params.get("target")).toBe("api");
    expect(params.get("sourceIp")).toBe("10.0.0.1");
    expect(params.get("since")).toBe("2026-05-31T12:00:00.000Z");
    expect(params.get("until")).toBe("2026-06-01T12:00:00.000Z");
  });

  it("uses the last 366 days for the all-time range", () => {
    const params = new URLSearchParams(buildAuditExportQuery("ndjson", {}, NOW));
    expect(params.get("format")).toBe("ndjson");
    expect(params.get("since")).toBe("2025-05-31T12:00:00.000Z");
    expect(params.has("type")).toBe(false);
  });
});
