import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";

/** A dashboard section that failed to load, with a retry. */
export function SectionError({ onRetry }: { onRetry: () => void }) {
  const { t } = useTranslation("dashboard");
  return (
    <div className="flex items-center justify-between rounded-md border border-dashed p-4 text-sm text-muted-foreground">
      <span>{t("errors.section")}</span>
      <Button variant="outline" size="sm" onClick={onRetry} data-testid="section-error-retry">
        {t("errors.retry")}
      </Button>
    </div>
  );
}
