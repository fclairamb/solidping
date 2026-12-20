import type { ReactNode } from "react";
import { Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { BookOpen, LayoutDashboard, Settings2 } from "lucide-react";

import { cn } from "@/lib/utils";

// The tab bar of the check and group pages (spec 2026-12-11-11, decision Q2):
// Knowledge sits next to the page itself, visible without opening a menu.
// Each tab is a link to its own route, so a tab can be bookmarked and shared.

type Active = "main" | "knowledge";

/** The count of notes AI agents wrote that wait for a person (spec 2026-12-11-12). */
function ToValidateBadge({ count, testId }: { count?: number; testId: string }) {
  const { t } = useTranslation("checks");
  if (!count) return null;
  return (
    <span
      className="rounded-full bg-amber-500/15 px-1.5 text-xs font-semibold text-amber-700 dark:text-amber-400"
      title={t("knowledge.review.badge", { count })}
      data-testid={testId}
    >
      {count}
    </span>
  );
}

const tabClass = (active: boolean) =>
  cn(
    "inline-flex items-center gap-2 border-b-2 px-3 py-2 text-sm font-medium transition-colors",
    active
      ? "border-primary text-foreground"
      : "border-transparent text-muted-foreground hover:text-foreground",
  );

function TabBar({ testId, children }: { testId: string; children: ReactNode }) {
  return (
    <nav className="flex gap-1 border-b" role="tablist" data-testid={testId}>
      {children}
    </nav>
  );
}

export function CheckTabs({
  org,
  checkUid,
  active,
  toValidate,
}: {
  org: string;
  checkUid: string;
  active: Active;
  /** Notes of AI agents to validate on this check. */
  toValidate?: number;
}) {
  const { t } = useTranslation("checks");
  return (
    <TabBar testId="check-tabs">
      <Link
        to="/orgs/$org/checks/$checkUid"
        params={{ org, checkUid }}
        role="tab"
        aria-selected={active === "main"}
        className={tabClass(active === "main")}
        data-testid="check-tab-overview"
      >
        <LayoutDashboard className="h-4 w-4" />
        {t("knowledge.tabOverview")}
      </Link>
      <Link
        to="/orgs/$org/checks/$checkUid/knowledge"
        params={{ org, checkUid }}
        role="tab"
        aria-selected={active === "knowledge"}
        className={tabClass(active === "knowledge")}
        data-testid="check-tab-knowledge"
      >
        <BookOpen className="h-4 w-4" />
        {t("knowledge.tab")}
        <ToValidateBadge count={toValidate} testId="check-tab-knowledge-badge" />
      </Link>
    </TabBar>
  );
}

export function GroupTabs({
  org,
  uid,
  active,
  toValidate,
}: {
  org: string;
  uid: string;
  active: Active;
  /** Notes of AI agents to validate on this group. */
  toValidate?: number;
}) {
  const { t } = useTranslation("checks");
  return (
    <TabBar testId="group-tabs">
      <Link
        to="/orgs/$org/check-groups/$uid/edit"
        params={{ org, uid }}
        role="tab"
        aria-selected={active === "main"}
        className={tabClass(active === "main")}
        data-testid="group-tab-details"
      >
        <Settings2 className="h-4 w-4" />
        {t("knowledge.tabDetails")}
      </Link>
      <Link
        to="/orgs/$org/check-groups/$uid/knowledge"
        params={{ org, uid }}
        role="tab"
        aria-selected={active === "knowledge"}
        className={tabClass(active === "knowledge")}
        data-testid="group-tab-knowledge"
      >
        <BookOpen className="h-4 w-4" />
        {t("knowledge.tab")}
        <ToValidateBadge count={toValidate} testId="group-tab-knowledge-badge" />
      </Link>
    </TabBar>
  );
}
