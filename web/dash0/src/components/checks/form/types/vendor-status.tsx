// Vendor status page check form (spec 2026-10-17-02). The vendor is picked from
// a searchable catalog or entered as a custom status page URL (Statuspage v2 or Uptime.com), then the
// components to watch are ticked (none = the whole page). The browser cannot
// fetch the vendor page itself (CSP), so the component list comes from the API.
import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Label } from "@/components/ui/label";
import { Input } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { cn } from "@/lib/utils";
import { getFieldError } from "@/hooks/use-check-validation";
import { apiFetch, ApiError } from "@/api/client";
import type { CheckTypeModule } from "./index";
import type { CheckConfig, CheckTypeFieldsProps } from "./common";
import { getConfigField, validationMessage } from "./common";
import { useCheckFormFields } from "./context";
import { fieldErrorId, fieldErrorProps } from "./field-error";

export interface VendorStatusState {
  url: string;
  // Catalog slug, "" for a custom URL.
  provider: string;
  components: string[];
  // Status page format found by the components lookup ("" until detected) and,
  // for Uptime.com pages, its slug. Stored so a run does not have to detect them.
  format: string;
  pageSlug: string;
}

interface CatalogEntry {
  slug: string;
  name: string;
  url: string;
  category: string;
}

interface VendorComponent {
  id: string;
  name: string;
  group?: string;
}

interface VendorComponentsResponse {
  data: VendorComponent[];
  format?: string;
  pageSlug?: string;
}

const asList = (value: unknown): string[] =>
  Array.isArray(value) ? value.filter((v): v is string => typeof v === "string") : [];

function useCatalog() {
  return useQuery({
    queryKey: ["check-types", "vendor-status", "catalog"],
    queryFn: async () =>
      (await apiFetch<{ data: CatalogEntry[] }>("/api/v1/check-types/vendor-status/catalog")).data ?? [],
    staleTime: 60 * 60 * 1000,
  });
}

function useVendorComponents(org: string, url: string) {
  return useQuery({
    queryKey: ["check-types", "vendor-status", "components", org, url],
    queryFn: async () => {
      const response = await apiFetch<VendorComponentsResponse>(`/api/v1/orgs/${org}/checks/vendor-status/components`, {
        method: "POST",
        body: JSON.stringify({ url }),
      });
      return { components: response.data ?? [], format: response.format ?? "", pageSlug: response.pageSlug ?? "" };
    },
    enabled: /^https?:\/\/[^/]+/i.test(url),
    retry: false,
    staleTime: 5 * 60 * 1000,
  });
}

function Fields({ state, onChange, errors }: CheckTypeFieldsProps<VendorStatusState>) {
  const { t } = useTranslation("checks");
  const { org } = useCheckFormFields();
  const catalog = useCatalog();
  const [search, setSearch] = useState("");
  // A stored check with no catalog slug is a custom URL.
  const [custom, setCustom] = useState(state.url !== "" && state.provider === "");
  const components = useVendorComponents(org, state.url.trim());

  // The lookup detected the page format: keep it in the config we submit.
  const detectedFormat = components.data?.format ?? "";
  const detectedSlug = components.data?.pageSlug ?? "";
  useEffect(() => {
    if (detectedFormat !== "" && state.format === "") {
      onChange({ ...state, format: detectedFormat, pageSlug: detectedSlug });
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [detectedFormat, detectedSlug, state.format]);

  // A page that answered but is in no supported format (HTTP 400): say so under the URL.
  const unsupported =
    components.error instanceof ApiError && components.error.status === 400 ? components.error.message : "";

  const needle = search.trim().toLowerCase();
  const entries = (catalog.data ?? []).filter(
    (entry) => needle === "" || entry.name.toLowerCase().includes(needle) || entry.slug.includes(needle),
  );

  const pick = (entry: CatalogEntry) => {
    setCustom(false);
    onChange({ url: entry.url, provider: entry.slug, components: [], format: "", pageSlug: "" });
  };

  const [manualId, setManualId] = useState("");
  const addManual = () => {
    const id = manualId.trim();
    if (id !== "" && !state.components.includes(id)) onChange({ ...state, components: [...state.components, id] });
    setManualId("");
  };
  const listed = new Set((components.data?.components ?? []).map((c) => c.id));
  const manualIds = state.components.filter((id) => !listed.has(id));

  const toggle = (id: string, on: boolean) => {
    const next = on ? [...state.components, id] : state.components.filter((c) => c !== id);
    onChange({ ...state, components: next });
  };

  return (
    <>
      <div className="space-y-2">
        <Label htmlFor="vendor-status-search">{t("vendorStatus.vendor")}</Label>
        <Input
          id="vendor-status-search"
          type="search"
          placeholder={t("vendorStatus.search")}
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          data-testid="check-vendor-status-catalog-search"
        />
        <div
          className="flex max-h-56 flex-wrap gap-2 overflow-y-auto rounded-md border p-2"
          data-testid="check-vendor-status-catalog"
        >
          {entries.map((entry) => (
            <Button
              key={entry.slug}
              type="button"
              size="sm"
              variant={!custom && state.provider === entry.slug ? "default" : "outline"}
              onClick={() => pick(entry)}
              data-testid={`check-vendor-status-catalog-${entry.slug}`}
            >
              {entry.name}
            </Button>
          ))}
          <Button
            type="button"
            size="sm"
            variant={custom ? "default" : "outline"}
            onClick={() => {
              setCustom(true);
              onChange({ url: "", provider: "", components: [], format: "", pageSlug: "" });
            }}
            data-testid="check-vendor-status-custom"
          >
            {t("vendorStatus.custom")}
          </Button>
        </div>
      </div>

      {custom && (
        <div className="space-y-2">
          <Label htmlFor="vendor-status-url">{t("vendorStatus.url")}</Label>
          <Input {...fieldErrorProps(errors, "url")}
            id="vendor-status-url"
            type="url"
            placeholder="https://status.acme.com"
            value={state.url}
            onChange={(e) => onChange({ ...state, url: e.target.value, provider: "", components: [], format: "", pageSlug: "" })}
            className={cn(getFieldError(errors, "url") && "border-destructive")}
            data-testid="check-vendor-status-url-input"
          />
          <p className="text-xs text-muted-foreground">{t("vendorStatus.urlHelp")}</p>
        </div>
      )}
      {getFieldError(errors, "url") && (
        <p id={fieldErrorId("url")} data-testid="check-vendor-status-url-error" className="text-xs text-destructive">
          {getFieldError(errors, "url")}
        </p>
      )}

      {unsupported !== "" && (
        <p id="check-vendor-status-unsupported-error" className="text-xs text-destructive" data-testid="check-vendor-status-unsupported-error">
          {unsupported}
        </p>
      )}

      {state.url.trim() !== "" && unsupported === "" && (
        <div className="space-y-2" data-testid="check-vendor-status-components">
          <Label>{t("vendorStatus.components")}</Label>
          <p className="text-xs text-muted-foreground">{t("vendorStatus.componentsHelp")}</p>
          {components.isLoading && <p className="text-sm text-muted-foreground">{t("vendorStatus.loading")}</p>}
          {components.isError && (
            <p className="text-sm text-destructive" data-testid="check-vendor-status-components-error">
              {t("vendorStatus.componentsError")}
            </p>
          )}
          <ul className="space-y-1">
            {(components.data?.components ?? []).map((component) => (
              <li key={component.id} className="flex items-center gap-2">
                <Checkbox
                  id={`vendor-status-component-${component.id}`}
                  checked={state.components.includes(component.id)}
                  onCheckedChange={(on) => toggle(component.id, on === true)}
                  data-testid={`check-vendor-status-component-${component.id}`}
                />
                <Label htmlFor={`vendor-status-component-${component.id}`} className="font-normal">
                  {component.group ? `${component.group} / ${component.name}` : component.name}
                </Label>
              </li>
            ))}
            {manualIds.map((id) => (
              <li key={id} className="flex items-center gap-2">
                <Checkbox
                  id={`vendor-status-component-${id}`}
                  checked
                  onCheckedChange={(on) => toggle(id, on === true)}
                  data-testid={`check-vendor-status-component-${id}`}
                />
                <Label htmlFor={`vendor-status-component-${id}`} className="font-normal">
                  {id}
                </Label>
              </li>
            ))}
          </ul>
          <Label htmlFor="vendor-status-add-component">{t("vendorStatus.addComponent")}</Label>
          <div className="flex gap-2">
            <Input
              id="vendor-status-add-component"
              placeholder={t("vendorStatus.addComponentPlaceholder")}
              value={manualId}
              onChange={(e) => setManualId(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  addManual();
                }
              }}
              data-testid="check-vendor-status-add-component-input"
            />
            <Button type="button" variant="outline" onClick={addManual} data-testid="check-vendor-status-add-component-button">
              {t("vendorStatus.addComponentButton")}
            </Button>
          </div>
        </div>
      )}
    </>
  );
}

export const vendorStatusModule: CheckTypeModule<VendorStatusState> = {
  types: ["vendor-status"],
  ownedKeys: ["url", "components", "provider", "format", "pageSlug"],
  fromConfig: (config: CheckConfig) => ({
    url: getConfigField(config, "url"),
    provider: getConfigField(config, "provider"),
    components: asList(config.components),
    format: getConfigField(config, "format"),
    pageSlug: getConfigField(config, "pageSlug"),
  }),
  toConfig: (state) => {
    const cfg: CheckConfig = {};
    const url = state.url.trim();
    if (url) cfg.url = url;
    if (state.provider) cfg.provider = state.provider;
    if (state.components.length > 0) cfg.components = state.components;
    if (state.format) cfg.format = state.format;
    if (state.pageSlug) cfg.pageSlug = state.pageSlug;
    const errors = [];
    if (!url) errors.push({ name: "url", message: validationMessage("vendorStatusUrl") });
    else if (!/^https:\/\/[^/]+/i.test(url)) {
      errors.push({ name: "url", message: validationMessage("vendorStatusHttps") });
    }
    return { config: cfg, errors };
  },
  Fields,
};
