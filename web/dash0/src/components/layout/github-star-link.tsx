import { useEffect, useRef, useState } from "react";
import { Star } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  GITHUB_STAR_LINK_UI_STATE_KEY,
  GITHUB_STAR_UI_STATE_KEY,
  useSetUiState,
  useUiState,
} from "@/api/hooks";
import { useGitHubStarEnabled } from "@/api/public-config";
import { SidebarMenuButton, SidebarMenuItem } from "@/components/ui/sidebar";
import { useAuth } from "@/contexts/AuthContext";
import { captureEvent } from "@/lib/analytics";
import {
  GITHUB_REPO_URL,
  shouldShowGitHubStarLink,
  type GitHubStarLinkUiState,
  type GitHubStarUiState,
} from "@/lib/github-star";

/**
 * Discreet "Star on GitHub" row in the sidebar footer. No star count and no
 * request to api.github.com: it is a plain link. It goes away for good once
 * the user clicked it (or the dashboard prompt's star button), and 30 days
 * after it was first shown to them (`shouldShowGitHubStarLink`, per-user
 * `github-star.link` ui-state). Renders nothing when the operator turned it
 * off (SP_APP_STARPROMPT=false).
 */
export function GitHubStarLink() {
  const { t } = useTranslation("common");
  const enabled = useGitHubStarEnabled();
  const { user } = useAuth();
  const isDemo = Boolean(user?.isDemo);
  const tracked = enabled && !isDemo;

  const linkQuery = useUiState<GitHubStarLinkUiState>(GITHUB_STAR_LINK_UI_STATE_KEY, {
    enabled: tracked,
  });
  const promptQuery = useUiState<GitHubStarUiState>(GITHUB_STAR_UI_STATE_KEY, {
    enabled: tracked,
  });
  const setLinkState = useSetUiState<GitHubStarLinkUiState>(GITHUB_STAR_LINK_UI_STATE_KEY);

  const [now] = useState(() => new Date());
  const shownWritten = useRef(false);

  const linkState = linkQuery.data;
  const visible = shouldShowGitHubStarLink({
    enabled,
    isDemo,
    linkState,
    promptState: promptQuery.data,
    loaded: !linkQuery.isPending && !promptQuery.isPending,
    now,
  });

  // Start the clock the first time the link is shown to this user.
  const needsShownWrite = tracked && visible && !linkState?.shownAt;
  useEffect(() => {
    if (!needsShownWrite || shownWritten.current) return;
    shownWritten.current = true;
    setLinkState.mutate({ shownAt: new Date().toISOString() });
    // setLinkState is a stable react-query mutation object.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [needsShownWrite]);

  if (!visible) return null;

  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        asChild
        size="sm"
        className="text-muted-foreground"
        tooltip={t("githubStar.sidebar")}
      >
        <a
          href={GITHUB_REPO_URL}
          target="_blank"
          rel="noopener noreferrer"
          data-testid="github-star-sidebar"
          onClick={() => {
            captureEvent("github_star_link_clicked", { source: "sidebar" });
            if (tracked) {
              setLinkState.mutate({
                shownAt: linkState?.shownAt ?? new Date().toISOString(),
                clickedAt: new Date().toISOString(),
              });
            }
          }}
        >
          <Star />
          <span>{t("githubStar.sidebar")}</span>
        </a>
      </SidebarMenuButton>
    </SidebarMenuItem>
  );
}
