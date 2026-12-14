import { describe, expect, it } from "vitest";
import type { TFunction } from "i18next";
import { ApiError } from "@/api/client";
import { integrationDeleteErrorMessage } from "./delete-error";

const t = ((key: string, opts?: unknown) =>
  `${key}${opts && typeof opts === "object" ? JSON.stringify(opts) : ""}`) as unknown as TFunction;

describe("integrationDeleteErrorMessage", () => {
  it("names the checks of a 409", () => {
    const err = new ApiError(
      "integration is used by checks: Kitchen sensor, mqtt-garage",
      "CONFLICT",
      undefined,
      409,
    );
    expect(integrationDeleteErrorMessage(err, t)).toBe(
      'integrations:deleteInUse{"checks":"Kitchen sensor, mqtt-garage"}',
    );
  });

  it("keeps a 409 message without a colon whole", () => {
    const err = new ApiError("in use", "CONFLICT", undefined, 409);
    expect(integrationDeleteErrorMessage(err, t)).toBe('integrations:deleteInUse{"checks":"in use"}');
  });

  it("explains a 403", () => {
    const err = new ApiError("forbidden", "FORBIDDEN", undefined, 403);
    expect(integrationDeleteErrorMessage(err, t)).toBe('permissionDenied{"ns":"common"}');
  });

  it("falls back to the generic message", () => {
    expect(integrationDeleteErrorMessage(new Error("boom"), t)).toBe("integrations:deleteFailed");
  });
});
