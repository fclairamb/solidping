// useDiscoverNow drives "Discover now" (spec 2026-12-19-04): it starts a
// listing of a check in every region, says what happened, then polls the
// listing state until a listing ends, so the page refreshes by itself.
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import { ApiError } from "@/api/client";
import { useRunDiscovery, type DiscoveryRunOutcome, type DiscoverySourceRegion } from "@/api/hooks";

/** How long a page waits for a listing to end before it stops polling. */
const WAIT_MS = 120_000;

/** listingDoneMark changes when a listing of any region ends, well or not. */
export function listingDoneMark(regions: DiscoverySourceRegion[] | undefined): string {
  return (regions ?? [])
    .map((r) => `${r.region}:${r.lastSucceededAt ?? ""}:${r.error ?? ""}:${r.itemCount ?? ""}`)
    .join("|");
}

export type DiscoverNowResult = "started" | "listingActive" | "notStarted";

/** runOutcomeResult reads the answer of "Discover now" over all regions. */
export function runOutcomeResult(outcomes: DiscoveryRunOutcome[]): DiscoverNowResult {
  if (outcomes.some((o) => o.started)) return "started";
  if (outcomes.length > 0 && outcomes.every((o) => o.reason === "listing_active")) {
    return "listingActive";
  }
  return "notStarted";
}

/** How often the listing state is read while a listing runs. */
const POLL_MS = 2000;

export function useDiscoverNow(
  org: string,
  checkUid: string,
  regions: DiscoverySourceRegion[] | undefined,
  /** Reads the listing state again. */
  onPoll: () => void,
  /** Called once the listing ended. */
  onListed: () => void,
) {
  const { t } = useTranslation("discovery");
  const run = useRunDiscovery(org);
  const [waitingFrom, setWaitingFrom] = useState<{ mark: string; at: number } | null>(null);
  const mark = listingDoneMark(regions);
  // Waiting from a "Discover now" until the listing state moves.
  const waiting = waitingFrom !== null && mark === waitingFrom.mark;
  const listed = waitingFrom !== null && mark !== waitingFrom.mark;

  useEffect(() => {
    if (!listed) return;
    onListed();
  }, [listed, onListed]);

  useEffect(() => {
    if (!waiting || !waitingFrom) return;
    const left = WAIT_MS - (Date.now() - waitingFrom.at);
    const timer = setTimeout(() => setWaitingFrom(null), Math.max(left, 0));
    const poll = setInterval(onPoll, POLL_MS);
    return () => {
      clearTimeout(timer);
      clearInterval(poll);
    };
  }, [waiting, waitingFrom, onPoll]);

  const discoverNow = () => {
    run.mutate(checkUid, {
      onSuccess: (res) => {
        const outcomes = res?.data ?? [];
        const result = runOutcomeResult(outcomes);
        if (result === "started") {
          toast.success(t("discoverNow.started"));
        } else if (result === "listingActive") {
          toast.info(t("discoverNow.listingActive"));
        } else {
          const reason = outcomes.find((o) => o.reason)?.reason ?? "";
          toast.error(
            t("discoverNow.notStarted", {
              reason: t(`discoverNow.reasons.${reason}`, { defaultValue: reason }),
            }),
          );
          return;
        }
        setWaitingFrom({ mark, at: Date.now() });
      },
      onError: (err) => {
        toast.error(
          err instanceof ApiError && err.status === 409
            ? t("discoverNow.off")
            : t("discoverNow.failed"),
        );
      },
    });
  };

  return {
    discoverNow,
    isPending: run.isPending,
    /** True from a listing start until it ends: the page polls meanwhile. */
    waiting,
  };
}
