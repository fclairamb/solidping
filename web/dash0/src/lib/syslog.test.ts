import { describe, expect, it } from "vitest";

import {
  SYSLOG_FACILITIES,
  syslogDefaultPort,
  syslogFacilityCode,
  syslogPreview,
  syslogTransport,
  withSyslogTransport,
} from "./syslog";

describe("syslog settings", () => {
  it("defaults to TLS on 6514, 514 for plain TCP", () => {
    expect(syslogTransport({})).toBe("tls");
    expect(syslogTransport({ transport: "tcp" })).toBe("tcp");
    expect(syslogDefaultPort("tls")).toBe(6514);
    expect(syslogDefaultPort("tcp")).toBe(514);
  });

  it("reads a facility by name or number, logaudit by default", () => {
    expect(SYSLOG_FACILITIES).toHaveLength(24);
    expect(syslogFacilityCode(undefined)).toBe(13);
    expect(syslogFacilityCode("local4")).toBe(20);
    expect(syslogFacilityCode("AUTH")).toBe(4);
    expect(syslogFacilityCode(3)).toBe(3);
    expect(syslogFacilityCode("17")).toBe(17);
    expect(syslogFacilityCode("local9")).toBe(13);
  });

  it("drops the TLS settings when switching to plain TCP", () => {
    const tls = { host: "siem", caCertificate: "ca", clientCertificate: "c", serverName: "s", clientKey: "k" };
    expect(withSyslogTransport(tls, "tcp", false)).toEqual({ host: "siem", transport: "tcp" });
    expect(withSyslogTransport(tls, "tcp", true)).toEqual({ host: "siem", transport: "tcp", clientKey: "" });
    expect(withSyslogTransport({ host: "siem" }, "tls", true)).toEqual({ host: "siem", transport: "tls" });
  });
});

describe("syslog preview", () => {
  it("builds an octet-counted RFC 5424 line by default", () => {
    const line = syslogPreview({}, "solidping.acme.com");
    const message = line.slice(line.indexOf(" ") + 1);
    expect(line.startsWith(`${new TextEncoder().encode(message).length} <109>1 `)).toBe(true);
    expect(message).toContain(" solidping.acme.com solidping - member.invited - {");
    expect(JSON.parse(message.slice(message.indexOf("{"))).eventType).toBe("member.invited");
  });

  it("follows the facility, app name, hostname and framing", () => {
    const line = syslogPreview(
      { facility: "local0", appName: "acme", hostname: "sp1", framing: "newline" },
      "ignored",
    );
    expect(line.startsWith("<133>1 2026-12-16T09:12:44.512000Z sp1 acme - member.invited - {")).toBe(true);
    expect(syslogPreview({ framing: "newline" }, "")).toContain(" - solidping - ");
  });
});
