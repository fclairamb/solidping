import type { TFunction } from "i18next";
import { ApiError } from "@/api/client";
import { isPermissionDenied } from "./admin-only-note";

/**
 * The toast text of a failed integration delete. A 409 is an MQTT integration
 * that mqtt checks take their broker from (issue #1410): the server names
 * them after the colon of its message, and the toast repeats those names.
 */
export function integrationDeleteErrorMessage(err: unknown, t: TFunction): string {
  if (isPermissionDenied(err)) return t("permissionDenied", { ns: "common" });
  if (err instanceof ApiError && err.status === 409) {
    const colon = err.message.indexOf(": ");
    const checks = colon >= 0 ? err.message.slice(colon + 2) : err.message;
    return t("integrations:deleteInUse", { checks });
  }
  return t("integrations:deleteFailed", "Delete failed");
}
