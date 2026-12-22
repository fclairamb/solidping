// Completes a federated login (Google, GitHub, GitLab, Microsoft, Discord,
// Slack, OIDC, SAML, the Slack app install) — spec 2026-09-25-12.
//
// The provider callback no longer puts the session tokens in the redirect URL.
// It stores the session server-side under a single-use, 60-second handoff
// code and redirects to `/d/auth/complete?code=…` (plus `membershipPending`
// when the org did not admit the user). The `auth.complete` route trades the
// code once through POST /api/v1/auth/handoff/exchange, feeds the
// login-shaped answer to AuthContext's applyLoginResponse, then navigates to
// what resolveHandoffLanding picks.
//
// A user with TOTP enabled gets no session from the callback (spec
// 2026-10-16-14): the exchange answers `requires2Fa` and a 2FA temp token, with
// no user or organization, and the route asks for the code before landing.
//
// The code param is deliberately named `code`: lib/analytics-redaction.ts
// scrubs it from every URL PostHog sees.

import { apiFetch } from "@/api/client";
import { isInviteReturnTo, orgCreationReturnTo, resolveDestination } from "./login-destination";

/** The route every provider callback redirects to (see join_policy.go). */
export const HANDOFF_COMPLETE_PATH = "/auth/complete";

/**
 * POST /api/v1/auth/handoff/exchange. The login response shape (the same one
 * `applyLoginResponse` consumes for a password login) plus where to land.
 */
export interface HandoffExchangeResponse {
  /** Absent on a 2FA challenge: no session exists until the code is accepted. */
  accessToken?: string;
  refreshToken?: string;
  expiresIn?: number;
  /** Absent on a 2FA challenge, like a password login stopped at the code prompt. */
  user?: {
    uid: string;
    email: string;
    name?: string;
    avatarUrl?: string;
    role: string;
    mustChangePassword?: boolean;
    demo?: boolean;
    twoFactorEnrollmentRequired?: boolean;
    twoFactorStepUpRequired?: boolean;
  };
  organization?: { uid: string; slug: string; name?: string };
  organizations?: { slug: string; name?: string; logoUrl?: string | null; role: string }[];
  loginAction?: string;
  /** The user has TOTP enabled: finish with verify2FA / useRecoveryCode on tempToken. */
  requires2Fa?: boolean;
  /** The 2FA temp token, only with requires2Fa. */
  tempToken?: string;
  /** The path the login started from. Followed only through resolveDestination's guards. */
  returnTo?: string;
  /** The org that has not admitted the user yet, for /no-org. */
  membershipPending?: string;
}

/** Where the browser goes once the exchanged session is stored. */
export type HandoffLanding =
  | { href: string }
  | { to: "/orgs/$org"; params: { org: string } }
  | { to: "/no-org"; search: { membershipPending?: string; returnTo?: string } };

/**
 * Picks the landing for an exchanged session. Pure: no router, no DOM.
 *
 * - An org-scoped session goes through {@link resolveDestination}, the funnel
 *   every other login uses: the `returnTo` is kept only when it is a safe,
 *   same-origin, in-app path in the session's org (or the MCP authorize /
 *   device-verification bounce); anything else lands on the org root. This is
 *   what lets a deep link or an MCP consent flow survive the provider
 *   round-trip, and what keeps a forged `returnTo` from going anywhere.
 * - An org-less session resumes an invitation `returnTo` (the only org-less
 *   page it may go back to), and otherwise (the org did not admit the user) lands on /no-org,
 *   naming the org that has the pending request and carrying a pending MCP
 *   authorization or device approval ({@link orgCreationReturnTo}). The
 *   exchange's answer wins over the URL's flag; the URL's is the fallback.
 */
export function resolveHandoffLanding(
  response: Pick<HandoffExchangeResponse, "organization" | "returnTo" | "membershipPending">,
  membershipPendingFromUrl: string | undefined,
  basepath: string,
): HandoffLanding {
  const org = response.organization?.slug;
  if (org) {
    return resolveDestination(org, response.returnTo ?? null, basepath);
  }

  // A user with no org at all is exactly the one an invitation brings back
  // (spec 2026-10-16-06): resume the invitation page before /no-org.
  if (isInviteReturnTo(response.returnTo, basepath)) {
    return { href: response.returnTo };
  }

  // A pending MCP authorization (or device approval) survives /no-org: the
  // org-creation form resumes it once the session has an org.
  const membershipPending = response.membershipPending || membershipPendingFromUrl || undefined;
  return {
    to: "/no-org",
    search: { membershipPending, returnTo: orgCreationReturnTo(response.returnTo, basepath) },
  };
}

/**
 * What the handoff route does with an in-app landing it has resolved:
 *
 * - `wait` while the stored session has not rendered yet (the router reads
 *   auth from its context, so navigating earlier lets the org route see the
 *   previous, signed-out session), or while it is still resolving;
 * - `go` once the session is authenticated;
 * - `stranded` when the session resolved to signed-out after all (e.g. a
 *   concurrent validateSession wiped it on a 401). Waiting on would spin on
 *   "Finishing sign-in…" forever, so the route shows its failure card and its
 *   link back to the login page instead.
 */
export function handoffLandingState(
  hasLanding: boolean,
  session: { isAuthenticated: boolean; isLoading: boolean },
): "none" | "wait" | "go" | "stranded" {
  if (!hasLanding) return "none";
  if (session.isLoading) return "wait";
  return session.isAuthenticated ? "go" : "stranded";
}

/**
 * The "your request to <pending> was sent" notice for a session that did NOT
 * land on /no-org, or null when there is nothing to say.
 *
 * A federated login refused by the org it started from still lands a real
 * member of another org on that org, with a full session (spec 2026-09-25-15).
 * /no-org is where the request-sent alert normally lives, so on this path the
 * dashboard has to say it itself: otherwise the user asked for one org, got
 * another, and was never told why. An org-less session says it on /no-org and
 * gets no notice here.
 */
export function membershipPendingNotice(
  response: Pick<HandoffExchangeResponse, "organization" | "membershipPending">,
  membershipPendingFromUrl: string | undefined,
): { pending: string; org: string } | null {
  const org = response.organization?.slug;
  const pending = response.membershipPending || membershipPendingFromUrl || undefined;
  if (!org || !pending || pending === org) return null;
  return { pending, org };
}

/**
 * Exchanges in flight, keyed by code. The code is single use, so a second
 * POST for the same code (React StrictMode runs effects twice in development)
 * would get a 401 and undo a perfectly good sign-in. Every caller for one code
 * shares one request instead.
 */
const inflight = new Map<string, Promise<HandoffExchangeResponse>>();

/**
 * The PKCE verifier a mobile app adds to the fragment (`#verifier=…`) when it
 * loads this route in its web view: a code minted for an app needs it. Read
 * from the fragment so that it never reaches a server log.
 */
export function handoffVerifier(hash: string): string | undefined {
  return new URLSearchParams(hash.replace(/^#/, "")).get("verifier") || undefined;
}

/** Redeems a handoff code. Rejects with an ApiError (401) when it is unusable. */
export function exchangeHandoffCode(
  code: string,
  codeVerifier?: string,
): Promise<HandoffExchangeResponse> {
  let pending = inflight.get(code);
  if (!pending) {
    pending = apiFetch<HandoffExchangeResponse>("/api/v1/auth/handoff/exchange", {
      method: "POST",
      body: JSON.stringify({ code, codeVerifier }),
      skipAuth: true,
    });
    inflight.set(code, pending);
  }
  return pending;
}
