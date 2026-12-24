import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { ArrowLeft } from "lucide-react";
import { toast } from "sonner";
import { useCreateStatusUpdate } from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { cleanTranslations } from "@/lib/localized-text";
import {
  StatusUpdateForm,
  type StatusUpdateFormData,
} from "@/components/shared/status-update-form";

export const Route = createFileRoute("/orgs/$org/status-updates/new")({
  component: NewStatusUpdatePage,
});

function NewStatusUpdatePage() {
  const { t } = useTranslation(["statusUpdates", "common"]);
  useDocumentTitle(t("statusUpdates:newStatusUpdate"));
  const { org } = Route.useParams();
  const navigate = useNavigate();
  const createMutation = useCreateStatusUpdate(org);

  const handleSubmit = async (data: StatusUpdateFormData) => {
    const cleaned = cleanTranslations(data.translations);
    const hasTranslations = Object.keys(cleaned).length > 0;
    await createMutation.mutateAsync({
      statusPageUid: data.statusPageUid,
      kind: data.kind,
      title: data.title,
      bodyMarkdown: data.bodyMarkdown,
      linkUrl: data.linkUrl || undefined,
      publishedAt: data.publishedAt
        ? new Date(data.publishedAt).toISOString()
        : undefined,
      sectionUid: data.sectionUid !== "none" ? data.sectionUid : undefined,
      checkUid: data.checkUid !== "none" ? data.checkUid : undefined,
      translations: hasTranslations ? cleaned : undefined,
    });
    toast.success(t("statusUpdates:toast.created"));
    navigate({ to: "/orgs/$org/status-updates", params: { org } });
  };

  return (
    <div className="space-y-6 max-w-2xl">
      <div className="flex items-start justify-between gap-4">
        <h1 className="text-xl font-semibold tracking-tight sm:text-2xl">
          {t("statusUpdates:newStatusUpdate")}
        </h1>
        <Button asChild variant="ghost" size="icon" aria-label={t("common:back")}>
          <Link to="/orgs/$org/status-updates" params={{ org }}>
            <ArrowLeft />
          </Link>
        </Button>
      </div>
      <StatusUpdateForm
        org={org}
        mode="create"
        isPending={createMutation.isPending}
        onCancel={() =>
          navigate({ to: "/orgs/$org/status-updates", params: { org } })
        }
        onSubmit={handleSubmit}
      />
    </div>
  );
}
