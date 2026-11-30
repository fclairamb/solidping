import { Command } from "cmdk";
import { ChevronLeft, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { type LabelSelection, useLabelSuggestions } from "@/api/hooks";
import {
  KEY_REGEX,
  SUGGESTION_DEBOUNCE_MS,
  SUGGESTION_LIMIT,
  useDebounced,
  VALUE_MAX,
} from "@/components/shared/label-shared";
import { FILTER_VALUE_BADGE_CLASS, FilterTrigger } from "@/components/shared/filter-trigger";
import { serializeLabelsParam } from "@/lib/labels";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";

export type LabelFilterProps = {
  org: string;
  value: Record<string, string>;
  onChange: (next: Record<string, string>) => void;
  /** Other facets of the checks list; the counts are scoped to them. */
  selection?: Omit<LabelSelection, "labels">;
};

// LabelFilter is the checks-list faceted label picker: applied filters render
// as removable chips and a single compact "+ Label" trigger opens one popover
// with a guided two-step cmdk list (pick a key, then pick/type a value).
// Selecting a value applies the filter immediately — there is no Add button.
// The URL contract (?labels=key:value,…) is owned by the caller via onChange.
export function LabelFilter({ org, value, onChange, selection }: LabelFilterProps) {
  const scope: LabelSelection = { ...selection, labels: serializeLabelsParam(value) };
  const { t } = useTranslation("common");
  const { t: tChecks } = useTranslation("checks");
  const [open, setOpen] = useState(false);
  const [step, setStep] = useState<"key" | "value">("key");
  const [activeKey, setActiveKey] = useState("");
  const [keyDraft, setKeyDraft] = useState("");
  const [valueDraft, setValueDraft] = useState("");

  const keyInputRef = useRef<HTMLInputElement>(null);
  const valueInputRef = useRef<HTMLInputElement>(null);

  // Reset to a clean step-1 state. Called when the popover closes (in the
  // onOpenChange handler, not an effect) and after applying a filter.
  const resetPicker = () => {
    setStep("key");
    setActiveKey("");
    setKeyDraft("");
    setValueDraft("");
  };

  // Focus the relevant input when the step changes (popover suppresses
  // auto-focus so cmdk keyboard nav keeps working).
  useEffect(() => {
    if (!open) return;
    const id = window.setTimeout(() => {
      if (step === "key") keyInputRef.current?.focus();
      else valueInputRef.current?.focus();
    }, 0);
    return () => window.clearTimeout(id);
  }, [open, step]);

  const remove = (key: string) => {
    const next = { ...value };
    delete next[key];
    onChange(next);
  };

  const applyValue = (key: string, val: string) => {
    onChange({ ...value, [key]: val });
    // Stay open and reset to step 1 so several filters can be stacked quickly.
    resetPicker();
  };

  const chooseKey = (key: string) => {
    if (value[key]) {
      // Already filtering by this key — don't advance; the inline hint explains.
      return;
    }
    setActiveKey(key);
    setStep("value");
    setValueDraft("");
  };

  const entries = Object.entries(value).sort(([a], [b]) => a.localeCompare(b));

  return (
    <div className="flex items-center gap-2 sm:flex-wrap">
      <Popover
        open={open}
        onOpenChange={(next) => {
          setOpen(next);
          if (!next) resetPicker();
        }}
      >
        <PopoverTrigger asChild>
          <FilterTrigger
            title={tChecks("filters.labels")}
            badges={entries.length > 0 ? [String(entries.length)] : []}
            data-testid="label-filter-trigger"
          />
        </PopoverTrigger>
        <PopoverContent
          align="start"
          className="w-64 p-0"
          onOpenAutoFocus={(e) => e.preventDefault()}
        >
          {step === "key" ? (
            <KeyStep
              org={org}
              value={value}
              scope={scope}
              keyDraft={keyDraft}
              onKeyDraftChange={setKeyDraft}
              onChooseKey={chooseKey}
              inputRef={keyInputRef}
            />
          ) : (
            <ValueStep
              org={org}
              activeKey={activeKey}
              scope={scope}
              valueDraft={valueDraft}
              onValueDraftChange={setValueDraft}
              onApply={(val) => applyValue(activeKey, val)}
              onBack={() => {
                setStep("key");
                setActiveKey("");
              }}
              inputRef={valueInputRef}
            />
          )}
        </PopoverContent>
      </Popover>
      {entries.length > 0 && (
        <div className="flex gap-2 sm:flex-wrap" data-testid="label-chips">
          {entries.map(([k, v]) => (
            <span
              key={k}
              className={`inline-flex shrink-0 items-center gap-1 pr-1 ${FILTER_VALUE_BADGE_CLASS}`}
            >
              <span>
                {k}: {v}
              </span>
              <button
                type="button"
                aria-label={t("labelPicker.removeLabel", { key: k })}
                onClick={() => remove(k)}
                className="ml-1 rounded-sm p-0.5 hover:bg-foreground/10"
                data-testid={`label-chip-remove-${k}`}
              >
                <X className="h-3 w-3" />
              </button>
            </span>
          ))}
        </div>
      )}
    </div>
  );
}

function KeyStep({
  org,
  value,
  scope,
  keyDraft,
  onKeyDraftChange,
  onChooseKey,
  inputRef,
}: {
  org: string;
  value: Record<string, string>;
  scope: LabelSelection;
  keyDraft: string;
  onKeyDraftChange: (v: string) => void;
  onChooseKey: (key: string) => void;
  inputRef: React.RefObject<HTMLInputElement | null>;
}) {
  const { t } = useTranslation("common");
  const debounced = useDebounced(keyDraft, SUGGESTION_DEBOUNCE_MS);
  const { data: scoped = [] } = useLabelSuggestions(org, {
    q: debounced,
    limit: SUGGESTION_LIMIT,
    selection: scope,
  });
  // Entries with no match in the current selection are hidden by the server,
  // except a key already in the filter: it stays, disabled.
  const prefix = debounced.trim().toLowerCase();
  const suggestions = [
    ...scoped,
    ...Object.keys(value)
      .filter((k) => k.toLowerCase().startsWith(prefix) && !scoped.some((s) => s.value === k))
      .map((k) => ({ value: k, count: 0 })),
  ];

  const trimmed = keyDraft.trim();
  const keyValid = KEY_REGEX.test(trimmed);
  const showKeyError = trimmed !== "" && !keyValid;
  const matchesExisting = suggestions.some((s) => s.value === trimmed);
  const showUseTyped = keyValid && !matchesExisting;
  const alreadyFiltering = trimmed !== "" && !!value[trimmed];

  return (
    <Command shouldFilter={false}>
      <Command.Input
        ref={inputRef}
        value={keyDraft}
        onValueChange={onKeyDraftChange}
        placeholder={t("labelPicker.filterPlaceholder")}
        className="w-full border-0 border-b border-border bg-transparent px-3 py-2.5 text-sm outline-none placeholder:text-muted-foreground"
        data-testid="label-filter-key-input"
      />
      <Command.List className="max-h-56 overflow-y-auto p-1">
        {alreadyFiltering && (
          <p
            className="px-2 py-1.5 text-xs text-muted-foreground"
            data-testid="label-filter-already"
          >
            {t("labelPicker.alreadyFiltering", { key: trimmed })}
          </p>
        )}
        {showUseTyped && !alreadyFiltering && (
          <Command.Item
            key="__use_typed_key__"
            value={`use-${trimmed}`}
            onSelect={() => onChooseKey(trimmed)}
            className="flex cursor-pointer items-center gap-2 rounded-sm px-2 py-1.5 text-sm aria-selected:bg-accent aria-selected:text-accent-foreground"
            data-testid="label-filter-key-use-typed"
          >
            {t("labelPicker.useTyped", { value: trimmed })}
          </Command.Item>
        )}
        {suggestions.length === 0 && !showUseTyped && !showKeyError && (
          <Command.Empty className="px-2 py-3 text-center text-xs text-muted-foreground">
            {t("labelPicker.noLabels")}
          </Command.Empty>
        )}
        {suggestions.map((s) => {
          const disabled = !!value[s.value];
          return (
            <Command.Item
              key={s.value}
              value={s.value}
              onSelect={() => onChooseKey(s.value)}
              disabled={disabled}
              data-testid={`label-filter-key-${s.value}`}
              className="flex cursor-pointer items-center justify-between rounded-sm px-2 py-1.5 text-sm aria-selected:bg-accent aria-selected:text-accent-foreground data-[disabled=true]:cursor-not-allowed data-[disabled=true]:opacity-50"
            >
              <span>{s.value}</span>
              <span
                className="text-xs text-muted-foreground"
                data-testid={`label-filter-key-count-${s.value}`}
              >
                {s.count}
              </span>
            </Command.Item>
          );
        })}
      </Command.List>
      {showKeyError && (
        <p
          className="border-t border-border px-3 py-2 text-xs text-destructive"
          data-testid="label-filter-key-error"
        >
          {t("labelPicker.keyError")}
        </p>
      )}
    </Command>
  );
}

function ValueStep({
  org,
  activeKey,
  scope,
  valueDraft,
  onValueDraftChange,
  onApply,
  onBack,
  inputRef,
}: {
  org: string;
  activeKey: string;
  scope: LabelSelection;
  valueDraft: string;
  onValueDraftChange: (v: string) => void;
  onApply: (val: string) => void;
  onBack: () => void;
  inputRef: React.RefObject<HTMLInputElement | null>;
}) {
  const { t } = useTranslation("common");
  const debounced = useDebounced(valueDraft, SUGGESTION_DEBOUNCE_MS);
  const { data: suggestions = [] } = useLabelSuggestions(org, {
    key: activeKey,
    q: debounced,
    limit: SUGGESTION_LIMIT,
    selection: scope,
  });

  const trimmed = valueDraft.trim();
  const valueValid = trimmed.length > 0 && trimmed.length <= VALUE_MAX;
  const matchesExisting = suggestions.some((s) => s.value === trimmed);
  const showUseTyped = valueValid && !matchesExisting;
  const tooLong = trimmed.length > VALUE_MAX;

  return (
    <Command shouldFilter={false}>
      <div className="flex items-center gap-1 border-b border-border px-1.5 py-1.5">
        <button
          type="button"
          onClick={onBack}
          aria-label={t("labelPicker.backToKeys")}
          className="inline-flex h-7 items-center gap-0.5 rounded-sm px-1 text-sm font-medium hover:bg-accent hover:text-accent-foreground"
          data-testid="label-filter-back"
        >
          <ChevronLeft className="h-4 w-4" />
          <span>{activeKey}</span>
        </button>
        <span className="text-muted-foreground">:</span>
        <Command.Input
          ref={inputRef}
          value={valueDraft}
          onValueChange={onValueDraftChange}
          placeholder={t("labelPicker.valuePlaceholder")}
          className="flex-1 border-0 bg-transparent px-1 py-1 text-sm outline-none placeholder:text-muted-foreground"
          data-testid="label-filter-value-input"
        />
      </div>
      <Command.List className="max-h-56 overflow-y-auto p-1">
        {showUseTyped && (
          <Command.Item
            key="__use_typed_value__"
            value={`use-${trimmed}`}
            onSelect={() => onApply(trimmed)}
            className="flex cursor-pointer items-center gap-2 rounded-sm px-2 py-1.5 text-sm aria-selected:bg-accent aria-selected:text-accent-foreground"
            data-testid="label-filter-value-use-typed"
          >
            {t("labelPicker.useTyped", { value: trimmed })}
          </Command.Item>
        )}
        {suggestions.length === 0 && !showUseTyped && (
          <Command.Empty className="px-2 py-3 text-center text-xs text-muted-foreground">
            {t("labelPicker.noValues")}
          </Command.Empty>
        )}
        {suggestions.map((s) => (
          <Command.Item
            key={s.value}
            value={s.value}
            onSelect={() => onApply(s.value)}
            data-testid={`label-filter-value-${s.value}`}
            className="flex cursor-pointer items-center justify-between rounded-sm px-2 py-1.5 text-sm aria-selected:bg-accent aria-selected:text-accent-foreground"
          >
            <span>{s.value}</span>
            <span
              className="text-xs text-muted-foreground"
              data-testid={`label-filter-value-count-${s.value}`}
            >
              {s.count}
            </span>
          </Command.Item>
        ))}
      </Command.List>
      {tooLong && (
        <p className="border-t border-border px-3 py-2 text-xs text-destructive">
          {t("labelPicker.valueTooLong", { max: VALUE_MAX })}
        </p>
      )}
    </Command>
  );
}
