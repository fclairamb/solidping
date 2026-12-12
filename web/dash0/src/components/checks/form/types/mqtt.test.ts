import { describe, expect, it } from "vitest";

import { mqttModule } from "./messaging";

describe("mqttModule", () => {
  it("keeps a roundtrip config free of subscribe keys", () => {
    const { config, errors } = mqttModule.toConfig(
      mqttModule.fromConfig({ host: "broker.acme.com" }),
    );

    expect(errors).toEqual([]);
    expect(config).toEqual({ host: "broker.acme.com" });
  });

  it("round-trips a subscribe config (Bambu Lab printer)", () => {
    const stored = {
      host: "192.168.1.50",
      port: 8883,
      tls: true,
      verifySsl: false,
      username: "bblp",
      topic: "device/SN1/report",
      mode: "subscribe",
      requestTopic: "device/SN1/request",
      requestPayload: '{"pushing":{"sequence_id":"0","command":"pushall"}}',
      waitForPath: "$.print.gcode_state",
      jsonPathAssertions: {
        type: "assertion",
        path: "$.print.print_error",
        operator: "eq",
        value: "0",
      },
      outputPaths: ["$.print.gcode_state", "$.print.mc_percent"],
    };

    const { config, errors } = mqttModule.toConfig(
      mqttModule.fromConfig(stored),
    );

    expect(errors).toEqual([]);
    expect(config).toEqual(stored);
  });

  it("requires a topic in subscribe mode", () => {
    const { errors } = mqttModule.toConfig(
      mqttModule.fromConfig({ host: "broker.acme.com", mode: "subscribe" }),
    );

    expect(errors.map((e) => e.name)).toEqual(["topic"]);
  });
});
