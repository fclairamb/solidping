// Confirmation of a federated sign-in started by a mobile app (spec
// 2026-12-22-01). The provider callback redirects the system browser to
// `/d/auth/app/confirm?requestId=…`; the `app_sign_in` cookie it set there is
// HttpOnly and authenticates these calls. The app receives nothing until the
// user continues.

import { apiFetch } from "@/api/client";

const APP_SIGN_IN_API = "/api/v1/auth/app-sign-in";

export interface AppSignIn {
  /** Empty for an account without an email. */
  email: string;
  name?: string;
}

/** The account being signed in. Rejects with a 401 ApiError when the request is unusable. */
export function fetchAppSignIn(requestId: string): Promise<AppSignIn> {
  return apiFetch<AppSignIn>(`${APP_SIGN_IN_API}?requestId=${encodeURIComponent(requestId)}`, {
    skipAuth: true,
  });
}

export type AppSignInDecision = "confirm" | "cancel";

/**
 * Sends the user's answer and returns the app address to open. It carries a
 * live code after a confirm: never render it, log it or keep it in a URL.
 */
export async function decideAppSignIn(
  requestId: string,
  decision: AppSignInDecision,
): Promise<string> {
  const { redirectUrl } = await apiFetch<{ redirectUrl: string }>(`${APP_SIGN_IN_API}/${decision}`, {
    method: "POST",
    body: JSON.stringify({ requestId }),
    skipAuth: true,
  });
  return redirectUrl;
}
