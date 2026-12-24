import { useTranslation } from "react-i18next";
import { Badge } from "@/components/ui/badge";
import type { PublicMaintenance, PublicMaintenanceBlocks } from "@/api/hooks";
import { maintenanceHint } from "@/lib/upcoming-maintenance";
import { displayLocale } from "@/lib/display-locale";

// timeZoneName cannot be combined with dateStyle/timeStyle (Intl throws).
const RANGE_OPTS: Intl.DateTimeFormatOptions = {
  year: "numeric",
  month: "short",
  day: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  timeZoneName: "short",
};

function formatRange(startsAt: string, endsAt: string, lang: string): string {
  const start = new Date(startsAt);
  const end = new Date(endsAt);
  if (Number.isNaN(start.getTime()) || Number.isNaN(end.getTime())) {
    return `${startsAt} - ${endsAt}`;
  }
  // Page language + timezone abbreviation, matching the incident timestamps.
  return `${start.toLocaleString(lang, RANGE_OPTS)} - ${end.toLocaleString(lang, RANGE_OPTS)}`;
}

function formatEnd(endsAt: string, lang: string): string {
  const end = new Date(endsAt);
  return Number.isNaN(end.getTime())
    ? endsAt
    : end.toLocaleString(lang, RANGE_OPTS);
}

type Kind = "ongoing" | "upcoming" | "past";

/**
 * One maintenance block (ongoing, upcoming or past). Renders nothing when it
 * has no entries. The description is operator-authored plain text: rendered as
 * text, never as markdown or HTML.
 */
function MaintenanceBlock({
  kind,
  items,
}: {
  kind: Kind;
  items: PublicMaintenance[] | undefined;
}) {
  const { t, i18n } = useTranslation();
  const lang = displayLocale(i18n);

  if (!items || items.length === 0) return null;

  const heading = t(
    kind === "ongoing"
      ? "maintenanceOngoing"
      : kind === "upcoming"
        ? "maintenanceUpcoming"
        : "maintenancePast",
  );

  return (
    <section
      aria-label={heading}
      className="space-y-3"
      data-testid={`maintenance-${kind}`}
    >
      <h2 className="text-lg font-semibold">{heading}</h2>
      <div className="space-y-3">
        {items.map((item) => {
          const hint = maintenanceHint(item.active, item.startsAt);
          const resources = item.affectedResources ?? [];
          return (
            <article
              key={`${item.uid}-${item.startsAt}`}
              className="rounded-lg border p-4"
              data-testid={`maintenance-${kind}-item`}
            >
              <div className="flex flex-wrap items-center gap-2">
                <h3 className="font-medium">{item.title}</h3>
                {kind === "ongoing" && (
                  <Badge
                    variant="warning"
                    data-testid="maintenance-active-badge"
                  >
                    {t("maintenanceInProgress")}
                  </Badge>
                )}
              </div>
              <p className="text-sm text-muted-foreground">
                {kind === "ongoing" ? (
                  <>
                    {t("maintenanceEndsAt", { when: formatEnd(item.endsAt, lang) })}
                  </>
                ) : (
                  formatRange(item.startsAt, item.endsAt, lang)
                )}
                {kind === "upcoming" && (
                  <> ({t(hint.key, { count: hint.count })})</>
                )}
              </p>
              {item.description && (
                <p className="mt-2 whitespace-pre-line text-sm">
                  {item.description}
                </p>
              )}
              {resources.length > 0 && (
                <p className="mt-2 text-sm text-muted-foreground">
                  {t("maintenanceAffects", { resources: resources.join(", ") })}
                </p>
              )}
            </article>
          );
        })}
      </div>
    </section>
  );
}

/**
 * The page's maintenance blocks (spec 2026-12-01-03): ongoing, upcoming and
 * past, each hidden when empty. `legacy` is the pre-0.61 flat list, used only
 * when talking to an older server that has no `maintenance` object.
 */
export function MaintenanceBlocks({
  blocks,
  legacy,
}: {
  blocks: PublicMaintenanceBlocks | undefined;
  legacy?: PublicMaintenance[];
}) {
  const effective: PublicMaintenanceBlocks | undefined =
    blocks ??
    (legacy
      ? {
          ongoing: legacy.filter((m) => m.active),
          upcoming: legacy.filter((m) => !m.active),
          past: [],
        }
      : undefined);

  if (!effective) return null;

  const empty =
    effective.ongoing.length + effective.upcoming.length + effective.past.length === 0;
  if (empty) return null;

  return (
    <div className="mt-6 mb-6 space-y-6" data-testid="maintenance-blocks">
      <MaintenanceBlock kind="ongoing" items={effective.ongoing} />
      <MaintenanceBlock kind="upcoming" items={effective.upcoming} />
      <MaintenanceBlock kind="past" items={effective.past} />
    </div>
  );
}
