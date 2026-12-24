import { afterAll, beforeAll, describe, expect, it } from "vitest";
import type { TFunction } from "i18next";
import i18n, { loadLanguage } from "@/i18n";
import { ApiError, type ApiErrorField } from "@/api/client";
import { accountRefusal } from "@/lib/account-refusal";

const refuse = (code: string, title: string, status: number, fields?: ApiErrorField[]) =>
  accountRefusal(i18n.t as TFunction<"auth">, new ApiError(title, code, undefined, status, undefined, fields));

describe("accountRefusal", () => {
  beforeAll(async () => {
    await loadLanguage("fr");
    await i18n.changeLanguage("fr");
  });
  afterAll(() => i18n.changeLanguage("en"));

  it("names a refused email instead of the bare 422 title", () => {
    expect(
      refuse("VALIDATION_ERROR", "Validation error", 422, [
        { name: "email", message: "Must be a valid email address" },
      ]),
    ).toEqual({ field: "email", message: "Saisissez une adresse e-mail valide." });
  });

  it("puts an address outside the allowed pattern on the email field", () => {
    expect(refuse("EMAIL_NOT_ALLOWED", "Email does not match the allowed pattern", 403)).toEqual({
      field: "email",
      message: "Cette adresse e-mail ne peut pas être utilisée pour s'inscrire sur ce serveur.",
    });
  });

  it.each([
    ["REGISTRATION_DISABLED", 403, "auth:accountRefusals.registrationDisabled"],
    ["LOCAL_LOGIN_DISABLED", 403, "auth:accountRefusals.localLoginDisabled"],
    ["ENTITLEMENT_EXCEEDED", 403, "auth:accountRefusals.userLimitReached"],
    ["TOO_MANY_INVITATIONS", 409, "auth:accountRefusals.tooManyInvitations"],
    ["INVITATION_NOT_FOUND", 404, "auth:invite.invalidDescription"],
    ["INVITATION_EXPIRED", 410, "auth:invite.invalidDescription"],
  ])("translates %s, for the whole form", (code, status, key) => {
    const refusal = refuse(code, "Server sentence", status);
    expect(refusal).toEqual({ message: i18n.t(key) });
    expect(refusal.message).not.toBe(key);
    expect(refusal.message).not.toBe("Server sentence");
  });

  it("shows what the server says for a refusal it does not know", () => {
    expect(
      refuse("VALIDATION_ERROR", "Validation error", 422, [{ name: "token", message: "Token is required" }]),
    ).toEqual({ message: "Token is required" });
    expect(refuse("CONFLICT", "Already done", 409)).toEqual({ message: "Already done" });
  });

  it("says an unexpected error happened when there is no API answer", () => {
    expect(accountRefusal(i18n.t as TFunction<"auth">, new TypeError("boom"))).toEqual({
      message: i18n.t("auth:unexpectedError"),
    });
  });
});
