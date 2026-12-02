import { describe, expect, it } from "vitest";

import hybrid from "./__fixtures__/browser-sealed-hybrid.json";
import classic from "./__fixtures__/browser-sealed.json";
import { isAgeRecipient } from "./sealing";

describe("isAgeRecipient", () => {
  it("accepts a hybrid age public key", () => {
    // `solidping agent region-key generate` prints hybrid keys (issue #1177 part C).
    expect(isAgeRecipient(hybrid.recipient)).toBe(true);
    expect(isAgeRecipient(`  ${hybrid.recipient}\n`)).toBe(true);
  });

  it("refuses a classic key, an identity, a truncated key or another prefix", () => {
    expect(isAgeRecipient(classic.recipient)).toBe(false);
    expect(isAgeRecipient(hybrid.identity)).toBe(false);
    expect(isAgeRecipient(hybrid.recipient.slice(0, -1))).toBe(false);
    expect(isAgeRecipient(`${hybrid.recipient.slice(0, -1)}b`)).toBe(false);
    expect(isAgeRecipient("ssh-ed25519 AAAA")).toBe(false);
    expect(isAgeRecipient("")).toBe(false);
  });
});
