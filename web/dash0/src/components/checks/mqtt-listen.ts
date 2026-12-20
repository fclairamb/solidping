// Helpers of the MQTT listening checks (spec 2026-12-13-07), shared by the
// form module and the check detail cards. Kept out of the component files so
// fast-refresh stays happy (components-only exports there).
import type { Check } from "@/api/hooks";

/** The config key of the reference to the broker check. */
export const BROKER_CHECK_UID_KEY = "brokerCheckUid";

/** Reports whether an `mqtt` check keeps its connection for listening checks. */
export function sharesConnection(check: Check | undefined): boolean {
  return check?.type === "mqtt" && check.config?.shareConnection === true;
}

/** Reads the broker check reference off a listening check's config. */
export function brokerCheckUidOf(check: Check | undefined): string | undefined {
  const value = check?.config?.[BROKER_CHECK_UID_KEY];
  return typeof value === "string" && value !== "" ? value : undefined;
}
