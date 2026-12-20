// Deliberately a static import despite the module cycle (token-refresh.ts
// imports getRefreshToken/setSession/clearToken back from this file): both
// sides only reference the imported bindings inside function bodies, never
// at module-evaluation time, so ESM's circular-import handling resolves it
// safely. Keeping it static (vs. a dynamic import()) keeps the single-flight
// behavior synchronous-enough to unit test without extra await hops.
import { refreshWithOutcome } from "@/lib/token-refresh";
import { isOrgPublicRoute } from "@/lib/org-public-routes";
import { isSafeReturnTo } from "@/lib/login-destination";
import { clearImpersonation, getImpersonationToken } from "@/lib/impersonation";
// A refused demo write is announced, not navigated away from (see
// announceDemoReadOnly). Static, because sonner is already in every page's
// bundle — a dynamic import here bought nothing and split no chunk.
import { toast } from "sonner";
import { getAnalyticsRequestHeaders } from "@/lib/analytics";
import {
  forgetSessionCleared,
  recordSessionCleared,
  recordSessionPersistFailed,
  REFRESH_TOKEN_KEY,
  TOKEN_KEY,
  type SessionClearReason,
} from "@/lib/session-diagnostics";
// i18next is usable outside React components/hooks — this module runs below
// any component tree, so it calls the singleton directly rather than going
// through useTranslation. Used to localize the DEMO_READ_ONLY message (see
// announceDemoReadOnly and the ApiError construction below).
import i18n from "@/i18n";

const EXPIRES_AT_KEY = "solidping_expires_at";

// Timestamp of the most recent apiFetch activity (request start or
// completion). The live-socket connection waits for a quiet gap before opening
// its long-lived connection so it never competes with first-paint data
// fetching — and so load-completion heuristics (e.g. Playwright's
// `networkidle`, which needs 500ms with zero in-flight requests) can latch
// before a permanent connection appears.
let lastApiActivityTs = 0;

export function noteApiActivity(): void {
  lastApiActivityTs = Date.now();
}

export function msSinceLastApiActivity(): number {
  if (lastApiActivityTs === 0) return Number.MAX_SAFE_INTEGER;
  return Date.now() - lastApiActivityTs;
}

/**
 * The access token every request carries. While this tab is impersonating a
 * user (spec 2026-09-29-03) that is the impersonation token from
 * sessionStorage; the admin's own session stays untouched in localStorage and
 * comes back the moment the impersonation is dropped.
 */
export function getToken(): string | null {
  return getImpersonationToken() ?? localStorage.getItem(TOKEN_KEY);
}

export function getRefreshToken(): string | null {
  return localStorage.getItem(REFRESH_TOKEN_KEY);
}

/** Epoch-ms deadline for the current access token, or null if unknown
 * (e.g. a session predating this field). */
export function getExpiresAt(): number | null {
  const raw = localStorage.getItem(EXPIRES_AT_KEY);
  if (!raw) return null;
  const parsed = parseInt(raw, 10);
  return isNaN(parsed) ? null : parsed;
}

/** Seconds remaining in the access token's lifetime at issuance, stored
 * verbatim so the proactive-refresh scheduler can derive its "1/3 of
 * lifetime remaining" threshold without reconstructing issuedAt. */
export function getExpiresInSeconds(): number | null {
  const raw = localStorage.getItem("solidping_expires_in");
  if (!raw) return null;
  const parsed = parseInt(raw, 10);
  return isNaN(parsed) ? null : parsed;
}

/**
 * Session generation. Bumped every time the stored refresh token is replaced
 * or dropped (a login-shaped response, switch-org, an org rename, a logout),
 * never by a plain access-token refresh, which keeps the same refresh token.
 *
 * Work that started on one session and settles after it was replaced must not
 * write over, or tear down, the newer one (solidping-business#81): a refresh
 * that spent the previous refresh token drops its result (token-refresh.ts),
 * and a request sent with a token that is no longer the stored one does not
 * clear the session on its 401 (handleResponse).
 */
let sessionEpoch = 0;

/** The current session generation. See `sessionEpoch`. */
export function getSessionEpoch(): number {
  return sessionEpoch;
}

/**
 * Persists the whole session — access token, refresh token, and the
 * computed absolute expiry — in one call. Every login-shaped response
 * (password, 2FA, passkey, OAuth, Slack, switch-org, confirm-registration,
 * refresh) must funnel through here — there is no lower-level "just the
 * access token" setter left to fall back on (see the 2026-07-08 funnel
 * audit: the OAuth handoff in main.tsx and confirm-registration used to
 * call a since-removed `setToken` and silently dropped the refresh token +
 * expiry for that login path).
 */
export function setSession(
  accessToken: string,
  refreshToken?: string,
  expiresIn?: number
): void {
  // Defense in depth (spec 2026-08-29-06): a login-shaped response missing
  // its access token must never reach here — every caller is expected to
  // treat that as its own error path — but if one ever does, silently
  // writing the literal string "undefined" into localStorage is worse than
  // refusing outright: it looks like a session, sends
  // `Authorization: Bearer undefined` on the next request, and gets the
  // user logged out with no indication anything went wrong.
  if (!accessToken) {
    console.error("setSession called with no access token — refusing to persist a session");
    return;
  }
  try {
    localStorage.setItem(TOKEN_KEY, accessToken);
    if (refreshToken) {
      if (refreshToken !== localStorage.getItem(REFRESH_TOKEN_KEY)) {
        sessionEpoch++;
      }
      localStorage.setItem(REFRESH_TOKEN_KEY, refreshToken);
    }
    if (typeof expiresIn === "number" && !isNaN(expiresIn)) {
      localStorage.setItem(EXPIRES_AT_KEY, String(Date.now() + expiresIn * 1000));
      localStorage.setItem("solidping_expires_in", String(expiresIn));
    }
  } catch (error) {
    // A WebKit quota or privacy-mode failure (cause (b) of
    // solidping-business#107): report it, then fail as before.
    recordSessionPersistFailed(error);
    throw error;
  }
  forgetSessionCleared();
}

/**
 * Ends the stored session. `reason` names the caller: it is recorded as a
 * `session_cleared` event and kept for the next page load's
 * `session_missing_on_load` (spec 2026-11-23-03).
 */
export function clearToken(reason: SessionClearReason): void {
  recordSessionCleared(reason);
  // A session that is over takes any impersonation riding on it with it.
  clearImpersonation();
  sessionEpoch++;
  localStorage.removeItem(TOKEN_KEY);
  localStorage.removeItem(REFRESH_TOKEN_KEY);
  localStorage.removeItem(EXPIRES_AT_KEY);
  localStorage.removeItem("solidping_expires_in");
}

/**
 * True for the duration of AuthContext's logout() — set the instant it
 * starts revoking the session, cleared once it settles. Suppresses
 * apiFetch's reactive 401 -> refresh-and-retry path below for requests that
 * were already in flight when logout began: queryClient.cancelQueries()
 * cannot abort a fetch that's already left the browser (nothing here wires
 * an AbortSignal through to it), so those requests still land and still
 * 401 once the session is revoked server-side. Without this flag each one
 * would call refreshAccessToken(), find the session already cleared (or
 * about to be), and log a spurious "no-refresh-token" failure — see
 * token-refresh.ts's doRefresh and spec 2026-09-25-14. The 401 still falls
 * through to the ordinary clearToken()+redirect handling below, just
 * without the wasted (and noisy) refresh attempt.
 *
 * Exactly one call is exempt from this suppression: logout()'s own
 * POST /auth/logout, via the `allowRefreshDuringLogout` FetchOption below —
 * see that option's doc comment for why.
 */
let loggingOut = false;

/** See `loggingOut`. Exported for AuthContext's logout() to toggle. */
export function setLoggingOut(value: boolean): void {
  loggingOut = value;
}

interface FetchOptions extends RequestInit {
  skipAuth?: boolean;
  suppress401Redirect?: boolean;
  /** Treat a 401 as an ordinary API error: no silent refresh-and-retry, no
   * clearToken(), no redirect — just an ApiError carrying the server's code.
   *
   * Only for endpoints where 401 means "the credential *in the body* is
   * wrong", not "your session expired" — today that is
   * POST /auth/change-password returning INVALID_CURRENT_PASSWORD. Without
   * this, mistyping your current password would log you out. */
  suppress401Handling?: boolean;
  /** Internal: set on the single retry attempt after a refresh-and-retry, so
   * a second 401 clears/redirects instead of looping back into another
   * refresh. Callers should never set this themselves. */
  _isRetry?: boolean;
  /**
   * Lets this one call refresh-and-retry on a 401 even while `loggingOut` is
   * set. Only AuthContext's logout() passes this, on its own
   * POST /auth/logout: that call is what revokes the session server-side, so
   * if the user's access token happened to already be expired when they
   * clicked "Sign out" (idle past the access-token lifetime — common), the
   * POST itself would 401 and, under the blanket `loggingOut` suppression,
   * never get retried with a refreshed token. The local logout would still
   * look successful (tokens cleared, redirected to login) while the
   * server-side session/refresh token stayed alive — silently defeating
   * queued spec 2026-09-25-24, which depends on this POST actually reaching
   * the server authenticated. Every other request made during logout
   * (background refetches, anything already in flight) must NOT retry,
   * which is exactly what `loggingOut` is for — this option carves out only
   * the one call that must.
   */
  allowRefreshDuringLogout?: boolean;
}

export class NetworkError extends Error {
  constructor(message: string = i18n.t("apiErrors.network", { ns: "common" })) {
    super(message);
    this.name = "NetworkError";
  }
}

/** A single field-level validation error, as returned in a VALIDATION_ERROR body's `fields`. */
export interface ApiErrorField {
  name: string;
  message: string;
  /** The specific config rule behind the finding ("required"), when known. */
  rule?: string;
}

/**
 * The message of a QUOTA_EXCEEDED body (entitlements.FormatQuotaError: no
 * title, the limit's name and numbers instead), or undefined for any other
 * body. Names the limit hit, so the user knows which one to raise.
 */
function quotaExceededMessage(error: {
  code?: unknown;
  limitName?: unknown;
  limit?: unknown;
  currentUsage?: unknown;
}): string | undefined {
  if (error.code !== "QUOTA_EXCEEDED" || typeof error.limitName !== "string" || !error.limitName) {
    return undefined;
  }
  if (typeof error.limit !== "number" || typeof error.currentUsage !== "number") {
    return i18n.t("apiErrors.quotaExceededName", { ns: "common", limitName: error.limitName });
  }
  return i18n.t("apiErrors.quotaExceeded", {
    ns: "common",
    limitName: error.limitName,
    limit: error.limit,
    currentUsage: error.currentUsage,
  });
}

export class ApiError extends Error {
  constructor(
    message: string,
    public code: string,
    public detail?: string,
    public status?: number,
    public retryAfter?: number,
    /** Field-level errors from a VALIDATION_ERROR response (e.g. slug conflicts), if any. */
    public fields?: ApiErrorField[]
  ) {
    super(message);
    this.name = "ApiError";
  }
}

/** The 422 body of an AI script generation that produced no passing script. */
export interface AIGenerationFailed {
  title: string;
  code: "AI_GENERATION_FAILED";
  detail?: string;
  lastScript?: string;
  lastRun?: { status: string; durationMs?: number; output?: Record<string, unknown> };
  turns: number;
  /** The model's last message, often why it gave up. */
  explanation?: string;
}

/** An AI script generation that produced no passing script, with its last attempt. */
export class AIGenerationFailedError extends ApiError {
  constructor(public failure: AIGenerationFailed) {
    super(failure.title, failure.code, failure.detail, 422);
    this.name = "AIGenerationFailedError";
  }
}

/** Looks up a single field's message from an ApiError's `fields`, if present. */
export function getApiErrorField(
  err: unknown,
  name: string
): string | undefined {
  if (!(err instanceof ApiError)) return undefined;
  return err.fields?.find((f) => f.name === name)?.message;
}

function getStoredOrg(): string | null {
  return localStorage.getItem("solidping_org");
}

function extractOrgFromPath(path: string): string | null {
  const match = path.match(/(?:^|\/)orgs\/([^/]+)/);
  return match ? match[1] : null;
}

/**
 * Slugs of organizations this tab has just deleted. In-memory and never
 * persisted: it only has to outlive the requests that were already in flight
 * when the DELETE landed (list queries, the live-events WebSocket), which all
 * fail against the now-404ing org and would otherwise escalate through
 * `redirectToExpiredLogin` and hard-navigate to the dead org's login page —
 * beating the intentional navigation to the surviving org / `/no-org`.
 */
const deletedOrgs = new Set<string>();

/** Records that `org` was just deleted by this tab. See `deletedOrgs`. */
export function markOrgDeleted(org: string): void {
  deletedOrgs.add(org);
}

/** True when `org` is one this tab deleted — exported for tests. */
export function isOrgDeleted(org: string | null): boolean {
  return org !== null && deletedOrgs.has(org);
}

/**
 * Sends the browser to the org login page with `session_expired=true` and a
 * `returnTo` back to the current page. Idempotent — no-ops on any route that
 * already shows (or is about to show) a login/register surface: the two
 * org-level public routes (`/orgs/:org/login`, `/orgs/:org/register`, via
 * `isOrgPublicRoute`) AND the separate root `/login` route
 * (`src/routes/login.tsx`, which just redirects on to an org's login page).
 * That's a union, not a superset in either direction — `isOrgPublicRoute`
 * alone misses root `/login`, and a bare `endsWith("/login")` alone misses
 * `/orgs/:org/register` (the bug this guard exists to not reintroduce). So
 * it's safe to call from multiple failure paths without coordinating who
 * "owns" the redirect — both `handleResponse` below and
 * token-refresh.ts's immediate-escalation cases call this.
 *
 * Defense in depth: this is not the fix for a stray authenticated call firing
 * on a public route (that call should simply be gated with `enabled`, e.g.
 * spec 2026-08-29-12) — it just keeps any *future* one from being
 * user-visible instead of a silent no-op, the same way it already is on
 * `/login`.
 *
 * When the org in play is one this tab just deleted, there is no login page to
 * send anyone to: the slug 404s, and its SSO buttons render a raw
 * "Organization not found" JSON body. Land on `/no-org` instead — the same
 * empty state a zero-org login reaches.
 */
export function redirectToExpiredLogin({ hadSession = true }: { hadSession?: boolean } = {}): void {
  const currentPath = window.location.pathname;
  if (currentPath.endsWith("/login") || isOrgPublicRoute(currentPath)) return;

  const basepath = import.meta.env.VITE_BASE_URL || "";
  const pathOrg = extractOrgFromPath(currentPath);
  const storedOrg = getStoredOrg();

  if (isOrgDeleted(pathOrg) || isOrgDeleted(storedOrg)) {
    window.location.href = `${basepath}/no-org`;
    return;
  }

  const org = pathOrg || storedOrg || "default";
  const returnTo = currentPath + window.location.search;
  window.location.href = `${basepath}/orgs/${org}/login?session_expired=${hadSession}&returnTo=${encodeURIComponent(returnTo)}`;
}

/** The route a session with a pending forced password rotation is confined to. */
export const PASSWORD_CHANGE_PATH = "/change-password";

/**
 * The machine-readable code the API returns (with HTTP 403) while the signed-in
 * account carries `must_change_password`. Deliberately distinct from FORBIDDEN:
 * the correct reaction is "go rotate your password", not "you lack a
 * permission". See server/internal/handlers/auth/password_rotation.go.
 */
export const PASSWORD_CHANGE_REQUIRED_CODE = "PASSWORD_CHANGE_REQUIRED";

/**
 * Sends the browser to the forced-rotation screen.
 *
 * This is the backstop half of what makes that screen inescapable: the login
 * response already carries `mustChangePassword` and AuthContext routes there
 * proactively, but a user who deep-links, hits Back, or restores an old tab
 * never sees that response. Every API call such a session makes answers 403 /
 * PASSWORD_CHANGE_REQUIRED, and every one of them lands here — so any attempt
 * to navigate elsewhere bounces straight back.
 *
 * Idempotent, so the several failing requests a page fires concurrently do not
 * fight over the navigation.
 */
/**
 * The machine-readable code the API returns (with HTTP 403) when a shared
 * public-demo session attempts a write outside its allowlist. Deliberately
 * distinct from FORBIDDEN, for the same reason PASSWORD_CHANGE_REQUIRED is: the
 * session is perfectly valid and the user lacks no permission — the demo is
 * simply bounded. See server/internal/handlers/auth/demo_guard.go.
 */
export const DEMO_READ_ONLY_CODE = "DEMO_READ_ONLY";

/**
 * The code the API returns (with HTTP 403) when an impersonation session tries
 * something it may never do: change the user's credentials, mint a token or a
 * session in their name (spec 2026-09-29-03). Like DEMO_READ_ONLY it is
 * announced as a toast, not rendered as a Permission Denied page.
 */
export const IMPERSONATION_FORBIDDEN_CODE = "IMPERSONATION_FORBIDDEN";

/**
 * Announces a refused demo write as a toast rather than by routing to the 403
 * page.
 *
 * A "Permission denied" screen would be actively wrong here: the visitor has
 * not lost access to anything, they have hit the edge of a sandbox that says so
 * on every page. The toast is also DEDUPLICATED by a fixed id, because a
 * dashboard page fires many background writes at once (UI state, read receipts,
 * last-seen markers) and a demo session would otherwise stack a dozen identical
 * toasts on its first render — the "degrade silently" requirement in §8.
 */
function announceDemoReadOnly(message: string): void {
  toast.info(message, { id: DEMO_READ_ONLY_CODE });
}

export function redirectToPasswordChange(): void {
  const basepath = import.meta.env.VITE_BASE_URL || "";
  if (window.location.pathname === `${basepath}${PASSWORD_CHANGE_PATH}`) return;
  window.location.href = `${basepath}${PASSWORD_CHANGE_PATH}`;
}

/**
 * The machine-readable code the API returns (with HTTP 403) while the signed-in
 * member has no second factor and the org requires one (spec 2026-12-13-10).
 * Like PASSWORD_CHANGE_REQUIRED it routes to the way out, here the account
 * security page, instead of a "Permission denied" screen.
 */
export const TWO_FACTOR_REQUIRED_CODE = "TWO_FACTOR_REQUIRED";

/** The search value the security page reads to show the enrolment banner. */
export const TWO_FACTOR_ENROLL_REQUIRED = "required";

/**
 * The code the API returns (with HTTP 403) when the org requires two-factor
 * authentication, the member's only second factor is a passkey, and this
 * session was opened without it (spec 2026-12-20-02). It routes to the
 * security page, which asks for the passkey.
 */
export const TWO_FACTOR_STEP_UP_REQUIRED_CODE = "TWO_FACTOR_STEP_UP_REQUIRED";

/** The search value the security page reads to ask for the passkey. */
export const TWO_FACTOR_STEP_UP = "step-up";

/**
 * Where a member blocked by the org's two-factor requirement goes back to
 * once enrolled: an in-app org path under the app base path, anything else
 * (`//host`, `/\host`, a scheme, a control character) is dropped. It shares
 * isSafeReturnTo with the login flow so the two guards cannot drift apart.
 */
export function safeReturnTo(value: string | null | undefined): string | undefined {
  const basepath = import.meta.env.VITE_BASE_URL || "";
  if (!value || !isSafeReturnTo(value, basepath)) return undefined;
  return value;
}

/**
 * Sends the browser to the account security page of `org` with the enrolment
 * banner, remembering where it was (or the login page's own returnTo). Like
 * redirectToPasswordChange it is idempotent: the many requests a page fires at
 * once while blocked all land here, and the page itself fires some.
 */
export function redirectToTwoFactorEnrollment(
  org?: string | null,
  returnTo?: string,
  reason: string = TWO_FACTOR_ENROLL_REQUIRED,
): void {
  const basepath = import.meta.env.VITE_BASE_URL || "";
  const { pathname, search } = window.location;
  const slug = org || extractOrgFromPath(pathname) || getStoredOrg();
  if (!slug) return;

  const target = `${basepath}/orgs/${slug}/account/security`;
  if (pathname === target) return;

  const params = new URLSearchParams({ enroll: reason });
  const fromLogin = pathname.endsWith("/login")
    ? new URLSearchParams(search).get("returnTo")
    : pathname + search;
  const back = safeReturnTo(returnTo ?? fromLogin);
  if (back) params.set("returnTo", back);

  window.location.href = `${target}?${params.toString()}`;
}

function isSameOrigin(url: string): boolean {
  try {
    return new URL(url, window.location.href).origin === window.location.origin;
  } catch {
    return false;
  }
}

async function doFetch(url: string, headers: Headers, fetchOptions: RequestInit): Promise<Response> {
  noteApiActivity();
  if (isSameOrigin(url)) {
    for (const [name, value] of Object.entries(getAnalyticsRequestHeaders())) {
      headers.set(name, value);
    }
  }
  try {
    const response = await fetch(url, { ...fetchOptions, headers });
    noteApiActivity();
    return response;
  } catch {
    noteApiActivity();
    throw new NetworkError();
  }
}

export async function apiFetch<T>(
  url: string,
  options: FetchOptions = {}
): Promise<T> {
  const { response, flags } = await fetchWithAuth(url, options);
  return handleResponse<T>(response, flags);
}

/** Like apiFetch, for a body the caller reads itself (an NDJSON stream): the
 * same auth and 401 refresh apply, and a non-2xx throws the usual ApiError. */
export async function apiFetchResponse(url: string, options: FetchOptions = {}): Promise<Response> {
  const { response, flags } = await fetchWithAuth(url, options);
  if (!response.ok || response.status === 401) {
    await handleResponse<never>(response, flags);
  }
  return response;
}

async function fetchWithAuth(
  url: string,
  options: FetchOptions
): Promise<{
  response: Response;
  flags: {
    skipAuth: boolean;
    suppress401Redirect: boolean;
    suppress401Handling: boolean;
    hadSession: boolean;
    sentToken: string | null;
  };
}> {
  const {
    skipAuth = false,
    suppress401Redirect = false,
    suppress401Handling = false,
    ...fetchOptions
  } = options;

  const headers = new Headers(fetchOptions.headers);
  // Read before any refresh attempt: a failed refresh clears the tokens, and
  // handleResponse would then mistake an expired session for a first visit.
  const hadSession = Boolean(getToken() || getRefreshToken());

  // The token this request actually carries (null when none). handleResponse
  // compares it with the stored one to tell "this session is over" from "this
  // request left before the session was swapped".
  let sentToken: string | null = null;
  if (!skipAuth) {
    const token = getToken();
    if (token) {
      headers.set("Authorization", `Bearer ${token}`);
      sentToken = token;
    }
  }

  if (
    fetchOptions.body &&
    typeof fetchOptions.body === "string" &&
    !headers.has("Content-Type")
  ) {
    headers.set("Content-Type", "application/json");
  }

  let response = await doFetch(url, headers, fetchOptions);

  // Reactive refresh: a 401 first tries one silent refresh-and-retry before
  // falling through to today's clear+redirect. `_isRetry` guards against a
  // retried request itself 401ing (e.g. the refresh succeeded but the new
  // token is somehow still rejected, or the refresh raced a logout) —
  // without it a second 401 would try to refresh again and loop.
  if (
    response.status === 401 &&
    !skipAuth &&
    !suppress401Handling &&
    !options._isRetry &&
    (!loggingOut || options.allowRefreshDuringLogout)
  ) {
    const { accessToken: newToken, failureReason } = await refreshWithOutcome();

    // The refresh could not reach a verdict (network down, server error).
    // The stored session may well be valid, so fail this request like any
    // other network error instead of letting handleResponse clear the tokens
    // and redirect to login?session_expired=true.
    if (failureReason === "unavailable") {
      throw new NetworkError("Session refresh unavailable");
    }

    if (newToken) {
      const retryHeaders = new Headers(headers);
      retryHeaders.set("Authorization", `Bearer ${newToken}`);
      sentToken = newToken;
      response = await doFetch(url, retryHeaders, fetchOptions);
      // Fall through to the normal status handling below with the retried
      // response. A second 401 here is not retried again — handleResponse
      // just clears/redirects, since the caller of doFetch above never
      // re-enters this refresh branch.
    }
  }

  return { response, flags: { skipAuth, suppress401Redirect, suppress401Handling, hadSession, sentToken } };
}

/** True when a JSON `Content-Type` header value denotes a JSON media type
 * (`application/json`, `application/problem+json`, etc.), ignoring any
 * `; charset=` suffix. */
function isJsonContentType(contentType: string | null): boolean {
  if (!contentType) return false;
  const mediaType = contentType.split(";")[0]?.trim().toLowerCase();
  return mediaType === "application/json" || mediaType.endsWith("+json");
}

/** True when a request was sent with a token and a DIFFERENT session is now
 * stored. No stored token means the session is gone, not replaced. */
function isStaleToken(sentToken: string | null | undefined): boolean {
  if (!sentToken) return false;
  const current = getToken();
  return current !== null && current !== sentToken;
}

/** Exported for tests only. */
export async function handleResponse<T>(
  response: Response,
  {
    skipAuth,
    suppress401Redirect,
    suppress401Handling = false,
    hadSession: hadSessionBeforeRequest,
    sentToken,
  }: {
    skipAuth: boolean;
    suppress401Redirect: boolean;
    suppress401Handling?: boolean;
    hadSession?: boolean;
    sentToken?: string | null;
  }
): Promise<T> {
  if (response.status === 401 && !skipAuth && !suppress401Handling && isStaleToken(sentToken)) {
    // The request left with a token that has since been replaced (an org
    // rename or switch adopted a new session while it was in flight). Its 401
    // says nothing about the session now in place: clearing that one and
    // redirecting to login?session_expired=true is how renaming the org
    // logged its owner out (solidping-business#81). Fail just this request.
    throw new ApiError(
      i18n.t("apiErrors.sessionChanged", { ns: "common" }),
      "SESSION_CHANGED",
      undefined,
      401,
    );
  }

  if (response.status === 401 && !skipAuth && !suppress401Handling) {
    // Read before clearing: a 401 with no token behind it is a visitor who
    // never had a session, and must not be told theirs expired.
    const hadSession = hadSessionBeforeRequest ?? Boolean(getToken() || getRefreshToken());
    clearToken("api-401");
    if (!suppress401Redirect) {
      redirectToExpiredLogin({ hadSession });
    }
    throw new ApiError(
      i18n.t("apiErrors.sessionExpired", { ns: "common" }),
      "UNAUTHORIZED",
      undefined,
      401,
    );
  }

  if (response.status === 429) {
    const retryAfterHeader = response.headers.get("Retry-After");
    const retryAfter = retryAfterHeader ? parseInt(retryAfterHeader, 10) : undefined;
    const error = await response.json().catch(() => ({}));
    throw new ApiError(
      error.title || i18n.t("apiErrors.rateLimited", { ns: "common" }),
      error.code || "RATE_LIMITED",
      error.detail,
      429,
      retryAfter && !isNaN(retryAfter) ? retryAfter : undefined
    );
  }

  if (!response.ok) {
    const error = await response.json().catch(() => ({}));

    // Forced password rotation: not an ordinary 403. Rendering the usual
    // "Permission denied" here would strand the user on a screen with no way
    // out, when the one action that unblocks them is a form we ship.
    if (
      response.status === 403 &&
      error.code === PASSWORD_CHANGE_REQUIRED_CODE
    ) {
      redirectToPasswordChange();
    }

    // The org requires two-factor authentication and this member has none:
    // send them to enrol, the one action that unblocks them.
    if (response.status === 403 && error.code === TWO_FACTOR_REQUIRED_CODE) {
      redirectToTwoFactorEnrollment();
    }

    // It does, and this session was opened without the member's passkey:
    // send them to confirm it.
    if (response.status === 403 && error.code === TWO_FACTOR_STEP_UP_REQUIRED_CODE) {
      redirectToTwoFactorEnrollment(undefined, undefined, TWO_FACTOR_STEP_UP);
    }

    // A refused demo write is not a permission problem. Surface it, do not
    // navigate — see announceDemoReadOnly. Translate by CODE, not by title:
    // `error.title` is always the server's English sentence (kept in the JSON
    // body verbatim for curl/CLI users — see auth.DemoWriteMessage), so a
    // French/German/Spanish dashboard printing `err.message` would otherwise
    // show English inside an otherwise-localized UI. Every `ApiError.message`
    // consumer — this toast, the check-form banner, anything added later —
    // gets the localized string for free from a single translation point.
    const isDemoReadOnly =
      response.status === 403 && error.code === DEMO_READ_ONLY_CODE;
    const isImpersonationForbidden =
      response.status === 403 && error.code === IMPERSONATION_FORBIDDEN_CODE;
    const message = isDemoReadOnly
      ? i18n.t("demo.writeRefused", { ns: "org" })
      : isImpersonationForbidden
        ? i18n.t("impersonation.forbidden", { ns: "server" })
        : quotaExceededMessage(error) ||
          error.title ||
          // A body with no title still says what went wrong in `detail`;
          // "An error occurred" hid it (solidping-business#116).
          error.detail ||
          i18n.t("apiErrors.generic", { ns: "common" });

    if (isDemoReadOnly) {
      announceDemoReadOnly(message);
    }

    if (isImpersonationForbidden) {
      toast.info(message, { id: IMPERSONATION_FORBIDDEN_CODE });
    }

    throw new ApiError(
      message,
      error.code || "UNKNOWN_ERROR",
      error.detail,
      response.status,
      undefined,
      error.fields
    );
  }

  // 204/205 are bodiless by spec regardless of what headers a proxy adds.
  if (response.status === 204 || response.status === 205) {
    return undefined as T;
  }

  // Any other status can still carry an empty body — e.g. TestSend's bare
  // `writer.WriteHeader(http.StatusAccepted)` — which is not limited to 204.
  // Go's WriteHeader-with-no-write sets neither Content-Length nor
  // Content-Type to anything JSON-like, so those headers are the first
  // signal that there is nothing to parse.
  const headersLookEmpty =
    response.headers.get("Content-Length") === "0" || !isJsonContentType(response.headers.get("Content-Type"));

  // Final backstop, robust regardless of what a proxy strips or adds:
  // actually read the body as text and only hand a non-empty string to
  // JSON.parse. response.json() throws a raw SyntaxError on an empty
  // stream — this is what avoids that without also swallowing a genuinely
  // malformed JSON body (a non-empty string under a JSON content-type still
  // reaches JSON.parse below and still throws).
  const text = await response.text();
  if (text === "") {
    return undefined as T;
  }

  if (headersLookEmpty) {
    // Non-empty bytes under headers that say "no JSON body" (e.g. no
    // Content-Type at all) — nothing in this codebase does this today, but
    // be lenient rather than throw a confusing SyntaxError on stray bytes
    // that were never meant to be parsed as JSON.
    return undefined as T;
  }

  return JSON.parse(text) as T;
}
