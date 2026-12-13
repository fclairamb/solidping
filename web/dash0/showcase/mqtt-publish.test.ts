import { describe, expect, it } from "vitest";

import {
  connectPacket,
  encodeRemainingLength,
  publishPacket,
} from "./mqtt-publish";

describe("encodeRemainingLength", () => {
  // The boundaries of the MQTT 3.1.1 specification, section 2.2.3.
  it.each([
    [0, [0x00]],
    [127, [0x7f]],
    [128, [0x80, 0x01]],
    [16_383, [0xff, 0x7f]],
    [16_384, [0x80, 0x80, 0x01]],
    [268_435_455, [0xff, 0xff, 0xff, 0x7f]],
  ])("encodes %d", (length, bytes) => {
    expect([...encodeRemainingLength(length)]).toEqual(bytes);
  });

  it("refuses a length the field cannot hold", () => {
    expect(() => encodeRemainingLength(268_435_456)).toThrow();
    expect(() => encodeRemainingLength(-1)).toThrow();
  });
});

describe("connectPacket", () => {
  it("asks for a clean MQTT 3.1.1 session under the client id", () => {
    expect(connectPacket("ab").toString("hex")).toBe(
      // CONNECT, 14 bytes: "MQTT", level 4, clean session, keep-alive 60, "ab".
      "100e" + "00044d515454" + "04" + "02" + "003c" + "00026162",
    );
  });
});

describe("publishPacket", () => {
  it("publishes at QoS 0, not retained", () => {
    expect(
      publishPacket({ topic: "a/b", payload: "hi" }).toString("hex"),
    ).toBe("3007" + "0003612f62" + "6869");
  });

  it("counts bytes, not characters", () => {
    const packet = publishPacket({ topic: "t", payload: "21 °C" });
    // 2 (topic length) + 1 (topic) + 6 (payload: "°" is two bytes).
    expect(packet[1]).toBe(9);
  });

  it("uses a multi-byte length for a large payload", () => {
    const packet = publishPacket({ topic: "t", payload: "x".repeat(200) });
    expect([...packet.subarray(0, 3)]).toEqual([0x30, 0xcb, 0x01]);
  });
});
