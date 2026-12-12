import { useQuery, type QueryClient } from "@tanstack/react-query";
import type { DeploymentMode } from "@/lib/marketing-url";
import {
  fetchPublicConfig,
  type DemoPublicConfig,
  type HeartbeatPublicConfig,
  type PublicConfig,
  type SMSPublicConfig,
} from "@/lib/analytics";

/**
 * Reads the instance's unauthenticated public configuration document
 * (`GET /api/v1/config`).
 *
 * `lib/analytics.ts` fetches the same document once at boot, fire-and-forget,
 * to bootstrap PostHog before React Query exists. Every *component* that needs
 * a public flag should go through this hook instead, so multiple consumers
 * share one cached response rather than each issuing its own request.
 *
 * The document is instance-level and effectively static for the lifetime of a
 * page, hence the very long staleTime.
 */
export function usePublicConfig() {
  return useQuery<PublicConfig | null>({
    queryKey: ["publicConfig"],
    queryFn: fetchPublicConfig,
    staleTime: 5 * 60 * 1000,
    // A missing/failed public config means "no optional features", not an
    // error state the UI should surface — fetchPublicConfig already returns
    // null rather than throwing.
    retry: false,
  });
}

/**
 * Whether the in-app bug-report button is offered. Off while loading, and off
 * unless the operator wired a GitHub issues token and repo.
 */
export function useBugReportEnabled(): boolean {
  const { data } = usePublicConfig();

  return Boolean(data?.bugReport?.enabled);
}

/** Whether the GitHub star link and prompt are shown. Missing means on. */
export function useGitHubStarEnabled(): boolean {
  const { data } = usePublicConfig();

  return data?.githubStar?.enabled !== false;
}

/**
 * Where the answers to the acquisition prompt go, or undefined when the
 * prompt is off (or the config is still loading).
 */
export function useAcquisitionContactUrl(): string | undefined {
  const { data } = usePublicConfig();
  const prompt = data?.acquisitionPrompt;

  return prompt?.enabled && prompt.contactUrl ? prompt.contactUrl : undefined;
}

/**
 * Whether AI-authored js checks are offered (an AI provider is configured on
 * the server, spec 2026-10-03-07). Off while loading.
 */
export function useAIChecksEnabled(): boolean {
  const { data } = usePublicConfig();

  return Boolean(data?.ai?.enabled);
}

/**
 * The embedded TCP/UDP heartbeat push transports. Undefined while loading, so
 * callers render nothing until the instance has said what is reachable.
 */
export function useHeartbeatPush(): HeartbeatPublicConfig | undefined {
  const { data } = usePublicConfig();

  return data?.heartbeat;
}

/** "saas" | "self-hosted", or undefined while loading. */
export function useDeploymentMode(): DeploymentMode | undefined {
  const { data } = usePublicConfig();

  return data?.deploymentMode;
}

/**
 * Whether a sign-in with no organization creates a personal one
 * (auth.auto_personal_org: on by default in SaaS mode, off otherwise). Undefined
 * while loading.
 */
export function useAutoPersonalOrg(): boolean | undefined {
  const { data } = usePublicConfig();

  return data?.autoPersonalOrg;
}

/**
 * The integration (connection) types the operator forbids on this instance
 * (integrations.enabled / integrations.disabled). Empty while loading, so the
 * picker lists everything until the instance has said otherwise; the API
 * refuses a forbidden type regardless.
 */
export function useDisabledIntegrationTypes(): string[] {
  const { data } = usePublicConfig();

  return data?.integrations?.disabledTypes ?? [];
}

/** The server run mode ("normal" | "demo" | "test"), or undefined while loading. */
export function useRunMode(): string | undefined {
  const { data } = usePublicConfig();

  return data?.runMode;
}

/**
 * Whether this instance can send WhatsApp alerts. Mirrors the backend's
 * resolved `config.WhatsAppConfig.Active()` rule: the dashboard only offers the
 * WhatsApp contact type and severity channel when a WABA is actually wired up.
 *
 * Defaults to false while loading, so the feature never flashes into view on an
 * instance that does not have it.
 */
export function useWhatsAppEnabled(): boolean {
  const { data } = usePublicConfig();

  return Boolean(data?.whatsapp?.enabled);
}

/**
 * Whether this instance can send Telegram alerts. Mirrors the backend's
 * resolved `config.TelegramConfig.Active()` rule: the dashboard only offers the
 * "Connect Telegram" action and the `telegram` severity channel when a bot is
 * actually wired up.
 *
 * Defaults to false while loading, so the feature never flashes into view on an
 * instance that does not have it.
 *
 * Deliberately in the same file (and over the same cached query) as
 * `useWhatsAppEnabled` — both read one public-config document, and a second
 * fetch of the same document would be pure waste.
 */
export function useTelegramEnabled(): boolean {
  const { data } = usePublicConfig();

  return Boolean(data?.telegram?.enabled);
}

/**
 * Whether Sign in with Telegram is on. A connected Telegram chat then also
 * signs in to the account, so connecting one asks for a re-authentication
 * (spec 2026-11-13-03). Defaults to false while loading.
 */
export function useTelegramLoginEnabled(): boolean {
  const { data } = usePublicConfig();

  return Boolean(data?.telegram?.loginEnabled);
}

/**
 * Whether this instance has a FULLY configured Discord bot. Mirrors the
 * backend's `config.DiscordOAuthConfig.BotConfigured()` rule — the very same
 * predicate the install routes are mounted on, so the button and the endpoint
 * it calls cannot disagree.
 *
 * This is not "is Discord enabled": Discord *login* runs on a client id and
 * secret, which is exactly what production had while the bot token and the
 * application public key were missing. The button was rendered anyway and the
 * install dead-ended at Discord (spec 2026-09-19-01).
 *
 * Defaults to false while loading, so the button never flashes into view on an
 * instance that cannot honour it. Over the same cached query as the other
 * public-config hooks — one document, one fetch.
 */
export function useDiscordBotEnabled(): boolean {
  const { data } = usePublicConfig();

  return Boolean(data?.discord?.botEnabled);
}

/**
 * The instance's server-provided SMS capability. Mirrors the backend's
 * resolved `config.SMSConfig.Active()` / `config.VoiceConfig.Active()` rules.
 *
 * Returns a fully-populated object rather than a possibly-undefined one so
 * callers never have to guard: while the document is loading, or on an
 * instance that predates the field, the answer is simply "the server provides
 * nothing", which is the safe default for a panel that explains where an
 * organization's SMS comes from.
 *
 * Deliberately over the same cached query as `useWhatsAppEnabled` /
 * `useTelegramEnabled` — one public-config document, one fetch.
 */
export function useInstanceSMSConfig(): SMSPublicConfig {
  const { data } = usePublicConfig();

  return {
    enabled: Boolean(data?.sms?.enabled),
    sender: data?.sms?.sender,
    provider: data?.sms?.provider,
    voiceEnabled: Boolean(data?.sms?.voiceEnabled),
  };
}

/**
 * The instance's shared live demo, if it has one.
 *
 * Returns a fully-populated object rather than a possibly-undefined one so
 * callers never have to guard: while the document is loading, and on any
 * instance that has the demo off, the answer is simply "there is no demo",
 * which is the safe default for a login page that would otherwise flash a
 * button nobody can use.
 *
 * Over the same cached query as the other public-config hooks — one document,
 * one fetch.
 */
/**
 * Whether the public-config document has not answered yet.
 *
 * Every other hook here deliberately collapses "loading" into "the feature is
 * off", which is the right default for something that would otherwise flash
 * into view. The org login page's demo auto-login is the one caller that must
 * tell the two apart: it decides whether to stand the
 * redirect-if-already-authenticated effect down, and treating "still loading"
 * as "no demo" would redirect an authenticated visitor away before the
 * instance has had a chance to say it has one. Over the same cached query —
 * no extra request.
 */
export function usePublicConfigLoading(): boolean {
  return usePublicConfig().isPending;
}

export function useDemoConfig(): DemoPublicConfig {
  const { data } = usePublicConfig();

  return {
    enabled: Boolean(data?.demo?.enabled),
    orgSlug: data?.demo?.orgSlug,
    email: data?.demo?.email,
    password: data?.demo?.password,
  };
}

/**
 * The demo org's slug, read **synchronously** out of the React Query cache.
 *
 * For the redirects that have to pick an org to send a demo visitor's login
 * page to (`/`, `/login`, and the `/orgs/$org` layout's `beforeLoad`). They run
 * before any component can subscribe to the public-config query, and spec
 * 2026-09-12-01 §A is explicit that they must NOT wait on the network for it:
 * the demo org's login page hops once more on its own if this returns
 * undefined, so a cold deep link still works — it just takes two hops instead
 * of one.
 *
 * Returns undefined unless the document is cached AND advertises a demo, so
 * "not answered yet" and "this install has no demo" both fall back to the
 * caller's existing choice rather than to a slug that does not exist.
 */
export function readCachedDemoOrgSlug(
  queryClient: QueryClient,
): string | undefined {
  const data = queryClient.getQueryData<PublicConfig | null>(["publicConfig"]);

  return data?.demo?.enabled ? data.demo.orgSlug : undefined;
}
