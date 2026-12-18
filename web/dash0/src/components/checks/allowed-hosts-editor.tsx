import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Plus, Wand2, X } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ALLOWED_HOSTS_ENV_PREFIX, resolveAllowedHosts } from "@/lib/allowed-hosts";

/**
 * The "Allowed hosts" field of a js check (spec 2026-12-17-33): a list
 * editor, the `env` keys offered as `env:KEY` choices, a "fill from the
 * script" action, and the list resolved against the current env.
 */
export function AllowedHostsEditor({
  value,
  onChange,
  env,
  onFill,
  filling,
  error,
}: {
  value: string[];
  onChange: (hosts: string[]) => void;
  env: Record<string, string>;
  onFill?: () => void;
  filling?: boolean;
  error?: string;
}) {
  const { t } = useTranslation("checks");
  const [draft, setDraft] = useState("");

  const add = (entry: string) => {
    const trimmed = entry.trim();
    if (!trimmed || value.includes(trimmed)) return;
    onChange([...value, trimmed]);
  };

  const envChoices = Object.keys(env)
    .filter((key) => key && !value.includes(ALLOWED_HOSTS_ENV_PREFIX + key))
    .sort();
  const resolved = resolveAllowedHosts(value, env);

  return (
    <div className="space-y-2" data-testid="js-allowed-hosts">
      <div className="flex items-start justify-between gap-2">
        <div>
          <Label htmlFor="js-allowed-host-add-input">{t("misc.jsAllowedHosts")}</Label>
          <p className="text-xs text-muted-foreground mt-0.5">{t("misc.jsAllowedHostsHelp")}</p>
        </div>
        {onFill && (
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={onFill}
            disabled={filling}
            data-testid="js-allowed-hosts-fill"
          >
            <Wand2 className="h-3.5 w-3.5" />
            {t("misc.jsAllowedHostsFill")}
          </Button>
        )}
      </div>
      {value.map((entry, index) => (
        <div className="flex items-center gap-2" key={`${index}-${entry}`} data-testid="js-allowed-host-row">
          <Input
            value={entry}
            onChange={(event) => onChange(value.map((current, i) => (i === index ? event.target.value : current)))}
            className="font-mono text-sm"
            aria-label={t("misc.jsAllowedHosts")}
            data-testid="js-allowed-host-input"
          />
          <Button
            type="button"
            variant="ghost"
            size="icon"
            onClick={() => onChange(value.filter((_, i) => i !== index))}
            aria-label={t("misc.jsAllowedHostsRemove", { host: entry })}
            data-testid="js-allowed-host-remove"
          >
            <X className="h-4 w-4" />
          </Button>
        </div>
      ))}
      <div className="flex items-center gap-2">
        <Input
          id="js-allowed-host-add-input"
          value={draft}
          placeholder="login.acme.com"
          onChange={(event) => setDraft(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === "Enter") {
              event.preventDefault();
              add(draft);
              setDraft("");
            }
          }}
          className="font-mono text-sm"
          data-testid="js-allowed-host-add-input"
        />
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            add(draft);
            setDraft("");
          }}
          disabled={!draft.trim()}
          data-testid="js-allowed-host-add"
        >
          <Plus className="h-3.5 w-3.5" />
          {t("misc.jsAllowedHostsAdd")}
        </Button>
      </div>
      {envChoices.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
          <span>{t("misc.jsAllowedHostsEnvChoices")}</span>
          {envChoices.map((key) => (
            <Button
              key={key}
              type="button"
              variant="secondary"
              size="sm"
              className="h-6 px-2 font-mono text-xs"
              onClick={() => add(ALLOWED_HOSTS_ENV_PREFIX + key)}
              data-testid="js-allowed-host-env-choice"
            >
              {ALLOWED_HOSTS_ENV_PREFIX + key}
            </Button>
          ))}
        </div>
      )}
      {resolved.hosts.length > 0 && (
        <p className="text-xs text-muted-foreground" data-testid="js-allowed-hosts-resolved">
          {t("templates.share.allowedHostsOnly", { hosts: resolved.hosts.join(", ") })}
        </p>
      )}
      {resolved.unresolved.length > 0 && (
        <p className="text-xs text-destructive" data-testid="js-allowed-hosts-unresolved">
          {t("misc.jsAllowedHostsUnresolved", { entries: resolved.unresolved.join(", ") })}
        </p>
      )}
      {error && <p className="text-xs text-destructive">{error}</p>}
    </div>
  );
}
