import { useRef, useState, useEffect } from "react";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { ArrowLeft, Loader2, Wand2, X, Info } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { Switch } from "@/components/ui/switch";
import { Badge } from "@/components/ui/badge";
import { toast } from "sonner";
import { ApiError, getApiErrorField } from "@/api/client";
import { isDemoReadOnlyError } from "@/lib/demo";
import { slugify } from "@/lib/utils";
import { buildStatusPageWandPrefill } from "@/lib/onboarding-wand";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import type {
  AvailabilitySettings,
  StatusPage,
  StatusPagePastIncidentsSettings,
  StatusPagePeriod,
  StatusPageRecentUpdatesSettings,
  StatusPageSubscriptionsSettings,
  StatusPageVisibility,
} from "@/api/hooks";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { LANGUAGES, supportedLanguage } from "@/lib/languages";
import { useUnsavedChanges } from "@/hooks/use-unsaved-changes";
import { LeaveConfirmDialog } from "@/components/shared/leave-confirm-dialog";
import { snapshotsEqual } from "@/lib/form-snapshot";

interface StatusPageFormData {
  name: string;
  slug: string;
  description: string;
  visibility: StatusPageVisibility;
  isDefault: boolean;
  enabled: boolean;
  showAvailability: boolean;
  showResponseTime: boolean;
  historyPeriod: StatusPagePeriod;
  // How often the public page refreshes, in seconds (0 = off; spec 2026-12-12-01).
  refreshIntervalSeconds: number;
  // Default language of the public page. undefined = don't send it (a new page
  // left on "From browser", or an untouched field on edit); null = clear it.
  language?: string | null;
  // White-label opt-in (spec 2026-08-21-07). Stored whether or not the org is
  // entitled, so an upgrade takes effect without the operator re-ticking it.
  hideBranding: boolean;
  // Write-only unlock password (spec 2026-08-21-07). undefined = leave the
  // stored one alone; a string sets/replaces it. It is never read back, so the
  // field always starts empty on the edit form.
  password?: string;
  // Incident auto-publication (spec 2026-08-19-08).
  autoPublish: boolean;
  autoPublishDelaySeconds: number;
  autoResolve: "always" | "if_untouched" | "never";
  // Horizons of the public maintenance blocks, in days (0 hides the block).
  maintenanceUpcomingDays: number;
  maintenancePastDays: number;
  // No deep merge: each section sent replaces the stored one. availability
  // is edit mode only (null resets it to the platform defaults, 99.9/99.0).
  settings?: {
    availability?: AvailabilitySettings | null;
    subscriptions?: StatusPageSubscriptionsSettings;
    recentUpdates?: StatusPageRecentUpdatesSettings;
    pastIncidents?: StatusPagePastIncidentsSettings;
  };
  // Checks attached to the page's default section, in submit order. Only
  // ever populated (and only ever sent) in create mode — editing a page's
  // resources happens on the page detail route, not here.
  checkUids: string[];
}

// Radix Select refuses an empty item value, so "From browser" (no default
// language) travels through the select as this sentinel.
const BROWSER_LANGUAGE = "browser";

// The select value for a stored tag: its supported equivalent ("fr-FR" is
// "fr"), else the raw tag so the form never misreports what is saved.
function languageSelectValue(stored: string | undefined): string {
  if (!stored) return BROWSER_LANGUAGE;
  return supportedLanguage(stored) ?? stored;
}

// Clamps a maintenance-horizon input to the API's 0..90 range; blank or
// unparseable input falls back to the default of 7 days.
function parseDays(input: string): number {
  const n = Number(input);
  if (input.trim() === "" || !Number.isFinite(n)) return 7;
  return Math.min(90, Math.max(0, Math.trunc(n)));
}

export function StatusPageForm({
  mode,
  initialData,
  isPending,
  onSubmit,
  onCancel,
  initialName,
  initialCheckUids,
  checkNamesByUid,
  orgName,
  allChecks,
  allChecksLoaded,
}: {
  mode: "create" | "edit";
  initialData?: StatusPage;
  isPending: boolean;
  onSubmit: (data: StatusPageFormData) => Promise<void>;
  onCancel: () => void;
  /**
   * Seeds the Name field on a fresh create form (e.g. the org's name, when
   * arriving from a check's "Publish on a status page" link). Never
   * overwrites a name the operator already typed.
   */
  initialName?: string;
  /**
   * Checks to pre-attach on mount — e.g. the single check carried by a
   * "Publish on a status page" deep link (`?checkUid=`). Rendered as
   * removable badges alongside anything the magic-wand or the operator adds.
   */
  initialCheckUids?: string[];
  /** uid -> display name, for rendering attached-check badges. */
  checkNamesByUid?: Map<string, string>;
  /**
   * Org display name, used by the "Prefill for me" wand to seed the Name
   * field. Distinct from `initialName`: that one only fires for the
   * check-deep-link flow, this one only fires on an explicit wand click.
   */
  orgName?: string;
  /** Every check currently in the org, for the wand's "attach every check". */
  allChecks?: { uid: string; name?: string }[];
  /** False while `allChecks` is still paginating in — disables the wand. */
  allChecksLoaded?: boolean;
}) {
  const { t } = useTranslation("statusPages");
  // The h1 of the form is the page heading; the tab title follows it.
  useDocumentTitle(mode === "create" ? t("form.newTitle") : t("form.editTitle"));
  // initialName (e.g. the org's name, when arriving from a check's
  // "Publish on a status page" link) is read from context synchronously —
  // no query in flight — so seeding it here is safe and needs no effect.
  const [name, setName] = useState(initialData?.name || initialName || "");
  const [slug, setSlug] = useState(initialData?.slug || "");
  const [slugManuallyEdited, setSlugManuallyEdited] = useState(mode === "edit");
  // The server's field-level message for a slug it rejected (bad format,
  // conflict), shown under the field until the operator edits it.
  const [slugError, setSlugError] = useState<string | undefined>(undefined);
  const [description, setDescription] = useState(initialData?.description || "");
  const [visibility, setVisibility] = useState<StatusPageVisibility>(
    initialData?.visibility || "public"
  );
  const [isDefault, setIsDefault] = useState(initialData?.isDefault || false);
  const [enabled, setEnabled] = useState(initialData?.enabled ?? true);
  const [showAvailability, setShowAvailability] = useState(initialData?.showAvailability ?? true);
  const [showResponseTime, setShowResponseTime] = useState(initialData?.showResponseTime ?? true);
  const [refreshIntervalSeconds, setRefreshIntervalSeconds] = useState<number>(
    initialData?.refreshIntervalSeconds ?? 30
  );
  const initialLanguage = languageSelectValue(initialData?.language);
  const [language, setLanguage] = useState(initialLanguage);
  const [showSubscriptions, setShowSubscriptions] = useState(
    !initialData?.settings?.subscriptions?.hidden
  );
  const [showRecentUpdates, setShowRecentUpdates] = useState(
    !initialData?.settings?.recentUpdates?.hidden
  );
  const [showPastIncidents, setShowPastIncidents] = useState(
    !initialData?.settings?.pastIncidents?.hidden
  );
  const [historyPeriod, setHistoryPeriod] = useState<StatusPagePeriod>(
    initialData?.historyPeriod ?? "90d"
  );
  const [hideBranding, setHideBranding] = useState(
    initialData?.hideBranding ?? false
  );
  // Always starts empty: the server never returns the password (only
  // `hasPassword`), so pre-filling anything here would be a fiction.
  const [password, setPassword] = useState("");
  // Auto-publish. A NEW page defaults to on; an existing page shows whatever
  // the server says, which for pages created before this feature is off — the
  // migration deliberately did not opt anyone in retroactively.
  const [autoPublish, setAutoPublish] = useState(
    initialData?.autoPublish ?? mode === "create"
  );
  const [autoPublishDelayInput, setAutoPublishDelayInput] = useState(
    (initialData?.autoPublishDelaySeconds ?? 60).toString()
  );
  const [upcomingDaysInput, setUpcomingDaysInput] = useState(
    (initialData?.maintenanceUpcomingDays ?? 7).toString()
  );
  const [pastDaysInput, setPastDaysInput] = useState(
    (initialData?.maintenancePastDays ?? 7).toString()
  );
  const [autoResolve, setAutoResolve] = useState<
    "always" | "if_untouched" | "never"
  >(
    (initialData?.autoResolve as "always" | "if_untouched" | "never") ??
      "if_untouched"
  );
  // Availability thresholds (edit mode only — defaults are right for a new
  // page). Kept as raw strings so an empty field can mean "use the default"
  // without fighting a numeric input's own empty-value coercion.
  const [thresholdUpInput, setThresholdUpInput] = useState(
    initialData?.settings?.availability?.thresholdUp?.toString() ?? ""
  );
  const [thresholdDegradedInput, setThresholdDegradedInput] = useState(
    initialData?.settings?.availability?.thresholdDegraded?.toString() ?? ""
  );
  // Planned maintenance is left out of the page's availability unless the
  // operator turns it back in (spec 2026-12-08-06). Omitted means true.
  const [excludeMaintenance, setExcludeMaintenance] = useState(
    initialData?.settings?.availability?.excludeMaintenance ?? true
  );
  // Attached checks. Seeded synchronously from initialCheckUids (no query in
  // flight for the seed itself — same reasoning as `initialName` above), then
  // fully controlled here: the wand can set it in bulk, and each badge can
  // remove itself.
  const [checkUids, setCheckUids] = useState<string[]>(initialCheckUids ?? []);

  // ── Unsaved-changes guard ─────────────────────────────────────────────────
  // The dirty check compares a snapshot of every persisted field against the
  // state the form was seeded with (captured once, before any edit). Covered
  // fields: name, slug, description, visibility, isDefault, enabled,
  // showAvailability, showResponseTime, historyPeriod, refreshIntervalSeconds,
  // language (as a change relative to the stored value, mirroring
  // `submittedLanguage`), subscriptions/recent-updates/past-incidents
  // visibility switches, hideBranding, unlock password (as typed),
  // autoPublish + delay + autoResolve, the two maintenance horizons (after
  // `parseDays`), the availability thresholds (raw input, edit mode),
  // excludeMaintenance, and the attached checkUids. Ephemeral UI state
  // (slugManuallyEdited, slugError, the wand) is excluded.
  const buildFormSnapshot = (): Record<string, unknown> => ({
    name,
    slug,
    description,
    visibility,
    isDefault,
    enabled,
    showAvailability,
    showResponseTime,
    historyPeriod,
    refreshIntervalSeconds,
    languageChanged: language !== initialLanguage,
    showSubscriptions,
    showRecentUpdates,
    showPastIncidents,
    hideBranding,
    password: password.trim(),
    autoPublish,
    autoPublishDelaySeconds: Number.isFinite(Number(autoPublishDelayInput))
      ? Math.max(0, Math.trunc(Number(autoPublishDelayInput)))
      : 60,
    autoResolve,
    maintenanceUpcomingDays: parseDays(upcomingDaysInput),
    maintenancePastDays: parseDays(pastDaysInput),
    thresholdUp: thresholdUpInput.trim(),
    thresholdDegraded: thresholdDegradedInput.trim(),
    excludeMaintenance,
    checkUids: [...checkUids],
  });
  const baselineSnapshot = useState(buildFormSnapshot)[0];
  const snapshotDirty = !snapshotsEqual(
    buildFormSnapshot(),
    baselineSnapshot,
  );
  // A successful save navigates before the form can re-render its new state,
  // so the submit handler flips this around `onSubmit` and the guard stays
  // silent for that navigation. Reset when still mounted after the submit
  // settles (failure, or a save that did not navigate) so the guard comes
  // back for further edits.
  const [savedBypass, setSavedBypass] = useState(false);
  const mountedRef = useRef(true);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);
  const dirty = snapshotDirty && !savedBypass;
  const { blocker } = useUnsavedChanges(dirty);

  // The wand only offers to fill a BLANK form — once the operator has typed a
  // name or attached a check (by hand or via a deep link), it steps aside.
  const showWand =
    mode === "create" && name.trim() === "" && checkUids.length === 0;

  const handleWandClick = () => {
    const prefill = buildStatusPageWandPrefill(orgName, allChecks ?? []);
    setName(prefill.name);
    setCheckUids(prefill.checkUids);
  };

  useEffect(() => {
    if (!slugManuallyEdited && mode === "create") {
      setSlug(slugify(name));
    }
  }, [name, slugManuallyEdited, mode]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();

    const subscriptions = { hidden: !showSubscriptions };
    const recentUpdates = { hidden: !showRecentUpdates };
    const pastIncidents = { hidden: !showPastIncidents };
    const anyVisibilityHidden =
      !showSubscriptions || !showRecentUpdates || !showPastIncidents;
    const settings =
      mode === "edit"
        ? {
            subscriptions,
            recentUpdates,
            pastIncidents,
            availability:
              thresholdUpInput.trim() === "" &&
              thresholdDegradedInput.trim() === "" &&
              excludeMaintenance
                ? null
                : {
                    thresholdUp:
                      thresholdUpInput.trim() === "" ? undefined : Number(thresholdUpInput),
                    thresholdDegraded:
                      thresholdDegradedInput.trim() === ""
                        ? undefined
                        : Number(thresholdDegradedInput),
                    excludeMaintenance: excludeMaintenance ? undefined : false,
                  },
          }
        : anyVisibilityHidden
          ? {
              ...(showSubscriptions ? {} : { subscriptions }),
              ...(showRecentUpdates ? {} : { recentUpdates }),
              ...(showPastIncidents ? {} : { pastIncidents }),
            }
          : undefined;

    setSlugError(undefined);
    setSavedBypass(true);
    try {
      await submit(settings);
    } catch (err) {
      // A rejected save must reach the operator, not error tracking as an
      // unhandled rejection. A refused demo write already got its toast from
      // api/client.ts.
      if (isDemoReadOnlyError(err)) return;
      const slugMessage = getApiErrorField(err, "slug");
      if (slugMessage) setSlugError(slugMessage);
      toast.error(
        err instanceof ApiError
          ? err.message
          : mode === "create"
            ? t("form.createFailed")
            : t("form.updateFailed")
      );
    } finally {
      // After a successful save the route has already navigated (the guard
      // stayed silent for it); only reset when the operator is still here.
      if (mountedRef.current) setSavedBypass(false);
    }
  };

  // Only send the language when there is something to say: saving another
  // setting must not rewrite "fr-FR" to "fr" or fill an unset page.
  const submittedLanguage = (): string | null | undefined => {
    if (language === initialLanguage) return undefined;
    return language === BROWSER_LANGUAGE ? null : language;
  };

  const submit = (settings: StatusPageFormData["settings"]) =>
    onSubmit({
      name,
      slug,
      description,
      visibility,
      isDefault,
      enabled,
      showAvailability,
      showResponseTime,
      historyPeriod,
      refreshIntervalSeconds,
      language: submittedLanguage(),
      hideBranding,
      // Send the password only when the operator typed one. An empty field on
      // an already-protected page means "leave it as it is", NOT "clear it" —
      // clearing is done by switching the page off `password` visibility.
      password: password.trim() === "" ? undefined : password,
      autoPublish,
      // An unparseable or blank delay falls back to the documented default
      // rather than sending NaN, which the API would reject with a validation
      // error the operator cannot act on.
      autoPublishDelaySeconds: Number.isFinite(Number(autoPublishDelayInput))
        ? Math.max(0, Math.trunc(Number(autoPublishDelayInput)))
        : 60,
      autoResolve,
      maintenanceUpcomingDays: parseDays(upcomingDaysInput),
      maintenancePastDays: parseDays(pastDaysInput),
      settings,
      checkUids,
    });

  return (
    <form onSubmit={handleSubmit} className="space-y-6 max-w-2xl">
      <LeaveConfirmDialog blocker={blocker} />
      <div className="flex flex-wrap items-center gap-4">
        <Button type="button" variant="ghost" size="icon" onClick={onCancel} aria-label={t("common:back")}>
          <ArrowLeft className="h-4 w-4" />
        </Button>
        <h1 className="text-xl font-semibold tracking-tight sm:text-2xl">
          {mode === "create" ? t("form.newTitle") : t("form.editTitle")}
        </h1>
        {showWand && (
          <Button
            type="button"
            variant="outline"
            className="ml-auto"
            onClick={handleWandClick}
            disabled={!allChecksLoaded}
            data-testid="wand-prefill-status-page"
            aria-label={t("wand.prefill", "Prefill for me")}
          >
            {allChecksLoaded ? (
              <Wand2 className="h-4 w-4 sm:mr-2" />
            ) : (
              <Loader2 className="h-4 w-4 animate-spin sm:mr-2" />
            )}
            <span className="hidden sm:inline">
              {t("wand.prefill", "Prefill for me")}
            </span>
          </Button>
        )}
      </div>

      <Card>
        <CardHeader>
          <CardTitle>{t("form.detailsTitle")}</CardTitle>
          <CardDescription>
            {mode === "create"
              ? t("form.detailsDescriptionCreate")
              : t("form.detailsDescriptionEdit")}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {checkUids.length > 0 && (
            <div
              className="flex flex-wrap items-center gap-2 rounded-md border bg-muted/40 px-3 py-2"
              data-testid="status-page-prefilled-check"
            >
              <span className="text-sm text-muted-foreground">
                {t("form.willInclude")}
              </span>
              {checkUids.map((uid) => (
                <Badge
                  key={uid}
                  variant="secondary"
                  className="gap-1 pr-1"
                  data-testid="status-page-attached-check"
                  data-check-name={checkNamesByUid?.get(uid) ?? uid}
                >
                  {checkNamesByUid?.get(uid) ?? uid}
                  <button
                    type="button"
                    onClick={() =>
                      setCheckUids((prev) =>
                        prev.filter((existing) => existing !== uid),
                      )
                    }
                    aria-label={t("form.removeCheck", "Remove")}
                    className="ml-0.5 rounded-full p-0.5 hover:bg-background/60"
                  >
                    <X className="h-3 w-3" />
                  </button>
                </Badge>
              ))}
            </div>
          )}

          <div className="space-y-2">
            <Label htmlFor="name">{t("form.name")}</Label>
            <Input
              id="name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder={t("form.namePlaceholder")}
              required
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="slug">{t("form.slug")}</Label>
            <Input
              id="slug"
              value={slug}
              onChange={(e) => {
                setSlug(e.target.value);
                setSlugManuallyEdited(true);
                setSlugError(undefined);
              }}
              placeholder={t("form.slugPlaceholder")}
              required
              pattern="^[a-z][a-z0-9-]{2,99}$"
              title={t("form.slugPatternHint")}
              aria-invalid={slugError ? true : undefined}
              data-testid="status-page-slug-input"
            />
            {slugError && (
              <p
                className="text-xs text-destructive"
                role="alert"
                data-testid="status-page-slug-error"
              >
                {slugError}
              </p>
            )}
            <p className="text-xs text-muted-foreground">
              {t("form.slugHelp")}
            </p>
          </div>

          <div className="space-y-2">
            <Label htmlFor="description">{t("form.description")}</Label>
            <Textarea
              id="description"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder={t("form.descriptionPlaceholder")}
              rows={3}
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="visibility">{t("visibilityField.label")}</Label>
            <Select value={visibility} onValueChange={(v) => setVisibility(v as StatusPageVisibility)}>
              <SelectTrigger id="visibility" aria-describedby="status-page-visibility-hint">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="public">{t("visibilityField.public")}</SelectItem>
                <SelectItem value="private">{t("visibilityField.private")}</SelectItem>
                <SelectItem value="password">{t("visibilityField.password")}</SelectItem>
              </SelectContent>
            </Select>
            <p
              id="status-page-visibility-hint"
              className="text-xs text-muted-foreground"
              data-testid="status-page-visibility-hint"
            >
              {visibility === "private"
                ? t("visibilityField.privateHint")
                : visibility === "password"
                  ? t("visibilityField.passwordHint")
                  : t("visibilityField.publicHint")}
            </p>
          </div>

          {/* The password field appears only for the visibility that uses it.
              On a page that already has one it is optional — the placeholder
              says so — because the server keeps the stored hash when the field
              is left empty, and re-typing a shared secret to save an unrelated
              setting would be a trap. */}
          {visibility === "password" && (
            <div className="space-y-2">
              <Label htmlFor="status-page-password">
                {t("visibilityField.passwordLabel")}
              </Label>
              <Input
                id="status-page-password"
                type="password"
                autoComplete="new-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required={!initialData?.hasPassword}
                minLength={6}
                placeholder={
                  initialData?.hasPassword
                    ? t("visibilityField.passwordKeepPlaceholder")
                    : t("visibilityField.passwordPlaceholder")
                }
                data-testid="status-page-password-field"
              />
              <p className="text-xs text-muted-foreground">
                {t("visibilityField.passwordFieldHint")}
              </p>
            </div>
          )}

          <div className="flex items-center justify-between">
            <div className="space-y-0.5">
              <Label htmlFor="default-status-page">{t("form.defaultLabel")}</Label>
              <p className="text-xs text-muted-foreground">
                {t("form.defaultHint")}
              </p>
            </div>
            <Switch id="default-status-page" checked={isDefault} onCheckedChange={setIsDefault} />
          </div>

          {/* White label (spec 2026-08-21-07). The toggle is NEVER disabled,
              even when the org is not entitled: the flag is stored either way,
              so upgrading a plan takes effect without anyone coming back here.
              The note below is what explains that the setting is currently
              inert — an entitlement is a billing state, not a form error. */}
          <div className="flex items-start justify-between gap-4">
            <div className="space-y-0.5">
              <Label htmlFor="hide-branding">{t("branding.hideBranding")}</Label>
              <p className="text-xs text-muted-foreground">
                {t("branding.hideBrandingHint")}
              </p>
              {hideBranding && initialData?.whiteLabelAllowed === false && (
                <p
                  className="text-xs text-muted-foreground"
                  data-testid="white-label-locked-note"
                >
                  {t("branding.hideBrandingLocked")}
                </p>
              )}
            </div>
            <Switch
              id="hide-branding"
              checked={hideBranding}
              onCheckedChange={setHideBranding}
              data-testid="hide-branding-switch"
            />
          </div>

          {mode === "edit" && (
            <div className="flex items-center justify-between">
              <div className="space-y-0.5">
                <Label htmlFor="status-page-enabled">{t("enabled")}</Label>
                <p className="text-xs text-muted-foreground">
                  {t("form.enabledHint")}
                </p>
              </div>
              <Switch id="status-page-enabled" checked={enabled} onCheckedChange={setEnabled} />
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>{t("form.displayOptionsTitle")}</CardTitle>
          <CardDescription>
            {t("form.displayOptionsDescription")}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex items-center justify-between">
            <div className="space-y-0.5">
              <Label htmlFor="show-availability">{t("form.showAvailability")}</Label>
              <p className="text-xs text-muted-foreground">
                {t("form.showAvailabilityHint")}
              </p>
            </div>
            <Switch id="show-availability" checked={showAvailability} onCheckedChange={setShowAvailability} />
          </div>

          {mode === "edit" && (
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2" data-testid="availability-thresholds">
              <div className="space-y-2">
                <Label htmlFor="thresholdUp">{t("form.thresholdUpLabel")}</Label>
                <Input
                  id="thresholdUp"
                  type="number"
                  min={0}
                  max={100}
                  step="any"
                  inputMode="decimal"
                  value={thresholdUpInput}
                  onChange={(e) => setThresholdUpInput(e.target.value)}
                  placeholder={t("form.thresholdUpPlaceholder")}
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="thresholdDegraded">{t("form.thresholdDegradedLabel")}</Label>
                <Input
                  id="thresholdDegraded"
                  type="number"
                  min={0}
                  max={100}
                  step="any"
                  inputMode="decimal"
                  value={thresholdDegradedInput}
                  onChange={(e) => setThresholdDegradedInput(e.target.value)}
                  placeholder={t("form.thresholdDegradedPlaceholder")}
                />
                <p className="text-xs text-muted-foreground sm:col-span-2">
                  {t("form.thresholdHint")}
                </p>
              </div>
            </div>
          )}

          {mode === "edit" && (
            <div className="flex items-center justify-between gap-4">
              <div className="space-y-0.5">
                <Label htmlFor="excludeMaintenance">{t("form.excludeMaintenance")}</Label>
                <p className="text-xs text-muted-foreground">
                  {t("form.excludeMaintenanceHint")}
                </p>
              </div>
              <Switch
                id="excludeMaintenance"
                checked={excludeMaintenance}
                onCheckedChange={setExcludeMaintenance}
                data-testid="exclude-maintenance-switch"
              />
            </div>
          )}

          <div className="flex items-center justify-between">
            <div className="space-y-0.5">
              <Label htmlFor="show-response-time">{t("form.showResponseTime")}</Label>
              <p className="text-xs text-muted-foreground">
                {t("form.showResponseTimeHint")}
              </p>
            </div>
            <Switch id="show-response-time" checked={showResponseTime} onCheckedChange={setShowResponseTime} />
          </div>

          <div className="flex items-center justify-between">
            <div className="space-y-0.5">
              <Label htmlFor="show-subscriptions">{t("form.showSubscriptions")}</Label>
              <p className="text-xs text-muted-foreground">
                {t("form.showSubscriptionsHint")}
              </p>
            </div>
            <Switch
              id="show-subscriptions"
              data-testid="show-subscriptions-switch"
              checked={showSubscriptions}
              onCheckedChange={setShowSubscriptions}
            />
          </div>

          <div className="flex items-center justify-between">
            <div className="space-y-0.5">
              <Label htmlFor="show-recent-updates">{t("form.showRecentUpdates")}</Label>
              <p className="text-xs text-muted-foreground">
                {t("form.showRecentUpdatesHint")}
              </p>
            </div>
            <Switch
              id="show-recent-updates"
              data-testid="show-recent-updates-switch"
              checked={showRecentUpdates}
              onCheckedChange={setShowRecentUpdates}
            />
          </div>

          <div className="flex items-center justify-between">
            <div className="space-y-0.5">
              <Label htmlFor="show-past-incidents">{t("form.showPastIncidents")}</Label>
              <p className="text-xs text-muted-foreground">
                {t("form.showPastIncidentsHint")}
              </p>
            </div>
            <Switch
              id="show-past-incidents"
              data-testid="show-past-incidents-switch"
              checked={showPastIncidents}
              onCheckedChange={setShowPastIncidents}
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="historyPeriod">{t("form.historyPeriod")}</Label>
            <Select
              value={historyPeriod}
              onValueChange={(v) => setHistoryPeriod(v as StatusPagePeriod)}
            >
              <SelectTrigger id="historyPeriod">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="24h">{t("form.historyPeriod24h")}</SelectItem>
                <SelectItem value="7d">{t("form.historyPeriod7d")}</SelectItem>
                <SelectItem value="30d">{t("form.historyPeriod30d")}</SelectItem>
                <SelectItem value="90d">{t("form.historyPeriod90d")}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="space-y-2">
            <Label htmlFor="refreshInterval">{t("form.refreshInterval")}</Label>
            <Select
              value={String(refreshIntervalSeconds)}
              onValueChange={(v) => setRefreshIntervalSeconds(Number(v))}
            >
              <SelectTrigger
                id="refreshInterval"
                data-testid="status-page-refresh-interval-select"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="0">{t("form.refreshIntervalOff")}</SelectItem>
                <SelectItem value="15">{t("form.refreshInterval15s")}</SelectItem>
                <SelectItem value="30">{t("form.refreshInterval30s")}</SelectItem>
                <SelectItem value="60">{t("form.refreshInterval1m")}</SelectItem>
                <SelectItem value="300">{t("form.refreshInterval5m")}</SelectItem>
              </SelectContent>
            </Select>
            <p className="text-xs text-muted-foreground">{t("form.refreshIntervalHint")}</p>
          </div>

          <div className="space-y-2">
            <div className="flex items-center gap-1">
              <Label htmlFor="language">{t("form.languageLabel")}</Label>
              {/* A popover rather than a tooltip: it has to open on a tap. */}
              <Popover>
                <PopoverTrigger asChild>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    className="h-6 w-6 text-muted-foreground"
                    aria-label={t("form.languageInfoLabel")}
                    data-testid="status-page-language-info"
                  >
                    <Info className="h-4 w-4" />
                  </Button>
                </PopoverTrigger>
                <PopoverContent
                  className="w-64 p-3 text-sm"
                  data-testid="status-page-language-info-content"
                >
                  {t("form.languageInfo")}
                </PopoverContent>
              </Popover>
            </div>
            <Select value={language} onValueChange={setLanguage}>
              <SelectTrigger id="language" data-testid="status-page-language-select">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={BROWSER_LANGUAGE}>{t("form.languageFromBrowser")}</SelectItem>
                {LANGUAGES.map(({ code, label }) => (
                  <SelectItem key={code} value={code}>
                    {label}
                  </SelectItem>
                ))}
                {initialLanguage !== BROWSER_LANGUAGE && !supportedLanguage(initialLanguage) && (
                  <SelectItem value={initialLanguage}>{initialLanguage}</SelectItem>
                )}
              </SelectContent>
            </Select>
            <p className="text-xs text-muted-foreground">{t("form.languageHint")}</p>
          </div>
        </CardContent>
      </Card>

      <Card data-testid="status-page-auto-publish-card">
        <CardHeader>
          <CardTitle>{t("form.publicationTitle")}</CardTitle>
          <CardDescription>
            {t("form.publicationDescription")}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex items-center justify-between gap-4">
            <div className="space-y-0.5">
              <Label htmlFor="autoPublish">{t("form.autoPublishLabel")}</Label>
              <p className="text-xs text-muted-foreground">
                {t("form.autoPublishHint")}
              </p>
            </div>
            <Switch
              id="autoPublish"
              checked={autoPublish}
              onCheckedChange={setAutoPublish}
              data-testid="status-page-auto-publish-switch"
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="autoPublishDelaySeconds">
              {t("form.autoPublishDelayLabel")}
            </Label>
            <Input
              id="autoPublishDelaySeconds"
              type="number"
              min={0}
              max={86400}
              value={autoPublishDelayInput}
              onChange={(e) => setAutoPublishDelayInput(e.target.value)}
              disabled={!autoPublish}
              data-testid="status-page-auto-publish-delay"
            />
            <p className="text-xs text-muted-foreground">
              {t("form.autoPublishDelayHint")}
            </p>
          </div>

          <div className="space-y-2">
            <Label htmlFor="autoResolve">{t("form.autoResolveLabel")}</Label>
            <Select
              value={autoResolve}
              onValueChange={(v) =>
                setAutoResolve(v as "always" | "if_untouched" | "never")
              }
              disabled={!autoPublish}
            >
              <SelectTrigger
                id="autoResolve"
                data-testid="status-page-auto-resolve"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="if_untouched">
                  {t("form.autoResolveIfUntouched")}
                </SelectItem>
                <SelectItem value="always">{t("form.autoResolveAlways")}</SelectItem>
                <SelectItem value="never">{t("form.autoResolveNever")}</SelectItem>
              </SelectContent>
            </Select>
            <p className="text-xs text-muted-foreground">
              {t("form.autoResolveHint")}
            </p>
          </div>
        </CardContent>
      </Card>

      <Card data-testid="status-page-maintenance-card">
        <CardHeader>
          <CardTitle>{t("form.maintenanceTitle")}</CardTitle>
          <CardDescription>{t("form.maintenanceDescription")}</CardDescription>
        </CardHeader>
        <CardContent className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div className="space-y-2">
            <Label htmlFor="maintenanceUpcomingDays">
              {t("form.maintenanceUpcomingDaysLabel")}
            </Label>
            <Input
              id="maintenanceUpcomingDays"
              type="number"
              min={0}
              max={90}
              value={upcomingDaysInput}
              onChange={(e) => setUpcomingDaysInput(e.target.value)}
              data-testid="status-page-maintenance-upcoming-days"
            />
            <p className="text-xs text-muted-foreground">
              {t("form.maintenanceDaysHint")}
            </p>
          </div>
          <div className="space-y-2">
            <Label htmlFor="maintenancePastDays">
              {t("form.maintenancePastDaysLabel")}
            </Label>
            <Input
              id="maintenancePastDays"
              type="number"
              min={0}
              max={90}
              value={pastDaysInput}
              onChange={(e) => setPastDaysInput(e.target.value)}
              data-testid="status-page-maintenance-past-days"
            />
            <p className="text-xs text-muted-foreground">
              {t("form.maintenanceDaysHint")}
            </p>
          </div>
        </CardContent>
      </Card>

      {/*
        Sticky: on the edit route, more cards (appearance, branding, custom
        domain, subscribers) follow the form, so a plain row would sit in the
        middle of the page. Pinned to the bottom of the viewport while the form
        is on screen, it stays reachable whatever is added below.
      */}
      <div
        className="sticky bottom-(--safe-bottom) z-10 flex gap-3 border-t bg-background py-3"
        data-testid="status-page-form-actions"
      >
        <Button
          type="button"
          variant="outline"
          onClick={onCancel}
          data-testid="status-page-form-cancel"
        >
          {t("form.cancel")}
        </Button>
        <Button
          type="submit"
          disabled={isPending || !name || !slug}
          data-testid="status-page-form-submit"
        >
          {isPending && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
          {mode === "create" ? t("form.createStatusPage") : t("form.saveChanges")}
        </Button>
      </div>
    </form>
  );
}
