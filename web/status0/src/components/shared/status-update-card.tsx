import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { useTranslation } from "react-i18next";
import { ExternalLink } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import type { BadgeProps } from "@/components/ui/badge";
import type { StatusUpdatePublicResponse } from "@/api/hooks";
import { localizeGenerated } from "@/lib/localized-text";
import { displayLocale } from "@/lib/display-locale";
import { useNow } from "@/hooks/use-now";

// ALLOWED_SCHEMES defines URL schemes that are safe to render as links.
const ALLOWED_SCHEMES = ["http", "https", "mailto"];

function SafeMarkdown({ content }: { content: string }) {
  const { t } = useTranslation();
  return (
    <ReactMarkdown
      remarkPlugins={[remarkGfm]}
      skipHtml
      components={{
        a: ({ href, children, ...props }) => {
          const scheme = href?.split(":")[0] ?? "";
          if (!ALLOWED_SCHEMES.includes(scheme)) return <>{children}</>;
          // Underlined at rest (Tailwind preflight resets links to inherit,
          // so the prose styles alone don't underline) and an sr-only hint so
          // screen readers announce that the link leaves this page.
          return (
            <a
              href={href}
              rel="noopener noreferrer"
              target="_blank"
              className="underline underline-offset-2"
              {...props}
            >
              {children}
              <span className="sr-only">{t("opensInNewTab")}</span>
            </a>
          );
        },
        // Cap heading depth so update content doesn't disrupt page hierarchy
        h1: "h3",
        h2: "h3",
        h3: "h3",
      }}
    >
      {content}
    </ReactMarkdown>
  );
}

function kindBadgeVariant(kind: string): BadgeProps["variant"] {
  switch (kind) {
    case "investigating":
    case "identified":
      return "warning";
    case "resolved":
      return "success";
    case "monitoring":
      return "default";
    case "maintenance":
    case "info":
    default:
      return "secondary";
  }
}

function kindLabel(kind: string): string {
  if (!kind) return "Update";
  return kind.charAt(0).toUpperCase() + kind.slice(1);
}

// Relative time in the page's language ("5 minutes ago", "il y a 5 minutes").
function formatRelativeTime(dateStr: string, lang: string): string {
  const date = new Date(dateStr);
  const now = new Date();
  const diffMs = now.getTime() - date.getTime();
  const diffMins = Math.floor(diffMs / 60_000);

  if (diffMins < 1) {
    return new Intl.RelativeTimeFormat(lang, { numeric: "auto" }).format(0, "second");
  }
  const rtf = new Intl.RelativeTimeFormat(lang, { numeric: "always" });
  if (diffMins < 60) return rtf.format(-diffMins, "minute");

  const diffHours = Math.floor(diffMins / 60);
  if (diffHours < 24) return rtf.format(-diffHours, "hour");

  return rtf.format(-Math.floor(diffHours / 24), "day");
}

/**
 * Absolute timestamp for the <time> element's title: page language, with a
 * timezone abbreviation so visitors can tell when "in 2 hours" actually is.
 */
function formatAbsoluteTime(dateStr: string, lang: string): string {
  const date = new Date(dateStr);
  if (Number.isNaN(date.getTime())) return dateStr;
  return date.toLocaleString(lang, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    timeZoneName: "short",
  });
}

/**
 * "card" (default): full chrome — rounded border, surface background, own
 * padding. "plain": no chrome/padding, for embedding inside a container that
 * already provides them (e.g. StatusUpdateThreadList's own `p-4` row nested
 * in an already-bordered incident card or "Incident thread" section).
 * Everything else — id/scroll anchor, header row, badges, hardened Markdown
 * body, "Read more" link, and all data-testid hooks — is unchanged.
 */
export type StatusUpdateCardVariant = "card" | "plain";

interface StatusUpdateCardProps {
  update: StatusUpdatePublicResponse;
  variant?: StatusUpdateCardVariant;
}

export function StatusUpdateCard({
  update,
  variant = "card",
}: StatusUpdateCardProps) {
  const { t, i18n } = useTranslation();
  // Re-render at least every 30 s so the relative timestamp stays fresh even
  // when the page's own polling is off (refreshIntervalSeconds: 0).
  useNow();
  const exists = (key: string) => i18n.exists(key);
  const lang = displayLocale(i18n);
  const body = localizeGenerated(t, exists, update.bodyI18n, update.bodyMarkdown, {
    translations: update.translations,
    field: "body",
    language: lang,
  });
  // Known kinds share the incident-state labels; an unknown one falls back to
  // its capitalized raw value.
  const kind = t(`incidentState.${update.kind || "info"}`, {
    defaultValue: kindLabel(update.kind),
  });
  return (
    <div
      id={`update-${update.uid}`}
      className={
        variant === "plain"
          ? "scroll-mt-24 space-y-2"
          : "scroll-mt-24 rounded-lg border border-border bg-card p-4 space-y-2"
      }
    >
      {/* Header row: title (left) + kind badge + timestamp (right) */}
      <div className="flex items-start justify-between gap-2 flex-wrap">
        <h3
          className="text-sm font-semibold text-foreground min-w-0 break-words"
          data-testid="status-update-title"
        >
          {localizeGenerated(t, exists, update.titleI18n, update.title, {
            translations: update.translations,
            field: "title",
            language: lang,
          })}
        </h3>
        {/* translate="no" on both: the kind label flips
            investigating → identified → resolved as the incident progresses,
            and the relative timestamp is recomputed on every render, so React
            rewrites these text nodes while their elements are reused. Neither
            is operator-authored. See NO_TRANSLATE in status-page-view.tsx. */}
        <div className="flex items-center gap-2 shrink-0">
          <Badge
            variant={kindBadgeVariant(update.kind)}
            aria-label={t("status.updateKindLabel", { kind })}
            data-testid="status-update-kind"
            translate="no"
          >
            {kind}
          </Badge>
          <time
            dateTime={update.publishedAt}
            title={formatAbsoluteTime(update.publishedAt, lang)}
            className="text-xs text-muted-foreground"
            data-testid="status-update-time"
            translate="no"
          >
            {formatRelativeTime(update.publishedAt, displayLocale(i18n))}
          </time>
        </div>
      </div>

      {/* Body markdown */}
      {body && (
        <div
          className="prose prose-sm max-w-none text-sm text-foreground [&>*:last-child]:mb-0"
          data-testid="status-update-body"
        >
          <SafeMarkdown content={body} />
        </div>
      )}

      {/* Component impact changes (spec 2026-12-03-03) */}
      {update.componentChanges && update.componentChanges.length > 0 && (
        <ul
          className="mt-1 space-y-0.5 text-sm text-muted-foreground"
          data-testid="status-update-component-changes"
          translate="no"
        >
          {update.componentChanges.map((change) => (
            <li
              key={`${change.resourceUid}-${change.to}`}
              data-testid="status-update-component-change"
              data-impact-from={change.from}
              data-impact-to={change.to}
            >
              {t("componentChange", {
                name: change.name,
                from: t(`impact.${change.from}`),
                to: t(`impact.${change.to}`),
              })}
            </li>
          ))}
        </ul>
      )}

      {/* Optional "Read more" link */}
      {update.linkUrl && (
        <a
          href={update.linkUrl}
          rel="noopener noreferrer"
          target="_blank"
          className="inline-flex min-h-6 items-center gap-1.5 text-xs text-primary hover:underline"
        >
          {t("status.readMore")}
          <ExternalLink className="h-3 w-3" aria-hidden="true" />
          <span className="sr-only">{t("opensInNewTab")}</span>
        </a>
      )}
    </div>
  );
}
