import { describe, expect, it } from "vitest";

import {
  isReservedTemplateLabelKey,
  splitReservedLabels,
  templateInputs,
  withTemplateSecrets,
} from "./check-templates";

describe("check templates", () => {
  it("knows the reserved label keys", () => {
    expect(isReservedTemplateLabelKey("solidping-template")).toBe(true);
    expect(isReservedTemplateLabelKey("solidping-template-hash")).toBe(true);
    expect(isReservedTemplateLabelKey("solidping-managed")).toBe(false);
    expect(isReservedTemplateLabelKey("env")).toBe(false);
  });

  it("splits the reserved labels out", () => {
    expect(
      splitReservedLabels({ env: "prod", "solidping-template-linked": "acme/x", "solidping-template-hash": "h" }),
    ).toEqual({
      editable: { env: "prod" },
      reserved: { "solidping-template-linked": "acme/x", "solidping-template-hash": "h" },
    });
    expect(splitReservedLabels(undefined)).toEqual({ editable: {}, reserved: {} });
  });

  it("writes scalar and map secrets into the config", () => {
    expect(
      withTemplateSecrets({ host: "a", secrets: { OTHER: "o" } }, { password: "p", "secrets.PASSWORD": "s" }),
    ).toEqual({ host: "a", password: "p", secrets: { OTHER: "o", PASSWORD: "s" } });
    expect(withTemplateSecrets(undefined, { "secrets.A": "1" })).toEqual({ secrets: { A: "1" } });
  });

  it("lists the inputs of a template", () => {
    expect(templateInputs("js", { script: "x", env: { BASE_URL: "https://acme.com", REALM: "main" } })).toEqual({
      target: undefined,
      env: ["BASE_URL", "REALM"],
    });
    expect(templateInputs("http", { url: "https://acme.com", env: { A: "1" } })).toEqual({ target: "url", env: [] });
    expect(templateInputs("ssh", { host: "a.acme.com" })).toEqual({ target: "host", env: [] });
    expect(templateInputs(undefined, undefined)).toEqual({ target: undefined, env: [] });
  });
});
