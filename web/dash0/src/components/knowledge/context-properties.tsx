import { useEffect, useRef } from "react";
import { useTranslation } from "react-i18next";
import { Plus, X } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  CONTEXT_PROPERTIES,
  type ContextPropertyName,
  type ContextPropertyValues,
} from "@/lib/knowledge";

// The properties of a knowledge context, all optional: the set ones in one
// wrapping row, and an "Add property" menu for the others.

const CRITICALITIES = ["low", "medium", "high", "critical"] as const;

const inputId = (name: ContextPropertyName) => `knowledge-field-${name}`;

export function ContextProperties({
  value,
  onChange,
  disabled = false,
}: {
  value: ContextPropertyValues;
  onChange: (value: ContextPropertyValues) => void;
  disabled?: boolean;
}) {
  const { t } = useTranslation("checks");
  const addRef = useRef<HTMLButtonElement>(null);
  const added = useRef<ContextPropertyName | null>(null);
  const removed = useRef(false);

  // Removing a property unmounts the focused button: keep the keyboard user
  // in the row.
  useEffect(() => {
    if (!removed.current) return;
    removed.current = false;
    addRef.current?.focus();
  }, [value]);

  const shown = CONTEXT_PROPERTIES.filter((name) => value[name] !== undefined);
  const available = CONTEXT_PROPERTIES.filter((name) => value[name] === undefined);

  if (disabled && shown.length === 0) return null;

  const set = (name: ContextPropertyName, next: string) => onChange({ ...value, [name]: next });

  const remove = (name: ContextPropertyName) => {
    removed.current = true;
    onChange({ ...value, [name]: undefined });
  };

  return (
    <div className="flex flex-wrap items-center gap-2" data-testid="knowledge-properties">
      {shown.map((name) => (
        <div
          key={name}
          className="flex min-h-9 w-full min-w-0 items-center rounded-md border border-input bg-control text-sm shadow-xs focus-within:border-ring focus-within:ring-[3px] focus-within:ring-ring/25 sm:w-auto sm:max-w-full"
          data-testid={`knowledge-property-${name}`}
        >
          {disabled ? (
            <>
              <span className="shrink-0 pl-3 text-muted-foreground">
                {t(`knowledge.fields.${name}`)}
              </span>
              <span
                className="min-w-0 px-2 py-1 pr-3 break-words"
                data-testid={inputId(name)}
              >
                {name === "criticality"
                  ? t(`knowledge.criticality.${value[name]}`)
                  : value[name]}
              </span>
            </>
          ) : (
            <>
              <label htmlFor={inputId(name)} className="shrink-0 pl-3 text-muted-foreground">
                {t(`knowledge.fields.${name}`)}
              </label>
              {name === "criticality" ? (
                <Select value={value[name]} onValueChange={(next) => set(name, next)}>
                  <SelectTrigger
                    id={inputId(name)}
                    className="h-8 min-w-0 flex-1 gap-1 border-0 bg-transparent px-2 shadow-none focus-visible:ring-0"
                    data-testid={inputId(name)}
                  >
                    <SelectValue placeholder={t("knowledge.fields.criticalityNone")} />
                  </SelectTrigger>
                  <SelectContent>
                    {CRITICALITIES.map((level) => (
                      <SelectItem key={level} value={level}>
                        {t(`knowledge.criticality.${level}`)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              ) : (
                <Input
                  id={inputId(name)}
                  value={value[name]}
                  placeholder={t(`knowledge.fields.${name}Placeholder`)}
                  onChange={(e) => set(name, e.target.value)}
                  className="h-8 min-w-0 flex-1 field-sizing-content border-0 bg-transparent px-2 shadow-none focus-visible:ring-0"
                  data-testid={inputId(name)}
                />
              )}
              <Button
                variant="ghost"
                size="icon"
                className="h-8 w-8 shrink-0 text-muted-foreground"
                aria-label={t("knowledge.fields.remove", { name: t(`knowledge.fields.${name}`) })}
                onClick={() => remove(name)}
                data-testid={`knowledge-property-remove-${name}`}
              >
                <X className="h-4 w-4" />
              </Button>
            </>
          )}
        </div>
      ))}
      {!disabled && available.length > 0 && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              ref={addRef}
              variant="outline"
              className="border-dashed text-muted-foreground"
              data-testid="knowledge-property-add"
            >
              <Plus className="mr-1 h-4 w-4" />
              {t("knowledge.fields.add")}
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent
            align="start"
            data-testid="knowledge-property-menu"
            onCloseAutoFocus={(event) => {
              // Go on typing in the property just added, not on the trigger.
              if (!added.current) return;
              event.preventDefault();
              document.getElementById(inputId(added.current))?.focus();
              added.current = null;
            }}
          >
            {available.map((name) => (
              <DropdownMenuItem
                key={name}
                onSelect={() => {
                  added.current = name;
                  set(name, "");
                }}
                data-testid={`knowledge-property-option-${name}`}
              >
                {t(`knowledge.fields.${name}`)}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </div>
  );
}
