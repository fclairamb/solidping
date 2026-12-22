import { describe, expect, it } from "vitest";
import type { TFunction } from "i18next";
import { oauthErrorMessage } from "./oauth-error";

const t = ((key: string) => key) as unknown as TFunction<"auth">;

describe("oauthErrorMessage", () => {
  it.each([
    ["access_denied", "auth:oauthErrors.cancelled"],
    ["PROVIDER_ERROR", "auth:oauthErrors.providerError"],
    ["INVALID_STATE", "auth:oauthErrors.expired"],
    ["INVALID_REQUEST", "auth:oauthErrors.incomplete"],
  ])("translates %s instead of showing the server's English text", (code, key) => {
    expect(oauthErrorMessage(t, code, "English text")).toBe(key);
  });

  it("falls back to the server's description, then to the code", () => {
    expect(oauthErrorMessage(t, "OAUTH_FAILED", "Sign-in failed")).toBe("Sign-in failed");
    expect(oauthErrorMessage(t, undefined, "Sign-in failed")).toBe("Sign-in failed");
    expect(oauthErrorMessage(t, "OAUTH_FAILED", undefined)).toBe("OAUTH_FAILED");
    expect(oauthErrorMessage(t, undefined, undefined)).toBeUndefined();
  });
});
