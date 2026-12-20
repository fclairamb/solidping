import { createFileRoute, Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { ArrowLeft, BookOpen } from "lucide-react";

import { useCheck } from "@/api/hooks";
import { KnowledgePanel } from "@/components/knowledge/knowledge-panel";
import { CheckTabsWithCount } from "@/components/knowledge/knowledge-tabs-count";
import { PageHeader } from "@/components/shared/page-header";
import { Button } from "@/components/ui/button";

// The Knowledge tab of a check (spec 2026-12-11-11): its context, its notes and
// what the agent sees when an incident of it is handed off.
export const Route = createFileRoute("/orgs/$org/checks/$checkUid/knowledge")({
  component: CheckKnowledgePage,
});

function CheckKnowledgePage() {
  const { org, checkUid } = Route.useParams();
  const { t } = useTranslation("checks");
  const { data: check } = useCheck(org, checkUid);
  const uid = check?.uid ?? checkUid;

  return (
    <div className="space-y-6" data-testid="check-knowledge-page">
      <PageHeader
        icon={BookOpen}
        title={t("knowledge.checkTitle", {
          name: check?.name || check?.slug || "",
        })}
        description={t("knowledge.checkDescription")}
        actions={
          <Button variant="outline" asChild data-testid="check-knowledge-back">
            <Link
              data-testid="check-knowledge-back-anchor"
              to="/orgs/$org/checks/$checkUid"
              params={{ org, checkUid }}
            >
              <ArrowLeft className="mr-1 h-4 w-4" />
              {t("knowledge.back")}
            </Link>
          </Button>
        }
      />
      <CheckTabsWithCount org={org} checkUid={checkUid} active="knowledge" />
      {check && (
        <KnowledgePanel
          org={org}
          scope={{ scopeType: "check", scopeUid: uid }}
          checkUid={uid}
        />
      )}
    </div>
  );
}
