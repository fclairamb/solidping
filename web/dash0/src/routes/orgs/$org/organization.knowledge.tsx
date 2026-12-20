import { createFileRoute } from "@tanstack/react-router";

import { KnowledgePanel } from "@/components/knowledge/knowledge-panel";

// The organization's own knowledge (spec 2026-12-11-11): read by everyone,
// written by admins.
export const Route = createFileRoute("/orgs/$org/organization/knowledge")({
  component: OrgKnowledgePage,
});

function OrgKnowledgePage() {
  const { org } = Route.useParams();

  return (
    <div data-testid="org-knowledge-page">
      <KnowledgePanel org={org} scope={{ scopeType: "org" }} />
    </div>
  );
}
