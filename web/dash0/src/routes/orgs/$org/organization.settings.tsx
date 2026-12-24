import { useState, useEffect } from "react";
import { useTranslation } from "react-i18next";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Alert, AlertDescription } from "@/components/ui/alert";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
} from "@/components/ui/card";
import { AlertCircle, Check, Loader2 } from "lucide-react";
import { ApiError, getApiErrorField, markOrgDeleted } from "@/api/client";
import { useQueryClient } from "@tanstack/react-query";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  useDeleteOrg,
  useEscalationPolicies,
  useOrgSettings,
  useUpdateOrgSettings,
} from "@/api/hooks";
import { useAuth } from "@/contexts/AuthContext";
import { reminderDurationLabel, reminderOptions } from "@/lib/reminder-interval";
import {
  ConfirmByTypingButton,
  DangerZone,
} from "@/components/shared/danger-zone";
import { OrgProfileCard } from "@/components/shared/org-profile-card";
import { DocsLink } from "@/components/shared/docs-link";
import { BrowserSealingCard } from "@/components/shared/browser-sealing-card";
import { RequireTwoFactorCard } from "@/components/shared/require-two-factor-card";
import { AuditRetentionCard } from "@/components/shared/audit-retention-card";
import { EventFeedsCard } from "@/components/shared/event-feeds-card";
import { DefaultRegionsCard } from "@/components/shared/default-regions-card";

// Sentinel Select value for "no org default" (Radix needs a non-empty value).
const NO_DEFAULT = "__none__";

export const Route = createFileRoute("/orgs/$org/organization/settings")({
  component: SettingsPage,
});

function SettingsPage() {
  const { t } = useTranslation("org");
  const { t: tc } = useTranslation("common");
  const { org } = Route.useParams();
  const navigate = useNavigate();
  const { user, adoptOrgDeletionSession } = useAuth();
  const queryClient = useQueryClient();
  const { data: settings, isLoading } = useOrgSettings(org);
  const deleteOrg = useDeleteOrg(org);
  const { data: policies } = useEscalationPolicies(org);
  const updateSettings = useUpdateOrgSettings(org);
  const updateSessionSettings = useUpdateOrgSettings(org);
  const updateEscalationSettings = useUpdateOrgSettings(org);
  const updateDiagnosticsSettings = useUpdateOrgSettings(org);
  const updateEmbedSettings = useUpdateOrgSettings(org);
  const updateAvailabilitySettings = useUpdateOrgSettings(org);
  const updateReminderSettings = useUpdateOrgSettings(org);

  const [defaultPolicyUid, setDefaultPolicyUid] = useState<string>(NO_DEFAULT);
  const [escalationError, setEscalationError] = useState<string | null>(null);
  const [escalationSaved, setEscalationSaved] = useState(false);

  // Path-trace-on-failure org default. Defaults to true BEFORE the settings
  // load, matching the server's "absent means on" — a false initial value would
  // flash an unchecked switch for an org that is in fact tracing.
  const [tracerouteOnFailure, setTracerouteOnFailure] = useState(true);
  // Availability excludes planned maintenance: "absent means on" server side.
  const [excludeMaintenance, setExcludeMaintenance] = useState(true);
  const [availabilityError, setAvailabilityError] = useState<string | null>(null);
  const [availabilitySaved, setAvailabilitySaved] = useState(false);
  const [diagnosticsError, setDiagnosticsError] = useState<string | null>(null);
  const [diagnosticsSaved, setDiagnosticsSaved] = useState(false);

  // Org default incident reminder interval (spec 2026-10-12-16), as the
  // select's string value. "0" (off) until the settings load, matching the
  // server's "absent means off".
  const [reminderDefault, setReminderDefault] = useState("0");
  const [reminderError, setReminderError] = useState<string | null>(null);
  const [reminderSaved, setReminderSaved] = useState(false);

  // Status-page embed allowlist, edited as one origin per line.
  const [embedOrigins, setEmbedOrigins] = useState("");
  const [embedError, setEmbedError] = useState<string | null>(null);
  const [embedSaved, setEmbedSaved] = useState(false);

  const [emailPattern, setEmailPattern] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [fieldError, setFieldError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  const [testEmail, setTestEmail] = useState("");

  // Hours, as a string so the field can be legitimately empty ("inherit the
  // platform default") rather than coerced to 0.
  const [sessionHours, setSessionHours] = useState("");
  const [sessionError, setSessionError] = useState<string | null>(null);
  const [sessionSaved, setSessionSaved] = useState(false);

  useEffect(() => {
    if (settings) {
      setEmailPattern(settings.registrationEmailPattern || "");
      setSessionHours(
        settings.sessionMaxDurationSeconds != null
          ? String(Math.round(settings.sessionMaxDurationSeconds / 3600))
          : "",
      );
      setDefaultPolicyUid(settings.defaultEscalationPolicyUid || NO_DEFAULT);
      setTracerouteOnFailure(settings.tracerouteOnFailure ?? true);
      setExcludeMaintenance(settings.availabilityExcludeMaintenance ?? true);
      setReminderDefault(String(settings.reminderIntervalSeconds ?? 0));
      setEmbedOrigins((settings.statusPageAllowedEmbedOrigins ?? []).join("\n"));
    }
  }, [settings]);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setFieldError(null);
    setSaved(false);

    try {
      await updateSettings.mutateAsync({
        registrationEmailPattern: emailPattern,
      });
      setSaved(true);
      setTimeout(() => setSaved(false), 3000);
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.code === "INVALID_AUTO_JOIN_REGEX") {
          setFieldError(err.message);
        } else {
          setError(err.message);
        }
      } else {
        setError(t("settings.unexpectedError"));
      }
    }
  };

  const handleSaveSessionDuration = async (e: React.FormEvent) => {
    e.preventDefault();
    setSessionError(null);
    setSessionSaved(false);

    const trimmed = sessionHours.trim();
    const hours = trimmed === "" ? 0 : Number(trimmed);

    if (trimmed !== "" && (!Number.isFinite(hours) || hours < 0)) {
      setSessionError(t("settings.unexpectedError"));
      return;
    }

    try {
      await updateSessionSettings.mutateAsync({
        // A value <= 0 clears the override (see UpdateOrgSettingsRequest) —
        // an empty field means "inherit the platform default".
        sessionMaxDurationSeconds: Math.round(hours * 3600),
      });
      setSessionSaved(true);
      setTimeout(() => setSessionSaved(false), 3000);
    } catch (err) {
      setSessionError(
        err instanceof ApiError ? err.message : t("settings.unexpectedError"),
      );
    }
  };

  const handleSaveDefaultEscalation = async (e: React.FormEvent) => {
    e.preventDefault();
    setEscalationError(null);
    setEscalationSaved(false);

    try {
      await updateEscalationSettings.mutateAsync({
        // Empty string clears the org default; a UID sets it.
        defaultEscalationPolicyUid:
          defaultPolicyUid === NO_DEFAULT ? "" : defaultPolicyUid,
      });
      setEscalationSaved(true);
      setTimeout(() => setEscalationSaved(false), 3000);
    } catch (err) {
      setEscalationError(
        err instanceof ApiError ? err.message : t("settings.unexpectedError"),
      );
    }
  };

  const handleSaveReminderDefault = async (e: React.FormEvent) => {
    e.preventDefault();
    setReminderError(null);
    setReminderSaved(false);

    try {
      await updateReminderSettings.mutateAsync({
        reminderIntervalSeconds: Number.parseInt(reminderDefault, 10) || 0,
      });
      setReminderSaved(true);
      setTimeout(() => setReminderSaved(false), 3000);
    } catch (err) {
      setReminderError(
        err instanceof ApiError ? err.message : t("settings.unexpectedError"),
      );
    }
  };

  const handleSaveAvailability = async (enabled: boolean) => {
    setAvailabilityError(null);
    setAvailabilitySaved(false);
    setExcludeMaintenance(enabled);

    try {
      await updateAvailabilitySettings.mutateAsync({
        availabilityExcludeMaintenance: enabled,
      });
      setAvailabilitySaved(true);
      setTimeout(() => setAvailabilitySaved(false), 3000);
    } catch (err) {
      setExcludeMaintenance(!enabled);
      setAvailabilityError(
        err instanceof ApiError ? err.message : t("settings.unexpectedError"),
      );
    }
  };

  const handleSaveDiagnostics = async (enabled: boolean) => {
    setDiagnosticsError(null);
    setDiagnosticsSaved(false);
    setTracerouteOnFailure(enabled);

    try {
      await updateDiagnosticsSettings.mutateAsync({
        tracerouteOnFailure: enabled,
      });
      setDiagnosticsSaved(true);
      setTimeout(() => setDiagnosticsSaved(false), 3000);
    } catch (err) {
      // Put the switch back: leaving it where the user clicked would show a
      // setting that was never saved.
      setTracerouteOnFailure(!enabled);
      setDiagnosticsError(
        err instanceof ApiError ? err.message : t("settings.unexpectedError"),
      );
    }
  };

  const handleSaveEmbedOrigins = async (e: React.FormEvent) => {
    e.preventDefault();
    setEmbedError(null);
    setEmbedSaved(false);

    // One origin per line; commas and spaces are accepted too so a pasted
    // comma-separated list works. The server validates each entry.
    const origins = embedOrigins
      .split(/[\s,]+/)
      .map((origin) => origin.trim())
      .filter((origin) => origin !== "");

    try {
      await updateEmbedSettings.mutateAsync({
        statusPageAllowedEmbedOrigins: origins,
      });
      setEmbedSaved(true);
      setTimeout(() => setEmbedSaved(false), 3000);
    } catch (err) {
      setEmbedError(
        getApiErrorField(err, "statusPageAllowedEmbedOrigins") ??
          (err instanceof ApiError ? err.message : t("settings.unexpectedError")),
      );
    }
  };

  const handleDeleteOrg = async () => {
    try {
      // Tombstone the slug BEFORE the request settles: list queries and the
      // live-events socket are still addressed to this org and start failing
      // the instant it is gone. Without this, redirectToExpiredLogin would
      // hard-navigate to the deleted org's login page (which 404s) and beat the
      // deliberate navigation below.
      markOrgDeleted(org);

      const session = await deleteOrg.mutateAsync(org);
      toast.success(t("settings.dangerZone.deleted", { org }));

      // Deleting an org must not sign the owner out (issue #206). The server
      // hands back a replacement session — scoped to a surviving org, or
      // org-less — and adopting it is what keeps the user authenticated.
      const nextOrg = adoptOrgDeletionSession(session);

      if (nextOrg) {
        await navigate({ to: "/orgs/$org", params: { org: nextOrg } });
      } else {
        await navigate({
          to: "/no-org",
          search: { membershipPending: undefined },
        });
      }

      // Only now, off the dead org's routes, drop its cached queries. Every
      // org-scoped key carries the slug, so this evicts exactly that org and
      // leaves the surviving one's cache (already being refetched) alone.
      queryClient.removeQueries({
        predicate: (query) => query.queryKey.includes(org),
      });
    } catch (err) {
      toast.error(
        err instanceof ApiError ? err.message : t("settings.unexpectedError"),
      );
    }
  };

  let testResult: "match" | "no-match" | null = null;
  if (emailPattern && testEmail) {
    try {
      testResult = new RegExp(emailPattern).test(testEmail)
        ? "match"
        : "no-match";
    } catch {
      testResult = "no-match";
    }
  }

  if (isLoading) {
    return (
      <div className="flex items-center justify-center py-12">
        <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
      </div>
    );
  }

  return (
    <>
      {/* Owner-only, like the danger zone below — the server enforces it with
          RequireOrgOwner, so hiding the card from an admin is UX only. */}
      {user?.isOwner && <OrgProfileCard org={org} />}

      <Card className={user?.isOwner ? "mt-6" : undefined}>
        <CardHeader className="flex flex-row items-start justify-between gap-3 space-y-0">
          <div>
            <h2 className="font-semibold leading-none tracking-tight">{t("settings.autoJoin")}</h2>
            <CardDescription>
              {t("settings.autoJoinFullDescription")}
            </CardDescription>
          </div>
          <DocsLink href="https://docs.solidping.io/configuration/authentication" />
        </CardHeader>
        <CardContent>
          <form onSubmit={handleSave} className="space-y-4">
            {error && (
              <Alert variant="destructive">
                <AlertCircle className="h-4 w-4" />
                <AlertDescription>{error}</AlertDescription>
              </Alert>
            )}

            {saved && (
              <Alert data-testid="settings-saved">
                <Check className="h-4 w-4" />
                <AlertDescription>{t("settings.saved")}</AlertDescription>
              </Alert>
            )}

            <div className="space-y-2">
              <Label htmlFor="emailPattern">{t("settings.emailPattern")}</Label>
              <Input
                id="emailPattern"
                type="text"
                placeholder={t("settings.emailPlaceholder")}
                value={emailPattern}
                onChange={(e) => {
                  setEmailPattern(e.target.value);
                  setFieldError(null);
                }}
                disabled={updateSettings.isPending}
                aria-invalid={fieldError != null}
              />
              {fieldError && (
                <p className="text-xs text-destructive">{fieldError}</p>
              )}
              <p
                className="text-xs text-muted-foreground"
                dangerouslySetInnerHTML={{ __html: t("settings.autoJoinHelp") }}
              />
            </div>

            <div className="space-y-2">
              <Label htmlFor="testEmail">
                {t("settings.testAgainstEmail", "Test against email")}
              </Label>
              <Input
                id="testEmail"
                type="email"
                value={testEmail}
                onChange={(e) => setTestEmail(e.target.value)}
                placeholder="user@example.com"
              />
              {testResult && (
                <p
                  data-testid="email-pattern-test-result"
                  data-result={testResult}
                  className={`text-xs ${
                    testResult === "match"
                      ? "text-green-600"
                      : "text-muted-foreground"
                  }`}
                >
                  {testResult === "match"
                    ? t("settings.testMatch", "✓ matches the pattern")
                    : t("settings.testNoMatch", "✗ does not match the pattern")}
                </p>
              )}
            </div>

            <Button
              type="submit"
              disabled={updateSettings.isPending}
              data-testid="auto-join-pattern-save"
            >
              {updateSettings.isPending ? (
                <>
                  <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                  {tc("saving")}
                </>
              ) : (
                tc("save")
              )}
            </Button>
          </form>
        </CardContent>
      </Card>

      <Card className="mt-6">
        <CardHeader>
          <h2 className="font-semibold leading-none tracking-tight">{t("settings.sessionDuration")}</h2>
          <CardDescription>
            {t("settings.sessionDurationFullDescription")}
          </CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={handleSaveSessionDuration} className="space-y-4">
            {sessionError && (
              <Alert variant="destructive">
                <AlertCircle className="h-4 w-4" />
                <AlertDescription>{sessionError}</AlertDescription>
              </Alert>
            )}

            {sessionSaved && (
              <Alert data-testid="session-settings-saved">
                <Check className="h-4 w-4" />
                <AlertDescription>{t("settings.saved")}</AlertDescription>
              </Alert>
            )}

            <div className="space-y-2">
              <Label htmlFor="sessionHours">
                {t("settings.sessionDurationHoursLabel")}
              </Label>
              <Input
                id="sessionHours"
                type="number"
                min="0"
                step="1"
                inputMode="numeric"
                placeholder={t("settings.sessionDurationPlaceholder")}
                value={sessionHours}
                onChange={(e) => {
                  setSessionHours(e.target.value);
                  setSessionError(null);
                }}
                disabled={updateSessionSettings.isPending}
                aria-invalid={sessionError != null}
                className="max-w-xs"
                data-testid="session-duration-hours"
              />
              <p className="text-xs text-muted-foreground">
                {t("settings.sessionDurationHelp")}
              </p>
            </div>

            <Button
              type="submit"
              disabled={updateSessionSettings.isPending}
              data-testid="session-duration-save"
            >
              {updateSessionSettings.isPending ? (
                <>
                  <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                  {tc("saving")}
                </>
              ) : (
                tc("save")
              )}
            </Button>
          </form>
        </CardContent>
      </Card>

      <RequireTwoFactorCard org={org} settings={settings} />

      <AuditRetentionCard org={org} settings={settings} canEdit={!!user?.isOwner} />

      <BrowserSealingCard org={org} settings={settings} />

      <EventFeedsCard org={org} />

      <DefaultRegionsCard org={org} />

      <Card className="mt-6">
        <CardHeader>
          <h2 className="font-semibold leading-none tracking-tight">
            {t("settings.defaultEscalation", "Default escalation policy")}
          </h2>
          <CardDescription>
            {t(
              "settings.defaultEscalationDescription",
              "Applied to checks that resolve to no policy of their own (check → group → org default → none). Leave unset for no org-wide fallback.",
            )}
          </CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={handleSaveDefaultEscalation} className="space-y-4">
            {escalationError && (
              <Alert variant="destructive">
                <AlertCircle className="h-4 w-4" />
                <AlertDescription>{escalationError}</AlertDescription>
              </Alert>
            )}

            {escalationSaved && (
              <Alert data-testid="escalation-saved">
                <Check className="h-4 w-4" />
                <AlertDescription>{t("settings.saved")}</AlertDescription>
              </Alert>
            )}

            <div className="space-y-2">
              <Label htmlFor="default-escalation-policy">
                {t("settings.defaultEscalation", "Default escalation policy")}
              </Label>
              <Select
                value={defaultPolicyUid}
                onValueChange={setDefaultPolicyUid}
              >
                <SelectTrigger
                  id="default-escalation-policy"
                  className="max-w-md"
                  data-testid="default-escalation-select"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NO_DEFAULT}>
                    {t("settings.defaultEscalationNone", "None (no fallback)")}
                  </SelectItem>
                  {(policies ?? []).map((p) => (
                    <SelectItem key={p.uid} value={p.uid}>
                      {p.name}
                      {(p.stepCount ?? p.steps?.length ?? 0) === 0 && (
                        <> — {t("settings.defaultEscalationSilent")}</>
                      )}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {settings?.inheritingCheckCount != null &&
                defaultPolicyUid !== NO_DEFAULT && (
                  <p
                    className="text-xs text-muted-foreground"
                    data-testid="escalation-blast-radius"
                  >
                    {t("settings.defaultEscalationBlastRadius", {
                      count: settings.inheritingCheckCount,
                    })}
                  </p>
                )}
            </div>

            <Button
              type="submit"
              disabled={updateEscalationSettings.isPending}
              data-testid="default-escalation-save"
            >
              {updateEscalationSettings.isPending ? (
                <>
                  <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                  {tc("saving")}
                </>
              ) : (
                tc("save")
              )}
            </Button>
          </form>
        </CardContent>
      </Card>

      <Card className="mt-6">
        <CardHeader className="flex flex-row items-start justify-between gap-3 space-y-0">
          <div className="space-y-1.5">
            <h2 className="font-semibold leading-none tracking-tight">{t("settings.traceroute.title")}</h2>
            <CardDescription>
              {t("settings.traceroute.description")}
            </CardDescription>
          </div>
          <DocsLink href="https://docs.solidping.io/features/traceroute-diagnostics" className="shrink-0" testId="org-traceroute-docs-link" />
        </CardHeader>
        <CardContent className="space-y-4">
          {diagnosticsError && (
            <Alert variant="destructive">
              <AlertCircle className="h-4 w-4" />
              <AlertDescription>{diagnosticsError}</AlertDescription>
            </Alert>
          )}

          {diagnosticsSaved && (
            <Alert>
              <Check className="h-4 w-4" />
              <AlertDescription>{t("settings.saved")}</AlertDescription>
            </Alert>
          )}

          <div className="flex items-start justify-between gap-4">
            <div className="space-y-1">
              <Label htmlFor="org-traceroute-toggle">
                {t("settings.traceroute.label")}
              </Label>
              <p className="text-xs text-muted-foreground">
                {t("settings.traceroute.help")}
              </p>
            </div>
            <Switch
              id="org-traceroute-toggle"
              checked={tracerouteOnFailure}
              onCheckedChange={handleSaveDiagnostics}
              disabled={updateDiagnosticsSettings.isPending || isLoading}
              data-testid="org-traceroute-toggle"
            />
          </div>
        </CardContent>
      </Card>

      <Card className="mt-6" data-testid="org-availability-maintenance-card">
        <CardHeader className="flex flex-row items-start justify-between gap-3 space-y-0">
          <div className="space-y-1.5">
            <h2 className="font-semibold leading-none tracking-tight">{t("settings.availabilityMaintenance.title")}</h2>
            <CardDescription>
              {t("settings.availabilityMaintenance.description")}
            </CardDescription>
          </div>
          <DocsLink href="https://docs.solidping.io/features/maintenance-windows#dashboard-availability" className="shrink-0" testId="org-availability-maintenance-docs-link" />
        </CardHeader>
        <CardContent className="space-y-4">
          {availabilityError && (
            <Alert variant="destructive">
              <AlertCircle className="h-4 w-4" />
              <AlertDescription>{availabilityError}</AlertDescription>
            </Alert>
          )}

          {availabilitySaved && (
            <Alert>
              <Check className="h-4 w-4" />
              <AlertDescription>{t("settings.saved")}</AlertDescription>
            </Alert>
          )}

          <div className="flex items-start justify-between gap-4">
            <div className="space-y-1">
              <Label htmlFor="org-exclude-maintenance-toggle">
                {t("settings.availabilityMaintenance.label")}
              </Label>
              <p className="text-xs text-muted-foreground">
                {t("settings.availabilityMaintenance.help")}
              </p>
            </div>
            <Switch
              id="org-exclude-maintenance-toggle"
              checked={excludeMaintenance}
              onCheckedChange={handleSaveAvailability}
              disabled={updateAvailabilitySettings.isPending || isLoading}
              data-testid="org-exclude-maintenance-toggle"
            />
          </div>
        </CardContent>
      </Card>

      <Card className="mt-6">
        <CardHeader className="flex flex-row items-start justify-between gap-3 space-y-0">
          <div className="space-y-1.5">
            <h2 className="font-semibold leading-none tracking-tight">{t("settings.reminders.title")}</h2>
            <CardDescription>
              {t("settings.reminders.description")}
            </CardDescription>
          </div>
          <DocsLink href="https://docs.solidping.io/features/incidents#reminders" className="shrink-0" testId="org-reminders-docs-link" />
        </CardHeader>
        <CardContent>
          <form onSubmit={handleSaveReminderDefault} className="space-y-4">
            {reminderError && (
              <Alert variant="destructive">
                <AlertCircle className="h-4 w-4" />
                <AlertDescription>{reminderError}</AlertDescription>
              </Alert>
            )}

            {reminderSaved && (
              <Alert>
                <Check className="h-4 w-4" />
                <AlertDescription>{t("settings.saved")}</AlertDescription>
              </Alert>
            )}

            <div className="space-y-2">
              <Label htmlFor="reminder-interval-default">
                {t("settings.reminders.label")}
              </Label>
              <Select
                value={reminderDefault}
                onValueChange={(value) => {
                  // Radix answers "" when the controlled value names an item it
                  // has not registered yet (the frame the loaded settings land
                  // in). Every real item is non-empty, so "" is only that reset
                  // signal and must not overwrite the loaded value.
                  if (value === "") return;
                  setReminderDefault(value);
                }}
              >
                <SelectTrigger
                  id="reminder-interval-default"
                  className="max-w-md"
                  data-testid="reminder-interval-default-select"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {reminderOptions(Number.parseInt(reminderDefault, 10) || 0).map((seconds) => (
                    <SelectItem
                      key={seconds}
                      value={String(seconds)}
                      data-testid={`reminder-interval-default-option-${seconds}`}
                    >
                      {reminderDurationLabel(seconds) ?? t("settings.reminders.off")}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <p className="text-xs text-muted-foreground">
                {t("settings.reminders.help")}
              </p>
            </div>

            <Button
              type="submit"
              disabled={updateReminderSettings.isPending || isLoading}
              data-testid="reminder-interval-default-save"
            >
              {updateReminderSettings.isPending ? (
                <>
                  <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                  {tc("saving")}
                </>
              ) : (
                tc("save")
              )}
            </Button>
          </form>
        </CardContent>
      </Card>

      <Card className="mt-6">
        <CardHeader>
          <h2 className="font-semibold leading-none tracking-tight">{t("settings.embed.title")}</h2>
          <CardDescription>{t("settings.embed.description")}</CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={handleSaveEmbedOrigins} className="space-y-4">
            {embedError && (
              <Alert variant="destructive">
                <AlertCircle className="h-4 w-4" />
                <AlertDescription data-testid="embed-origins-error">
                  {embedError}
                </AlertDescription>
              </Alert>
            )}

            {embedSaved && (
              <Alert data-testid="embed-origins-saved">
                <Check className="h-4 w-4" />
                <AlertDescription>{t("settings.saved")}</AlertDescription>
              </Alert>
            )}

            <div className="space-y-2">
              <Label htmlFor="embedOrigins">{t("settings.embed.label")}</Label>
              <Textarea
                id="embedOrigins"
                rows={4}
                spellCheck={false}
                autoCapitalize="off"
                autoCorrect="off"
                placeholder={t("settings.embed.placeholder")}
                value={embedOrigins}
                onChange={(e) => {
                  setEmbedOrigins(e.target.value);
                  setEmbedError(null);
                }}
                disabled={updateEmbedSettings.isPending || isLoading}
                aria-invalid={embedError != null}
                className="font-mono"
                data-testid="embed-origins"
              />
              <p className="text-xs text-muted-foreground">
                {t("settings.embed.help")}
              </p>
            </div>

            <Button
              type="submit"
              disabled={updateEmbedSettings.isPending || isLoading}
              data-testid="embed-origins-save"
            >
              {updateEmbedSettings.isPending ? (
                <>
                  <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                  {tc("saving")}
                </>
              ) : (
                tc("save")
              )}
            </Button>
          </form>
        </CardContent>
      </Card>

      {/* Owner-only. The server enforces it too (RequireOrgOwner): an admin who
          reaches the endpoint gets a 403, the hidden card is only UX. */}
      {user?.isOwner && (
        <DangerZone
          title={t("settings.dangerZone.title")}
          description={t("settings.dangerZone.description")}
          testId="org-danger-zone"
        >
          <div className="space-y-3">
            <p className="text-sm text-muted-foreground">
              {t("settings.dangerZone.deleteHelp", { org })}
            </p>
            <ConfirmByTypingButton
              buttonLabel={t("settings.dangerZone.deleteButton")}
              title={t("settings.dangerZone.confirmTitle")}
              description={t("settings.dangerZone.confirmBody", { org })}
              inputLabel={t("settings.dangerZone.confirmInputLabel", { org })}
              confirmValue={org}
              confirmLabel={t("settings.dangerZone.confirmAction")}
              onConfirm={handleDeleteOrg}
              disabled={deleteOrg.isPending}
              testId="delete-org"
            />
          </div>
        </DangerZone>
      )}
    </>
  );
}
