// Single source of truth for how a check / availability status is rendered on
// the public status page (status0). Every status surface — the status hero,
// resource dots and badges, the availability bars, and the response-time
// chart — routes through statusStyle() so the warning/degraded amber
// treatment stays consistent.
//
// Two distinct amber states:
//   - "warning"  — the live current status ("up, but something to report").
//   - "degraded" — the aggregated rollup status (a window had warning(s) but
//                  no dominating failure).
// Both render amber; they differ only in their label.

import type { StatusPageResource } from "@/api/hooks";

export type BadgeVariant =
  | "success"
  | "warning"
  | "destructive"
  | "secondary"
  | "info";

export interface StatusStyle {
  // Tailwind background class for solid swatches (dots, badges).
  color: string;
  // The same solid colour as a CSS colour value, for SVG `fill`. The
  // availability bar is drawn rather than laid out (see lib/segment-layout.ts),
  // and an SVG shape cannot wear a `bg-*` class.
  barFill: string;
  // recharts / inline SVG fill colour (hex), neutral when not down.
  chartColor: string;
  // Badge variant from components/ui/badge.tsx.
  badgeVariant: BadgeVariant;
  // i18n label key (top-level status.json key, e.g. "degraded").
  labelKey: string;
  // True when this status reads as a hard failure (down / error).
  isDown: boolean;
  // Tailwind classes for the full-width hero banner: border + tinted gradient
  // fill. Ported from dash0's OverallStatusBanner
  // (web/dash0/src/components/dashboard/dashboard-page.tsx) so the operator
  // console and the public page announce a state the same way. Only the
  // page-level rollup uses these; per-resource rows never render a banner.
  bannerSurface: string;
  // Tailwind text colour for the banner headline.
  bannerTitle: string;
  // Tailwind classes for the trailing pill on the banner.
  bannerPill: string;
  // --- TV / wallboard mode (spec 2026-08-29-08) ---
  //
  // The same status vocabulary, rendered for a 4 m reading distance instead of
  // 40 cm: a whole-viewport tinted surface rather than a slim banner.
  //
  // Committed to a DARK ground on purpose, independent of the visitor's theme.
  // A wallboard is a fixed installation that runs 24/7, and a full-brightness
  // light-green wash is both glaring in an office and hard on the panel. The
  // tint is therefore a dark base with the status colour mixed in, which keeps
  // the three states unmistakably different without lighting up the room.
  //
  // Colour is never the only carrier — every consumer pairs these with the
  // status icon and the status word, because roughly one man in twelve cannot
  // separate this green from this red.
  tvSurface: string;
  // Text/icon colour for the headline on that surface.
  tvAccent: string;
  // Border/edge treatment for cards sitting on the surface.
  tvCard: string;
}

const NEUTRAL_CHART = "transparent";
// Themed via CSS custom properties rather than hex literals, so the
// availability/response-time SVG fills track light and dark like every other
// surface. `var()` is legal in an SVG `fill`, and the tokens are defined on
// :root in index.css, so these resolve wherever the chart is mounted.
const DOWN_CHART = "var(--status-error)";
const WARNING_CHART = "var(--status-warning)";

export function statusStyle(status: string | undefined | null): StatusStyle {
  switch (status) {
    case "ok":
    case "up":
    case "operational":
      return {
        color: "bg-status-ok",
        barFill: "var(--status-ok)",
        chartColor: NEUTRAL_CHART,
        badgeVariant: "success",
        labelKey: "operational",
        tvSurface: "bg-[oklch(0.19_0.05_150)] text-[oklch(0.95_0.02_150)]",
        tvAccent: "text-[oklch(0.86_0.17_150)]",
        tvCard: "border-[oklch(0.42_0.09_150)] bg-[oklch(0.24_0.05_150)]",
        bannerSurface:
          "border-status-ok/25 bg-gradient-to-r from-status-ok/[0.10] via-status-ok/[0.04] to-transparent",
        bannerTitle: "text-status-ok-foreground",
        bannerPill:
          "border-status-ok/25 bg-status-ok/10 text-status-ok-foreground",
        isDown: false,
      };
    case "warning":
      return {
        color: "bg-status-warning",
        barFill: "var(--status-warning)",
        chartColor: WARNING_CHART,
        badgeVariant: "warning",
        labelKey: "warning",
        tvSurface: "bg-[oklch(0.21_0.05_85)] text-[oklch(0.96_0.02_85)]",
        tvAccent: "text-[oklch(0.88_0.16_85)]",
        tvCard: "border-[oklch(0.45_0.09_85)] bg-[oklch(0.26_0.05_85)]",
        bannerSurface:
          "border-status-warning/30 bg-gradient-to-r from-status-warning/[0.12] via-status-warning/[0.05] to-transparent",
        bannerTitle: "text-status-warning-foreground",
        bannerPill:
          "border-status-warning/30 bg-status-warning/15 text-status-warning-foreground",
        isDown: false,
      };
    case "degraded":
      return {
        color: "bg-status-warning",
        barFill: "var(--status-warning)",
        chartColor: WARNING_CHART,
        badgeVariant: "warning",
        labelKey: "degraded",
        tvSurface: "bg-[oklch(0.21_0.05_85)] text-[oklch(0.96_0.02_85)]",
        tvAccent: "text-[oklch(0.88_0.16_85)]",
        tvCard: "border-[oklch(0.45_0.09_85)] bg-[oklch(0.26_0.05_85)]",
        bannerSurface:
          "border-status-warning/30 bg-gradient-to-r from-status-warning/[0.12] via-status-warning/[0.05] to-transparent",
        bannerTitle: "text-status-warning-foreground",
        bannerPill:
          "border-status-warning/30 bg-status-warning/15 text-status-warning-foreground",
        isDown: false,
      };
    case "abandoned":
      // Reaper-minted: nothing was ever reported for the attempt (our side
      // died, not the target). Excluded from availability everywhere, so it
      // reads neutral — never as an outage (spec 2026-08-18-10).
      return {
        color: "bg-status-neutral",
        barFill: "var(--status-neutral)",
        chartColor: NEUTRAL_CHART,
        badgeVariant: "secondary",
        labelKey: "abandoned",
        tvSurface: "bg-[oklch(0.19_0.01_250)] text-[oklch(0.93_0.01_250)]",
        tvAccent: "text-[oklch(0.80_0.02_250)]",
        tvCard: "border-[oklch(0.38_0.01_250)] bg-[oklch(0.24_0.01_250)]",
        bannerSurface:
          "border-border bg-gradient-to-r from-muted/60 via-muted/25 to-transparent",
        bannerTitle: "text-foreground",
        bannerPill: "border-border bg-muted text-muted-foreground",
        isDown: false,
      };
    case "stale":
      // A component nobody is measuring right now (spec 2026-09-25-02): no
      // real result for max(3 × period, 5 min). Neutral, labelled "No data" —
      // never "operational", which is the whole point of the status.
      return {
        color: "bg-status-neutral",
        barFill: "var(--status-neutral)",
        chartColor: NEUTRAL_CHART,
        badgeVariant: "secondary",
        labelKey: "noData",
        tvSurface: "bg-[oklch(0.19_0.01_250)] text-[oklch(0.93_0.01_250)]",
        tvAccent: "text-[oklch(0.80_0.02_250)]",
        tvCard: "border-[oklch(0.38_0.01_250)] bg-[oklch(0.24_0.01_250)]",
        bannerSurface:
          "border-border bg-gradient-to-r from-muted/60 via-muted/25 to-transparent",
        bannerTitle: "text-foreground",
        bannerPill: "border-border bg-muted text-muted-foreground",
        isDown: false,
      };
    case "partial":
      // A declared partial outage (spec 2026-12-03-03): orange, between the
      // amber of degraded and the red of down. Only an operator's declaration
      // produces it.
      return {
        color: "bg-status-partial",
        barFill: "var(--status-partial)",
        chartColor: "var(--status-partial)",
        badgeVariant: "warning",
        labelKey: "partialOutage",
        tvSurface: "bg-[oklch(0.21_0.06_50)] text-[oklch(0.96_0.02_50)]",
        tvAccent: "text-[oklch(0.85_0.16_50)]",
        tvCard: "border-[oklch(0.45_0.11_50)] bg-[oklch(0.26_0.06_50)]",
        bannerSurface:
          "border-status-partial/30 bg-gradient-to-r from-status-partial/[0.12] via-status-partial/[0.05] to-transparent",
        bannerTitle: "text-status-partial-foreground",
        bannerPill:
          "border-status-partial/30 bg-status-partial/15 text-status-partial-foreground",
        isDown: false,
      };
    case "error":
    case "down":
      return {
        color: "bg-status-error",
        barFill: "var(--status-error)",
        chartColor: DOWN_CHART,
        badgeVariant: "destructive",
        labelKey: "outage",
        tvSurface: "bg-[oklch(0.20_0.07_25)] text-[oklch(0.96_0.02_25)]",
        tvAccent: "text-[oklch(0.83_0.18_25)]",
        tvCard: "border-[oklch(0.44_0.13_25)] bg-[oklch(0.26_0.08_25)]",
        bannerSurface:
          "border-status-error/30 bg-gradient-to-r from-status-error/[0.12] via-status-error/[0.05] to-transparent",
        bannerTitle: "text-status-error-foreground",
        bannerPill:
          "border-status-error/30 bg-status-error/15 text-status-error-foreground",
        isDown: true,
      };
    // Page-level rollup only (spec 2026-08-08-05) — no individual check ever
    // reports this status itself, but the page-level overallStatus does when
    // a resource is inside an active maintenance window. Blue/info, distinct
    // from the amber warning/degraded treatment: maintenance is planned, not
    // a fault.
    case "maintenance":
      return {
        color: "bg-primary",
        barFill: "var(--primary)",
        chartColor: NEUTRAL_CHART,
        badgeVariant: "info",
        labelKey: "underMaintenance",
        tvSurface: "bg-[oklch(0.19_0.05_250)] text-[oklch(0.95_0.02_250)]",
        tvAccent: "text-[oklch(0.80_0.14_250)]",
        tvCard: "border-[oklch(0.42_0.10_250)] bg-[oklch(0.25_0.06_250)]",
        bannerSurface:
          "border-primary/25 bg-gradient-to-r from-primary/[0.10] via-primary/[0.04] to-transparent",
        bannerTitle: "text-primary",
        bannerPill: "border-primary/25 bg-primary/10 text-primary",
        isDown: false,
      };
    default:
      // Also covers the page-level "unknown" rollup (spec 2026-08-08-05,
      // no resource has a usable status yet) — same muted/gray treatment as
      // an individual resource with no live data. The hero renders its own
      // "Status Unknown" label text; this default's labelKey stays
      // "unknown" for the per-resource case.
      return {
        color: "bg-status-neutral",
        barFill: "var(--status-neutral)",
        chartColor: NEUTRAL_CHART,
        badgeVariant: "secondary",
        labelKey: "unknown",
        tvSurface: "bg-[oklch(0.19_0.01_250)] text-[oklch(0.93_0.01_250)]",
        tvAccent: "text-[oklch(0.80_0.02_250)]",
        tvCard: "border-[oklch(0.38_0.01_250)] bg-[oklch(0.24_0.01_250)]",
        bannerSurface:
          "border-border bg-gradient-to-r from-muted/60 via-muted/25 to-transparent",
        bannerTitle: "text-foreground",
        bannerPill: "border-border bg-muted text-muted-foreground",
        isDown: false,
      };
  }
}

// --- Incident publication severity (spec 2026-08-19-08) ----------------------

/**
 * Visual treatment for an incident publication's severity badge.
 *
 * This is the SINGLE source of truth for severity colour, for the same reason
 * statusStyle() is for status colour: the top banner, the incident cards and
 * the per-resource "affected" badge must agree, and three ad-hoc palettes on
 * one page defeat a reader's ability to judge severity from colour alone.
 *
 * It deliberately reuses the existing status-* design tokens rather than
 * introducing a fourth colour ramp — minor reads like a warning, major and
 * critical like a failure, with critical carrying the heavier fill.
 */
export interface SeverityStyle {
  /** Card surface for one incident entry. */
  cardSurface: string;
  /** Banner classes, matching StatusStyle's three banner fields. */
  bannerSurface: string;
  bannerTitle: string;
  bannerPill: string;
  badgeVariant: BadgeVariant;
  /** i18n key under `incidentSeverity`. */
  labelKey: string;
}

const SEVERITY_STYLES: Record<string, SeverityStyle> = {
  minor: {
    cardSurface: "border-status-warning/30 bg-status-warning/[0.07]",
    bannerSurface:
      "border-status-warning/30 bg-gradient-to-r from-status-warning/[0.12] via-status-warning/[0.05] to-transparent",
    bannerTitle: "text-status-warning-foreground",
    bannerPill:
      "border-status-warning/30 bg-status-warning/15 text-status-warning-foreground",
    badgeVariant: "warning",
    labelKey: "incidentSeverity.minor",
  },
  major: {
    cardSurface: "border-status-error/25 bg-status-error/[0.06]",
    bannerSurface:
      "border-status-error/25 bg-gradient-to-r from-status-error/[0.10] via-status-error/[0.04] to-transparent",
    bannerTitle: "text-status-error-foreground",
    bannerPill:
      "border-status-error/25 bg-status-error/10 text-status-error-foreground",
    badgeVariant: "destructive",
    labelKey: "incidentSeverity.major",
  },
  critical: {
    cardSurface: "border-status-error/45 bg-status-error/[0.12]",
    bannerSurface:
      "border-status-error/45 bg-gradient-to-r from-status-error/[0.18] via-status-error/[0.08] to-transparent",
    bannerTitle: "text-status-error-foreground",
    bannerPill:
      "border-status-error/45 bg-status-error/20 text-status-error-foreground",
    badgeVariant: "destructive",
    labelKey: "incidentSeverity.critical",
  },
};

/**
 * Returns the treatment for a severity, or null when the operator graded the
 * incident with none. Null is meaningful and must not be defaulted: guessing a
 * severity would put words in the operator's mouth, so an ungraded incident
 * renders neutral and leaves the banner on its rollup colour.
 */
export function severityStyle(
  severity: string | undefined | null,
): SeverityStyle | null {
  if (!severity) return null;

  return SEVERITY_STYLES[severity] ?? null;
}

// SEVERITY_RANK orders severities so a page with several open incidents can
// colour its banner by the WORST one. Anything ungraded ranks below every
// graded severity.
const SEVERITY_RANK: Record<string, number> = {
  minor: 1,
  major: 2,
  critical: 3,
};

/**
 * Returns the highest-ranked severity among the given incidents, or null when
 * none of them carries one.
 */
export function highestSeverity(
  severities: (string | undefined)[],
): string | null {
  let best: string | null = null;
  let bestRank = 0;

  for (const severity of severities) {
    if (!severity) continue;
    const rank = SEVERITY_RANK[severity] ?? 0;
    if (rank > bestRank) {
      bestRank = rank;
      best = severity;
    }
  }

  return best;
}

/**
 * The status a declared component impact renders as (spec 2026-12-03-03):
 * degraded performance is degraded, a partial outage is partial, a major
 * outage is down.
 */
export function impactStatus(impact: string | undefined | null): string {
  switch (impact) {
    case "degraded_performance":
      return "degraded";
    case "partial_outage":
      return "partial";
    case "major_outage":
      return "down";
    default:
      return "operational";
  }
}

/**
 * True when a resource's status is the frozen one of a disabled check (issue
 * #1729). An impact an open incident declares is a person's word, not a probe's:
 * it stays live, as in the server's rollup.
 */
export function isDisabled(
  resource: Pick<StatusPageResource, "check" | "impact">,
): boolean {
  const declared = resource.impact && resource.impact !== "operational";

  return !declared && (resource.check?.disabled ?? false);
}

/** The four impact levels, mildest first, for legends. */
export const IMPACT_LEVELS = [
  "operational",
  "degraded_performance",
  "partial_outage",
  "major_outage",
] as const;
