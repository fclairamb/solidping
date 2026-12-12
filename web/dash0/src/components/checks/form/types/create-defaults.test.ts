import { describe, expect, it } from "vitest";

import {
  SSL_POST_QUANTUM_DEFAULT_FROM,
  sslPostQuantumDefault,
  withCreateDefaults,
} from "./create-defaults";
import { sleepModule, sslModule, type SleepState, type SslState } from "./misc";
import { assembleSubmittedConfig } from "./common";

const BEFORE = new Date(2027, 0, 31, 23, 59);
const AFTER = new Date(2027, 1, 1, 0, 0);

describe("sslPostQuantumDefault", () => {
  it("is off before 1 February 2027 and on from that day", () => {
    expect(SSL_POST_QUANTUM_DEFAULT_FROM.getTime()).toBe(AFTER.getTime());
    expect(sslPostQuantumDefault(BEFORE)).toBe(false);
    expect(sslPostQuantumDefault(AFTER)).toBe(true);
  });
});

describe("withCreateDefaults", () => {
  it("leaves a new ssl check unticked before the date", () => {
    const state = withCreateDefaults("ssl", sslModule.fromConfig({}), BEFORE) as SslState;
    expect(state.requirePostQuantum).toBe(false);
    expect(state.port).toBe("443");
    expect(sslModule.toConfig(state).config).not.toHaveProperty("requirePostQuantum");
  });

  it("ticks a new ssl check from the date", () => {
    const state = withCreateDefaults("ssl", sslModule.fromConfig({}), AFTER) as SslState;
    expect(state.requirePostQuantum).toBe(true);
    expect(sslModule.toConfig(state).config.requirePostQuantum).toBe(true);
    // The certificate requirement is never ticked by default: no CA issues them yet.
    expect(state.requirePostQuantumCertificate).toBe(false);
    expect(sslModule.toConfig(state).config).not.toHaveProperty("requirePostQuantumCertificate");
  });

  it("starts a new sleep check with a duration, so it saves as is (#1400)", () => {
    const state = withCreateDefaults("sleep", sleepModule.fromConfig({})) as SleepState;
    expect(state.sleepMs).toBe("500");
    const { config, errors } = sleepModule.toConfig(state);
    expect(errors).toEqual([]);
    expect(config.sleep_ms).toBe(500);
  });

  it("keeps a sleep duration already set", () => {
    const state = withCreateDefaults("sleep", sleepModule.fromConfig({ sleep_ms: 42 })) as SleepState;
    expect(state.sleepMs).toBe("42");
  });

  it("does not add the key to other types", () => {
    const state = withCreateDefaults("tcp", { host: "", port: "" }, AFTER);
    expect(state).toEqual({ host: "", port: "443" });
  });
});

describe("sslModule requirePostQuantum", () => {
  it("keeps a stored check without the key off when it is edited after the date", () => {
    const stored = { host: "acme.com", criticalDays: 7 };
    const state = sslModule.fromConfig(stored);
    expect(state.requirePostQuantum).toBe(false);
    const saved = assembleSubmittedConfig({
      initialConfig: stored,
      ownedKeys: sslModule.ownedKeys,
      secretFields: [],
      moduleConfig: sslModule.toConfig(state).config,
    });
    expect(saved).not.toHaveProperty("requirePostQuantum");
  });

  it("reads a stored true and drops the key once unticked", () => {
    const stored = { host: "acme.com", requirePostQuantum: true };
    const state = sslModule.fromConfig(stored);
    expect(state.requirePostQuantum).toBe(true);
    const saved = assembleSubmittedConfig({
      initialConfig: stored,
      ownedKeys: sslModule.ownedKeys,
      secretFields: [],
      moduleConfig: sslModule.toConfig({ ...state, requirePostQuantum: false }).config,
    });
    expect(saved).not.toHaveProperty("requirePostQuantum");
  });
});

describe("sslModule requirePostQuantumCertificate", () => {
  it("round-trips a stored true and drops the key once unticked", () => {
    const stored = { host: "acme.com", requirePostQuantumCertificate: true };
    const state = sslModule.fromConfig(stored);
    expect(state.requirePostQuantumCertificate).toBe(true);
    expect(sslModule.toConfig(state).config.requirePostQuantumCertificate).toBe(true);
    const saved = assembleSubmittedConfig({
      initialConfig: stored,
      ownedKeys: sslModule.ownedKeys,
      secretFields: [],
      moduleConfig: sslModule.toConfig({ ...state, requirePostQuantumCertificate: false }).config,
    });
    expect(saved).not.toHaveProperty("requirePostQuantumCertificate");
  });
});
