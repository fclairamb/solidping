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

  it("choosing an integration drops the broker settings from the config", () => {
    const state = mqttModule.fromConfig({
      host: "broker.acme.com",
      port: 8883,
      username: "acme",
      password: "s3cret",
      tls: true,
      verifySsl: false,
      topic: "acme/health",
    });

    const { config, errors } = mqttModule.toConfig({
      ...state,
      brokerSource: "integration",
      connectionUid: "0190c0de-0000-7000-8000-000000000001",
    });

    expect(errors).toEqual([]);
    expect(config).toEqual({
      connectionUid: "0190c0de-0000-7000-8000-000000000001",
      topic: "acme/health",
    });
    for (const key of ["host", "port", "username", "password", "tls", "verifySsl"]) {
      expect(config).not.toHaveProperty(key);
    }
  });

  it("requires an integration once chosen", () => {
    const state = mqttModule.fromConfig({});
    const { errors } = mqttModule.toConfig({ ...state, brokerSource: "integration" });

    expect(errors.map((e) => e.name)).toEqual(["connectionUid"]);
  });

  it("going back to settings removes connectionUid", () => {
    const state = mqttModule.fromConfig({
      connectionUid: "0190c0de-0000-7000-8000-000000000001",
      topic: "acme/health",
    });
    expect(state.brokerSource).toBe("integration");
    expect(mqttModule.ownedKeys).toContain("connectionUid");

    const { config, errors } = mqttModule.toConfig({
      ...state,
      brokerSource: "settings",
      host: "broker.acme.com",
    });

    expect(errors).toEqual([]);
    expect(config).toEqual({ host: "broker.acme.com", topic: "acme/health" });
  });
});
