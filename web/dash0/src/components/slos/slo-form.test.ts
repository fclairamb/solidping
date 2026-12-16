import { describe, expect, it } from "vitest";
import type { TFunction } from "i18next";

import { formatDowntime } from "./slo-form";

const t = ((key: string, opts: { n: number }) => `${key}:${opts.n}`) as unknown as TFunction;

describe("formatDowntime", () => {
  it("rounds 99.9 % of a month to 43 minutes", () => {
    expect(formatDowntime(99.9, t)).toBe("slos:form.downtimeMinutes:43");
  });

  it("uses seconds below a minute", () => {
    expect(formatDowntime(99.999, t)).toBe("slos:form.downtimeSeconds:26");
  });

  it("uses hours from two hours up", () => {
    expect(formatDowntime(99, t)).toBe("slos:form.downtimeHours:7");
  });
});
