import { useState } from "react";
import { useTranslation } from "react-i18next";
import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { AlertCircle, ArrowLeft, Loader2, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";

import { ApiError } from "@/api/client";
import { useSetSystemRegionConfig, useSystemRegionConfig, type SystemRegionConfig } from "@/api/hooks";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { regionConfigFromDrafts, regionDraftProblem, type RegionDraft } from "@/lib/region-admin";

export const Route = createFileRoute("/orgs/$org/server/regions/edit")({
  component: RegionsEditPage,
});

/**
 * Edits the cloud region list and the system default regions (spec
 * 2026-12-14-01). An existing region keeps its slug: checks, jobs and workers
 * name it. The server refuses to remove a region that is still in use.
 */
function RegionsEditPage() {
  const { t } = useTranslation("server");
  const { org } = Route.useParams();
  const { data: config, isLoading } = useSystemRegionConfig();

  return (
    <div className="space-y-4">
      <Button variant="ghost" size="sm" asChild className="-ml-2" data-testid="server-regions-back-button">
        <Link to="/orgs/$org/server/regions" params={{ org }} replace data-testid="server-regions-back">
          <ArrowLeft className="mr-2 h-4 w-4" />
          {t("regions.edit.back")}
        </Link>
      </Button>

      <Card data-testid="server-regions-edit-card">
        <CardHeader>
          <CardTitle>{t("regions.edit.title")}</CardTitle>
          <CardDescription>{t("regions.edit.description")}</CardDescription>
        </CardHeader>
        <CardContent>
          {isLoading || !config ? (
            <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
          ) : (
            <RegionsForm org={org} config={config} />
          )}
        </CardContent>
      </Card>
    </div>
  );
}

function draftsFromConfig(config: SystemRegionConfig): RegionDraft[] {
  const defaults = new Set(config.defaultRegions);
  return config.regions.map((r) => ({
    slug: r.slug,
    emoji: r.emoji,
    name: r.name,
    isDefault: defaults.has(r.slug),
    isNew: false,
  }));
}

function RegionsForm({ org, config }: { org: string; config: SystemRegionConfig }) {
  const { t } = useTranslation("server");
  const { t: tc } = useTranslation("common");
  const navigate = useNavigate();
  const save = useSetSystemRegionConfig();

  const [drafts, setDrafts] = useState<RegionDraft[]>(() => draftsFromConfig(config));
  const [error, setError] = useState<string | null>(null);

  const update = (index: number, patch: Partial<RegionDraft>) => {
    setDrafts((current) => current.map((d, i) => (i === index ? { ...d, ...patch } : d)));
  };

  const onSubmit = async (event: React.FormEvent) => {
    event.preventDefault();
    setError(null);

    const problem = regionDraftProblem(drafts);
    if (problem) {
      setError(t(`regions.edit.problems.${problem}`));
      return;
    }

    try {
      await save.mutateAsync(regionConfigFromDrafts(drafts));
      toast.success(t("regions.edit.saved"));
      navigate({ to: "/orgs/$org/server/regions", params: { org }, replace: true });
    } catch (err) {
      setError(err instanceof ApiError ? err.message : t("unexpectedError"));
    }
  };

  return (
    <form onSubmit={onSubmit} className="space-y-4" data-testid="server-regions-form">
      {error && (
        <Alert variant="destructive" data-testid="server-regions-error">
          <AlertCircle className="h-4 w-4" />
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}

      <div className="space-y-3">
        {drafts.map((draft, index) => (
          <div
            key={index}
            className="grid grid-cols-1 gap-3 rounded-md border p-3 sm:grid-cols-[5rem_1fr_1fr_auto_auto] sm:items-end"
            data-testid={`server-region-draft-${index}`}
          >
            <div className="space-y-1">
              <Label htmlFor={`region-emoji-${index}`}>{t("regions.edit.emoji")}</Label>
              <Input
                id={`region-emoji-${index}`}
                value={draft.emoji}
                onChange={(e) => update(index, { emoji: e.target.value })}
                data-testid={`server-region-emoji-${index}`}
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor={`region-name-${index}`}>{t("regions.edit.name")}</Label>
              <Input
                id={`region-name-${index}`}
                value={draft.name}
                onChange={(e) => update(index, { name: e.target.value })}
                data-testid={`server-region-name-${index}`}
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor={`region-slug-${index}`}>{t("regions.edit.slug")}</Label>
              <Input
                id={`region-slug-${index}`}
                value={draft.slug}
                disabled={!draft.isNew}
                title={draft.isNew ? undefined : t("regions.edit.slugLocked")}
                onChange={(e) => update(index, { slug: e.target.value })}
                className="font-mono"
                data-testid={`server-region-slug-${index}`}
              />
            </div>
            <label className="flex min-h-10 cursor-pointer items-center gap-2 text-sm">
              <Checkbox
                checked={draft.isDefault}
                onCheckedChange={(checked) => update(index, { isDefault: checked === true })}
                data-testid={`server-region-default-${index}`}
              />
              {t("regions.edit.default")}
            </label>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="text-destructive"
              aria-label={t("regions.edit.remove")}
              title={t("regions.edit.remove")}
              onClick={() => setDrafts((current) => current.filter((_, i) => i !== index))}
              data-testid={`server-region-remove-${index}`}
            >
              <Trash2 className="h-4 w-4" />
            </Button>
          </div>
        ))}
      </div>

      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() =>
          setDrafts((current) => [
            ...current,
            { slug: "", emoji: "", name: "", isDefault: false, isNew: true },
          ])
        }
        data-testid="server-regions-add"
      >
        <Plus className="mr-2 h-4 w-4" />
        {t("regions.edit.add")}
      </Button>

      <p className="text-xs text-muted-foreground">{t("regions.edit.defaultsHint")}</p>
      <p className="text-xs text-muted-foreground">{t("regions.edit.removeHint")}</p>

      <div className="flex gap-2">
        <Button type="submit" disabled={save.isPending} data-testid="server-regions-save">
          {save.isPending ? (
            <>
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              {tc("saving")}
            </>
          ) : (
            tc("save")
          )}
        </Button>
        <Button variant="outline" asChild data-testid="server-regions-cancel-button">
          <Link to="/orgs/$org/server/regions" params={{ org }} replace data-testid="server-regions-cancel">
            {tc("cancel")}
          </Link>
        </Button>
      </div>
    </form>
  );
}
