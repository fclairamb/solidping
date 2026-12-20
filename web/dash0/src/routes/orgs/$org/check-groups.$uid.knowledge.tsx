import { createFileRoute, Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { ArrowLeft, BookOpen } from "lucide-react";

import { useCheckGroup } from "@/api/hooks";
import { KnowledgePanel } from "@/components/knowledge/knowledge-panel";
import { GroupTabsWithCount } from "@/components/knowledge/knowledge-tabs-count";
import { PageHeader } from "@/components/shared/page-header";
import { Button } from "@/components/ui/button";

// The Knowledge tab of a check group, the host or system (spec 2026-12-11-11).
export const Route = createFileRoute("/orgs/$org/check-groups/$uid/knowledge")({
  component: GroupKnowledgePage,
});

function GroupKnowledgePage() {
  const { org, uid } = Route.useParams();
  const { t } = useTranslation("checks");
  const { data: group } = useCheckGroup(org, uid);

  return (
    <div className="space-y-6" data-testid="group-knowledge-page">
      <PageHeader
        icon={BookOpen}
        title={t("knowledge.groupTitle", { name: group?.name ?? "" })}
        description={t("knowledge.groupDescription")}
        actions={
          <Button variant="outline" asChild data-testid="group-knowledge-back">
            <Link
              data-testid="group-knowledge-back-anchor"
              to="/orgs/$org/check-groups/$uid/edit"
              params={{ org, uid }}
            >
              <ArrowLeft className="mr-1 h-4 w-4" />
              {t("knowledge.back")}
            </Link>
          </Button>
        }
      />
      <GroupTabsWithCount org={org} uid={uid} active="knowledge" />
      {group && (
        <KnowledgePanel
          org={org}
          scope={{ scopeType: "group", scopeUid: group.uid }}
        />
      )}
    </div>
  );
}
