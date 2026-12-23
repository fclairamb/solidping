import { DASH_BASE } from "./base-path";
import { setLastAuthMethod } from "./last-auth-method";
import { isMonitorReturnTo } from "./pending-check";

/**
 * Resolves where a just-authenticated user should land.
 *
 * Every post-login success path — the silent single-org redirect
 * (`orgRedirect`), the password/passkey/2FA `default` case, the multi-org
 * picker, and the already-authenticated effect — funnels through
 * {@link resolveDestination} so a deep link captured as `returnTo` on the way
 * *into* /login is honored on the way *out*, instead of dumping the user on
 * the org root.
 *
 * A `returnTo` is honored only when it is a safe, same-origin, in-app path
 * (`{basepath}/orgs/…`, never an absolute or protocol-relative URL) AND its
 * org segment matches the org the session actually resolved to. On any
 * mismatch or unsafe value it falls back to that org's root — we never send a
 * user to an org they did not log into, and never follow an open redirect.
 *
 * Two additional shapes are honored, both org-agnostic by construction:
 *
 * - the embedded MCP OAuth authorization endpoint (`/api/v1/oauth/authorize?…`,
 *   see {@link isOAuthAuthorizeReturnTo}). The server bounces session-less
 *   /authorize requests through /login with that relative path as returnTo;
 *   honoring it resumes the MCP consent flow.
 * - the device-authorization verification page (`{basepath}/device?user_code=…`,
 *   see {@link isDeviceVerificationReturnTo}). That route is deliberately
 *   org-less — it is the short URL the CLI prints and a human retypes — and it
 *   resolves the org from the session AFTER login. Applying the org-match rule
 *   to it would drop the returnTo for every user whose org is not literally
 *   the slug the logged-out visitor happened to be bounced through, losing the
 *   pre-filled one-time code and breaking the approve-from-your-phone flow
 *   that the device grant exists for (spec 2026-08-08-02).
 * - the invitation page (`{basepath}/invite/<token>`, see
 *   {@link isInviteReturnTo}). An existing account signs in to accept an
 *   invitation into an org it is not a member of yet (spec 2026-10-16-06).
 */
export type LoginDestination =
  | { href: string }
  | { to: "/orgs/$org"; params: { org: string } };

/**
 * Picks the post-login destination for `resolvedOrg`.
 *
 * @param resolvedOrg the org slug the session actually resolved to
 * @param returnTo    the captured deep link (may include the app base path)
 * @param basepath    the app base path (`import.meta.env.VITE_BASE_URL || ""`)
 */
export function resolveDestination(
  resolvedOrg: string,
  returnTo: string | undefined | null,
  basepath: string,
): LoginDestination {
  // MCP OAuth consent bounce: the embedded authorization server
  // (server/internal/oauth/authorize.go redirectToLogin) sends a session-less
  // /authorize request here with a relative returnTo pointing back at itself.
  // Honor it without the org-match rule — the authorize endpoint derives the
  // org from the session claims, and the consent screen displays it.
  if (isOAuthAuthorizeReturnTo(returnTo)) {
    return { href: returnTo };
  }
  // Device-authorization consent bounce: the org-less /device route sends a
  // logged-out visitor to /login with itself as returnTo, then resolves the
  // org from the restored session. Honoring it without the org-match rule is
  // what keeps the one-time code pre-filled across the login.
  if (isDeviceVerificationReturnTo(returnTo, basepath)) {
    return { href: returnTo };
  }
  // The link shown by a small device (an ESP32 board): org-less too.
  if (isAgentApprovalReturnTo(returnTo, basepath)) {
    return { href: returnTo };
  }
  // Invitation bounce (spec 2026-10-16-06): an invitation for an existing
  // account is accepted only signed in as that account, so the org-less
  // /invite/$token page sends the visitor to /login with itself as returnTo.
  // The invited org is one the user is not a member of yet, so the org-match
  // rule would always drop it.
  if (isInviteReturnTo(returnTo, basepath)) {
    return { href: returnTo };
  }
  // "Monitor this" deep link (spec 2026-10-14-03): org-less, so the org-match
  // rule below would drop it. The /monitor route re-filters its own query.
  if (isMonitorReturnTo(returnTo, basepath)) {
    return { href: returnTo };
  }
  if (
    returnTo &&
    isSafeReturnTo(returnTo, basepath) &&
    returnToOrg(returnTo, basepath) === resolvedOrg
  ) {
    return { href: returnTo };
  }
  return { to: "/orgs/$org", params: { org: resolvedOrg } };
}

/** The embedded MCP OAuth authorization endpoint (relative, path-anchored). */
const OAUTH_AUTHORIZE_PATH = "/api/v1/oauth/authorize";

/**
 * True when `returnTo` is the embedded OAuth authorization endpoint — exactly
 * `/api/v1/oauth/authorize`, optionally with a query string. Path-anchored, so
 * it can never carry a scheme (`https:`) or a protocol-relative (`//host`)
 * form: navigating to it is same-origin by construction, no open-redirect
 * risk. Anything else (subpaths, absolute URLs, lookalikes) is rejected.
 */
export function isOAuthAuthorizeReturnTo(
  returnTo: string | undefined | null,
): returnTo is string {
  if (!returnTo) return false;
  return (
    returnTo === OAUTH_AUTHORIZE_PATH ||
    returnTo.startsWith(`${OAUTH_AUTHORIZE_PATH}?`)
  );
}

/** The org-less device-authorization verification route. */
const DEVICE_VERIFICATION_PATH = "/device";

/**
 * True when `returnTo` is exactly the device verification page under the app
 * base path, optionally with a query string (`?user_code=…`).
 *
 * Path-anchored on `{basepath}/device`, so — like
 * {@link isOAuthAuthorizeReturnTo} — it can never carry a scheme (`https:`) or
 * a protocol-relative (`//host`) form: navigating to it is same-origin by
 * construction. Subpaths and lookalikes (`/deviceX`, `/device/extra`) are
 * rejected.
 */
export function isDeviceVerificationReturnTo(
  returnTo: string | undefined | null,
  basepath: string,
): returnTo is string {
  if (!returnTo) return false;
  const path = `${basepath}${DEVICE_VERIFICATION_PATH}`;
  return returnTo === path || returnTo.startsWith(`${path}?`);
}

/**
 * Builds the returnTo the org-less /device route hands to /login: the device
 * page itself, carrying the one-time code so it survives the round trip.
 */
export function deviceVerificationReturnTo(
  basepath: string,
  userCode: string | undefined,
): string {
  const path = `${basepath}${DEVICE_VERIFICATION_PATH}`;
  return userCode
    ? `${path}?user_code=${encodeURIComponent(userCode)}`
    : path;
}

/**
 * The org-less page that approves a small device (an ESP32 board) by its code.
 * The firmware builds `{server}/d/agent?code=…`: never change its shape.
 */
const AGENT_APPROVAL_PATH = "/agent";

/** True when `returnTo` is exactly the agent approval page, query allowed. */
export function isAgentApprovalReturnTo(
  returnTo: string | undefined | null,
  basepath: string,
): returnTo is string {
  if (!returnTo) return false;
  const path = `${basepath}${AGENT_APPROVAL_PATH}`;
  return returnTo === path || returnTo.startsWith(`${path}?`);
}

/** The returnTo the org-less /agent route hands to /login: itself, with its code. */
export function agentApprovalReturnTo(basepath: string, code: string | undefined): string {
  const path = `${basepath}${AGENT_APPROVAL_PATH}`;
  return code ? `${path}?code=${encodeURIComponent(code)}` : path;
}

/**
 * The pending flow an org-less session resumes once it has created its first
 * org, or undefined when there is none to resume.
 *
 * A brand-new account sent to /login by an MCP client (or by the CLI's device
 * flow) has no org yet, so it lands on /no-org instead of the consent screen.
 * Both flows are org-agnostic by construction (see {@link resolveDestination})
 * and resume as soon as the session is scoped to an org, so /no-org carries
 * them through org creation. Two shapes are kept:
 *
 * - the flow itself: the OAuth authorize request, the device page or the
 *   agent approval page;
 * - the login page wrapping it (`{basepath}/orgs/<org>/login?returnTo=<authorize>`),
 *   which is what a federated login hands back (see {@link buildOAuthLoginUrl}).
 *   The inner value is returned, so it goes through the same guards.
 *
 * Anything else, an in-app deep link included, returns undefined: it named an
 * org the user is not a member of, and the new org's root is the right landing.
 */
export function orgCreationReturnTo(
  returnTo: unknown,
  basepath: string,
): string | undefined {
  if (typeof returnTo !== "string" || !returnTo) return undefined;
  // A plain boolean: the type guards would narrow `returnTo` to never below.
  const resumable: boolean =
    isOAuthAuthorizeReturnTo(returnTo) ||
    isDeviceVerificationReturnTo(returnTo, basepath) ||
    isAgentApprovalReturnTo(returnTo, basepath);
  if (resumable) return returnTo;
  if (!isSafeReturnTo(returnTo, basepath)) return undefined;

  const [path, query = ""] = returnTo.split("#")[0].split("?", 2);
  if (!/^\/orgs\/[^/]+\/login$/.test(path.slice(basepath.length))) return undefined;
  const inner = new URLSearchParams(query).get("returnTo");
  return isOAuthAuthorizeReturnTo(inner) ? inner : undefined;
}

/** The org-less invitation page prefix. */
const INVITE_PATH = "/invite/";

/**
 * True when `returnTo` is exactly one invitation page under the app base path:
 * `{basepath}/invite/<one segment>`, with no query string, no fragment and no
 * extra path. Path-anchored like {@link isDeviceVerificationReturnTo}, so it
 * can never carry a scheme or a protocol-relative (`//host`) form.
 */
export function isInviteReturnTo(
  returnTo: string | undefined | null,
  basepath: string,
): returnTo is string {
  if (!returnTo) return false;
  const prefix = `${basepath}${INVITE_PATH}`;
  if (!returnTo.startsWith(prefix)) return false;
  const token = returnTo.slice(prefix.length);
  return /^[A-Za-z0-9_-]+$/.test(token);
}

/**
 * A short, informational notice the login page shows on arrival. Only the
 * listed values are honoured: the notice text is ours, never the URL's.
 */
export type LoginNotice = "invite_login_required";

/** Parses the `notice` search param of the login routes. */
export function parseLoginNotice(raw: unknown): LoginNotice | undefined {
  return raw === "invite_login_required" ? raw : undefined;
}

/** Builds the returnTo the invitation page hands to /login: the page itself. */
export function inviteReturnTo(basepath: string, token: string): string {
  return `${basepath}${INVITE_PATH}${encodeURIComponent(token)}`;
}

/**
 * Query params a failed provider callback appends to the SPA URL
 * (server/internal/handlers/auth/*.go redirectWithError).
 */
const OAUTH_ERROR_PARAMS = ["error", "error_description"];

/**
 * Strips `error` / `error_description` from a relative in-app path.
 *
 * A failed OAuth callback lands the browser on `…?error=…&error_description=…`;
 * that URL is then captured as `returnTo` by the 401 bounce and handed straight
 * back to `/api/v1/auth/{provider}/login?redirect_uri=…`. Without this, every
 * retry nests the previous attempt's error params one URL-encoding deeper —
 * the compounding `redirect_uri` seen in the 2026-08-24 Discord HAR.
 *
 * Everything else survives untouched: other query params keep their order and
 * repeated values, the hash is preserved, and a query string left empty loses
 * its `?` rather than becoming a bare trailing one. Operates on the string
 * directly (never `new URL(...)`) so a relative path stays relative and no
 * origin is ever invented for it.
 */
export function stripOAuthErrorParams(path: string): string {
  const hashAt = path.indexOf("#");
  const hash = hashAt === -1 ? "" : path.slice(hashAt);
  const withoutHash = hashAt === -1 ? path : path.slice(0, hashAt);

  const queryAt = withoutHash.indexOf("?");
  if (queryAt === -1) return path;

  const pathname = withoutHash.slice(0, queryAt);
  const params = new URLSearchParams(withoutHash.slice(queryAt + 1));
  for (const name of OAUTH_ERROR_PARAMS) params.delete(name);

  const query = params.toString();
  return `${pathname}${query ? `?${query}` : ""}${hash}`;
}

/**
 * The OAuth error carried inside `returnTo`, or undefined.
 *
 * A refused provider sign-in sends the browser to the post-login destination
 * with `?error=…&error_description=…`. That destination usually needs a
 * session, so the route guard bounces to the login page with the whole URL,
 * error included, nested in `returnTo`: the login page must read it there,
 * or the visitor never sees why the sign-in failed.
 */
export function oauthErrorFromReturnTo(returnTo: string | undefined): string | undefined {
  const params = returnToParams(returnTo);

  return params?.get("error_description") || params?.get("error") || undefined;
}

/** The code of the error {@link oauthErrorFromReturnTo} describes, or undefined. */
export function oauthErrorCodeFromReturnTo(returnTo: string | undefined): string | undefined {
  return returnToParams(returnTo)?.get("error") || undefined;
}

function returnToParams(returnTo: string | undefined): URLSearchParams | undefined {
  if (!returnTo) return undefined;

  const withoutHash = returnTo.split("#", 1)[0];
  const queryAt = withoutHash.indexOf("?");

  return queryAt === -1 ? undefined : new URLSearchParams(withoutHash.slice(queryAt + 1));
}

/**
 * True when `returnTo` is a same-origin relative path pointing at an in-app
 * org route under the app base path. Rejects absolute URLs (`https://…`),
 * protocol-relative (`//host`) and backslash-obfuscated (`/\host`) forms so
 * the value can never drive an open redirect. ASCII control characters are
 * refused too: the browser strips tabs and newlines before it parses a URL,
 * so `/<tab>/host` would otherwise leave for `//host`.
 */
export function isSafeReturnTo(returnTo: string, basepath: string): boolean {
  // eslint-disable-next-line no-control-regex -- matching them is the point.
  if (/[\u0000-\u001f\u007f]/.test(returnTo)) return false;
  // Protocol-relative ("//evil.com") or backslash-obfuscated ("/\evil.com").
  if (returnTo.startsWith("//") || returnTo.startsWith("/\\")) return false;
  // Absolute URL carrying a scheme ("https:", "javascript:", "data:"…).
  if (/^[a-z][a-z\d+.-]*:/i.test(returnTo)) return false;
  // Must be an in-app org path under the app base path.
  return returnTo.startsWith(`${basepath}/orgs/`);
}

/**
 * Extracts the org slug from the `/orgs/{slug}/…` segment of a `returnTo`
 * path (query/hash stripped, base path removed). Returns null when absent.
 */
export function returnToOrg(returnTo: string, basepath: string): string | null {
  const pathOnly = returnTo.split(/[?#]/)[0];
  const rest = pathOnly.startsWith(basepath)
    ? pathOnly.slice(basepath.length)
    : pathOnly;
  const match = rest.match(/^\/orgs\/([^/]+)/);
  return match ? match[1] : null;
}

/**
 * Builds the full-page URL that starts a third-party sign-in for `providerType`.
 *
 * This is the single place that knows the provider redirect shape. It is
 * called by BOTH auth surfaces — the login page's promoted "last used" slot
 * and the shared `OAuthProviderButtons` grid rendered on /login and /register
 * (spec 2026-09-09-02) — because a second hand-rolled copy would drift from
 * the two non-obvious branches below.
 *
 * Deliberately pure: it computes a URL and nothing else. Recording the intent
 * (`setLastAuthMethod`) and performing the navigation stay with the callers,
 * which is what makes the three branches unit-testable without a DOM.
 *
 * Three cases, in order:
 *
 * 1. `returnTo` is the embedded MCP OAuth authorize endpoint. The provider
 *    callback hands the session to the SPA's /auth/complete route (a
 *    single-use code, spec 2026-09-25-12), which then lands on this
 *    `redirect_uri`. We make that the login page with `returnTo` preserved,
 *    so its already-authenticated effect refreshes the `access_token` cookie
 *    before resuming the consent flow on /api/v1/oauth/authorize.
 * 2. Any other `returnTo`: passed through {@link stripOAuthErrorParams}. A
 *    previous failed attempt leaves `error`/`error_description` on the URL and
 *    the 401 bounce captures them into `returnTo`; without the strip, each
 *    retry nests the last failure one URL-encoding deeper (spec 2026-08-25-01).
 * 3. No `returnTo` (the register page never has one): the org root.
 */
export function buildOAuthLoginUrl({
  org,
  providerType,
  returnTo,
}: {
  org: string;
  providerType: string;
  returnTo?: string | null;
}): string {
  const redirectURI = isOAuthAuthorizeReturnTo(returnTo)
    ? `${DASH_BASE}/orgs/${org}/login?returnTo=${encodeURIComponent(returnTo)}`
    : stripOAuthErrorParams(returnTo || `${DASH_BASE}/orgs/${org}`);

  return `/api/v1/auth/${providerType}/login?org=${encodeURIComponent(org)}&redirect_uri=${encodeURIComponent(redirectURI)}`;
}

/**
 * Records the intent and sends the browser off to `providerType`'s sign-in.
 *
 * The two halves belong together: OAuth navigates away from the app, so
 * there is no "on success" moment left in which to remember what the visitor
 * chose — the write has to happen immediately before the redirect, on every
 * surface that offers a provider button (the /login promoted slot, and the
 * shared grid on /login and /register).
 *
 * It lives at module scope rather than inside those components on purpose:
 * assigning `window.location.href` from a component body trips
 * react-hooks/immutability, and this genuinely is not React state — it is a
 * full-page navigation out of the SPA.
 */
export function startOAuthLogin(params: {
  org: string;
  providerType: string;
  returnTo?: string | null;
}): void {
  setLastAuthMethod(`oauth:${params.providerType}`);
  window.location.href = buildOAuthLoginUrl(params);
}
