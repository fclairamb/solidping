import { useId, useState } from "react";
import { RotateCcw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { cn } from "@/lib/utils";

const HEX_COLOR = /^#[0-9a-fA-F]{6}$/;

export interface ColorFieldProps {
  /** Token name, used in the test ids: `color-field-<name>-picker|hex|reset`. */
  name: string;
  label: string;
  /** The override, `#rrggbb`; `undefined` means "inherit". */
  value: string | undefined;
  /** Emits a valid `#rrggbb`, or `undefined` when the override is cleared. */
  onChange: (value: string | undefined) => void;
  /** The inherited color: shown as the placeholder and in the picker while unset. */
  inherited?: string;
  resetLabel: string;
  invalidLabel: string;
  className?: string;
}

/**
 * A native color picker and a hex text input kept in sync, with a per-token
 * reset. An invalid hex is flagged inline and never emitted; clearing the text
 * (or the reset button) emits `undefined`.
 */
export function ColorField({
  name,
  label,
  value,
  onChange,
  inherited,
  resetLabel,
  invalidLabel,
  className,
}: ColorFieldProps) {
  const id = useId();
  // The text being typed while it is not (yet) a valid color. It only applies
  // to the value it was typed against: a preset or reset replacing the value
  // discards it.
  const [draft, setDraft] = useState<{ base: string | undefined; text: string } | null>(null);
  const activeDraft = draft && draft.base === value ? draft.text : null;
  const text = activeDraft ?? value ?? "";
  const invalid = activeDraft !== null && activeDraft !== "" && !HEX_COLOR.test(activeDraft);
  const pickerValue = value ?? (inherited && HEX_COLOR.test(inherited) ? inherited : "#000000");

  const handleText = (raw: string) => {
    const next = raw.trim();
    if (next === "") {
      setDraft(null);
      onChange(undefined);
      return;
    }
    if (HEX_COLOR.test(next)) {
      setDraft(null);
      onChange(next.toLowerCase());
      return;
    }
    setDraft({ base: value, text: next });
  };

  return (
    <div className={cn("space-y-1", className)} data-testid={`color-field-${name}`}>
      <Label htmlFor={id} className="text-xs">
        {label}
      </Label>
      <div className="flex items-center gap-2">
        <input
          type="color"
          aria-label={label}
          value={pickerValue.toLowerCase()}
          onChange={(event) => {
            setDraft(null);
            onChange(event.target.value);
          }}
          data-testid={`color-field-${name}-picker`}
          className={cn(
            "h-9 w-10 shrink-0 cursor-pointer rounded-md border border-input bg-control p-1",
            value === undefined && "opacity-60",
          )}
        />
        <Input
          id={id}
          value={text}
          placeholder={inherited ?? "#rrggbb"}
          onChange={(event) => handleText(event.target.value)}
          aria-invalid={invalid || undefined}
          maxLength={7}
          spellCheck={false}
          data-testid={`color-field-${name}-hex`}
          className="font-mono"
        />
        <Button
          type="button"
          variant="ghost"
          size="icon"
          aria-label={resetLabel}
          title={resetLabel}
          disabled={value === undefined && activeDraft === null}
          onClick={() => {
            setDraft(null);
            onChange(undefined);
          }}
          data-testid={`color-field-${name}-reset`}
        >
          <RotateCcw className="h-4 w-4" />
        </Button>
      </div>
      {invalid && (
        <p className="text-xs text-destructive" role="alert" data-testid={`color-field-${name}-invalid`}>
          {invalidLabel}
        </p>
      )}
    </div>
  );
}
