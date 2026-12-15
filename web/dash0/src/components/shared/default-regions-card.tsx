import { useState } from "react";
import { useTranslation } from "react-i18next";
import { AlertCircle, Loader2 } from "lucide-react";
import { toast } from "sonner";

import { ApiError } from "@/api/client";
import {
  useOrgDefaultRegions,
  useRegions,
  useSetOrgDefaultRegions,
  type OrgDefaultRegions,
} from "@/api/hooks";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { regionDisplayLabel, regionName } from "@/lib/region-label";
import { isRegionOffline } from "@/lib/region-outage";

/**
 * "Default regions" (spec 2026-12-14-01): where a new check runs when it does
 * not pick its regions. Either the server's default (the switch on) or a list
 * of the org's own, cloud regions and private locations alike. Existing checks
 * keep their regions: this only seeds new ones.
 */
export function DefaultRegionsCard({ org }: { org: string }) {
  const { t } = useTranslation("org");
  const { data: defaults, isLoading } = useOrgDefaultRegions(org);

  return (
    <Card className="mt-6" data-testid="default-regions-card">
      <CardHeader>
        <CardTitle>{t("settings.defaultRegions.title")}</CardTitle>
        <CardDescription>{t("settings.defaultRegions.description")}</CardDescription>
      </CardHeader>
      <CardContent>
        {isLoading || !defaults ? (
          <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />
        ) : (
          // Remount on a saved change so the form starts from the stored value.
          <DefaultRegionsForm key={defaults.regions.join(",")} org={org} defaults={defaults} />
        )}
      </CardContent>
    </Card>
  );
}

function DefaultRegionsForm({ org, defaults }: { org: string; defaults: OrgDefaultRegions }) {
  const { t } = useTranslation("org");
  const { t: tc } = useTranslation("common");
  const { data: regionsData } = useRegions(org);
  const save = useSetOrgDefaultRegions(org);

  const [inherit, setInherit] = useState(defaults.regions.length === 0);
  const [selected, setSelected] = useState<string[]>(
    defaults.regions.length > 0 ? defaults.regions : defaults.inherited,
  );
  const [error, setError] = useState<string | null>(null);

  const regions = regionsData?.regions ?? [];
  const inheritedLabels = defaults.inherited.map((slug) => regionDisplayLabel(regions, slug)).join(", ");

  const toggle = (slug: string) => {
    setSelected((current) =>
      current.includes(slug) ? current.filter((s) => s !== slug) : [...current, slug],
    );
  };

  const onSave = async (event: React.FormEvent) => {
    event.preventDefault();
    setError(null);

    if (!inherit && selected.length === 0) {
      setError(t("settings.defaultRegions.pickOne"));
      return;
    }

    // Keep the order of the region list, not the order of the clicks.
    const ordered = regions.map((r) => r.slug).filter((slug) => selected.includes(slug));

    try {
      await save.mutateAsync(inherit ? [] : ordered);
      // The form remounts on the stored value, so the confirmation is a toast.
      toast.success(t("settings.saved"));
    } catch (err) {
      setError(err instanceof ApiError ? err.message : t("settings.unexpectedError"));
    }
  };

  return (
    <form onSubmit={onSave} className="space-y-4" data-testid="default-regions-form">
      {error && (
        <Alert variant="destructive" data-testid="default-regions-error">
          <AlertCircle className="h-4 w-4" />
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}


      <div className="flex items-start gap-3">
        <Switch
          id="default-regions-inherit"
          checked={inherit}
          onCheckedChange={setInherit}
          data-testid="default-regions-inherit"
        />
        <div className="space-y-1">
          <Label htmlFor="default-regions-inherit">{t("settings.defaultRegions.inherit")}</Label>
          <p className="text-sm text-muted-foreground" data-testid="default-regions-inherited">
            {t("settings.defaultRegions.inheritHint", { regions: inheritedLabels || "—" })}
          </p>
        </div>
      </div>

      {!inherit && (
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2" data-testid="default-regions-picker">
          {regions.map((region) => (
            <label
              key={region.slug}
              className="flex min-h-11 cursor-pointer flex-wrap items-center gap-2 rounded-md border p-2 hover:bg-muted/50"
              data-testid={`default-region-option-${region.slug}`}
            >
              <Checkbox
                checked={selected.includes(region.slug)}
                onCheckedChange={() => toggle(region.slug)}
                data-testid={`default-region-checkbox-${region.slug}`}
              />
              <span className="text-sm">
                {region.emoji} {regionName(region)}
              </span>
              <span className="ml-auto flex items-center gap-1">
                {region.private && (
                  <Badge variant="secondary" className="text-[10px]">
                    {t("settings.defaultRegions.private")}
                  </Badge>
                )}
                {isRegionOffline(region) && (
                  <Badge variant="destructive" className="text-[10px]">
                    {t("settings.defaultRegions.offline")}
                  </Badge>
                )}
              </span>
            </label>
          ))}
        </div>
      )}

      <p className="text-xs text-muted-foreground">{t("settings.defaultRegions.existingChecks")}</p>

      <Button type="submit" disabled={save.isPending} data-testid="default-regions-save">
        {save.isPending ? (
          <>
            <Loader2 className="mr-2 h-4 w-4 animate-spin" />
            {tc("saving")}
          </>
        ) : (
          tc("save")
        )}
      </Button>
    </form>
  );
}
