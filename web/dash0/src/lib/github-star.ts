import type { CheckStats } from "@/api/hooks";

export const GITHUB_REPO_URL = "https://github.com/solidping/solidping";

const DAY_MS = 24 * 60 * 60 * 1000;
/** The org must have had an enabled check for this long. */
export const MIN_CHECK_AGE_DAYS = 7;
/** An ignored prompt stops showing this long after its first display. */
export const PROMPT_LIFETIME_DAYS = 14;

/** The sidebar link goes away this long after it was first shown. */
export const SIDEBAR_LINK_LIFETIME_DAYS = 30;

/** Value stored under the `github-star.link` ui-state key. */
export interface GitHubStarLinkUiState {
  shownAt?: string;
  clickedAt?: string;
}

/** Value stored under the `github-star` ui-state key. */
export interface GitHubStarUiState {
  shownAt?: string;
  outcome?: "starred" | "dismissed";
}

export interface GitHubStarPromptInput {
  /** Public config `githubStar.enabled`; a missing key means on. */
  enabled: boolean;
  isDemo: boolean;
  stats: Pick<CheckStats, "oldestEnabledCheckCreatedAt" | "down">;
  uiState: GitHubStarUiState | null | undefined;
  uiStateLoaded: boolean;
  /** The user already clicked the sidebar link: no need to ask again. */
  linkClicked?: boolean;
  now: Date;
}

/** Whether the one-time "star us on GitHub" prompt may be shown. */
export function shouldShowGitHubStarPrompt(input: GitHubStarPromptInput): boolean {
  const { enabled, isDemo, stats, uiState, uiStateLoaded, linkClicked, now } = input;
  if (!enabled || isDemo || !uiStateLoaded) return false;
  if (uiState?.outcome || linkClicked) return false;
  if (stats.down !== 0) return false;

  const oldest = stats.oldestEnabledCheckCreatedAt;
  if (!oldest) return false;
  const oldestMs = Date.parse(oldest);
  if (Number.isNaN(oldestMs) || now.getTime() - oldestMs < MIN_CHECK_AGE_DAYS * DAY_MS) {
    return false;
  }

  if (uiState?.shownAt) {
    const shownMs = Date.parse(uiState.shownAt);
    if (!Number.isNaN(shownMs) && now.getTime() - shownMs >= PROMPT_LIFETIME_DAYS * DAY_MS) {
      return false;
    }
  }

  return true;
}

export interface GitHubStarLinkInput {
  /** Public config `githubStar.enabled`; a missing key means on. */
  enabled: boolean;
  /** Demo accounts are shared: no per-user state, the link always shows. */
  isDemo: boolean;
  linkState: GitHubStarLinkUiState | null | undefined;
  promptState: GitHubStarUiState | null | undefined;
  /** Both ui-state entries answered (a missing entry counts as loaded). */
  loaded: boolean;
  now: Date;
}

/**
 * Whether the sidebar "Star on GitHub" link shows. It is not permanent: it
 * goes away for good once the user clicked it or the prompt's star button,
 * and SIDEBAR_LINK_LIFETIME_DAYS after it was first shown to them.
 */
export function shouldShowGitHubStarLink(input: GitHubStarLinkInput): boolean {
  const { enabled, isDemo, linkState, promptState, loaded, now } = input;
  if (!enabled) return false;
  if (isDemo) return true;
  if (!loaded) return false;
  if (linkState?.clickedAt || promptState?.outcome === "starred") return false;

  if (linkState?.shownAt) {
    const shownMs = Date.parse(linkState.shownAt);
    if (!Number.isNaN(shownMs) && now.getTime() - shownMs >= SIDEBAR_LINK_LIFETIME_DAYS * DAY_MS) {
      return false;
    }
  }

  return true;
}

/** Whole days between the oldest enabled check and now. */
export function checkAgeDays(oldest: string, now: Date): number {
  return Math.floor((now.getTime() - Date.parse(oldest)) / DAY_MS);
}
