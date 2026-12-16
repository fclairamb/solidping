import { Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { FlaskConical } from "lucide-react";

import { useSampleChecks } from "@/api/hooks";
import { isPausedSample, liveSampleCount } from "@/components/checks/sample";

/**
 * One line under the dashboard KPIs while the org has first-boot samples
 * (spec 2026-12-16-22): how many, how many could not run here, both linking to
 * the checks list filtered on the samples. No button: removing them lives on
 * the checks list.
 */
export function SamplesLine({ org, count, paused }: { org: string; count: number; paused: number }) {
  const { t } = useTranslation("dashboard");
  if (count <= 0) return null;

  const linkClass = "text-primary hover:underline";
  return (
    <p
      className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm text-muted-foreground"
      data-testid="dashboard-samples-line"
    >
      <FlaskConical className="h-4 w-4 shrink-0" aria-hidden="true" />
      <Link
        to="/orgs/$org/checks"
        params={{ org }}
        search={{ sample: true }}
        className={linkClass}
        data-testid="dashboard-samples-link"
      >
        {t("samples.count", { count })}
      </Link>
      {paused > 0 && (
        <>
          <span aria-hidden="true">·</span>
          <Link
            to="/orgs/$org/checks"
            params={{ org }}
            search={{ sample: true }}
            className={linkClass}
            data-testid="dashboard-samples-paused-link"
          >
            {t("samples.paused", { count: paused })}
          </Link>
        </>
      )}
    </p>
  );
}

/** {@link SamplesLine} fed from the org's sample checks. */
export function DashboardSamplesLine({ org, count }: { org: string; count: number }) {
  const samples = useSampleChecks(org, count > 0);
  const paused = (samples.data ?? []).filter(isPausedSample).length;
  return <SamplesLine org={org} count={liveSampleCount(count, samples.data)} paused={paused} />;
}
