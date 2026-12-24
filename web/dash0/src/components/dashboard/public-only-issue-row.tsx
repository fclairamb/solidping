import { useTranslation } from "react-i18next";
import { Link } from "@tanstack/react-router";
import { Clock, Globe } from "lucide-react";
import type { OpenPublication } from "@/api/hooks";
import { ResolvePublicationButton } from "@/components/incidents/resolve-publication-button";
import { localizeGenerated } from "@/lib/localized-text";

/**
 * One public status-page entry still open with no active incident behind it:
 * its incident resolved, or it was declared on the page directly. The second
 * kind may still be going on, so its resolve asks for a confirmation.
 */
export function PublicOnlyIssueRow({
  org,
  issue: { page, publication },
  openedAgo,
}: {
  org: string;
  issue: OpenPublication;
  /** How long ago the entry was published, already formatted. */
  openedAgo: string;
}) {
  const { t } = useTranslation("dashboard");

  return (
    <li
      className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2 px-4 py-2.5 sm:px-6"
      data-testid="public-only-issue"
    >
      <Link
        to="/orgs/$org/status-pages/$statusPageUid/incidents/$uid"
        params={{ org, statusPageUid: page.uid, uid: publication.uid }}
        className="flex min-w-0 flex-1 basis-60 items-center gap-3 hover:underline"
        data-testid="public-only-issue-link"
      >
        <Globe className="h-4 w-4 shrink-0 text-status-warning" />
        <div className="min-w-0">
          <div className="truncate text-sm font-medium">
            {localizeGenerated(t, publication.titleI18n, publication.title, {
              translations: publication.translations,
              field: "title",
            })}
          </div>
          <div className="truncate text-xs text-muted-foreground">
            {t(
              publication.stale
                ? "activeIncidents.stillPublic"
                : "activeIncidents.publicOnly",
              { page: page.name },
            )}
          </div>
        </div>
      </Link>
      <div className="flex shrink-0 items-center gap-3">
        <span className="flex items-center gap-1 text-xs tabular-nums text-muted-foreground">
          <Clock className="h-3 w-3" />
          {openedAgo}
        </span>
        <ResolvePublicationButton
          org={org}
          publication={publication}
          pageName={page.name}
          variant="outline"
          size="sm"
          confirm={!publication.stale}
        />
      </div>
    </li>
  );
}
