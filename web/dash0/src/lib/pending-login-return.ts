// Where a signed-out visitor was going when they started a password reset.
//
// The login page carries the deep link as `?returnTo=` (and its org in the
// path). A password reset leaves that page and comes back through the emailed
// link, which opens in a new tab with nothing but the token, so the deep link
// and the org are kept in localStorage while the reset is in progress. The
// reset page reads them back to send "Sign in" to the right org login page
// with the right `returnTo`. The value is re-validated on read and the login
// page clears it once a sign-in succeeds.

import { isSafeReturnTo } from "./login-destination";

const PENDING_KEY = "solidping_pending_login_return";
/** Matches the server's password-reset link lifetime (passwordResetTTL). */
export const PENDING_LOGIN_RETURN_TTL_MS = 60 * 60 * 1000;

export interface LoginReturn {
  /** The deep link to honor after signing in again. */
  returnTo?: string;
  /** The org whose login page the visitor came from. */
  org?: string;
}

const ORG_SLUG = /^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/;

/**
 * Drops anything that cannot be used: a `returnTo` that is not a safe in-app
 * org path, an org that is not slug-shaped.
 */
export function sanitizeLoginReturn(
  value: { returnTo?: unknown; org?: unknown },
  basepath: string,
): LoginReturn {
  const out: LoginReturn = {};
  if (typeof value.returnTo === "string" && isSafeReturnTo(value.returnTo, basepath)) {
    out.returnTo = value.returnTo;
  }
  if (typeof value.org === "string" && ORG_SLUG.test(value.org)) {
    out.org = value.org;
  }
  return out;
}

export function savePendingLoginReturn(
  value: LoginReturn,
  basepath: string,
  now = Date.now(),
): void {
  const clean = sanitizeLoginReturn(value, basepath);
  if (!clean.returnTo && !clean.org) return;
  try {
    localStorage.setItem(
      PENDING_KEY,
      JSON.stringify({ ...clean, expiresAt: now + PENDING_LOGIN_RETURN_TTL_MS }),
    );
  } catch {
    // Storage blocked: the visitor still signs in, only the deep link is lost.
  }
}

/** The pending deep link and org, or an empty object when none or expired. */
export function readPendingLoginReturn(basepath: string, now = Date.now()): LoginReturn {
  try {
    const raw = localStorage.getItem(PENDING_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as Record<string, unknown>;
    if (typeof parsed.expiresAt !== "number" || parsed.expiresAt <= now) {
      localStorage.removeItem(PENDING_KEY);
      return {};
    }
    return sanitizeLoginReturn(parsed, basepath);
  } catch {
    return {};
  }
}

export function clearPendingLoginReturn(): void {
  try {
    localStorage.removeItem(PENDING_KEY);
  } catch {
    // ignore
  }
}

/**
 * The login link for a visitor coming back from the reset pages: the org's own
 * login page when the org is known, the generic /login otherwise, with the
 * deep link either way.
 */
export function loginLinkFor(value: LoginReturn):
  | { to: "/orgs/$org/login"; params: { org: string }; search: { session_expired: false; returnTo?: string } }
  | { to: "/login"; search: { returnTo?: string } } {
  if (value.org) {
    return {
      to: "/orgs/$org/login",
      params: { org: value.org },
      search: { session_expired: false, returnTo: value.returnTo },
    };
  }
  return { to: "/login", search: { returnTo: value.returnTo } };
}
