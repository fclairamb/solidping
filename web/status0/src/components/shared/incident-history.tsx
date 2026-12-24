import { useId, useState } from "react";
import { useTranslation } from "react-i18next";
import { usePublicIncidentHistory } from "@/api/hooks";
import { IncidentCard } from "./active-incidents";

/**
 * Past incidents for a status page.
 *
 * Collapsed by default and fetched only once opened: the overwhelming majority
 * of visitors are here to find out whether something is broken RIGHT NOW, and
 * a wall of resolved incidents above the fold answers a question nobody asked
 * - while still costing everyone the request.
 */
export function IncidentHistory({ org, slug }: { org: string; slug: string }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  // Stable pairing between the disclosure toggle and the panel it reveals
  // (aria-controls / id), regardless of how many sections use this component.
  const panelId = useId();
  const { data, isLoading, isError, refetch } = usePublicIncidentHistory(
    open ? org : "",
    slug,
  );

  const resolved = (data?.data ?? []).filter(
    (incident) => incident.state === "resolved",
  );

  return (
    <section
      aria-label={t("incidentHistory")}
      className="mt-8"
      data-testid="incident-history"
    >
      <button
        type="button"
        onClick={() => setOpen((value) => !value)}
        aria-expanded={open}
        aria-controls={panelId}
        className="inline-flex min-h-6 items-center text-sm font-medium text-primary hover:underline"
        data-testid="incident-history-toggle"
      >
        {open ? t("hideIncidentHistory") : t("showIncidentHistory")}
      </button>

      <div id={panelId} hidden={!open} className="mt-4 space-y-3">
        {open && (
          <>
          {isLoading && (
            <p role="status" className="text-sm text-muted-foreground">
              {t("loading")}
            </p>
          )}
          {/* Before the empty-state check: a failed load must never read as
              "No past incidents" - that invents history. Announced as an
              alert, with a retry that refetches without collapsing the
              panel. */}
          {isError && (
            <div className="text-sm text-destructive">
              <p role="alert">{t("historyLoadError")}</p>
              <button
                type="button"
                onClick={() => void refetch()}
                className="mt-2 rounded border px-3 py-1.5 text-sm font-medium"
                data-testid="incident-history-retry"
              >
                {t("retry")}
              </button>
            </div>
          )}
          {!isLoading && !isError && resolved.length === 0 && (
            <p className="text-sm text-muted-foreground">
              {t("noPastIncidents")}
            </p>
          )}
          {!isError &&
            resolved.map((incident) => (
              <IncidentCard key={incident.uid} incident={incident} />
            ))}
          </>
        )}
      </div>
    </section>
  );
}
