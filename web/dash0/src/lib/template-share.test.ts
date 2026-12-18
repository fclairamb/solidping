import { describe, expect, it, vi } from "vitest";

import {
  configSecretPath,
  durationToHMS,
  isPrivateHost,
  normalizeInstanceAddress,
  ownInstanceTarget,
  parseTemplateLinkValue,
  rememberInstance,
  rememberedInstance,
  sharedTemplateDocumentURL,
  templateDocumentCheck,
  templateOrigin,
  templateShareLink,
  templateShareSnippets,
  templateSourceAddress,
} from "./template-share";

describe("parseTemplateLinkValue", () => {
  it("accepts the two shapes", () => {
    expect(parseTemplateLinkValue("acme/keycloak-login")).toEqual({ kind: "ref", org: "acme", slug: "keycloak-login" });
    const url = "https://solidping.io/api/v1/orgs/acme/check-templates/keycloak-login";
    expect(parseTemplateLinkValue(url)).toEqual({ kind: "url", url });
  });

  it("refuses anything else", () => {
    for (const value of [
      undefined,
      42,
      "",
      "acme",
      "acme/KC",
      "acme/a",
      "acme/x/y",
      "http://solidping.io/t.json",
      "javascript://x/%0Aalert(1)",
      "https://u:p@solidping.io/t.json",
      "https://not a url",
      `https://solidping.io/${"a".repeat(2000)}`,
    ]) {
      expect(parseTemplateLinkValue(value)).toBeNull();
    }
  });
});

describe("normalizeInstanceAddress", () => {
  it("takes https anywhere and http on a private or loopback host", () => {
    expect(normalizeInstanceAddress("https://sp.acme.com/")).toEqual({ base: "https://sp.acme.com", host: "sp.acme.com" });
    expect(normalizeInstanceAddress(" https://sp.acme.com/d/add ")?.base).toBe("https://sp.acme.com");
    expect(normalizeInstanceAddress("https://acme.com/monitoring/d")?.base).toBe("https://acme.com/monitoring");
    for (const ok of [
      "http://localhost:4000",
      "http://127.0.0.1:4000",
      "http://10.0.0.5",
      "http://192.168.1.10",
      "http://172.20.0.1",
      "http://nas.local",
      "http://[::1]:4000",
    ]) {
      expect(normalizeInstanceAddress(ok), ok).not.toBeNull();
    }
  });

  it("refuses public http and garbage", () => {
    for (const bad of ["", "sp.acme.com", "http://sp.acme.com", "http://172.32.0.1", "ftp://x", "https://u:p@x.com"]) {
      expect(normalizeInstanceAddress(bad), bad).toBeNull();
    }
    expect(isPrivateHost("fcdomain.com")).toBe(false);
    expect(isPrivateHost("300.1.1.1")).toBe(false);
  });
});

describe("share links", () => {
  it("builds the link, its snippets and the own-instance target", () => {
    const link = templateShareLink("https://solidping.io", "/d", "acme/kc");
    expect(link).toBe("https://solidping.io/d/add?template=acme/kc");
    expect(templateShareSnippets(link)).toEqual({
      markdown: "[Add to SolidPing](https://solidping.io/d/add?template=acme/kc)",
      html: '<a href="https://solidping.io/d/add?template=acme/kc">Add to SolidPing</a>',
    });
    const doc = sharedTemplateDocumentURL("https://solidping.io", "acme", "kc");
    expect(doc).toBe("https://solidping.io/api/v1/orgs/acme/check-templates/kc");
    expect(ownInstanceTarget("http://localhost:4000", doc)).toBe(
      "http://localhost:4000/d/add?template=https%3A%2F%2Fsolidping.io%2Fapi%2Fv1%2Forgs%2Facme%2Fcheck-templates%2Fkc",
    );
  });

  it("remembers the reader's instance", () => {
    const store = new Map<string, string>();
    vi.stubGlobal("localStorage", {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => void store.set(k, v),
    });
    expect(rememberedInstance()).toBe("");
    rememberInstance("https://sp.acme.com");
    expect(rememberedInstance()).toBe("https://sp.acme.com");
    vi.unstubAllGlobals();
  });
});

describe("template documents", () => {
  it("reads the check, the period from the defaults", () => {
    expect(
      templateDocumentCheck({
        version: 2,
        defaults: { period: "5m" },
        checks: [{ type: "js", name: "KC", config: { script: "x" } }],
      }),
    ).toEqual({ type: "js", name: "KC", description: undefined, period: "00:05:00", config: { script: "x" } });
    expect(templateDocumentCheck({ version: 2, checks: [] })).toBeNull();
    expect(templateDocumentCheck(undefined)).toBeNull();
  });

  it("converts durations", () => {
    expect(durationToHMS("1h30m")).toBe("01:30:00");
    expect(durationToHMS("90s")).toBe("00:01:30");
    expect(durationToHMS("00:10:00")).toBe("00:10:00");
    expect(durationToHMS("soon")).toBeUndefined();
    expect(durationToHMS(undefined)).toBeUndefined();
  });

  it("names where a template comes from", () => {
    expect(configSecretPath("config.secrets.PASSWORD")).toBe("secrets.PASSWORD");
    expect(configSecretPath("password")).toBe("password");
    expect(templateOrigin("https://files.acme.com/kc.json")).toBe("files.acme.com");
    expect(templateOrigin("acme/kc")).toBe("acme/kc");
    expect(templateOrigin(undefined)).toBe("");
  });
});

describe("templateSourceAddress", () => {
  it("reads a copied template's source again", () => {
    expect(templateSourceAddress("acme/kc")).toBe("acme/kc");
    expect(templateSourceAddress("solidping.io/acme/kc")).toBe(
      "https://solidping.io/api/v1/orgs/acme/check-templates/kc",
    );
    expect(templateSourceAddress("https://files.acme.com/kc.json")).toBe("https://files.acme.com/kc.json");
    expect(templateSourceAddress("document")).toBeUndefined();
    expect(templateSourceAddress("a/b/c/d")).toBeUndefined();
    expect(templateSourceAddress(undefined)).toBeUndefined();
  });
});
