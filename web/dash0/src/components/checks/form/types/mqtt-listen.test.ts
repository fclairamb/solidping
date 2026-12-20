import { describe, expect, it } from "vitest";

import { mqttListenModule } from "./mqtt-listen";
import { mqttModule } from "./messaging";
import {
  brokerCheckUidOf,
  sharesConnection,
} from "@/components/checks/mqtt-listen";

describe("mqttListenModule", () => {
  it("round-trips a listening config", () => {
    const stored = {
      brokerCheckUid: "0b0c3c5e-1c1f-4a52-9b6f-2d2f7a1f0001",
      topic: "sensors/+/temperature",
      waitForPath: "$.temperature",
      jsonPathAssertions: {
        type: "assertion",
        path: "$.temperature",
        operator: "lt",
        value: "90",
      },
      outputPaths: ["$.temperature", "$.battery"],
      countRetained: true,
    };

    const { config, errors } = mqttListenModule.toConfig(
      mqttListenModule.fromConfig(stored),
    );

    expect(errors).toEqual([]);
    expect(config).toEqual(stored);
  });

  it("leaves the optional keys out of a minimal config", () => {
    const stored = { brokerCheckUid: "broker", topic: "devices/#" };

    const { config, errors } = mqttListenModule.toConfig(
      mqttListenModule.fromConfig(stored),
    );

    expect(errors).toEqual([]);
    expect(config).toEqual(stored);
  });

  it("requires a broker check and a topic", () => {
    const { errors } = mqttListenModule.toConfig(
      mqttListenModule.fromConfig({}),
    );

    expect(errors.map((e) => e.name)).toEqual(["brokerCheckUid", "topic"]);
  });
});

describe("mqttModule shareConnection", () => {
  it("round-trips the option, and omits it when off", () => {
    const on = mqttModule.toConfig(
      mqttModule.fromConfig({ host: "broker.acme.com", shareConnection: true }),
    );
    expect(on.config).toEqual({ host: "broker.acme.com", shareConnection: true });

    const off = mqttModule.toConfig(
      mqttModule.fromConfig({ host: "broker.acme.com", shareConnection: false }),
    );
    expect(off.config).toEqual({ host: "broker.acme.com" });
  });
});

describe("listening helpers", () => {
  it("only an mqtt check with shareConnection is a broker check", () => {
    expect(
      sharesConnection({ uid: "a", type: "mqtt", config: { shareConnection: true } }),
    ).toBe(true);
    // Positive control above; these are not usable.
    expect(sharesConnection({ uid: "a", type: "mqtt", config: {} })).toBe(false);
    expect(
      sharesConnection({ uid: "a", type: "kafka", config: { shareConnection: true } }),
    ).toBe(false);
    expect(sharesConnection(undefined)).toBe(false);
  });

  it("reads the broker check reference", () => {
    expect(
      brokerCheckUidOf({ uid: "a", type: "mqtt-listen", config: { brokerCheckUid: "b" } }),
    ).toBe("b");
    expect(brokerCheckUidOf({ uid: "a", type: "mqtt-listen", config: {} })).toBeUndefined();
  });
});
