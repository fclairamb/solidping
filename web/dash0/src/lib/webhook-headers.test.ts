import { describe, expect, it } from "vitest";

import {
  headerRowErrors,
  headerRowsFromSettings,
  isSigningHeader,
  looksLikeCredential,
  splitHeaderRows,
  type WebhookHeaderRow,
} from "./webhook-headers";

const row = (name: string, value: string, secret = false, stored = false): WebhookHeaderRow => ({
  name,
  value,
  secret,
  stored,
});

describe("looksLikeCredential", () => {
  it.each([
    ["Authorization", true],
    ["proxy-authorization", true],
    ["Cookie", true],
    ["X-Api-Key", true],
    ["X-Auth-Token", true],
    ["X-Client-Secret", true],
    ["X-Password", true],
    ["X-Tenant", false],
    ["", false],
  ])("%s → %s", (name, expected) => {
    expect(looksLikeCredential(name)).toBe(expected);
  });
});

describe("isSigningHeader", () => {
  it("matches the three Standard Webhooks headers, case-insensitively", () => {
    expect(isSigningHeader("Webhook-Id")).toBe(true);
    expect(isSigningHeader("webhook-timestamp")).toBe(true);
    expect(isSigningHeader("WEBHOOK-SIGNATURE")).toBe(true);
    expect(isSigningHeader("Webhook-Other")).toBe(false);
  });
});

describe("headerRowsFromSettings", () => {
  it("lists plain headers with their value and stored secrets by name", () => {
    expect(
      headerRowsFromSettings({ headers: { "X-Tenant": "acme", bad: 1 } }, ["Authorization"]),
    ).toEqual([row("X-Tenant", "acme"), row("Authorization", "", true, true)]);
    expect(headerRowsFromSettings(undefined, undefined)).toEqual([]);
    expect(headerRowsFromSettings({ headers: ["x"] }, undefined)).toEqual([]);
  });
});

describe("headerRowErrors", () => {
  it("refuses the signing headers and duplicate names", () => {
    expect(
      headerRowErrors([
        row("X-A", "1"),
        row("webhook-id", "x"),
        row("x-a", "2", true),
        row("", ""),
      ]),
    ).toEqual([undefined, "signing", "duplicate", undefined]);
  });
});

describe("splitHeaderRows", () => {
  it("splits rows between headers and secretHeaders", () => {
    expect(
      splitHeaderRows(
        [row("X-Tenant", "acme"), row("Authorization", "Splunk abc", true), row(" ", "x")],
        {},
      ),
    ).toEqual({
      headers: { "X-Tenant": "acme" },
      secretHeaders: { Authorization: "Splunk abc" },
    });
  });

  it("leaves untouched stored secrets out, so the server keeps them", () => {
    expect(
      splitHeaderRows([row("Authorization", "", true, true)], {
        secretHeaderNames: ["Authorization"],
      }),
    ).toEqual({ headers: undefined, secretHeaders: undefined });
  });

  it("sends a kept secret with an empty value when another one is added", () => {
    expect(
      splitHeaderRows(
        [row("Authorization", "", true, true), row("X-Api-Key", "k", true)],
        { secretHeaderNames: ["Authorization"] },
      ).secretHeaders,
    ).toEqual({ Authorization: "", "X-Api-Key": "k" });
  });

  it("removes a secret header by leaving it out, and clears emptied plain headers", () => {
    expect(
      splitHeaderRows([], {
        headers: { "X-Tenant": "acme" },
        secretHeaderNames: ["Authorization"],
      }),
    ).toEqual({ headers: {}, secretHeaders: {} });
  });
});

describe("headerRowErrors with the OTLP policy", () => {
  it("refuses the headers the OTLP sink sets, not the signing ones", () => {
    const row = (name: string) => ({ name, value: "x", secret: false, stored: false });
    expect(
      headerRowErrors(
        [row("Content-Type"), row("user-agent"), row("webhook-id"), row("Authorization")],
        "otlp-logs",
      ),
    ).toEqual(["reserved", "reserved", undefined, undefined]);
    expect(headerRowErrors([row("Content-Type")])).toEqual([undefined]);
  });
});
