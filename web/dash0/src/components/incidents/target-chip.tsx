import { useTranslation } from "react-i18next";
import { X } from "lucide-react";
import { Button } from "@/components/ui/button";

/** A picked target of the declare form, with its remove button. */
export function TargetChip({
  label,
  onRemove,
  testId,
}: {
  label: string;
  onRemove: () => void;
  testId: string;
}) {
  const { t } = useTranslation("incidents");
  return (
    <li
      className="flex max-w-full items-center gap-1 rounded-md border border-border bg-muted px-2 py-1 text-sm"
      data-testid={testId}
    >
      <span className="truncate">{label}</span>
      <Button
        type="button"
        variant="ghost"
        size="icon"
        className="h-5 w-5"
        aria-label={t("targets.remove")}
        onClick={onRemove}
        data-testid={`${testId}-remove`}
      >
        <X className="h-3 w-3" />
      </Button>
    </li>
  );
}
