import { describe, expect, it, vi } from "vitest";
import {
  acquisitionFormBody,
  shouldShowAcquisitionPrompt,
  submitAcquisition,
  type AcquisitionPromptInput,
} from "./acquisition";

const base: AcquisitionPromptInput = {
  enabled: true,
  deploymentMode: "saas",
  isDemo: false,
  isAdmin: false,
  totalChecks: 1,
  uiState: null,
  uiStateLoaded: true,
};

describe("shouldShowAcquisitionPrompt", () => {
  it("asks every SaaS user once the org has a check", () => {
    expect(shouldShowAcquisitionPrompt(base)).toBe(true);
  });

  it("asks only admins on a self-hosted instance", () => {
    expect(shouldShowAcquisitionPrompt({ ...base, deploymentMode: "self-hosted" })).toBe(false);
    expect(
      shouldShowAcquisitionPrompt({ ...base, deploymentMode: "self-hosted", isAdmin: true }),
    ).toBe(true);
  });

  it.each<[string, Partial<AcquisitionPromptInput>]>([
    ["prompt off", { enabled: false }],
    ["demo session", { isDemo: true }],
    ["no check yet", { totalChecks: 0 }],
    ["ui-state loading", { uiStateLoaded: false }],
    ["deployment mode unknown", { deploymentMode: undefined }],
    ["already answered", { uiState: { source: "github" } }],
    ["dismissed", { uiState: { dismissed: true } }],
  ])("stays hidden: %s", (_, patch) => {
    expect(shouldShowAcquisitionPrompt({ ...base, ...patch })).toBe(false);
  });
});

describe("acquisitionFormBody", () => {
  const sub = {
    contactUrl: "https://contact.solidping.io",
    deploymentMode: "saas" as const,
    source: "github" as const,
    other: "ignored",
    details: "",
    email: "alice@acme.com",
  };

  it("files a SaaS answer under the solidping site and drops `other` unless chosen", () => {
    const body = acquisitionFormBody(sub);
    expect(Object.fromEntries(body)).toEqual({
      site: "solidping",
      form: "acquisition",
      source: "github",
      email: "alice@acme.com",
    });
  });

  it("files a self-hosted answer apart and keeps the free text of Other", () => {
    const body = acquisitionFormBody({
      ...sub,
      deploymentMode: "self-hosted",
      source: "other",
      other: "  a meetup  ",
    });
    expect(body.get("site")).toBe("solidping-selfhosted");
    expect(body.get("other")).toBe("a meetup");
  });

  it("never names the page or the host of the install", () => {
    const body = acquisitionFormBody({ ...sub, deploymentMode: "self-hosted" });
    expect(body.has("page")).toBe(false);
    for (const value of body.values()) expect(value).not.toContain("/d/orgs");
  });

  it("sends the optional details as the message, trimmed and capped", () => {
    expect(acquisitionFormBody(sub).has("message")).toBe(false);
    const body = acquisitionFormBody({ ...sub, details: `  ${"x".repeat(3000)}  ` });
    expect(body.get("message")).toBe("x".repeat(2000));
  });
});

describe("submitAcquisition", () => {
  const sub = {
    contactUrl: "https://contact.solidping.io/",
    deploymentMode: "saas" as const,
    source: "ai" as const,
    other: "",
    details: "",
    email: "alice@acme.com",
  };

  it("posts to /api/submit asking for JSON", async () => {
    const fetchImpl = vi.fn().mockResolvedValue({ ok: true });
    await expect(submitAcquisition(sub, fetchImpl)).resolves.toBe(true);
    const [url, init] = fetchImpl.mock.calls[0];
    expect(url).toBe("https://contact.solidping.io/api/submit");
    expect(init.method).toBe("POST");
    expect(init.headers).toEqual({ Accept: "application/json" });
    expect(init.credentials).toBe("omit");
    expect(init.referrerPolicy).toBe("no-referrer");
  });

  it("never throws on a network failure", async () => {
    const fetchImpl = vi.fn().mockRejectedValue(new TypeError("blocked"));
    await expect(submitAcquisition(sub, fetchImpl)).resolves.toBe(false);
  });
});
