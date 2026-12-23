import {
  createContext,
  useContext,
  useState,
  useEffect,
  useCallback,
  useRef,
  type ReactNode,
} from "react";
import { useQueryClient } from "@tanstack/react-query";
import {
  ApiError,
  NetworkError,
  apiFetch,
  setSession,
  clearToken,
  getToken,
  getRefreshToken,
  getExpiresAt,
  getExpiresInSeconds,
  redirectToPasswordChange,
  redirectToTwoFactorEnrollment,
  TWO_FACTOR_ENROLL_REQUIRED,
  TWO_FACTOR_STEP_UP,
  setLoggingOut,
} from "@/api/client";
import { refreshAccessToken, refreshWithOutcome, shouldRefreshNow } from "@/lib/token-refresh";
import { identifyAnalytics, resetAnalytics } from "@/lib/analytics";
import { disconnectAllLiveSockets } from "@/contexts/LiveEventsContext";
import { persistSessionOrg, SESSION_ORG_KEY } from "@/lib/session-org";
import { exitImpersonation, getImpersonation, isImpersonationExpired } from "@/lib/impersonation";
import i18n from "@/i18n";
import { clearRequestedLanguage, requestedLanguage } from "@/lib/language-query";
import { browserTimezone, supportedLanguage, type LanguageCode } from "@/lib/languages";
import {
  planPreferencesSync,
  preferencesSyncMode,
  type PreferencesPatch,
  type UserPreferences,
} from "@/lib/preferences-sync";

interface User {
  // Pseudonymous user UUID. Used for the analytics distinct id; never shown.
  uid: string;
  email: string;
  // Optional name accepted at sign-in instead of the email (issue #1751).
  username?: string;
  name?: string;
  avatarUrl?: string;
  roles: string[];
  // isAdmin means "at least admin" — an owner outranks an admin and must pass
  // every admin gate (spec 2026-08-08-11).
  isAdmin: boolean;
  isOwner: boolean;
  isSuperAdmin: boolean;
  // isDemo marks the shared public live demo session (spec 2026-09-06-02).
  // Everything this session can see is shared with every other visitor, and
  // anything it creates is deleted within the hour — so the UI says so, and
  // hides the actions the server's write guard would refuse anyway.
  isDemo: boolean;
  // mustChangeEmail is true while the forced first-login screen should also
  // ask for a real email: the account still signs in with the default admin
  // address (spec 2026-10-13-02).
  mustChangeEmail?: boolean;
  // Set only when this session is a super admin viewing the dashboard as this
  // user (spec 2026-09-29-03), as reported by /auth/me. Drives the
  // non-dismissible "viewing as" banner.
  impersonation?: ImpersonationInfo | null;
  // The session reaches nothing but the password rotation screen until the
  // password is changed: every write answers 403, so nothing is synced to it.
  mustChangePassword: boolean;
  // The language and timezone the server writes this user's emails in (spec
  // 2026-10-21-01). undefined when the response carried none (an older
  // server); {} when nothing is saved yet.
  preferences?: UserPreferences;
}

export interface ImpersonationInfo {
  impersonatorUid: string;
  impersonatorEmail?: string;
  expiresAt?: string;
}

export interface OrganizationSummary {
  slug: string;
  name?: string;
  // Absolute http(s) URL, or a relative /pub/assets/<uid> path for an
  // uploaded logo. null when the org has none — render the default mark.
  logoUrl?: string | null;
  role: string;
}

// The organization the session is scoped to, as every login-shaped response
// and /auth/me carry it. Unlike `organizations` (the caller's memberships), it
// is present for a super admin working in an org they don't belong to.
export interface SessionOrganization {
  uid: string;
  slug: string;
  name?: string;
  logoUrl?: string | null;
}

export interface LoginResult {
  loginAction: string;
  organizations: OrganizationSummary[];
  resolvedOrg?: string;
  // 2FA challenge — when set, the login *did not* succeed; the caller
  // must collect a TOTP code (or recovery code) and call verify2FA /
  // useRecoveryCode with the temp token to complete the sign-in.
  requires2FA?: boolean;
  tempToken?: string;
  // Set when the session was stored but the account must rotate its password
  // first: applyLoginResponse already sent the browser to that screen, so the
  // caller must not navigate anywhere else.
  mustChangePassword?: boolean;
  // Set when the session was stored but the org requires a second factor the
  // account does not have, or the passkey this session did not prove:
  // applyLoginResponse already sent the browser to the security page, so the
  // caller must not navigate anywhere else.
  twoFactorEnrollmentRequired?: boolean;
}

// RenamedOrgSession is the session half of the PATCH /orgs/:org response.
export interface RenamedOrgSession {
  slug: string;
  // The slug the org had before the rename: its cached queries are cancelled
  // and dropped, and its switcher entry is renamed in place.
  previousSlug?: string;
  accessToken: string;
  refreshToken?: string;
  expiresIn?: number;
}

// DeletedOrgSession is the login-shaped payload DELETE /orgs/:org answers with.
// Every field is optional on purpose: the org-less variant (the caller has no
// organization left) carries no `organization` and no `refreshToken` at all,
// and the server may answer an empty object when it could not mint anything.
export interface DeletedOrgSession {
  accessToken?: string;
  refreshToken?: string;
  expiresIn?: number;
  user?: {
    uid: string;
    email: string;
    username?: string;
    name?: string;
    avatarUrl?: string;
    role: string;
    // See AuthResponse.user.demo.
    demo?: boolean;
    // See AuthResponse.user.mustChangeEmail.
    mustChangeEmail?: boolean;
    // See User.preferences.
    preferences?: UserPreferences;
    // See SessionUser.twoFactorEnrollmentRequired.
    twoFactorEnrollmentRequired?: boolean;
    // See SessionUser.twoFactorStepUpRequired.
    twoFactorStepUpRequired?: boolean;
  };
  organization?: SessionOrganization;
  organizations?: OrganizationSummary[];
  loginAction?: string;
}

interface AuthContextType {
  user: User | null;
  org: string | null;
  organizations: OrganizationSummary[];
  // The org the session is scoped to (see SessionOrganization). Use
  // useOrganizationIdentity to read an org's name and logo.
  sessionOrganization: SessionOrganization | null;
  isAuthenticated: boolean;
  isLoading: boolean;
  login: (org: string, email: string, password: string) => Promise<LoginResult>;
  loginWithOAuth: (
    accessToken: string,
    orgSlug: string,
    refreshToken?: string,
    expiresIn?: number
  ) => Promise<void>;
  acceptInviteSession: (response: AuthResponse) => void;
  logout: () => Promise<void>;
  switchOrg: (orgSlug: string) => Promise<void>;
  // Adopts the session PATCH /orgs/:org hands back after an owner renames the
  // organization. The current access token is scoped to the OLD slug and would
  // 403 against the new one, so the tokens must be swapped in before the app
  // navigates to the new URL — this is switchOrg's problem without the
  // round-trip, since the server already minted the session.
  //
  // `navigateToRenamedOrg` runs while the swap still counts as an org switch in
  // flight (isSwitchOrgInFlight): until the URL carries the new slug, OrgLayout
  // must not react to auth.org disagreeing with it (solidping-business#81).
  adoptRenamedOrgSession: (
    session: RenamedOrgSession,
    navigateToRenamedOrg?: () => Promise<void>,
  ) => Promise<void>;
  // Adopts the session DELETE /orgs/:org hands back after an owner deletes the
  // organization. The org the current token names no longer exists, so without
  // this the user would be logged out by their own maintenance action (issue
  // #206). Returns the slug the session landed on, or null for an org-less
  // session (the caller belongs to no organization any more) — the caller uses
  // it to decide between the next org's dashboard and /no-org.
  adoptOrgDeletionSession: (session: DeletedOrgSession) => string | null;
  refreshUser: () => Promise<void>;
  // Completes a 2FA login from a temp token + a TOTP / recovery code.
  // Both call paths return the same shape as a normal login result so
  // callers route on loginAction identically.
  verify2FA: (tempToken: string, code: string) => Promise<LoginResult>;
  useRecoveryCode: (tempToken: string, code: string) => Promise<LoginResult>;
  // Hands an already-issued passkey login response back to the auth
  // context so user/org/token state lands in the same place as a
  // password login.
  applyLoginResponse: (response: AuthResponse) => Promise<LoginResult>;
  // Switches the dashboard language. Signed in, it is also saved as the
  // user's language, the one their emails are written in; signed out (or in a
  // session that cannot write it) it stays in this browser. Rejects when the
  // save fails; the dashboard language has changed by then.
  changeLanguage: (code: LanguageCode) => Promise<void>;
  /**
   * Saves preference fields that only the dashboard reads (the availability
   * window). Applied to the user at once; written to the server only when the
   * session may write its own preferences, so a demo or impersonating session
   * keeps the choice for this page load without touching the account.
   */
  updatePreferences: (patch: PreferencesPatch) => Promise<void>;
}

const AuthContext = createContext<AuthContextType | null>(null);

// Module-level (not React state) flag tracking whether a switchOrg() call is
// currently in flight. AuthProvider is mounted once app-wide, so a plain
// variable is enough — it doesn't need to be reactive, only readable at the
// moment OrgLayout's auto-switch-org guard effect (routes/orgs/$org.tsx)
// decides whether to fire its own switchOrg() call.
//
// Why this exists: a switcher UI (AppSidebar, CommandMenu, the organizations
// page) calls `await switchOrg(slug); navigate(...)`. switchOrg's internal
// `await apiFetch("/auth/me")` (line ~498) yields to the event loop *after*
// already updating `org` state — which lets OrgLayout, still mounted on the
// OLD url (navigate() hasn't run yet), re-render and see auth.org !== the
// still-old URL param. Its guard then fires ITS OWN switchOrg() call for the
// stale URL org, reverting the session mid-flight — a real, reproducible
// race (not a test flake): three switch-org requests ping-pong and the
// session can settle on the wrong org depending on which network call
// resolves last. Skipping the guard while an explicit switch is already in
// flight removes the conflicting call; the guard re-evaluates safely once
// the explicit switch finishes and the caller's navigate() catches the URL
// up to the (now-authoritative) org state.
let switchOrgInFlight = false;

/** Whether a switchOrg() call is currently in flight. See the flag's doc
 * comment above for why OrgLayout's auto-switch-org guard checks this. */
export function isSwitchOrgInFlight(): boolean {
  return switchOrgInFlight;
}

interface AuthResponse {
  accessToken: string;
  // Present on every login-shaped response (password, 2FA, passkey,
  // accept-invite, switch-org) — captured alongside the access token so the
  // client can silently refresh instead of hard-logging-out on expiry.
  refreshToken?: string;
  expiresIn?: number;
  user: {
    uid: string;
    email: string;
    username?: string;
    name?: string;
    avatarUrl?: string;
    role: string;
    // Present (and true) only while the account must rotate its password.
    // The session handed over IS valid — it simply reaches nothing but the
    // rotation endpoint — so this is what routes the user to the
    // "set a new password" screen instead of letting them walk into a wall of
    // 403s on the dashboard's first data fetch.
    mustChangePassword?: boolean;
    // Present (and true) only for the shared public-demo account. It rides on
    // every login-shaped response and on /auth/me so the dashboard shows the
    // demo banner and hides what the write guard refuses PROACTIVELY, instead
    // of discovering the state by tripping a 403.
    demo?: boolean;
    // Present (and true) only while mustChangePassword is set AND the account
    // still signs in with the default admin address (spec 2026-10-13-02).
    mustChangeEmail?: boolean;
    // See User.preferences.
    preferences?: UserPreferences;
    // See SessionUser.twoFactorEnrollmentRequired.
    twoFactorEnrollmentRequired?: boolean;
    // See SessionUser.twoFactorStepUpRequired.
    twoFactorStepUpRequired?: boolean;
  };
  organization?: SessionOrganization;
  organizations?: OrganizationSummary[];
  loginAction?: string;
  // The password-login path may return a 2FA challenge instead of
  // tokens. When requires2Fa is true, accessToken is empty and the
  // caller must complete the flow with verify2FA / useRecoveryCode.
  requires2Fa?: boolean;
  tempToken?: string;
}

interface MeResponse {
  user: {
    uid: string;
    email: string;
    username?: string;
    name?: string;
    avatarUrl?: string;
    role: string;
    // See AuthResponse.user.mustChangePassword. /auth/me is deliberately one
    // of the three endpoints a flagged session can still reach, precisely so a
    // cold page load with a stored token can learn its own state here rather
    // than by failing somewhere less legible.
    mustChangePassword?: boolean;
    // See AuthResponse.user.demo. /auth/me is how a cold page load with a
    // stored token learns it is a demo session, so the banner survives a
    // refresh instead of only appearing right after the login call.
    demo?: boolean;
    // See AuthResponse.user.mustChangeEmail.
    mustChangeEmail?: boolean;
    // See User.preferences.
    preferences?: UserPreferences;
    // See SessionUser.twoFactorEnrollmentRequired.
    twoFactorEnrollmentRequired?: boolean;
    // See SessionUser.twoFactorStepUpRequired.
    twoFactorStepUpRequired?: boolean;
  };
  // Optional — a zero-org session (a user who belongs to no organization yet)
  // gets a 200 from /auth/me with no organization. Mirrors the sibling
  // AuthResponse.organization above, which is already optional.
  organization?: SessionOrganization;
  organizations: OrganizationSummary[];
  // Present only for a super-admin impersonation token (spec 2026-09-29-03).
  impersonation?: ImpersonationInfo;
}

const ORG_KEY = SESSION_ORG_KEY;

function getStoredOrg(): string | null {
  return localStorage.getItem(ORG_KEY);
}

function setStoredOrg(org: string): void {
  localStorage.setItem(ORG_KEY, org);
}

function clearStoredOrg(): void {
  localStorage.removeItem(ORG_KEY);
}

// The user shape every login-shaped response, /auth/me and the org-deletion
// session carry.
interface SessionUser {
  uid: string;
  email: string;
  username?: string;
  name?: string;
  avatarUrl?: string;
  role: string;
  mustChangePassword?: boolean;
  demo?: boolean;
  mustChangeEmail?: boolean;
  preferences?: UserPreferences;
  // The org of this session requires two-factor authentication and the
  // account has none yet (spec 2026-12-13-10).
  twoFactorEnrollmentRequired?: boolean;
  // The org of this session requires two-factor authentication, the account's
  // only second factor is a passkey, and the session was opened without it
  // (spec 2026-12-20-02).
  twoFactorStepUpRequired?: boolean;
}

// Delays before retrying /auth/me on a cold page load. A returning visitor's
// first request is the one that meets a waking network or a restarting pod,
// and giving up on it would send a still-valid session to the login page.
const ME_RETRY_DELAYS_MS = [1000, 3000];

/** GET /auth/me, retried on a transient failure (no network, 5xx, or a
 * refresh that could not reach a verdict). A 401/403 is a verdict and is
 * thrown at once. */
async function fetchMeWithRetry(): Promise<MeResponse> {
  for (let attempt = 0; ; attempt++) {
    try {
      return await apiFetch<MeResponse>(`/api/v1/auth/me`, { suppress401Redirect: true });
    } catch (e) {
      const transient = e instanceof NetworkError || (e instanceof ApiError && (e.status ?? 0) >= 500);
      if (!transient || attempt >= ME_RETRY_DELAYS_MS.length) {
        throw e;
      }
      await new Promise((resolve) => setTimeout(resolve, ME_RETRY_DELAYS_MS[attempt]));
    }
  }
}

function toUser(user: SessionUser, impersonation?: ImpersonationInfo | null): User {
  return {
    uid: user.uid,
    email: user.email,
    username: user.username,
    name: user.name,
    avatarUrl: user.avatarUrl,
    roles: [user.role],
    isAdmin: user.role === "owner" || user.role === "admin" || user.role === "superadmin",
    isOwner: user.role === "owner" || user.role === "superadmin",
    isSuperAdmin: user.role === "superadmin",
    isDemo: Boolean(user.demo),
    mustChangeEmail: Boolean(user.mustChangeEmail),
    impersonation,
    mustChangePassword: Boolean(user.mustChangePassword),
    preferences: user.preferences,
  };
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient();
  const [user, setUser] = useState<User | null>(null);
  const [org, setOrg] = useState<string | null>(getStoredOrg());
  // Organization UUID, tracked alongside the slug purely so product analytics
  // can build the same pseudonymous distinct id as the backend. Never
  // persisted, never rendered.
  const [sessionOrganization, setSessionOrganization] = useState<SessionOrganization | null>(null);
  const orgUid = sessionOrganization?.uid ?? null;
  const [organizations, setOrganizations] = useState<OrganizationSummary[]>([]);
  const [isLoading, setIsLoading] = useState(true);

  // Identify the analytics session whenever the resolved org/user pair
  // changes (login, session restore, org switch). Pseudonymous UUIDs only —
  // no email, no slug — and a pure no-op unless PostHog is configured.
  useEffect(() => {
    if (user?.uid) {
      identifyAnalytics(orgUid, user.uid);
    }
  }, [orgUid, user?.uid]);

  // Writes preference fields and records the server's answer on the user, so
  // the sync effect below sees them as saved and does not write them again.
  const savePreferences = useCallback(async (uid: string, patch: PreferencesPatch) => {
    const data = await apiFetch<MeResponse>(`/api/v1/auth/me`, {
      method: "PATCH",
      body: JSON.stringify({ preferences: patch }),
    });
    setUser((prev) =>
      prev && prev.uid === uid
        ? { ...prev, preferences: data.user?.preferences ?? { ...prev.preferences, ...patch } }
        : prev,
    );
  }, []);

  // Keeps the language and timezone the server writes emails in matched with
  // this browser (spec 2026-10-21-01, decision 5): a saved language switches
  // the dashboard to it, a missing one is saved from the dashboard's, and the
  // timezone follows the browser. planPreferencesSync holds the rules.
  const sentPreferencePatches = useRef(new Set<string>());
  const uid = user?.uid;
  const hasPreferences = user?.preferences !== undefined;
  const savedLocale = user?.preferences?.locale;
  const savedTimezone = user?.preferences?.timezone;
  const isDemo = user?.isDemo ?? false;
  const impersonating = Boolean(user?.impersonation);
  const mustChangePassword = user?.mustChangePassword ?? false;
  useEffect(() => {
    if (!uid) {
      return;
    }
    const plan = planPreferencesSync({
      server: hasPreferences ? { locale: savedLocale, timezone: savedTimezone } : undefined,
      uiLanguage: i18n.resolvedLanguage,
      requestedLanguage: requestedLanguage(),
      browserTimezone: browserTimezone(),
      mode: preferencesSyncMode({
        isDemo,
        impersonating: impersonating || getImpersonation() !== null,
        mustChangePassword,
      }),
    });
    if (plan.changeLanguage) {
      i18n.changeLanguage(plan.changeLanguage).catch(() => {
        // Chunk failed to load: keep the current language.
      });
    }
    // Each distinct write goes out once per page load: a refused or failed
    // PATCH (an odd browser zone the server does not know) is not retried in
    // a loop, and a re-render cannot send it twice.
    const pending = (plan.patches ?? []).filter((patch) => {
      const key = JSON.stringify([uid, patch]);
      if (sentPreferencePatches.current.has(key)) {
        return false;
      }
      sentPreferencePatches.current.add(key);
      return true;
    });
    if (pending.length === 0) {
      return;
    }
    // One at a time, in the planned order: a refused timezone leaves the
    // language saved before it.
    void (async () => {
      for (const patch of pending) {
        try {
          await savePreferences(uid, patch);
        } catch {
          // Best effort: the next page load tries again.
        }
      }
    })();
  }, [
    uid,
    hasPreferences,
    savedLocale,
    savedTimezone,
    isDemo,
    impersonating,
    mustChangePassword,
    savePreferences,
  ]);

  const changeLanguage = useCallback(
    async (code: LanguageCode) => {
      clearRequestedLanguage();
      await i18n.changeLanguage(code);
      if (!user || user.preferences === undefined) {
        return;
      }
      const mode = preferencesSyncMode({
        isDemo: user.isDemo,
        impersonating: Boolean(user.impersonation) || getImpersonation() !== null,
        mustChangePassword: user.mustChangePassword,
      });
      if (mode !== "full" || supportedLanguage(user.preferences.locale) === code) {
        return;
      }
      await savePreferences(user.uid, { locale: code });
    },
    [user, savePreferences],
  );

  const updatePreferences = useCallback(
    async (patch: PreferencesPatch) => {
      if (!user) {
        return;
      }
      setUser((prev) =>
        prev && prev.uid === user.uid
          ? { ...prev, preferences: { ...prev.preferences, ...patch } }
          : prev,
      );
      const mode = preferencesSyncMode({
        isDemo: user.isDemo,
        impersonating: Boolean(user.impersonation) || getImpersonation() !== null,
        mustChangePassword: user.mustChangePassword,
      });
      if (mode !== "full" || user.preferences === undefined) {
        return;
      }
      await savePreferences(user.uid, patch);
    },
    [user, savePreferences],
  );

  const validateSession = useCallback(async () => {
    const token = getToken();
    if (!token) {
      setIsLoading(false);
      return;
    }

    // Legacy/partial session: an access token with no expiry metadata (a
    // session predating expires_at tracking, or one of the funnel-audit
    // paths that used to drop it — see api/client.ts setSession) can't be
    // scheduled by the proactive timer (shouldRefreshNow needs both fields)
    // and won't reliably 401 soon on its own. Refresh once, up front, so it
    // either lands on solid footing (full session with a refresh token) or
    // is cleared immediately instead of coasting until a surprise 401 (spec
    // A.4).
    //
    // Only force this when there's actually a refresh token to spend. A
    // zero-org session (a user with no organization) has no refresh token by
    // design, so an unconditional up-front refresh would escalate
    // ("no-refresh-token" → clear + redirect) and log out a perfectly valid
    // session. With no refresh token we let /auth/me below be the arbiter: a
    // 200 (including one with no org) keeps the session, a 401/403 still
    // clears it in the catch. This defers the "give up" decision to real
    // evidence instead of blindly killing a session that /auth/me can still
    // validate — the genuinely-dead case is still cleared, just by /auth/me.
    if (getExpiresAt() === null && getRefreshToken() !== null && !getImpersonation()) {
      const outcome = await refreshWithOutcome();
      if (!outcome.accessToken && outcome.failureReason !== "unavailable") {
        // escalate() inside token-refresh.ts already cleared the session
        // and redirected to login — nothing left to validate.
        setIsLoading(false);
        return;
      }
    }

    try {
      const data = await fetchMeWithRetry();
      // A stored session restored on a cold page load never saw a login
      // response, so this is where such a tab discovers it is confined to the
      // rotation screen.
      if (data.user.mustChangePassword) {
        redirectToPasswordChange();
      } else if (data.user.twoFactorEnrollmentRequired) {
        // Same for an org that requires two-factor authentication: a restored
        // tab goes to the enrolment page rather than into a wall of 403s.
        redirectToTwoFactorEnrollment(data.organization?.slug);
      } else if (data.user.twoFactorStepUpRequired) {
        // A session opened without the member's passkey (spec 2026-12-20-02).
        redirectToTwoFactorEnrollment(data.organization?.slug, undefined, TWO_FACTOR_STEP_UP);
      }
      setUser(toUser(data.user, data.impersonation ?? null));
      // Update org from server response. An org-less token clears it: a slug
      // left over from an earlier session would read as "already scoped to
      // this org" and skip OrgLayout's switch-org (spec 2026-09-25-15).
      setOrg(persistSessionOrg(data.organization));
      setSessionOrganization(data.organization ?? null);
      setOrganizations(data.organizations || []);
    } catch (e) {
      // Only clear auth state on auth-failure responses (401/403). Transient
      // errors — network aborts from navigation, 5xx, etc. — must not wipe a
      // freshly-issued OAuth token, or the next page load redirects to login.
      const isAuthFailure = e instanceof ApiError && (e.status === 401 || e.status === 403);
      if (isAuthFailure) {
        clearToken("auth-me-rejected");
        clearStoredOrg();
        setUser(null);
        setOrg(null);
        setOrganizations([]);
      }
    } finally {
      setIsLoading(false);
    }
  }, []);

  useEffect(() => {
    validateSession();
  }, [validateSession]);

  // Proactive refresh: every 60s, check whether less than 1/3 of the
  // access-token lifetime remains; if so, refresh silently. This is what
  // keeps a merely-idle-in-the-background tab (no 401 to react to yet)
  // from ever reaching expiry in the first place — the reactive 401 path
  // in apiFetch is the fallback for when this timer didn't get there first
  // (tab was fully suspended, laptop asleep, etc.).
  useEffect(() => {
    const interval = setInterval(() => {
      // An impersonation token is never refreshed (spec 2026-09-29-03): it
      // ends, and the tab goes back to the admin's own session.
      const impersonation = getImpersonation();
      if (impersonation) {
        if (isImpersonationExpired(impersonation)) {
          exitImpersonation();
        }
        return;
      }

      if (shouldRefreshNow(getExpiresAt(), getExpiresInSeconds())) {
        void refreshAccessToken();
      }
    }, 60_000);

    return () => clearInterval(interval);
  }, []);

  const applyLoginResponse = async (data: AuthResponse): Promise<LoginResult> => {
    if (data.requires2Fa && data.tempToken) {
      return {
        loginAction: "",
        organizations: [],
        requires2FA: true,
        tempToken: data.tempToken,
      };
    }

    const loginAction = data.loginAction || "";
    const resolvedOrg = data.organization?.slug;

    setSession(data.accessToken, data.refreshToken, data.expiresIn);

    // Forced rotation: store the session (the rotation form needs it as its
    // proof of identity) and go straight to the screen. Every login-shaped
    // response funnels through here — password, 2FA, recovery code, passkey —
    // so no sign-in path can slip past it.
    if (data.user.mustChangePassword) {
      redirectToPasswordChange();
      return { loginAction: "", organizations: [], resolvedOrg, mustChangePassword: true };
    }

    // An org-less session (no membership yet, or a federated login the org
    // refused) clears the stored org rather than keeping the previous
    // session's slug — see persistSessionOrg (spec 2026-09-25-15).
    setOrg(persistSessionOrg(data.organization));
    setSessionOrganization(data.organization ?? null);

    setUser(toUser(data.user));

    // The org signed into requires a second factor this account lacks (spec
    // 2026-12-13-10): the session is stored, the browser goes to enrol.
    // A passkey-only member who signed in another way confirms the passkey
    // there too (spec 2026-12-20-02).
    if (data.user.twoFactorEnrollmentRequired || data.user.twoFactorStepUpRequired) {
      setOrganizations(data.organizations || []);
      redirectToTwoFactorEnrollment(
        resolvedOrg,
        undefined,
        data.user.twoFactorEnrollmentRequired ? TWO_FACTOR_ENROLL_REQUIRED : TWO_FACTOR_STEP_UP,
      );
      return {
        loginAction: "",
        organizations: data.organizations || [],
        resolvedOrg,
        twoFactorEnrollmentRequired: true,
      };
    }

    const orgs = data.organizations || [];
    if (orgs.length > 0) {
      setOrganizations(orgs);
    } else {
      // The payload carried no list, so /auth/me has to fill it in — and that
      // `await` ends React's auto-batch. Everything set above (user, org,
      // isAuthenticated) therefore COMMITS a render before the list arrives,
      // and in that render `organizations` is still the initial [].
      //
      // Consumers that decide where to send a fresh session from that list
      // (pickAccessibleOrg, spec 2026-09-08-01) read the gap as "this user
      // belongs to no organization at all" and bounce to /no-org. `isLoading`
      // is the session's existing "still resolving" signal — the org layout
      // already gates on it — so hold it up across the fetch instead of
      // inventing a second flag. It is raised in the same batch as setUser, so
      // no render ever sees an authenticated session with a half-built org
      // list.
      setIsLoading(true);
      try {
        const meData = await apiFetch<MeResponse>(`/api/v1/auth/me`);
        setOrganizations(meData.organizations || []);
      } catch {
        setOrganizations([]);
      } finally {
        setIsLoading(false);
      }
    }

    return { loginAction, organizations: orgs, resolvedOrg };
  };

  const login = async (orgSlug: string, email: string, password: string): Promise<LoginResult> => {
    const data = await apiFetch<AuthResponse>(
      `/api/v1/auth/login`,
      {
        method: "POST",
        body: JSON.stringify({ org: orgSlug, email, password }),
        skipAuth: true,
      }
    );

    return applyLoginResponse(data);
  };

  // The temp token from the 2FA login challenge travels as a Bearer header —
  // the backend never reads it from the body.
  const verify2FA = async (tempToken: string, code: string): Promise<LoginResult> => {
    const data = await apiFetch<AuthResponse>(`/api/v1/auth/2fa/verify`, {
      method: "POST",
      headers: { Authorization: `Bearer ${tempToken}` },
      body: JSON.stringify({ code }),
      skipAuth: true,
    });
    return applyLoginResponse(data);
  };

  const useRecoveryCode = async (tempToken: string, code: string): Promise<LoginResult> => {
    const data = await apiFetch<AuthResponse>(`/api/v1/auth/2fa/recovery`, {
      method: "POST",
      headers: { Authorization: `Bearer ${tempToken}` },
      body: JSON.stringify({ recoveryCode: code }),
      skipAuth: true,
    });
    return applyLoginResponse(data);
  };

  const acceptInviteSession = (data: AuthResponse) => {
    setSession(data.accessToken, data.refreshToken, data.expiresIn);
    if (data.organization?.slug) {
      setStoredOrg(data.organization.slug);
      setOrg(data.organization.slug);
    }
    setSessionOrganization(data.organization ?? null);
    setUser(toUser(data.user));
    setOrganizations(data.organizations || []);
  };

  const loginWithOAuth = async (
    accessToken: string,
    orgSlug: string,
    refreshToken?: string,
    expiresIn?: number
  ) => {
    setSession(accessToken, refreshToken, expiresIn);
    setStoredOrg(orgSlug);
    setOrg(orgSlug);

    // Fetch user info using the token
    const data = await apiFetch<MeResponse>(
      `/api/v1/auth/me`
    );
    setSessionOrganization(data.organization ?? null);
    setUser(toUser(data.user));
    setOrganizations(data.organizations || []);
  };

  const switchOrg = async (orgSlug: string) => {
    switchOrgInFlight = true;
    try {
      const data = await apiFetch<AuthResponse>(`/api/v1/auth/switch-org`, {
        method: "POST",
        body: JSON.stringify({ org: orgSlug }),
      });
      // switch-org mints a NEW refresh token scoped to the target org — the
      // client must overwrite (not merge/keep) the old one, or a subsequent
      // background refresh would silently flip back to the login-time org.
      setSession(data.accessToken, data.refreshToken, data.expiresIn);
      const resolvedOrg = data.organization?.slug || orgSlug;
      setStoredOrg(resolvedOrg);
      setOrg(resolvedOrg);
      setSessionOrganization(data.organization ?? null);
      setUser(toUser(data.user));
      // Re-fetch organizations from /me (consistent with login)
      try {
        const meData = await apiFetch<MeResponse>(`/api/v1/auth/me`);
        setOrganizations(meData.organizations || []);
      } catch {
        // Fallback: preserve existing list with updated role
        setOrganizations((prev) =>
          prev.map((o) =>
            o.slug === resolvedOrg ? { ...o, role: data.user.role } : o
          )
        );
      }
    } finally {
      switchOrgInFlight = false;
    }
  };

  const adoptRenamedOrgSession = async (
    session: RenamedOrgSession,
    navigateToRenamedOrg?: () => Promise<void>,
  ) => {
    const previousSlug = session.previousSlug;
    const isPreviousOrgQuery = (query: { queryKey: readonly unknown[] }) =>
      previousSlug !== undefined && query.queryKey.includes(previousSlug);

    // From here until the URL carries the new slug, auth.org disagrees with
    // the URL on purpose. OrgLayout's guard used to read that as "switch to
    // the URL's org" and POST switch-org for the old slug, whose 401 sent the
    // owner to login?session_expired=true (solidping-business#81).
    switchOrgInFlight = true;
    try {
      // Nothing addressed to the old slug may settle on top of the new session.
      if (previousSlug) {
        await queryClient.cancelQueries({ predicate: isPreviousOrgQuery });
      }

      // Overwrite (never merge) both tokens: the refresh token was re-minted for
      // the renamed org, and keeping the old one would let a background refresh
      // resurrect a session scoped to a slug that no longer exists. setSession
      // bumps the session epoch, so a refresh or a request still in flight on
      // the old session cannot overwrite or tear down this one.
      setSession(session.accessToken, session.refreshToken, session.expiresIn);
      setStoredOrg(session.slug);
      setOrg(session.slug);
      if (previousSlug) {
        setOrganizations((prev) =>
          prev.map((o) => (o.slug === previousSlug ? { ...o, slug: session.slug } : o)),
        );
      }

      try {
        const data = await apiFetch<MeResponse>(`/api/v1/auth/me`);
        setSessionOrganization(data.organization ?? null);
        setOrganizations(data.organizations || []);
      } catch {
        // The session is adopted and the switcher entry already renamed: a
        // failed /me only leaves the org details stale until the next one.
      }

      await navigateToRenamedOrg?.();
    } finally {
      switchOrgInFlight = false;
    }

    // Only now, off the old slug's routes, drop its cache (same order as the
    // org-deletion flow): every org-scoped key carries the slug.
    if (previousSlug) {
      queryClient.removeQueries({ predicate: isPreviousOrgQuery });
    }
  };

  // Synchronous on purpose: the caller navigates away the moment this returns,
  // and an awaited /auth/me round-trip in between is exactly the window in
  // which a query addressed to the deleted org can escalate to "session
  // expired". Everything needed (user, org, switcher list) is already in the
  // DELETE response.
  const adoptOrgDeletionSession = (session: DeletedOrgSession): string | null => {
    const nextOrg = session.organization?.slug ?? null;

    if (session.accessToken) {
      // Drop the whole previous session first. The refresh token it holds was
      // scoped to the org that was just deleted and is revoked server-side, and
      // setSession does NOT overwrite a stored refresh token when the new
      // session has none (the org-less case) — leaving it in place would make
      // the next proactive refresh spend a dead token and log the user out.
      clearToken("org-deletion-swap");
      setSession(session.accessToken, session.refreshToken, session.expiresIn);
    }

    if (nextOrg) {
      setStoredOrg(nextOrg);
      setOrg(nextOrg);
      setSessionOrganization(session.organization ?? null);
    } else {
      // Nothing may keep pointing at the deleted slug: both routes/login.tsx
      // and redirectToExpiredLogin fall back to the stored org.
      clearStoredOrg();
      setOrg(null);
      setSessionOrganization(null);
    }

    if (session.user) {
      setUser(toUser(session.user));
    }

    // Always overwrite: the list the app was holding still contains the org
    // that just died.
    setOrganizations(session.organizations || []);

    return nextOrg;
  };

  const refreshUser = useCallback(async () => {
    const data = await apiFetch<MeResponse>(`/api/v1/auth/me`);
    setSessionOrganization(data.organization ?? null);
    setUser(toUser(data.user));
    setOrganizations(data.organizations || []);
  }, []);

  const logout = async () => {
    // Signing out of an impersonation is exiting it: the admin's own session
    // is untouched, and the target's sessions are none of this tab's business.
    if (getImpersonation()) {
      exitImpersonation();
      return;
    }

    // setLoggingOut(true) below must always be paired with setLoggingOut(false)
    // in the finally, or a throw from any pre-POST step (cancelQueries,
    // disconnectAllLiveSockets — none expected to throw today, but nothing
    // guarantees that forever) would leave the flag stuck true for the rest
    // of the page's life, silently disabling refresh-and-retry on every later
    // 401. Everything from here through the POST is inside the try for
    // exactly that reason.
    setLoggingOut(true);
    try {
      // Stop everything server-bound BEFORE revoking the session below, not
      // after: the mounted dashboard's React Query queries keep refetching on
      // their intervals for the whole duration of the awaited POST, and the
      // live socket would otherwise try to redial with a token that's about
      // to be dead. Each of those 401s used to call refreshAccessToken(),
      // find no refresh token, and log "token refresh failed:
      // no-refresh-token" — 3 to 4 spurious errors per logout, now also
      // filed to PostHog by spec 2026-09-25-13's console-error autocapture
      // (spec 2026-09-25-14).
      //
      // cancelQueries() cannot abort a fetch that's already left the browser
      // (nothing here wires its AbortSignal through to apiFetch), so a
      // request already in flight can still land a 401 after this — that's
      // what the loggingOut flag suppresses in apiFetch. This stops the
      // *next* refetch tick and drops the cache so nothing here reads stale
      // data after logout.
      await queryClient.cancelQueries();
      queryClient.clear();
      // Close the live socket immediately rather than let it notice on its
      // own: a close-code-triggered reconnect (or the run() loop's own
      // pre-dial check) would otherwise call refreshWithOutcome() directly —
      // a path apiFetch's loggingOut flag doesn't cover — using a refresh
      // token that's about to be revoked server-side.
      disconnectAllLiveSockets();

      await apiFetch(`/api/v1/auth/logout`, {
        method: "POST",
        // This is the one call that must still refresh-and-retry on a 401
        // despite loggingOut being set: it's what revokes the session
        // server-side, and if the access token already expired before the
        // user clicked "Sign out" (idle past its lifetime — a common case,
        // not an edge case), skipping the retry here would mean the POST
        // 401s, is never retried, and the server-side session/refresh token
        // is never revoked — even though the local logout looks successful.
        // Every OTHER request made during logout still gets the suppression.
        allowRefreshDuringLogout: true,
      });
    } catch {
      // Ignore logout errors
    } finally {
      clearToken("logout");
      clearStoredOrg();
      setUser(null);
      setOrg(null);
      setSessionOrganization(null);
      setOrganizations([]);
      // Drop the pseudonymous analytics identity so a subsequent login on the
      // same browser is not stitched onto the previous user. No-op when
      // analytics is off.
      resetAnalytics();
      setLoggingOut(false);
    }
  };

  return (
    <AuthContext.Provider
      value={{
        user,
        org,
        organizations,
        sessionOrganization,
        isAuthenticated: !!user,
        isLoading,
        login,
        loginWithOAuth,
        acceptInviteSession,
        logout,
        switchOrg,
        adoptRenamedOrgSession,
        adoptOrgDeletionSession,
        refreshUser,
        verify2FA,
        useRecoveryCode,
        applyLoginResponse,
        changeLanguage,
        updatePreferences,
      }}
    >
      {children}
    </AuthContext.Provider>
  );
}

export function useAuth() {
  const context = useContext(AuthContext);
  if (!context) {
    throw new Error("useAuth must be used within an AuthProvider");
  }
  return context;
}

// The name and logo of the organization `slug`: the caller's membership entry
// when there is one, otherwise the org the session is scoped to. A super admin
// working in an org they don't belong to has no membership entry, so reading
// `organizations` alone showed an empty name and the default logo after every
// page reload.
export function useOrganizationIdentity(
  slug: string,
): Pick<OrganizationSummary, "name" | "logoUrl"> | undefined {
  const { organizations, sessionOrganization } = useAuth();

  return (
    organizations.find((entry) => entry.slug === slug) ??
    (sessionOrganization?.slug === slug ? sessionOrganization : undefined)
  );
}
