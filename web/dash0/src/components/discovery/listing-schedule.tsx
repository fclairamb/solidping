// When a check lists (spec 2026-12-19-05): "Listed every 15 minutes", or
// "Listed on demand" for a check whose schedule is manual.
import { useTranslation } from "react-i18next";

import { DISCOVERY_PERIODS, discoverySettingsFrom } from "@/lib/discovery-from-checks";

export function ListingSchedule({
  config,
  className,
  "data-testid": testId,
}: {
  config: Record<string, unknown> | undefined;
  className?: string;
  "data-testid"?: string;
}) {
  const { t } = useTranslation("discovery");
  const settings = discoverySettingsFrom(config);
  const known = DISCOVERY_PERIODS.some((p) => p.value === settings.period);
  const label =
    settings.schedule === "manual"
      ? t("schedule.onDemand")
      : t("schedule.every", {
          period: known ? t(`form.periods.${settings.period}`) : settings.period,
        });
  return (
    <span className={className} data-testid={testId} data-schedule={settings.schedule}>
      {label}
    </span>
  );
}
