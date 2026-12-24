import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { statusStyle } from "@/lib/status-style";

/**
 * Screen-reader-only live region for poll-driven status changes.
 *
 * A status page refreshes itself, and a visitor relying on a screen reader
 * has no way to notice the banner changed colour under them. This component
 * watches the overall status and the open-incident count and, when either
 * changes BETWEEN loads, writes ONE message into a `role="status"`
 * (aria-live="polite") region.
 *
 * The "previous" ref is initialized from the FIRST data it sees, not from
 * `undefined`: the initial load must never announce anything (the page has
 * not "changed" — it simply arrived). Each effect run sets at most one
 * message, so a poll that flips both status and incident count yields a
 * single sentence, not a queue.
 *
 * The visible hero badge deliberately stays non-live: it would announce on
 * every poll tick and bury the meaningful change in repetition.
 */
export function StatusAnnouncer({
  overallStatus,
  activeIncidentsCount,
}: {
  overallStatus: string;
  activeIncidentsCount: number;
}) {
  const { t } = useTranslation();
  const [message, setMessage] = useState("");
  const previous = useRef<{
    status: string;
    incidents: number;
  } | null>(null);

  useEffect(() => {
    const prev = previous.current;
    if (prev === null) {
      // First data: remember it, announce nothing.
      previous.current = {
        status: overallStatus,
        incidents: activeIncidentsCount,
      };
      return;
    }
    if (
      prev.status === overallStatus &&
      prev.incidents === activeIncidentsCount
    ) {
      return;
    }
    let next: string;
    if (prev.status !== overallStatus) {
      next = t("statusChangedTo", {
        status: t(statusStyle(overallStatus).labelKey),
      });
    } else {
      next = t("incidentCountChanged", { count: activeIncidentsCount });
    }
    previous.current = {
      status: overallStatus,
      incidents: activeIncidentsCount,
    };
    setMessage(next);
  }, [overallStatus, activeIncidentsCount, t]);

  return (
    <div
      role="status"
      aria-live="polite"
      className="sr-only"
      data-testid="status-announcer"
    >
      {message}
    </div>
  );
}
