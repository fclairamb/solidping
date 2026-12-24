import type { TFunction } from "i18next";

import { ApiError, getApiErrorField } from "@/api/client";

/** Why a sign-up, an invitation or its acceptance was refused, for display. */
export interface AccountRefusal {
  /** Translated, unless the server sent a code this dashboard does not know. */
  message: string;
  /** The input to show the message under; undefined for a refusal of the whole form. */
  field?: "email";
}

/**
 * Turns a refusal of POST /auth/register, POST /auth/accept-invite or
 * POST /orgs/:org/invitations into the text to show.
 *
 * It goes by the error code and the field name: the server's sentences are
 * English only, and the title of a 422 is just "Validation error". The codes
 * are those of handleRegistrationError and handleInvitationError
 * (server/internal/handlers/auth/handler.go). Any other refusal shows the
 * server's field messages, then its title.
 */
export function accountRefusal(t: TFunction<"auth">, err: unknown): AccountRefusal {
  if (!(err instanceof ApiError)) return { message: t("auth:unexpectedError") };

  if (getApiErrorField(err, "email") !== undefined) {
    return { field: "email", message: t("auth:accountRefusals.invalidEmail") };
  }

  switch (err.code) {
    case "EMAIL_NOT_ALLOWED":
      return { field: "email", message: t("auth:accountRefusals.emailNotAllowed") };
    case "REGISTRATION_DISABLED":
      return { message: t("auth:accountRefusals.registrationDisabled") };
    case "LOCAL_LOGIN_DISABLED":
      return { message: t("auth:accountRefusals.localLoginDisabled") };
    case "ENTITLEMENT_EXCEEDED":
      return { message: t("auth:accountRefusals.userLimitReached") };
    case "TOO_MANY_INVITATIONS":
      return { message: t("auth:accountRefusals.tooManyInvitations") };
    case "INVITATION_NOT_FOUND":
    case "INVITATION_EXPIRED":
      return { message: t("auth:invite.invalidDescription") };
    default:
      return { message: err.fields?.map((f) => f.message).join(", ") || err.message };
  }
}
