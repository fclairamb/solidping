import type { TFunction } from "i18next";

import { ApiError } from "@/api/client";

/** The sign-up of this address still waits for its email confirmation. */
export function isEmailNotConfirmed(err: unknown): boolean {
  return err instanceof ApiError && err.code === "EMAIL_NOT_CONFIRMED";
}

/**
 * Turns a refusal of POST /auth/login or POST /auth/resend-confirmation into
 * the text to show. It goes by the error code, since the server's sentences are
 * English only (handleAuthError in server/internal/handlers/auth/handler.go).
 * Any other refusal shows the server's message.
 */
export function signInError(t: TFunction<"auth">, err: unknown): string {
  if (!(err instanceof ApiError)) return t("auth:unexpectedError");

  switch (err.code) {
    case "INVALID_CREDENTIALS":
      return t("auth:signInErrors.invalidCredentials");
    case "EMAIL_NOT_CONFIRMED":
      return t("auth:signInErrors.emailNotConfirmed");
    case "LOCAL_LOGIN_DISABLED":
      return t("auth:accountRefusals.localLoginDisabled");
    case "RATE_LIMITED":
      return t("auth:signInErrors.rateLimited");
    default:
      return err.message;
  }
}
