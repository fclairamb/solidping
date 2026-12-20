import { describe, expect, it } from "vitest";
import "@/i18n";

import { isIPv4CIDR, lanScanModule, splitList } from "./lan-scan";
import type { CheckConfig } from "./common";

function roundTrip(stored: CheckConfig): CheckConfig {
  return lanScanModule.toConfig(lanScanModule.fromConfig(stored)).config;
}

describe("lanScanModule", () => {
  it("round-trips the ranges and the ports", () => {
    const stored = { cidrs: ["192.168.1.0/24", "10.0.0.0/28"], ports: [22, 443] };
    expect(roundTrip(stored)).toEqual(stored);
  });

  it("leaves the ports out when none is typed: the server probes its defaults", () => {
    expect(roundTrip({ cidrs: ["192.168.1.0/24"] })).toEqual({ cidrs: ["192.168.1.0/24"] });
  });

  it("needs a range", () => {
    const { errors } = lanScanModule.toConfig({ cidrs: "  ", ports: "" });
    expect(errors.map((e) => e.name)).toEqual(["cidrs"]);
  });

  it("refuses an IPv6 or malformed range", () => {
    for (const cidrs of ["fd00::/64", "192.168.1.0", "300.1.1.0/24", "10.0.0.0/33"]) {
      const { errors } = lanScanModule.toConfig({ cidrs, ports: "" });
      expect(errors.map((e) => e.name), cidrs).toEqual(["cidrs"]);
    }
  });

  it("refuses a port out of range, or too many", () => {
    for (const ports of ["0", "70000", "ssh", Array.from({ length: 33 }, (_, i) => i + 1).join(",")]) {
      const { errors } = lanScanModule.toConfig({ cidrs: "10.0.0.0/24", ports });
      expect(errors.map((e) => e.name), ports).toEqual(["ports"]);
    }
  });

  it("splits on newlines, commas and spaces", () => {
    expect(splitList("10.0.0.0/24\n10.0.1.0/24, 10.0.2.0/24")).toEqual([
      "10.0.0.0/24",
      "10.0.1.0/24",
      "10.0.2.0/24",
    ]);
    expect(isIPv4CIDR("10.0.0.0/24")).toBe(true);
  });
});
