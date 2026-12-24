import { useTranslation } from "react-i18next";
import { Link } from "@tanstack/react-router";
import { AlertTriangle } from "lucide-react";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ResolvePublicationButton } from "@/components/incidents/resolve-publication-button";
import type { StalePublication } from "@/api/hooks";
import { groupStaleByPage } from "@/lib/stale-publications";
import { localizeGenerated } from "@/lib/localized-text";

interface StalePublicationsBannerProps {
  org: string;
  /** Open publications whose linked incident has already resolved. */
  stale: StalePublication[];
}

/**
 * StalePublicationsBanner tells an operator that their public status page is
 * still announcing an incident that recovered (spec 2026-09-02-05).
 *
 * Nothing else in dash0 can say this. The checks list knows nothing about
 * publications; the incident behind it is resolved, so the incidents list has
 * moved on; and the only surfaces that still show the entry — the public page
 * and the wallboard — are the ones the operator is not looking at when they
 * wonder why the TV is amber. The reported case sat unnoticed for ten days.
 *
 * A warning, never destructive: nothing is broken and nothing is lost, there
 * is simply a stale public claim, and each entry has a one-click resolve here,
 * next to the link to its own page. Renders nothing when every page is clean.
 */
export function StalePublicationsBanner({
  org,
  stale,
}: StalePublicationsBannerProps) {
  const { t } = useTranslation(["statusPages"]);
  const groups = groupStaleByPage(stale);

  if (groups.length === 0) {
    return null;
  }

  return (
    <Alert variant="warning" data-testid="stale-publications-banner">
      <AlertTriangle />
      <AlertTitle>{t("statusPages:stalePublications.title")}</AlertTitle>
      <AlertDescription className="space-y-2">
        {groups.map((group) => (
          <div
            key={group.pageUid}
            className="flex flex-wrap items-center gap-x-3 gap-y-1"
            data-testid="stale-publications-page"
          >
            <span>
              {t("statusPages:stalePublications.description", {
                count: group.publications.length,
                page: group.pageName,
              })}
            </span>
            {/*
              Straight to the entry when there is exactly one. With several, each entry gets its own link,
              because dash0 has no list of a page's entries to send them to.
            */}
            {group.publications.length === 1 && (
              <>
                <ResolvePublicationButton
                  org={org}
                  publication={group.publications[0]}
                  pageName={group.pageName}
                  variant="outline"
                  size="sm"
                />
                <Button asChild variant="outline" size="sm">
                  <Link
                    to="/orgs/$org/status-pages/$statusPageUid/incidents/$uid"
                    params={{
                      org,
                      statusPageUid: group.pageUid,
                      uid: group.publications[0].uid,
                    }}
                    data-testid="stale-publication-link"
                  >
                    {t("statusPages:stalePublications.review")}
                  </Link>
                </Button>
              </>
            )}
            {group.publications.length > 1 && (
              <ul className="w-full space-y-2">
                {group.publications.map((publication) => (
                  <li
                    key={publication.uid}
                    className="flex flex-wrap items-center gap-x-3 gap-y-1"
                  >
                    <Link
                      to="/orgs/$org/status-pages/$statusPageUid/incidents/$uid"
                      params={{
                        org,
                        statusPageUid: group.pageUid,
                        uid: publication.uid,
                      }}
                      className="underline underline-offset-2 hover:opacity-80"
                      data-testid="stale-publication-link"
                    >
                      {localizeGenerated(t, publication.titleI18n, publication.title, {
                        translations: publication.translations,
                        field: "title",
                      })}
                    </Link>
                    <ResolvePublicationButton
                      org={org}
                      publication={publication}
                      pageName={group.pageName}
                      variant="outline"
                      size="sm"
                    />
                  </li>
                ))}
              </ul>
            )}
          </div>
        ))}
        <p className="text-sm opacity-90">
          {t("statusPages:stalePublications.hint")}
        </p>
      </AlertDescription>
    </Alert>
  );
}
