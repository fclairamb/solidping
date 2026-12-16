import { Decrypter } from "age-encryption";
import { describe, expect, it } from "vitest";

import fixture from "./__fixtures__/browser-sealed.json";
import hybridFixture from "./__fixtures__/browser-sealed-hybrid.json";
import goHybridFixture from "./__fixtures__/go-sealed-hybrid.json";
import bindingFixture from "./__fixtures__/target-binding.json";
import {
  ALL_PUBLIC_KEYS,
  BINDING_KEY,
  canonicalTarget,
  normalizeTargetURL,
  targetChanged,
  targetDigest,
  generateRegionKey,
  hasConfigValue,
  isBrowserSealingEligible,
  MIXED_RECIPIENT_KINDS,
  recipientKind,
  recipientFingerprint,
  sealSecrets,
  splitSecrets,
  withoutSecretKeys,
} from "./sealing";

function fromBase64(value: string): Uint8Array {
  return Uint8Array.from(atob(value), (c) => c.charCodeAt(0));
}

async function open(identity: string, ct: string): Promise<unknown> {
  const decrypter = new Decrypter();
  decrypter.addIdentity(identity);
  return JSON.parse(await decrypter.decrypt(fromBase64(ct), "text"));
}

describe("sealing", () => {
  // Hybrid (post-quantum) keys, issue #1177 part C. The Go side opens the
  // typage fixture (sealing_browser_test.go) and seals the Go one.
  it("opens the hybrid fixture typage sealed", async () => {
    expect(await recipientFingerprint(hybridFixture.recipient)).toBe(hybridFixture.fingerprint);
    expect(await open(hybridFixture.identity, hybridFixture.ct)).toEqual(hybridFixture.secrets);
  });

  it("opens a hybrid blob the Go server sealed", async () => {
    expect(recipientKind(goHybridFixture.recipient)).toBe("hybrid");
    expect(await open(goHybridFixture.identity, goHybridFixture.ct)).toEqual(goHybridFixture.secrets);
  });

  it("generates hybrid region keys and seals to them", async () => {
    const key = await generateRegionKey();
    expect(key.recipient.startsWith("age1pq1")).toBe(true);
    expect(key.identity.startsWith("AGE-SECRET-KEY-PQ-1")).toBe(true);
    const sealed = await sealSecrets([{ recipient: key.recipient }], { password: "p" });
    expect(await open(key.identity, sealed.ct)).toEqual({ password: "p" });
  });

  it("refuses to seal to a list mixing classic and hybrid keys", async () => {
    await expect(
      sealSecrets([{ recipient: fixture.recipient }, { recipient: hybridFixture.recipient }], { password: "p" }),
    ).rejects.toThrow(MIXED_RECIPIENT_KINDS);
  });

  it("computes the same fingerprint as credentials.RecipientFingerprint", async () => {
    // The Go side asserts the same fixture (sealing_browser_fixture_test.go).
    expect(await recipientFingerprint(fixture.recipient)).toBe(fixture.fingerprint);
  });

  it("opens the committed fixture with its identity", async () => {
    expect(await open(fixture.identity, fixture.ct)).toEqual(fixture.secrets);
  });

  it("seals to every recipient, with sorted keys and fingerprints", async () => {
    const other = await generateRegionKey();
    const sealed = await sealSecrets(
      [{ recipient: other.recipient }, { recipient: hybridFixture.recipient }],
      { password: "p", basicAuth: "a:b" },
    );
    expect(sealed.keys).toEqual(["basicAuth", "password"]);
    expect(sealed.fingerprints).toEqual(
      [hybridFixture.fingerprint, other.fingerprint].sort(),
    );
    expect(await open(hybridFixture.identity, sealed.ct)).toEqual({ password: "p", basicAuth: "a:b" });
    expect(await open(other.identity, sealed.ct)).toEqual({ password: "p", basicAuth: "a:b" });
  });

  it("refuses an empty recipient list", async () => {
    await expect(sealSecrets([], { password: "p" })).rejects.toThrow();
  });

  it("generates a region key whose recipient matches its identity", async () => {
    const key = await generateRegionKey();
    expect(key.identity.startsWith("AGE-SECRET-KEY-PQ-1")).toBe(true);
    expect(key.recipient.startsWith("age1")).toBe(true);
    expect(key.fingerprint).toBe(await recipientFingerprint(key.recipient));
  });

  it("is eligible only when every region is private", () => {
    expect(isBrowserSealingEligible(["@dc1", "@dc2"])).toBe(true);
    expect(isBrowserSealingEligible(["@dc1", "eu-fr"])).toBe(false);
    expect(isBrowserSealingEligible([])).toBe(false);
  });

  it("splits secrets out of the config and folds http basic auth", () => {
    expect(
      splitSecrets(
        "http",
        { url: "u", username: "alice", password: "pw", secretHeaders: { "X-T": "t" } },
        ["basicAuth", "password", "secretHeaders"],
      ),
    ).toEqual({
      publicConfig: { url: "u" },
      secrets: { basicAuth: "alice:pw", secretHeaders: { "X-T": "t" } },
    });
    expect(splitSecrets("ssh", { host: "h", password: "" }, ["password"])).toEqual({
      publicConfig: { host: "h", password: "" },
      secrets: {},
    });
  });

  it("a locked form never sends a cleared secret key", () => {
    // "add a secret header row, remove it, save" leaves secretHeaders: {}.
    expect(
      withoutSecretKeys(
        "http",
        { url: "https://acme.com", secretHeaders: {}, username: "", password: "", basicAuth: "" },
        ["basicAuth", "secretHeaders"],
      ),
    ).toEqual({ url: "https://acme.com" });
    expect(withoutSecretKeys("ssh", { host: "h", password: null }, ["password"])).toEqual({ host: "h" });
  });

  // Target binding (spec 2026-11-11-01): the Go side reads the same fixture
  // (credentials/binding_test.go).
  it("gives the Go canonical target and digest for every shared vector", async () => {
    expect(bindingFixture.cases.length).toBeGreaterThan(0);
    for (const vector of bindingFixture.cases) {
      const config = vector.config as Record<string, unknown>;
      expect(canonicalTarget(vector.targetFields, config), vector.name).toBe(vector.canonical);
      expect(await targetDigest(vector.targetFields, config), vector.name).toBe(vector.digest);
    }
  });

  it("normalises a target URL like the Go side", () => {
    expect(normalizeTargetURL("HTTPS://Acme.COM")).toBe("https://acme.com:443");
    expect(normalizeTargetURL("http://[::1]/")).toBe("http://[::1]:80/");
    expect(normalizeTargetURL("wss://u:P@Acme.com:9000/x")).toBe("wss://u:P@acme.com:9000/x");
    expect(normalizeTargetURL("not a url")).toBe("not a url");
  });

  it("tells a target change from any other edit", () => {
    const fields = ["tunnelCheckUid", "url"];
    const before = { url: "https://db.acme.com", timeout: "5s" };
    expect(targetChanged(fields, before, { url: "https://DB.acme.com:443", timeout: "9s" })).toBe(false);
    expect(targetChanged(fields, before, { url: "https://evil.example" })).toBe(true);
    expect(targetChanged(fields, before, { ...before, tunnelCheckUid: "bastion" })).toBe(true);
  });

  // Spec 2026-11-12-02: a JS check binds its env, a plugin every public key.
  it("binds a JS check's env and every public key of a plugin", () => {
    const js = ["env", "script", "tunnelCheckUid"];
    const before = { script: "return env.BASE_URL;", env: { BASE_URL: "https://api.acme.com" }, timeout: "5s" };
    expect(targetChanged(js, before, { ...before, env: { BASE_URL: "https://evilco.example" } })).toBe(true);
    expect(targetChanged(js, before, { ...before, timeout: "9s" })).toBe(false);
    expect(targetChanged(js, { script: "s" }, { script: "s", env: {} })).toBe(false);

    const plugin = [ALL_PUBLIC_KEYS, "tunnelCheckUid"];
    const cfg = { target: "mail.acme.com", timeout: "5s" };
    expect(targetChanged(plugin, cfg, { ...cfg, target: "evilco.example" })).toBe(true);
    expect(targetChanged(plugin, cfg, { ...cfg, extra: "x" })).toBe(true);
    expect(targetChanged(plugin, cfg, { ...cfg, timeout: "9s" })).toBe(false);
  });

  it("seals the binding next to the secrets, out of the key list", async () => {
    const target = { type: "http", targetFields: ["tunnelCheckUid", "url"], config: { url: "https://db.acme.com" } };
    const sealed = await sealSecrets([{ recipient: fixture.recipient }], { basicAuth: "a:b" }, target);
    expect(sealed.keys).toEqual(["basicAuth"]);
    expect(sealed.bound).toBe(true);
    expect(sealed.targetFields).toEqual(["tunnelCheckUid", "url"]);
    expect(await open(fixture.identity, sealed.ct)).toEqual({
      basicAuth: "a:b",
      [BINDING_KEY]: { type: "http", digest: await targetDigest(target.targetFields, target.config) },
    });
  });
});

describe("hasConfigValue — clear semantics shared with the server", () => {
  it("treats an empty map like null or an empty string (a clear)", () => {
    expect(hasConfigValue(undefined)).toBe(false);
    expect(hasConfigValue(null)).toBe(false);
    expect(hasConfigValue("")).toBe(false);
    expect(hasConfigValue({})).toBe(false);
    expect(hasConfigValue([])).toBe(false);
    expect(hasConfigValue({ "X-Api-Key": "k" })).toBe(true);
    expect(hasConfigValue(["x"])).toBe(true);
    expect(hasConfigValue("value")).toBe(true);
  });
});
