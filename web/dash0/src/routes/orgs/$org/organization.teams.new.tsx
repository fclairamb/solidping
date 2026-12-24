import { useState } from "react";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { ArrowLeft, Loader2 } from "lucide-react";
import { toast } from "sonner";

import { ApiError } from "@/api/client";
import { useCreateTeam } from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";

export const Route = createFileRoute("/orgs/$org/organization/teams/new")({
  component: TeamNewPage,
});

function TeamNewPage() {
  const { t } = useTranslation(["org", "common"]);
  useDocumentTitle(t("teams.form.newTitle"));
  const { org } = Route.useParams();
  const navigate = useNavigate();
  const createTeam = useCreateTeam(org);
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");

  const goBack = () => navigate({ to: "/orgs/$org/organization/teams", params: { org } });

  const handleSubmit = async (event: React.FormEvent) => {
    event.preventDefault();
    try {
      const created = await createTeam.mutateAsync({
        name: name.trim(),
        description: description.trim() || undefined,
      });
      toast.success(t("teams.form.created"));
      if (created) {
        navigate({
          to: "/orgs/$org/organization/teams/$team",
          params: { org, team: created.slug },
        });
      }
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t("teams.form.saveFailed"));
    }
  };

  return (
    <form onSubmit={handleSubmit} className="max-w-2xl space-y-6" data-testid="team-new-form">
      <div className="flex items-center gap-4">
        <Button
          type="button"
          variant="ghost"
          size="icon"
          onClick={goBack}
          aria-label={t("teams.back")}
          data-testid="team-back"
        >
          <ArrowLeft className="h-4 w-4" />
        </Button>
        <h2 className="text-lg font-semibold tracking-tight">{t("teams.form.newTitle")}</h2>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>{t("teams.form.detailsTitle")}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="team-name">{t("teams.form.name")}</Label>
            <Input
              id="team-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder={t("teams.form.namePlaceholder")}
              required
              data-testid="team-name-input"
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="team-description">{t("teams.form.description")}</Label>
            <Textarea
              id="team-description"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              rows={2}
              data-testid="team-description-input"
            />
          </div>
        </CardContent>
      </Card>

      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" onClick={goBack} data-testid="team-new-cancel">
          {t("common:cancel")}
        </Button>
        <Button
          type="submit"
          disabled={createTeam.isPending || name.trim() === ""}
          data-testid="team-create-submit"
        >
          {createTeam.isPending && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
          {t("teams.form.create")}
        </Button>
      </div>
    </form>
  );
}
