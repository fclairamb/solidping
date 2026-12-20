import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { useSubmitShortcut } from "@/hooks/use-hotkey";
import { useState, type ReactNode } from "react";
import { useIsDemoSession } from "@/hooks/use-is-demo-session";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import {
  useCreateCheck,
  useCheckGroups,
  useRegions,
  useDependencyGraph,
} from "@/api/hooks";
import { apiFetch } from "@/api/client";
import { mapDependencySaveError } from "@/lib/dependency-save-error";
import { loadLastPlacement, saveLastPlacement } from "@/lib/last-placement";
import { toCreateCheckRequest } from "@/lib/check-request";
import { isDemoReadOnlyError } from "@/lib/demo";
import { CheckForm } from "@/components/shared/check-form";
import { Button } from "@/components/ui/button";
import { ChevronDown, LayoutTemplate, Link2 } from "lucide-react";
import {
  CheckFromResolvedTemplate,
  CheckFromTemplate,
  TemplateFromURLCard,
  TemplatePickerCard,
} from "@/components/checks/check-from-template";
import type { Check } from "@/api/hooks";

function secondsToHMS(seconds: number): string {
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = seconds % 60;
  return `${String(h).padStart(2, "0")}:${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
}

// Multi-value query params use the singular form, comma-separated, and may also
// repeat (e.g. `?region=us1,eu2` or `?label=env:prod&label=team:infra`). Flatten
// a raw search value (string | string[] | undefined) into a clean string list.
function toList(value: unknown): string[] {
  const raw = Array.isArray(value) ? value : value === undefined ? [] : [value];
  return raw
    .flatMap((v) => {
      if (typeof v === "string") return v.split(",");
      if (typeof v === "number") return [String(v)];
      return [];
    })
    .map((s) => s.trim())
    .filter(Boolean);
}

function listOrUndef(value: unknown): string[] | undefined {
  const list = toList(value);
  return list.length > 0 ? list : undefined;
}

// TanStack Router's default search parser turns bare numeric query values into
// JS numbers (e.g. `?timeout=12` → 12), while non-numeric ones stay strings, so
// accept both.
function toInt(value: unknown): number | undefined {
  if (typeof value === "number") {
    return Number.isFinite(value) ? Math.trunc(value) : undefined;
  }
  if (typeof value !== "string") return undefined;
  const n = parseInt(value, 10);
  return Number.isNaN(n) ? undefined : n;
}

// Parse repeatable `label=key:value` params into a labels record.
function parseLabels(value: unknown): Record<string, string> | undefined {
  const entries = toList(value)
    .map((pair) => {
      const idx = pair.indexOf(":");
      if (idx <= 0) return null;
      return [pair.slice(0, idx).trim(), pair.slice(idx + 1).trim()] as const;
    })
    .filter((e): e is readonly [string, string] => e !== null && e[0] !== "");
  if (entries.length === 0) return undefined;
  return Object.fromEntries(entries);
}

export const Route = createFileRoute("/orgs/$org/checks/new")({
  validateSearch: (search: Record<string, unknown>) => ({
    checkType:
      typeof search.checkType === "string" ? search.checkType : undefined,
    checkPeriod: toInt(search.checkPeriod),
    checkName:
      typeof search.checkName === "string" ? search.checkName : undefined,
    checkSlug:
      typeof search.checkSlug === "string" ? search.checkSlug : undefined,
    httpUrl: typeof search.httpUrl === "string" ? search.httpUrl : undefined,
    httpMethod:
      typeof search.httpMethod === "string" ? search.httpMethod : undefined,
    host: typeof search.host === "string" ? search.host : undefined,
    port: toInt(search.port),
    url: typeof search.url === "string" ? search.url : undefined,
    domain: typeof search.domain === "string" ? search.domain : undefined,
    username: typeof search.username === "string" ? search.username : undefined,
    database: typeof search.database === "string" ? search.database : undefined,
    expectedStatus: toInt(search.expectedStatus),
    timeout: toInt(search.timeout),
    // Labels: `?label=key:value`, repeatable and/or comma-separated. Kept as a
    // raw string list so the value round-trips through the URL idempotently;
    // it is parsed into a record in the component.
    label: listOrUndef(search.label),
    // Regions: `?region=us1,eu2` (singular, comma-separated, repeatable).
    region: listOrUndef(search.region),
    // Group slug — resolved to its uid in the component (needs the group list).
    group: typeof search.group === "string" ? search.group : undefined,
    confirmationPeriod: toInt(search.confirmationPeriod),
    recoveryPeriod: toInt(search.recoveryPeriod),
    // `?section=<name>` deep-link: expand + scroll that collapsible on load.
    section: typeof search.section === "string" ? search.section : undefined,
    // A template address `<org>/<slug>` (spec 2026-12-17-30).
    ...(typeof search.template === "string" && search.template ? { template: search.template } : {}),
  }),
  component: CheckNewPage,
});

function CheckNewPage() {
  const { org } = Route.useParams();
  const search = Route.useSearch();
  // A pasted template document (spec 2026-12-17-32): too big for the URL,
  // kept in the page until the form is saved or cancelled.
  const [pastedTemplate, setPastedTemplate] = useState<string>();
  // The two ways to start from a template fold into one row under the page
  // title, so the form is the first thing on the page (#1616). The chosen
  // panel expands above the form only when asked for.
  const [entry, setEntry] = useState<"template" | "url">();
  const { t } = useTranslation("checks");
  const toggle = (next: "template" | "url") => setEntry((current) => (current === next ? undefined : next));

  if (search.template) {
    return <CheckFromTemplate org={org} templateRef={search.template} />;
  }

  if (pastedTemplate !== undefined) {
    return (
      <CheckFromResolvedTemplate
        org={org}
        document={pastedTemplate}
        onCancel={() => setPastedTemplate(undefined)}
      />
    );
  }

  return (
    <CheckNewForm
      belowHeader={
        search.checkType ? undefined : (
          <div className="space-y-3">
            <div className="flex flex-wrap items-center gap-1" data-testid="check-new-entry-row">
              <EntryToggle
                icon={<LayoutTemplate className="h-4 w-4" />}
                label={t("templates.fromATemplate")}
                open={entry === "template"}
                onClick={() => toggle("template")}
                testId="check-new-from-template-toggle"
              />
              <span className="text-muted-foreground" aria-hidden="true">
                ·
              </span>
              <EntryToggle
                icon={<Link2 className="h-4 w-4" />}
                label={t("templates.share.fromURL")}
                open={entry === "url"}
                onClick={() => toggle("url")}
                testId="check-new-from-url-toggle"
              />
            </div>
            {entry === "template" && <TemplatePickerCard org={org} />}
            {entry === "url" && <TemplateFromURLCard org={org} onPasted={setPastedTemplate} />}
          </div>
        )
      }
    />
  );
}

function EntryToggle({
  icon,
  label,
  open,
  onClick,
  testId,
}: {
  icon: ReactNode;
  label: string;
  open: boolean;
  onClick: () => void;
  testId: string;
}) {
  return (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      aria-expanded={open}
      onClick={onClick}
      className={open ? "bg-accent" : undefined}
      data-testid={testId}
    >
      {icon}
      {label}
      <ChevronDown className={`h-4 w-4 transition-transform ${open ? "rotate-180" : ""}`} />
    </Button>
  );
}

function CheckNewForm({ belowHeader }: { belowHeader?: ReactNode }) {
  useSubmitShortcut();
  const { t } = useTranslation(["checks", "dependencies"]);
  const { t: tOrg } = useTranslation(["org"]);
  const isDemoSession = useIsDemoSession();
  const navigate = useNavigate();
  const { org } = Route.useParams();
  const search = Route.useSearch();
  const createCheck = useCreateCheck(org);
  const { data: checkGroups } = useCheckGroups(org);
  const { data: regionsData } = useRegions(org);
  const { data: dependencyGraph } = useDependencyGraph(org);
  // The placement of the last check created here (solidping-business#113):
  // read once per form, so a run of checks pinned to the same regions keeps
  // them without re-picking.
  const [lastPlacement] = useState(() => loadLastPlacement(org));

  const hasSearchParams = Object.values(search).some((v) => v !== undefined);

  // A `?group=<slug>` param carries a group slug; the form's group picker keys
  // off the uid, so resolve it here (needs the loaded group list).
  const groupUid = search.group
    ? checkGroups?.find((g) => g.slug === search.group)?.uid
    : undefined;

  const initialData: Partial<Check> | undefined = hasSearchParams
    ? {
        type: search.checkType as Check["type"] | undefined,
        name: search.checkName,
        slug: search.checkSlug,
        period: search.checkPeriod
          ? secondsToHMS(search.checkPeriod)
          : undefined,
        checkGroupUid: groupUid,
        regions: search.region,
        labels: parseLabels(search.label),
        confirmationPeriodSeconds: search.confirmationPeriod,
        recoveryPeriodSeconds: search.recoveryPeriod,
        config: {
          ...(search.httpUrl && { url: search.httpUrl }),
          ...(search.httpMethod && { method: search.httpMethod }),
          ...(search.host && { host: search.host }),
          ...(search.port && { port: search.port }),
          ...(search.url && { url: search.url }),
          ...(search.domain && { domain: search.domain }),
          ...(search.username && { username: search.username }),
          ...(search.database && { database: search.database }),
          ...(search.expectedStatus !== undefined && {
            expectedStatus: search.expectedStatus,
          }),
          ...(search.timeout !== undefined && {
            timeout: `${search.timeout}s`,
          }),
        },
      }
    : undefined;

  return (
    <CheckForm
      org={org}
      mode="create"
      initialData={initialData as Check | undefined}
      initialSection={search.section}
      belowHeader={belowHeader}
      checkGroups={checkGroups}
      availableRegions={regionsData?.regions}
      defaultRegions={regionsData?.defaultRegions}
      lastPlacement={lastPlacement}
      isPending={createCheck.isPending}
      onCancel={() => navigate({ to: "/orgs/$org/checks", params: { org } })}
      onTypeChange={(newType) => {
        navigate({
          to: "/orgs/$org/checks/new",
          params: { org },
          search: {
            ...search,
            checkType: newType,
          },
          replace: true,
        });
      }}
      onSubmit={async (data) => {
        // toCreateCheckRequest forwards every field the form collected, minus
        // the three applied through their own endpoints below. It replaces a
        // hand-picked list whose own comment warned about the bug it then
        // shipped twice — see lib/check-request.ts.
        const check = await createCheck.mutateAsync(toCreateCheckRequest(data));
        saveLastPlacement(org, data);
        if (data.connectionUids && data.connectionUids.length > 0) {
          try {
            await apiFetch(`/api/v1/orgs/${org}/checks/${check.uid}/channels`, {
              method: "PUT",
              body: JSON.stringify({ connectionUids: data.connectionUids }),
            });
          } catch (err) {
            // The check itself is already created. A demo session is refused
            // this route by design (spec 2026-09-06-02 §2), and aborting here
            // would strand the visitor on the form with the check silently
            // made — the opposite of the flow the demo exists to show. Only
            // DEMO_READ_ONLY is swallowed; every other failure still surfaces,
            // because for an ordinary user a dropped channel binding is a real
            // error worth seeing.
            if (!isDemoReadOnlyError(err)) {
              throw err;
            }
          }
        }
        if (data.dependsOn && data.dependsOn.length > 0) {
          // Post the kind and description the form staged. This used to
          // hard-code `kind: "hard"`, so a soft edge picked on the create page
          // was silently created as a hard one.
          for (const draft of data.dependsOn) {
            try {
              await apiFetch(
                `/api/v1/orgs/${org}/checks/${check.uid}/dependencies`,
                {
                  method: "POST",
                  body: JSON.stringify({
                    parentCheckUid: draft.parentCheckUid,
                    kind: draft.kind,
                    ...(draft.description
                      ? { description: draft.description }
                      : {}),
                  }),
                },
              );
            } catch (err) {
              throw mapDependencySaveError(err, t, {
                graph: dependencyGraph,
                childUid: check.uid,
                parentUid: draft.parentCheckUid,
              });
            }
          }
        }
        // The deletion IS the conversion hook (spec 2026-09-06-02): a visitor
        // who just watched results arrive from three continents is the moment
        // to say "this disappears in an hour, keep it".
        toast.success(t("toast.created"));

        if (isDemoSession) {
          toast.info(tOrg("org:demo.checkExpires"), { duration: 10000 });
        }

        // The publication hint is rendered inline on the detail page (spec
        // 2026-10-12-05), not as a toast: a late toast landed over the header
        // actions. Skipped for a demo session, which cannot write to a status
        // page anyway.
        navigate({
          to: "/orgs/$org/checks/$checkUid",
          params: { org, checkUid: check.uid },
          search: {
            graphPeriod: undefined,
            graphFull: undefined,
            region: undefined,
            created: isDemoSession ? undefined : true,
          },
        });
      }}
    />
  );
}
