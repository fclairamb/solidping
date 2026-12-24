import { useEffect, useRef } from "react";
import { useTranslation } from "react-i18next";
import { isNotFoundError } from "@/api/hooks";

interface StatusPageErrorProps {
  /** The React Query error from the page read; undefined means no answer at all. */
  error: unknown;
  /** Refetches the page read — wired to the Retry button in the transient state. */
  onRetry: () => void;
}

/**
 * Full-screen error state for a status page that failed to load.
 *
 * The two modes mean opposite things, and mixing them up lies to the visitor:
 *
 * - A 404 is a STATEMENT from the API — this page does not exist, is disabled,
 *   or is private — so the not-found screen replaces the page.
 * - Anything else (5xx, timeout, dropped connection) says nothing about the
 *   page at all, so it renders as a transient outage with a Retry button
 *   instead of claiming the page is gone.
 *
 * A missing error (query settled without data or an error, e.g. the read was
 * disabled) keeps the not-found screen: the visitor asked for a page the app
 * could not produce.
 */
export function StatusPageError({ error, onRetry }: StatusPageErrorProps) {
  const { t } = useTranslation();
  const headingRef = useRef<HTMLHeadingElement>(null);

  // This screen replaces the whole page, so move focus to its heading once
  // mounted (a full-page swap otherwise leaves focus on <body>).
  useEffect(() => {
    headingRef.current?.focus();
  }, []);

  if (isNotFoundError(error)) {
    return (
      <div className="min-h-screen flex items-center justify-center">
        <div className="text-center">
          <h1
            ref={headingRef}
            tabIndex={-1}
            className="text-2xl font-bold focus:outline-none"
            data-testid="status-page-not-found"
          >
            {t("statusPageNotFound")}
          </h1>
          <p className="mt-2 text-muted-foreground">
            {t("statusPageNotFoundDescription")}
          </p>
        </div>
      </div>
    );
  }

  return (
    <div
      data-testid="status-page-unavailable"
      className="min-h-screen flex items-center justify-center"
    >
      <div className="text-center">
        {/* Keep the assertive live region on the text only; a focusable Retry
            button inside role="alert" would be re-announced as part of the
            atomic alert. */}
        <div role="alert">
          <h1
            ref={headingRef}
            tabIndex={-1}
            className="text-2xl font-bold focus:outline-none"
          >
            {t("temporarilyUnavailable")}
          </h1>
          <p className="mt-2 text-muted-foreground">
            {t("temporarilyUnavailableDescription")}
          </p>
        </div>
        <button
          type="button"
          onClick={onRetry}
          className="mt-6 rounded border px-4 py-2 text-sm font-medium"
          data-testid="status-page-retry"
        >
          {t("retry")}
        </button>
      </div>
    </div>
  );
}
