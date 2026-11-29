import { useState } from "react";
import { useTranslation } from "react-i18next";
import { FileText, Loader2, Save } from "lucide-react";
import { toast } from "sonner";
import { useDraftPostmortem, useSavePostmortem, type IncidentDetail } from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Textarea } from "@/components/ui/textarea";

interface PostmortemPanelProps {
  org: string;
  incident: IncidentDetail;
}

// PostmortemPanel reads and edits an incident's markdown post-mortem (spec
// 2026-11-29-04). A resolved incident without one can have it drafted from its
// timeline; `/solidping postmortem` in Slack does the same. The parent keys it
// on postmortemUpdatedAt, so a draft or a save elsewhere resets the editor to
// the server copy.
export function PostmortemPanel({ org, incident }: PostmortemPanelProps) {
  const { t } = useTranslation("incidents");
  const uid = incident.uid ?? "";
  const saved = incident.postmortem ?? "";
  const [text, setText] = useState(saved);
  const save = useSavePostmortem(org);
  const draft = useDraftPostmortem(org);

  const dirty = text !== saved;
  const resolved = incident.state === "resolved";

  const handleSave = async () => {
    try {
      await save.mutateAsync({ uid, postmortem: text });
      toast.success(t("postmortem.saved"));
    } catch {
      toast.error(t("postmortem.saveFailed"));
    }
  };

  const handleDraft = async () => {
    try {
      await draft.mutateAsync({ uid });
      toast.success(t("postmortem.drafted"));
    } catch {
      toast.error(t("postmortem.draftFailed"));
    }
  };

  return (
    <Card data-testid="postmortem-panel">
      <CardHeader>
        <CardTitle>{t("postmortem.title")}</CardTitle>
        <CardDescription data-testid="postmortem-status">
          {incident.postmortemUpdatedAt
            ? t("postmortem.updatedAt", {
                date: new Date(incident.postmortemUpdatedAt).toLocaleString(),
              })
            : t("postmortem.none")}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {!saved && resolved && (
          <Button
            variant="outline"
            onClick={handleDraft}
            disabled={draft.isPending}
            data-testid="postmortem-draft-button"
          >
            {draft.isPending ? (
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
            ) : (
              <FileText className="mr-2 h-4 w-4" />
            )}
            {t("postmortem.draft")}
          </Button>
        )}
        {!saved && !resolved && (
          <p className="text-sm text-muted-foreground" data-testid="postmortem-open-hint">
            {t("postmortem.openHint")}
          </p>
        )}
        <Textarea
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder={t("postmortem.placeholder")}
          className="min-h-[360px] font-mono text-sm"
          data-testid="postmortem-editor"
        />
        <div className="flex justify-end">
          <Button
            onClick={handleSave}
            disabled={!dirty || save.isPending}
            data-testid="postmortem-save-button"
          >
            {save.isPending ? (
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
            ) : (
              <Save className="mr-2 h-4 w-4" />
            )}
            {t("postmortem.save")}
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}
