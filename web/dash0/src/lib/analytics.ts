/**
 * Product analytics (PostHog) for the dashboard.
 *
 * # Off unless configured
 *
 * `posthog-js` is NEVER imported statically anywhere in the app. It is loaded
 * through a dynamic `import()` that only runs after `GET /api/v1/config`
 * reports PostHog as enabled. Vite therefore emits it as a separate chunk that
 * the browser only fetches when the feature is genuinely on: with no
 * credentials configured the dashboard downloads no analytics code and issues
 * no request to any PostHog host. There is deliberately no `<script>` tag in
 * `index.html`.
 *
 * # Only with consent
 *
 * PostHog sets cookies and records session replays, so it only loads once the
 * visitor accepted it and the browser sends neither Do Not Track nor Global
 * Privacy Control (`./analytics-consent`, checked by `AnalyticsProvider`
 * before {@link initAnalytics} is called).
 *
 * # Typed values masked, no credentials
 *
 * Replays keep layout, cursor, scroll, clicks and the page's own text, but
 * every value typed into a form field is masked (`maskAllInputs`): a field can
 * hold a colleague's email, a phone number or a monitored URL, and the replay
 * does not need them to show where someone got stuck.
 *
 * Credentials are covered separately: session
 * tokens, one-time codes and single-use links in URLs are replaced with
 * `REDACTED` by the hooks in `./analytics-redaction` (spec 2026-09-25-11),
 * and network header/body capture is pinned off, both wired in
 * `initAnalytics` below. Credentials rendered as page text are blocked
 * element by element instead: every shown-once secret goes through
 * `SecretText` (`components/ui/secret-text`), whose `ph-no-capture` class
 * posthog-js keeps out of both session replay and autocapture, and the
 * region key dialog also pauses the recording while it is open
 * ({@link pauseSessionRecording}, spec 2026-11-11-05).
 * The distinct id is still pseudonymous
 * and built from UUIDs only (see `distinctId` below) — it must match
 * `analytics.DistinctID` in `server/internal/analytics/analytics.go` exactly
 * so browser sessions and server-side events stitch together.
 */

import { redactCapturedNetworkRequest, redactCredentialsBeforeSend } from "./analytics-redaction";
import type { DeploymentMode } from "@/lib/marketing-url";

/**
 * `$exception` events matched here are dropped outright in `before_send` —
 * never redacted, never sent, never counted. One entry per known source,
 * with a comment on where it comes from, so a hit can be traced back to its
 * cause without re-deriving it.
 */
export const KNOWN_EXCEPTION_NOISE: readonly RegExp[] = [
  // CefSharp-based Microsoft Safe Links-style email link scanners opening
  // forgot-password/login links overnight, ~00:45-03:00 UTC (investigated
  // 2026-09-25, spec 2026-09-25-13): a scanner-side bug, not a SolidPing one.
  // Left uncaught it drowns real errors once exception autocapture is on.
  // Not anchored at the start: posthog-js reports a non-Error rejection as
  // "Non-Error promise rejection captured with value: <message>".
  /(?:^|: )Object Not Found Matching Id:\d+, MethodName:\w+, ParamCount:\d+$/,
];

/** Browser-safe PostHog settings, as returned by GET /api/v1/config. */
export interface PostHogPublicConfig {
  enabled: boolean;
  projectApiKey?: string;
  host?: string;
  uiHost?: string;
  /**
   * Whether the visitor must be asked before posthog-js loads
   * (posthog.require_consent). Absent means true.
   */
  requireConsent?: boolean;
}

/**
 * Browser-safe WhatsApp capability flag, as returned by GET /api/v1/config.
 * A single resolved boolean — no credential, phone-number id or template name
 * is ever exposed to the browser.
 */
export interface WhatsAppPublicConfig {
  enabled: boolean;
}

/**
 * Browser-safe Telegram capability flag, as returned by GET /api/v1/config.
 * The bot token and the webhook secret are never exposed; the bot *username*
 * is public by nature (anyone can find the bot in Telegram) and the browser
 * needs it to build the `t.me/<botUsername>?start=<token>` connect link.
 */
export interface TelegramPublicConfig {
  enabled: boolean;
  botUsername?: string;
  /** Sign in with Telegram is on: a connected chat also signs in. */
  loginEnabled?: boolean;
}

/**
 * Browser-safe view of the instance's SERVER-PROVIDED SMS and voice
 * capability, as returned by GET /api/v1/config — the mode an organization
 * gets when it has not brought its own provider account.
 *
 * `sender` and `provider` are not secrets: the sender is the string every
 * recipient's handset displays, and the provider name is what lets the UI
 * explain what "server-provided" means on this deployment. No key, token or
 * service name is ever exposed.
 *
 * `voiceEnabled` is resolved INDEPENDENTLY of `enabled`: OVHcloud has no voice
 * API, so an instance can offer OVH SMS and Twilio voice at the same time — or
 * SMS with no voice at all.
 */
export interface SMSPublicConfig {
  enabled: boolean;
  sender?: string;
  provider?: string;
  voiceEnabled: boolean;
}

/**
 * The shared public live demo, as returned by GET /api/v1/config.
 *
 * The password really is here, and really is public: the whole feature is
 * "anyone can log in and look around", and the server serves the credential
 * explicitly so this bundle does not have to hardcode a copy that drifts from
 * whatever the operator configured. Nothing is emitted at all when the demo is
 * off, so a self-hosted install advertises no account.
 */
export interface DemoPublicConfig {
  enabled: boolean;
  orgSlug?: string;
  email?: string;
  password?: string;
}

/**
 * Browser-safe Discord BOT capability flag, as returned by GET /api/v1/config.
 *
 * Deliberately not about Discord *login*: login needs a client id and secret,
 * the bot additionally needs a bot token and the application public key, and
 * production has had the first pair and not the second. The login page reads
 * GET /api/v1/auth/providers; this flag exists so the integration settings
 * panel never offers an install this deployment cannot complete.
 */
export interface DiscordPublicConfig {
  botEnabled: boolean;
}

/** Whether the in-app bug-report button is offered, from GET /api/v1/config. */
export interface BugReportPublicConfig {
  enabled: boolean;
}

/**
 * Embedded TCP/UDP heartbeat push transports (spec 2026-09-01-06), from
 * GET /api/v1/config. Reported by the server so the check detail page only
 * advertises a transport a device can actually reach.
 */
export interface HeartbeatPublicConfig {
  tcpEnabled: boolean;
  udpEnabled: boolean;
  /** Hostname devices should send beats to; empty when it can't be derived. */
  host: string;
  /** 0 when the matching transport is disabled. */
  tcpPort: number;
  udpPort: number;
}

/** The public config document. Extra keys are ignored. */
export interface PublicConfig {
  posthog?: PostHogPublicConfig;
  whatsapp?: WhatsAppPublicConfig;
  telegram?: TelegramPublicConfig;
  sms?: SMSPublicConfig;
  demo?: DemoPublicConfig;
  discord?: DiscordPublicConfig;
  bugReport?: BugReportPublicConfig;
  heartbeat?: HeartbeatPublicConfig;
  /** GitHub star link and prompt (SP_APP_STARPROMPT); a missing key means on. */
  githubStar?: { enabled: boolean };
  /** One-time "How did you hear about SolidPing?" prompt (SP_APP_ACQUISITIONPROMPT). */
  acquisitionPrompt?: { enabled: boolean; contactUrl?: string };
  /** AI-authored js checks (spec 2026-10-03-07): on when SP_AI_PROVIDER is set. */
  ai?: { enabled: boolean };
  runMode?: string;
  deploymentMode?: DeploymentMode;
  /** Sign-ins create a personal org (auth.auto_personal_org, spec 2026-10-30-04). */
  autoPersonalOrg?: boolean;
  /** Connection types the operator forbids (integrations.* policy, spec 2026-12-12-06). */
  integrations?: { disabledTypes?: string[] };
}

/**
 * THE enablement rule, identical to config.PostHogConfig.Active() on the
 * backend: enabled AND a non-empty project key. Anything else is off.
 */
export function isAnalyticsEnabled(config: PublicConfig | null | undefined): boolean {
  const ph = config?.posthog;
  return Boolean(ph?.enabled && ph.projectApiKey && ph.projectApiKey.trim() !== "");
}

/**
 * Builds the pseudonymous distinct id. MUST stay byte-identical to
 * analytics.DistinctID in the Go backend.
 */
export function distinctId(orgUid?: string | null, userUid?: string | null): string {
  const org = orgUid ?? "";
  const user = userUid ?? "";
  if (!org && !user) return "anonymous";
  if (!user) return `org:${org}`;
  if (!org) return `user:${user}`;
  return `org:${org}/user:${user}`;
}

// Minimal structural type for the bits of posthog-js we use. Declared locally
// so no module-level `import type` from "posthog-js" can drag the package into
// the main bundle graph.
interface PostHogLike {
  init: (key: string, options: Record<string, unknown>) => void;
  identify: (id: string, properties?: Record<string, unknown>) => void;
  reset: () => void;
  capture: (event: string, properties?: Record<string, unknown>) => void;
  captureException: (error: unknown, properties?: Record<string, unknown>) => void;
  get_session_id?: () => string;
  get_distinct_id?: () => string;
  sessionRecordingStarted?: () => boolean;
  stopSessionRecording?: () => void;
  startSessionRecording?: () => void;
  opt_out_capturing?: () => void;
}

let client: PostHogLike | null = null;
let loading: Promise<PostHogLike | null> | null = null;
// Remembered so identify() calls that land before the async import resolves
// are replayed once the client is up, rather than dropped.
let pendingIdentity: string | null = null;
// Events captured through captureEventQueued before posthog-js is loaded
// (spec 2026-11-23-03): a page-load diagnostic fires on the first render,
// well ahead of the /api/v1/config round trip. In memory only, bounded,
// replayed by initAnalytics and dropped when analytics turns out to be off.
const PENDING_EVENTS_LIMIT = 10;
const pendingEvents: { event: string; properties: Record<string, unknown> }[] = [];

/**
 * Error-boundary de-duplication (spec 2026-09-25-13). `ErrorBoundary` and
 * `RouteErrorFallback` each keep their `console.error(...)` call (feeds the
 * bug-report ring buffer, see error-boundary.tsx) AND call
 * {@link captureException} explicitly, so the PostHog event carries
 * `componentStack` / `routeId`. With `capture_console_errors: true` below,
 * that same `console.error` call is ALSO autocaptured by posthog-js as a
 * second, poorer `$exception` event for the identical error (mechanism
 * `handled: false`, no boundary context) — so `captureException` records a
 * short-lived signature of every error it reports explicitly, and
 * {@link dedupeAutocapturedBoundaryExceptions} drops the matching
 * autocaptured duplicate that follows right behind it. An autocaptured
 * exception that does not match anything just reported explicitly — the
 * overwhelming majority: real unhandled errors, real `console.error` calls
 * anywhere else in the app — passes through untouched.
 */
const RECENT_EXPLICIT_EXCEPTIONS_LIMIT = 5;
const recentExplicitExceptionSignatures: string[] = [];

function exceptionSignature(type: unknown, value: unknown): string {
  return `${typeof type === "string" ? type : ""}\u0000${typeof value === "string" ? value : ""}`;
}

function rememberExplicitException(error: unknown): void {
  const type = error instanceof Error ? error.name : "Error";
  const value = error instanceof Error ? error.message : String(error);
  recentExplicitExceptionSignatures.push(exceptionSignature(type, value));
  if (recentExplicitExceptionSignatures.length > RECENT_EXPLICIT_EXCEPTIONS_LIMIT) {
    recentExplicitExceptionSignatures.shift();
  }
}

interface ExceptionEventLike {
  event?: string;
  properties?: Record<string, unknown>;
}

/**
 * `before_send` hook: drops the autocaptured duplicate of an exception this
 * module already reported explicitly via {@link captureException}. See the
 * comment above {@link recentExplicitExceptionSignatures} for why. Runs
 * after redaction (it only reads `type`/`value`/`mechanism`, already
 * redacted or not — matching is unaffected either way).
 */
export function dedupeAutocapturedBoundaryExceptions<T extends ExceptionEventLike>(
  event: T | null,
): T | null {
  if (!event || event.event !== "$exception") return event;
  const list = event.properties?.$exception_list as
    | Array<{ type?: unknown; value?: unknown; mechanism?: { handled?: boolean } }>
    | undefined;
  const first = list?.[0];
  if (!first || first.mechanism?.handled !== false) return event;

  const sig = exceptionSignature(first.type, first.value);
  const idx = recentExplicitExceptionSignatures.indexOf(sig);
  if (idx < 0) return event;

  recentExplicitExceptionSignatures.splice(idx, 1);
  return null;
}

function isKnownExceptionNoise(message: unknown): boolean {
  return typeof message === "string" && KNOWN_EXCEPTION_NOISE.some((pattern) => pattern.test(message));
}

/**
 * `before_send` hook: drops `$exception` events whose message matches a
 * known-noise pattern (see {@link KNOWN_EXCEPTION_NOISE}). Every other event
 * passes through untouched.
 */
export function dropKnownExceptionNoise<T extends ExceptionEventLike>(event: T | null): T | null {
  if (!event || event.event !== "$exception") return event;
  const list = event.properties?.$exception_list as Array<{ value?: unknown }> | undefined;
  if (Array.isArray(list) && list.some((exception) => isKnownExceptionNoise(exception?.value))) {
    return null;
  }
  return event;
}

/**
 * Loads and initializes posthog-js — and ONLY then. Returns false without
 * importing anything when analytics is off.
 */
export async function initAnalytics(config: PublicConfig | null | undefined): Promise<boolean> {
  if (!isAnalyticsEnabled(config)) {
    // Analytics stays off: discard anything identifyAnalytics queued while the
    // config fetch was in flight. It was only ever held in memory.
    pendingIdentity = null;
    pendingEvents.length = 0;

    return false;
  }

  if (client) {
    return true;
  }

  const settings = config!.posthog!;

  if (!loading) {
    // Routed through ./posthog-loader so the emitted chunk carries a
    // recognizable "posthog" filename that tests can assert on.
    loading = import("./posthog-loader")
      .then((mod) => {
        const posthog = (mod.default ?? mod) as unknown as PostHogLike;
        const options: Record<string, unknown> = {
          // Defaults to the first-party proxy path so ad blockers do not drop
          // events; the backend sends an explicit host when one is configured.
          api_host: settings.host || "/ingest",
          autocapture: true,
          // Exception autocapture (spec 2026-09-25-13): the Solidping PostHog
          // project had never received a single $exception event — replays
          // showed sessions with real errors, but plain `window.onerror` /
          // `unhandledrejection` autocapture never sees the app's actual
          // failure mode, a `console.error` call (React error boundaries,
          // failed background requests). Code config is the source of truth
          // here — NOT the project's `autocapture_exceptions_opt_in` toggle —
          // so a self-hosted install with its own PostHog project behaves
          // the same.
          capture_exceptions: {
            capture_unhandled_errors: true,
            capture_unhandled_rejections: true,
            capture_console_errors: true,
          },
          // Session replay, with typed values masked (see the file header):
          // it exists to see where a first-run user stalls before their
          // first check, which layout, clicks and page text answer.
          disable_session_recording: false,
          // ...except credentials. The replay network plugin records the
          // document's navigation entry with its ORIGINAL URL, so the OAuth
          // handoff's `?access_token=…&refresh_token=…` reached PostHog even
          // though main.tsx strips it before we load. posthog-js also runs the
          // replay Meta `href` through this hook. See ./analytics-redaction.
          session_recording: {
            maskCapturedNetworkRequestFn: redactCapturedNetworkRequest,
            // Pinned off whatever the PostHog project says (a client-side
            // `false` wins over remote config). Supplying the mask fn above
            // disables posthog-js's own body scrubber, so bodies and headers
            // must never be recorded unless a real scrubber is added first.
            recordHeaders: false,
            recordBody: false,
            maskAllInputs: true,
          },
          // Same filter on URL-shaped event properties, so a clean
          // `$current_url` does not depend on main.tsx running first, AND on
          // `$exception_list` (message + stack frame filenames) now that
          // exception autocapture is on. redactCredentialsBeforeSend stays
          // FIRST so the noise filter and de-dupe hooks after it only ever
          // see redacted data.
          before_send: [
            redactCredentialsBeforeSend,
            dropKnownExceptionNoise,
            dedupeAutocapturedBoundaryExceptions,
          ],
          // Only create person profiles for users we explicitly identify.
          person_profiles: "identified_only",
        };
        // When api_host is the first-party proxy path, posthog-js cannot derive
        // the PostHog app host, so toolbar and "view in PostHog" links need it
        // explicitly. Omitted when the backend leaves it empty.
        if (settings.uiHost) {
          options.ui_host = settings.uiHost;
        }
        posthog.init(settings.projectApiKey!.trim(), options);
        client = posthog;
        if (pendingIdentity) {
          posthog.identify(pendingIdentity);
          pendingIdentity = null;
        }
        for (const { event, properties } of pendingEvents.splice(0)) {
          posthog.capture(event, properties);
        }
        return posthog;
      })
      .catch(() => {
        // A blocked or failed analytics chunk must never break the dashboard.
        loading = null;
        pendingEvents.length = 0;
        return null;
      });
  }

  return (await loading) !== null;
}

/**
 * Identifies the current session with the pseudonymous org+user id. No-op when
 * analytics was never initialized.
 */
export function identifyAnalytics(orgUid?: string | null, userUid?: string | null): void {
  if (!userUid && !orgUid) return;

  const id = distinctId(orgUid, userUid);

  if (client) {
    client.identify(id);
    return;
  }

  // Queue unconditionally, including before the /api/v1/config fetch resolves:
  // a restored session identifies almost immediately on boot, usually ahead of
  // the config round trip, and dropping it there would silently lose the
  // identity for the whole session. The id is held in memory only and is
  // replayed by initAnalytics — if analytics turns out to be off, initAnalytics
  // discards it and nothing is ever sent.
  pendingIdentity = id;
}

/**
 * Stops analytics for the rest of the page's life after consent is withdrawn:
 * PostHog stops capturing and forgets the session. The caller clears the
 * browser storage and reloads.
 */
export function shutdownAnalytics(): void {
  pendingIdentity = null;
  pendingEvents.length = 0;
  if (!client) return;
  client.opt_out_capturing?.();
  client.stopSessionRecording?.();
  client.reset();
  client = null;
  loading = null;
}

/** Clears the identified session on logout. No-op when analytics is off. */
export function resetAnalytics(): void {
  pendingIdentity = null;
  client?.reset();
}

/**
 * Captures a custom product event. A pure no-op when analytics was never
 * initialized (kill switch off, no credentials, or a blocked/failed load) —
 * callers never need to check `isAnalyticsEnabled` themselves.
 */
export function captureEvent(event: string, properties?: Record<string, unknown>): void {
  client?.capture(event, properties ?? {});
}

/**
 * Like {@link captureEvent}, but an event captured before analytics finished
 * loading is held (in memory, at most {@link PENDING_EVENTS_LIMIT}) and sent
 * once it has; it is dropped if analytics turns out to be off. For events
 * that fire on page load, ahead of the config fetch.
 */
export function captureEventQueued(event: string, properties?: Record<string, unknown>): void {
  if (client) {
    client.capture(event, properties ?? {});
    return;
  }
  if (pendingEvents.length < PENDING_EVENTS_LIMIT) {
    pendingEvents.push({ event, properties: properties ?? {} });
  }
}

/**
 * Reports an exception to PostHog error tracking. A pure no-op when
 * analytics was never initialized — same rule as {@link captureEvent}.
 * Records the error's signature so the matching `capture_console_errors`
 * autocapture of a `console.error(..., error)` call right next to this one
 * (ErrorBoundary, RouteErrorFallback) gets dropped instead of double-reported
 * — see the comment above {@link recentExplicitExceptionSignatures}.
 */
export function captureException(error: unknown, properties?: Record<string, unknown>): void {
  if (!client) return;
  rememberExplicitException(error);
  client.captureException(error, properties ?? {});
}

/**
 * Headers that let the server link one of its own errors (5xx, panic) to this
 * PostHog session replay. Empty when analytics is off, so the API client works
 * unchanged without posthog-js. Callers must only attach them to same-origin
 * requests.
 */
export function getAnalyticsRequestHeaders(): Record<string, string> {
  if (!client) return {};
  const headers: Record<string, string> = {};
  const sessionId = client.get_session_id?.();
  const distinct = client.get_distinct_id?.();
  if (sessionId) headers["X-POSTHOG-SESSION-ID"] = sessionId;
  if (distinct) headers["X-POSTHOG-DISTINCT-ID"] = distinct;
  return headers;
}

// Nesting depth of pauseSessionRecording calls, and whether the outermost
// one actually stopped a running recording (so resume never starts a
// recording the session did not have).
let recordingPauseDepth = 0;
let recordingStoppedByPause = false;

/**
 * Stops session replay while a screen that shows a secret is open — defence
 * in depth behind `SecretText`'s `ph-no-capture`, in case a later edit moves
 * the secret out of the blocked element. Calls nest: only the outermost pause
 * stops the recording, and only if it was recording. A no-op when analytics
 * is off. Always pair it with {@link resumeSessionRecording}.
 */
export function pauseSessionRecording(): void {
  recordingPauseDepth++;
  if (recordingPauseDepth !== 1 || !client) return;
  if (client.sessionRecordingStarted?.()) {
    client.stopSessionRecording?.();
    recordingStoppedByPause = true;
  }
}

/**
 * Ends a {@link pauseSessionRecording}. Restarts the recording when the last
 * pause ends, and only when that pause is the one that stopped it.
 */
export function resumeSessionRecording(): void {
  if (recordingPauseDepth === 0) return;
  recordingPauseDepth--;
  if (recordingPauseDepth !== 0) return;
  if (recordingStoppedByPause) {
    recordingStoppedByPause = false;
    client?.startSessionRecording?.();
  }
}

/** Test seam: forgets any loaded client. Used by unit tests only. */
export function __resetAnalyticsForTests(): void {
  recordingPauseDepth = 0;
  recordingStoppedByPause = false;
  client = null;
  loading = null;
  pendingIdentity = null;
  pendingEvents.length = 0;
  recentExplicitExceptionSignatures.length = 0;
}

/**
 * Fetches the public config document. Any failure (offline, 404 on an older
 * server) resolves to "analytics off" rather than rejecting.
 */
export async function fetchPublicConfig(): Promise<PublicConfig | null> {
  try {
    const response = await fetch("/api/v1/config", {
      headers: { Accept: "application/json" },
    });
    if (!response.ok) return null;
    return (await response.json()) as PublicConfig;
  } catch {
    return null;
  }
}
