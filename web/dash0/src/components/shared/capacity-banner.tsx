import { useState } from "react";
import { Link, useLocation } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { Gauge, X } from "lucide-react";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useLastSchedulingReview, useRegions } from "@/api/hooks";
import { useAuth } from "@/contexts/AuthContext";
import { capacityRegionId, capacityRegionLabel } from "@/lib/capacity";

export const CAPACITY_BANNER_DISMISSED_KEY = "sp.capacityBannerDismissed";

function readDismissed(): string | null {
  try {
    return window.localStorage.getItem(CAPACITY_BANNER_DISMISSED_KEY);
  } catch {
    return null;
  }
}

/**
 * CapacityBanner tells a super admin that the last daily scheduling review
 * found a region with too few check workers ("add") or one more than it needs
 * ("remove"). Only a super admin can change the worker pool, so nobody else
 * sees it. Dismissing it hides it until the next daily review.
 */
export function CapacityBanner({ org }: { org: string }) {
  const { t } = useTranslation(["server"]);
  const { user } = useAuth();
  const location = useLocation();
  const isSuperAdmin = Boolean(user?.isSuperAdmin) && !user?.impersonation;
  const { data: last } = useLastSchedulingReview(isSuperAdmin);
  const [dismissed, setDismissed] = useState<string | null>(readDismissed);

  if (!isSuperAdmin || !last) {
    return null;
  }

  // The capacity page itself says the same thing, in more detail.
  if (location.pathname.endsWith("/server/capacity")) {
    return null;
  }

  const flagged = last.regions.filter((r) => r.verdict === "add" || r.verdict === "remove");
  if (flagged.length === 0 || dismissed === last.at) {
    return null;
  }

  const needsMore = flagged.some((r) => r.verdict === "add");
  const dismiss = () => {
    try {
      window.localStorage.setItem(CAPACITY_BANNER_DISMISSED_KEY, last.at);
    } catch {
      // Private mode: the banner just hides for this page view.
    }
    setDismissed(last.at);
  };

  return (
    <Alert
      variant={needsMore ? "warning" : "default"}
      className="mb-3"
      data-testid="capacity-banner"
    >
      <Gauge />
      <AlertTitle className="flex items-start justify-between gap-2">
        <span>{needsMore ? t("server:capacity.banner.titleAdd") : t("server:capacity.banner.titleRemove")}</span>
        <Button
          variant="ghost"
          size="icon"
          className="-mt-1 -mr-2 size-6"
          onClick={dismiss}
          aria-label={t("server:capacity.banner.dismiss")}
          data-testid="capacity-banner-dismiss"
        >
          <X className="size-4" />
        </Button>
      </AlertTitle>
      <AlertDescription>
        <ul className="list-disc pl-4">
          {flagged.map((r) => (
            <li key={capacityRegionId(r)}>
              <FlaggedRegion
                org={org}
                region={r.region}
                organization={r.organization}
                add={r.verdict === "add"}
              />
            </li>
          ))}
        </ul>
        <Link
          to="/orgs/$org/server/capacity"
          params={{ org }}
          className="underline"
          data-testid="capacity-banner-link"
        >
          {t("server:capacity.banner.open")}
        </Link>
      </AlertDescription>
    </Alert>
  );
}

// FlaggedRegion names one flagged region. It holds the region-definitions
// query so that the query only mounts while the banner shows: mounted on every
// page from the org layout, it kept a cached copy alive that pages creating
// regions then read stale.
function FlaggedRegion({
  org,
  region,
  organization,
  add,
}: {
  org: string;
  region: string;
  organization?: string;
  add: boolean;
}) {
  const { t } = useTranslation(["server"]);
  const { data: regionsData } = useRegions(org);

  return (
    <>
      {t(`server:capacity.banner.${add ? "regionAdd" : "regionRemove"}`, {
        region: capacityRegionLabel(t, regionsData?.regions, region, organization, org),
      })}
    </>
  );
}
