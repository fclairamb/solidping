import { useState, useEffect, useRef } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Link, useParams } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { AgentTokensSection } from "@/components/integrations/a2a-agent-tokens";
import {
  Check,
  ChevronsUpDown,
  Copy,
  Loader2,
  MonitorSmartphone,
  RefreshCw,
  AlertTriangle,
  CheckCircle2,
  Download,
  Info,
  Search,
  Send,
  Trash2,
} from "lucide-react";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { RecipientsInput } from "@/components/shared/recipients-input";
import { TokenChipsInput } from "@/components/shared/token-chips-input";
import { isValidEmail } from "@/lib/email";
import { detectChatWebhookUrl } from "@/lib/chat-webhook-url";
import { isDiscordDestinationSaved } from "@/lib/discord-destination";
import { Switch } from "@/components/ui/switch";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { integrationErrorMessage } from "@/lib/integration-test-message";
import { IntegrationMaskedNote } from "@/components/integrations/admin-only-note";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import { toast } from "sonner";
import type {
  Integration,
  ConnectionType,
  SlackChannel,
  SlackUser,
  MSTeamsDestination,
  IntegrationTestResult,
  IntegrationIdentity,
} from "@/api/hooks";
import { useAuth } from "@/contexts/AuthContext";
import {
  useSlackDestinations,
  startSlackInstall,
  useRotateWebhookSecret,
  useTestIntegration,
  useDiscordDestinations,
  useOpenDiscordDM,
  type DiscordDestinationUser,
  useMSTeamsBotDestinations,
  useMSTeamsBotStatus,
  startDiscordInstall,
  type DiscordChannel,
  useStartMSTeamsLink,
  downloadMSTeamsManifest,
  useIntegrationIdentities,
  useSyncIntegrationIdentities,
  useSetIntegrationIdentity,
  useDeleteIntegrationIdentity,
  useResolveA2ACard,
  type A2ACardResult,
  useFindTelegramChats,
  type TelegramChat,
  type TelegramChatsResult,
  canNotify,
} from "@/api/hooks";
import { useDiscordBotEnabled } from "@/api/public-config";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { WebPushEnableButton } from "@/components/notifications/WebPushEnableButton";
import { deriveDeviceLabel } from "@/lib/browser-detection";
import { SecretText } from "@/components/ui/secret-text";
import { NO_CAPTURE_CLASS } from "@/lib/no-capture";
import { AuditStreamPanel } from "@/components/integrations/audit-stream-panel";
import { WebhookHeadersEditor } from "@/components/integrations/webhook-headers-editor";
import {
  auditStreamFormValue,
  canStreamAudit,
  enableAuditStream,
  isAuditDestination,
  isAuditStreamValid,
  type AuditStreamFormValue,
} from "@/lib/audit-stream";
import {
  SYSLOG_DEFAULT_APP_NAME,
  SYSLOG_DEFAULT_FACILITY,
  SYSLOG_FACILITIES,
  syslogDefaultPort,
  syslogPreview,
  syslogTransport,
  withSyslogTransport,
  type SyslogTransport,
} from "@/lib/syslog";
import {
  headerRowErrors,
  headerRowsFromSettings,
  splitHeaderRows,
  type HeaderPolicy,
  type WebhookHeaderRow,
} from "@/lib/webhook-headers";
import { copyText } from "@/lib/clipboard";

export interface IntegrationFormState {
  name: string;
  enabled: boolean;
  isDefault: boolean;
  settings: Record<string, unknown>;
  /**
   * Whether the per-type settings panel considers its current values valid.
   * Defaults to true for types with no client-side validation. The email
   * panel sets this to false while any recipient fails isValidEmail, so the
   * caller can block Save/Create until every address is fixed.
   */
  isValid?: boolean;
  /**
   * The "Audit events" panel (spec 2026-12-16-03): the top-level
   * `auditStream` field of the request, not a settings key. Undefined for a
   * type that cannot stream.
   */
  auditStream?: AuditStreamFormValue;
}

interface IntegrationFormProps {
  type: ConnectionType;
  initial?: Integration | null;
  initialName?: string;
  /** Pre-filled settings for the create flow (e.g. a URL carried over from another type). */
  initialSettings?: Record<string, unknown>;
  onChange: (state: IntegrationFormState) => void;
  /** Org slug — passed through to the Slack destination picker */
  org?: string;
  /** Channel UID — if provided, enables the live Slack destination picker */
  channelUid?: string;
  /**
   * Whether the Send-test button may run. The test always uses the persisted
   * settings, so the edit page passes `!isDirty` here to block testing while
   * there are unsaved edits. Defaults to true (e.g. the create flow).
   */
  canTest?: boolean;
  /**
   * Whether the viewer may change the integration (org admin or owner). The
   * "Audit events" panel is shown to them only.
   */
  canManage?: boolean;
}

// IntegrationForm is the type-dispatched edit surface. Common fields render
// once; a per-type panel slots in below for the channel-specific
// settings. Each panel keeps its own narrow shape — no anything-goes
// JSON editor.
export function IntegrationForm({ type, initial, initialName, initialSettings, onChange, org, channelUid, canTest = true, canManage = false }: IntegrationFormProps) {
  const { t } = useTranslation("integrations");
  const [name, setName] = useState(initial?.name || initialName || "");
  const [enabled, setEnabled] = useState(initial?.enabled ?? true);
  // Create flow (initial === null) starts enabled: most users setting up a
  // notification channel want it wired into new checks by default. Edit flows
  // pass a real `initial`, so the stored value is respected.
  // A type that cannot notify (an audit log destination) is never a default
  // channel of new checks: the API refuses it.
  const notifies = canNotify(type);
  const [isDefault, setIsDefault] = useState(initial?.isDefault ?? notifies);
  const [settings, setSettings] = useState<Record<string, unknown>>(
    initial?.settings || initialSettings || {},
  );

  // Sync settings when the server-side channel data changes (e.g. after
  // a secret rotation mutation invalidates and refetches the query).
  useEffect(() => {
    setSettings(initial?.settings ?? {});
  }, [initial]);

  const streams = canStreamAudit(type);
  // An audit log destination exists only to stream: its switch starts on.
  const initialStream = (from?: Integration | null) =>
    !from && isAuditDestination(type)
      ? enableAuditStream(auditStreamFormValue(undefined))
      : auditStreamFormValue(from?.auditStream);
  const [auditStream, setAuditStream] = useState<AuditStreamFormValue>(() =>
    initialStream(initial),
  );
  // A save refetches the integration: start again from the stored stream.
  const [streamSource, setStreamSource] = useState(initial);
  if (streamSource !== initial) {
    setStreamSource(initial);
    setAuditStream(initialStream(initial));
  }
  // The webhook header editor reports a refused row (a signing header, a
  // duplicate name) here so Save stays blocked until it is fixed.
  const [headersValid, setHeadersValid] = useState(true);

  // Per-type client-side validity. Only the email panel has any today: every
  // stored recipient must pass isValidEmail. Other types have nothing to
  // validate client-side, so they're always valid.
  const isValid =
    type === "email"
      ? (Array.isArray(settings.to) ? (settings.to as unknown[]) : []).every(
          (v) => typeof v === "string" && isValidEmail(v),
        )
      : headersValid &&
        (!streams || isAuditStreamValid(auditStream)) &&
        // A syslog destination needs its receiver.
        (type !== "syslog" || (typeof settings.host === "string" && settings.host.trim() !== "")) &&
        // A WAHA channel needs its server and its destination chat.
        (type !== "waha" ||
          (typeof settings.server_url === "string" &&
            settings.server_url.trim() !== "" &&
            typeof settings.chat_id === "string" &&
            settings.chat_id.trim() !== ""));
  const streamState = streams ? auditStream : undefined;

  useEffect(() => {
    onChange({
      name,
      enabled,
      isDefault: notifies && isDefault,
      settings,
      isValid,
      auditStream: streamState,
    });
  }, [name, enabled, isDefault, notifies, settings, isValid, streamState, onChange]);

  return (
    <div className="space-y-4">
      <div className="space-y-2">
        <Label htmlFor="ch-name">{t("form.name", "Name")}</Label>
        <Input
          id="ch-name"
          data-testid="ch-name"
          value={name}
          required
          onChange={(e) => setName(e.target.value)}
          placeholder={t("form.namePlaceholder", "On-call alerts")}
        />
      </div>

      {initial?.masked && <IntegrationMaskedNote />}

      {/* Masked credentials (non-admins) are read-only text: the masked value
          is not the real one, and only admins can save anyway. */}
      <fieldset
        disabled={Boolean(initial?.masked)}
        className="contents"
        data-testid="integration-settings-fieldset"
      >
        <PerTypePanel
          type={type}
          settings={settings}
          onChange={setSettings}
          org={org}
          channelUid={channelUid}
          privateKeys={initial?.settingsPrivateKeys}
          canTest={canTest}
          savedSettings={initial?.settings}
          secretHeaderNames={initial?.secretHeaderNames}
          onHeadersValidChange={setHeadersValid}
        />
      </fieldset>

      {streams && canManage && (
        <AuditStreamPanel
          type={type}
          value={auditStream}
          onChange={setAuditStream}
          savedEnabled={initial?.auditStream?.enabled ?? false}
        />
      )}

      <div className="flex items-center justify-between rounded border p-3">
        <div>
          <Label htmlFor="ch-enabled" className="font-medium">
            {t("form.enabled", "Enabled")}
          </Label>
          <p className="text-xs text-muted-foreground">
            {t("form.enabledHelp", "Disabled channels never send notifications.")}
          </p>
        </div>
        <Switch id="ch-enabled" checked={enabled} onCheckedChange={setEnabled} />
      </div>

      {notifies && (
        <div className="flex items-center justify-between rounded border p-3">
          <div>
            <Label htmlFor="ch-default" className="font-medium">
              {t("form.default", "Default for new checks")}
            </Label>
            <p className="text-xs text-muted-foreground">
              {t(
                "form.defaultHelp",
                "Pre-checked when creating a new check. Existing checks are unaffected.",
              )}
            </p>
          </div>
          <Switch
            id="ch-default"
            checked={isDefault}
            onCheckedChange={setIsDefault}
          />
        </div>
      )}

      {/* Test delivery — available on every notifiable integration once it
          exists (channelUid present). Data sources (Freebox, Kubernetes) and
          audit log destinations (OTLP logs) are not notification targets:
          Freebox has nothing to test, Kubernetes has its own "test connection"
          probe inside its panel, and an audit destination has "Send a test
          event" on its audit stream card. */}
      {channelUid && notifies && type !== "a2a" && (
        <TestNotificationSection
          org={org}
          channelUid={channelUid}
          canTest={canTest}
        />
      )}
    </div>
  );
}

interface TestNotificationSectionProps {
  org?: string;
  channelUid: string;
  /**
   * Whether testing is allowed. Disabled while the form has unsaved edits,
   * because the test runs against the persisted settings, not the current
   * (unsaved) form state.
   */
  canTest?: boolean;
}

// TestNotificationSection sends a sample notification through the saved
// integration and shows whether it was delivered. It tests the persisted
// settings, so unsaved form edits are not reflected until saved.
function TestNotificationSection({ org, channelUid, canTest = true }: TestNotificationSectionProps) {
  const { t } = useTranslation("integrations");
  const test = useTestIntegration(org ?? "");
  const [testResult, setTestResult] = useState<IntegrationTestResult | null>(
    null,
  );

  function handleTest() {
    test.mutate(channelUid, {
      onSuccess: (res) => setTestResult(res),
      onError: (err) =>
        setTestResult({
          success: false,
          statusCode: 0,
          durationMs: 0,
          error: err instanceof Error ? err.message : String(err),
        }),
    });
  }

  return (
    <div
      className="space-y-2 rounded border p-3"
      data-testid="integration-test-section"
    >
      <div className="flex items-center justify-between gap-3">
        <div>
          <Label className="font-medium">
            {t("form.testTitle", "Send a test notification")}
          </Label>
          <p className="text-xs text-muted-foreground">
            {t(
              "form.testHelp",
              "Deliver a sample alert to confirm this integration is wired up. The test uses the saved settings.",
            )}
          </p>
        </div>
        {/* A natively-disabled button emits no hover events, so the tooltip
            trigger wraps the button in a focusable span. The tooltip warns
            only when disabled due to unsaved edits (not while a test is in
            flight). */}
        <Tooltip>
          <TooltipTrigger asChild>
            <span tabIndex={0} className="inline-flex">
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={!canTest || test.isPending}
                onClick={handleTest}
                data-testid="webhook-send-test"
              >
                {test.isPending ? (
                  <Loader2 className="mr-1 h-4 w-4 animate-spin" />
                ) : (
                  <Send className="mr-1 h-4 w-4" />
                )}
                {t("form.sendTest", "Send test")}
              </Button>
            </span>
          </TooltipTrigger>
          {!canTest && (
            <TooltipContent data-testid="webhook-send-test-tooltip">
              {t(
                "form.testNeedsSave",
                "Save your changes first — the test uses the saved settings.",
              )}
            </TooltipContent>
          )}
        </Tooltip>
      </div>
      {testResult?.code === "INTEGRATION_MISCONFIGURED" ? (
        <Badge variant="destructive" data-testid="webhook-test-result">
          {testResult.missingSetting
            ? t(
                "form.testMissingSetting",
                "This integration is missing its {{setting}}",
                { setting: testResult.missingSetting },
              )
            : t(
                "form.testMisconfigured",
                "This integration is missing a required setting",
              )}
        </Badge>
      ) : testResult && testResult.success ? (
        <Badge variant="success" data-testid="webhook-test-result">
          {testResult.error
            ? `${testResult.durationMs} ms — ${testResult.error}`
            : testResult.statusCode
              ? `${testResult.statusCode} OK · ${testResult.durationMs} ms`
              : `${t("form.testDelivered", "Delivered")} · ${testResult.durationMs} ms`}
        </Badge>
      ) : testResult && (
        <Alert variant="destructive" data-testid="webhook-test-result">
          <AlertTriangle />
          <AlertDescription className="break-words">
            {integrationErrorMessage(testResult.code, t) ??
              `${testResult.statusCode || "—"} · ${testResult.durationMs} ms${
                testResult.error ? ` — ${testResult.error}` : ""
              }`}
          </AlertDescription>
        </Alert>
      )}
    </div>
  );
}

interface PerTypePanelProps {
  type: ConnectionType;
  settings: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
  org?: string;
  channelUid?: string;
  /** Names of the settings keys stored encrypted (so secret inputs can render
   *  a "leave blank to keep" hint instead of echoing the value). */
  privateKeys?: string[];
  /** Whether a "test connection" probe may run (false while edits unsaved). */
  canTest?: boolean;
  /** Settings as stored on the server (undefined on create). */
  savedSettings?: Record<string, unknown>;
  /** Names of the sealed webhook headers (secretHeaderNames). */
  secretHeaderNames?: string[];
  /** The webhook header editor reports whether its rows can be saved. */
  onHeadersValidChange?: (valid: boolean) => void;
}

function PerTypePanel({ type, settings, onChange, org, channelUid, privateKeys, canTest, savedSettings, secretHeaderNames, onHeadersValidChange }: PerTypePanelProps) {
  const { t } = useTranslation("integrations");

  const update = (key: string, value: unknown) =>
    onChange({ ...settings, [key]: value });

  switch (type) {
    case "webhook":
      return (
        <div className="space-y-3">
          <UrlPanel
            label={t("form.webhookUrl", "Webhook URL")}
            value={(settings.url as string) || ""}
            onChange={(v) => update("url", v)}
          />
          <ChatWebhookHint url={(settings.url as string) || ""} org={org} />
          {org && channelUid && (
            <WebhookSigningPanel
              settings={settings}
              org={org}
              channelUid={channelUid}
            />
          )}
          <WebhookHeadersPanel
            settings={settings}
            onChange={onChange}
            savedSettings={savedSettings}
            secretHeaderNames={secretHeaderNames}
            onValidChange={onHeadersValidChange}
          />
        </div>
      );
    case "syslog":
      return <SyslogPanel settings={settings} onChange={onChange} privateKeys={privateKeys} />;
    case "otlp-logs":
      return (
        <OTLPLogsPanel
          settings={settings}
          onChange={onChange}
          savedSettings={savedSettings}
          secretHeaderNames={secretHeaderNames}
          onHeadersValidChange={onHeadersValidChange}
        />
      );
    case "discord":
      return (
        <DiscordDestinationPanel
          settings={settings}
          onChange={onChange}
          org={org}
          channelUid={channelUid}
          savedSettings={savedSettings}
        />
      );
    case "googlechat":
    case "slack-webhook":
      return (
        <UrlPanel
          label={t("form.webhookUrl", "Webhook URL")}
          value={(settings.webhook_url as string) || ""}
          onChange={(v) => update("webhook_url", v)}
        />
      );
    case "mattermost":
      return (
        <div className="space-y-3">
          <UrlPanel
            label={t("form.webhookUrl", "Webhook URL")}
            value={(settings.webhook_url as string) || ""}
            onChange={(v) => update("webhook_url", v)}
          />
          <div className="flex items-start justify-between gap-3 rounded border p-3">
            <div className="space-y-1">
              <Label htmlFor="ch-mattermost-blocks">
                {t("form.mattermostBlocks", "Use Mattermost Blocks")}
              </Label>
              <p className="text-xs text-muted-foreground">
                {t(
                  "form.mattermostBlocksHint",
                  "Send rich, interactive cards with Acknowledge and a dashboard link. Requires Mattermost v11.10+ with Mattermost Blocks enabled; older clients do not render the card. Acknowledge needs Mattermost to reach this SolidPing instance's public URL.",
                )}
              </p>
            </div>
            <Switch
              id="ch-mattermost-blocks"
              checked={settings.message_format === "mm_blocks"}
              onCheckedChange={(checked) =>
                update("message_format", checked ? "mm_blocks" : "attachments")
              }
              data-testid="mattermost-use-blocks"
            />
          </div>
        </div>
      );
    case "msteams":
      return (
        <div className="space-y-2">
          <UrlPanel
            label={t("form.webhookUrl", "Webhook URL")}
            value={(settings.webhook_url as string) || ""}
            onChange={(v) => update("webhook_url", v)}
          />
          <p className="text-xs text-muted-foreground">
            {t(
              "form.msteamsWebhookHint",
              'In Teams, open Workflows → "Post to a channel when a webhook request is received", finish the wizard, then paste the workflow URL it gives you here. The legacy "Incoming Webhook" connector is retired and will not work.',
            )}
          </p>
        </div>
      );
    case "email": {
      const recipients = Array.isArray(settings.to)
        ? (settings.to as string[])
        : [];
      const hasInvalid = recipients.some((v) => !isValidEmail(v));
      return (
        <div className="space-y-2">
          <Label htmlFor="ch-to">
            {t("form.recipients", "Recipients")}
          </Label>
          <RecipientsInput
            id="ch-to"
            value={recipients}
            onChange={(next) => update("to", next)}
            placeholder={t(
              "form.recipientsPlaceholder",
              "ops@example.com, oncall@example.com",
            )}
            data-testid="email-recipients"
          />
          <p className="text-xs text-muted-foreground">
            {t(
              "form.recipientsHint",
              "Separate addresses with a space, comma, semicolon, or newline — or paste a list.",
            )}
          </p>
          {hasInvalid && (
            <p
              className="text-xs text-destructive"
              data-testid="email-recipients-error"
            >
              {t(
                "form.recipientsInvalidHint",
                "Fix or remove the highlighted address before saving.",
              )}
            </p>
          )}
        </div>
      );
    }
    case "ntfy":
      return (
        <div className="space-y-3">
          <UrlPanel
            label={t("form.ntfyServer", "Server URL")}
            value={(settings.server_url as string) || "https://ntfy.sh"}
            onChange={(v) => update("server_url", v)}
          />
          <div className="space-y-2">
            <Label htmlFor="ch-topic">{t("form.ntfyTopic", "Topic")}</Label>
            <Input
              id="ch-topic"
              data-testid="ch-topic"
              value={(settings.topic as string) || ""}
              onChange={(e) => update("topic", e.target.value)}
              placeholder="solidping-alerts"
            />
          </div>
          <SecretPanel
            id="ch-ntfy-token"
            label={t("form.ntfyAccessToken", "Access token (optional)")}
            value={(settings.auth_token as string) || ""}
            onChange={(v) => update("auth_token", v)}
          />
          <div className="space-y-2">
            <Label htmlFor="ch-priority">
              {t("form.ntfyPriority", "Priority (1-5, default 3)")}
            </Label>
            <Input
              id="ch-priority"
              data-testid="ch-priority"
              type="number"
              min={1}
              max={5}
              value={(settings.priority as number) || 3}
              onChange={(e) =>
                update("priority", Number.parseInt(e.target.value, 10))
              }
            />
          </div>
        </div>
      );
    case "gotify":
      return (
        <div className="space-y-3">
          <UrlPanel
            label={t("form.gotifyServer", "Server URL")}
            value={(settings.server_url as string) || ""}
            onChange={(v) => update("server_url", v)}
          />
          <SecretPanel
            id="ch-gotify-token"
            label={t("form.gotifyAppToken", "Application token")}
            value={(settings.app_token as string) || ""}
            onChange={(v) => update("app_token", v)}
          />
          <div className="space-y-2">
            <Label htmlFor="ch-gotify-priority">
              {t("form.gotifyPriority", "Priority (0-10, default 5)")}
            </Label>
            <Input
              id="ch-gotify-priority"
              data-testid="ch-gotify-priority"
              type="number"
              min={0}
              max={10}
              value={(settings.priority as number) ?? 5}
              onChange={(e) =>
                update("priority", Number.parseInt(e.target.value, 10))
              }
            />
          </div>
        </div>
      );
    case "waha": {
      const apiKeyStored = privateKeys?.includes("api_key") ?? false;
      return (
        <div className="space-y-3">
          <UrlPanel
            label={t("form.wahaServer", "Server URL")}
            value={(settings.server_url as string) || ""}
            onChange={(v) => update("server_url", v)}
            placeholder="https://waha.example.com"
          />
          <SecretPanel
            id="ch-waha-api-key"
            testId="ch-waha-api-key"
            label={t("form.wahaApiKey", "API key (optional)")}
            value={(settings.api_key as string) || ""}
            onChange={(v) => update("api_key", v)}
            stored={apiKeyStored}
            storedLabel={t("form.wahaApiKeyStored", "Stored, leave blank to keep")}
          />
          <p className="text-xs text-muted-foreground">
            {t(
              "form.wahaApiKeyHint",
              "Sent as the X-Api-Key header. Recommended: set an API key on your WAHA server.",
            )}
          </p>
          <div className="space-y-2">
            <Label htmlFor="ch-waha-session">
              {t("form.wahaSession", "Session")}
            </Label>
            <Input
              id="ch-waha-session"
              data-testid="ch-waha-session"
              value={(settings.session as string) || ""}
              placeholder="default"
              onChange={(e) => update("session", e.target.value)}
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="ch-waha-chat-id">
              {t("form.wahaChatId", "Chat or group id")}
            </Label>
            <Input
              id="ch-waha-chat-id"
              data-testid="ch-waha-chat-id"
              value={(settings.chat_id as string) || ""}
              placeholder="+33 6 12 34 56 78 or 120363…@g.us"
              onChange={(e) => update("chat_id", e.target.value)}
            />
            <p className="text-xs text-muted-foreground">
              {t(
                "form.wahaChatIdHelp",
                "A bare international number is normalized to <number>@c.us; anything containing @ is kept as-is. Find a group id with WAHA's GET /api/{session}/groups.",
              )}
            </p>
          </div>
          <Alert variant="warning" data-testid="waha-ban-warning">
            <AlertTriangle />
            <AlertTitle>
              {t("form.wahaWarningTitle", "Unofficial WhatsApp client")}
            </AlertTitle>
            <AlertDescription>
              {t(
                "form.wahaWarning",
                "WAHA uses an unofficial WhatsApp client. WhatsApp may ban the number it runs on: use a dedicated number, and keep another channel in your escalation policy.",
              )}
            </AlertDescription>
          </Alert>
        </div>
      );
    }
    case "mqtt":
      return (
        <div className="space-y-3">
          <div className="space-y-2">
            <Label htmlFor="ch-mqtt-broker">
              {t("form.mqttBrokerUrl", "Broker URL")}
            </Label>
            <Input
              id="ch-mqtt-broker"
              data-testid="ch-mqtt-broker"
              value={(settings.broker_url as string) || ""}
              onChange={(e) => update("broker_url", e.target.value)}
              placeholder="mqtts://broker.example.com:8883"
            />
            <p className="text-xs text-muted-foreground">
              {t(
                "form.mqttBrokerUrlHint",
                "mqtt:// or mqtts:// (TLS). The port defaults to 1883 or 8883.",
              )}
            </p>
          </div>
          <div className="space-y-2">
            <Label htmlFor="ch-mqtt-username">
              {t("form.mqttUsername", "Username (optional)")}
            </Label>
            <Input
              id="ch-mqtt-username"
              data-testid="ch-mqtt-username"
              autoComplete="off"
              value={(settings.username as string) || ""}
              onChange={(e) => update("username", e.target.value)}
            />
          </div>
          <SecretPanel
            id="ch-mqtt-password"
            label={t("form.mqttPassword", "Password (optional)")}
            value={(settings.password as string) || ""}
            onChange={(v) => update("password", v)}
          />
          <div className="space-y-2">
            <Label htmlFor="ch-mqtt-state-topic">
              {t("form.mqttStateTopic", "State topic")}
            </Label>
            <Input
              id="ch-mqtt-state-topic"
              data-testid="ch-mqtt-state-topic"
              value={(settings.state_topic as string) || ""}
              onChange={(e) => update("state_topic", e.target.value)}
              placeholder="solidping/$org/checks/$check_slug/state"
            />
            <p className="text-xs text-muted-foreground">
              {t(
                "form.mqttStateTopicHint",
                "Retained, one per check: must contain $check_slug or $check_id. $check_id never changes, so Home Assistant keeps working when a check is renamed.",
              )}
            </p>
          </div>
          <div className="space-y-2">
            <Label htmlFor="ch-mqtt-events-topic">
              {t("form.mqttEventsTopic", "Events topic")}
            </Label>
            <Input
              id="ch-mqtt-events-topic"
              data-testid="ch-mqtt-events-topic"
              value={(settings.events_topic as string) || ""}
              onChange={(e) => update("events_topic", e.target.value)}
              placeholder="solidping/$org/events"
            />
            <p className="text-xs text-muted-foreground">
              {t(
                "form.mqttEventsTopicHint",
                "Incident events, never retained. Variables: $org, $check_slug, $check_id.",
              )}
            </p>
          </div>
          <div className="space-y-2">
            <Label htmlFor="ch-mqtt-client-id">
              {t("form.mqttClientId", "Client ID (optional)")}
            </Label>
            <Input
              id="ch-mqtt-client-id"
              data-testid="ch-mqtt-client-id"
              value={(settings.client_id as string) || ""}
              onChange={(e) => update("client_id", e.target.value)}
              placeholder="solidping-…"
            />
            <p className="text-xs text-muted-foreground">
              {t(
                "form.mqttClientIdHint",
                "Leave empty for a random ID per delivery. A fixed ID makes the broker drop a delivery when two run at once.",
              )}
            </p>
          </div>
          <div className="space-y-2">
            <Label htmlFor="ch-mqtt-qos">{t("form.mqttQos", "QoS")}</Label>
            <Select
              value={String((settings.qos as number) ?? 0)}
              onValueChange={(v) => update("qos", Number.parseInt(v, 10))}
            >
              <SelectTrigger id="ch-mqtt-qos" data-testid="ch-mqtt-qos">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="0">{t("form.mqttQos0", "0 (at most once)")}</SelectItem>
                <SelectItem value="1">{t("form.mqttQos1", "1 (at least once)")}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="flex items-center justify-between rounded border p-3">
            <div>
              <Label htmlFor="ch-mqtt-retain" className="font-medium">
                {t("form.mqttRetain", "Retain check states")}
              </Label>
              <p className="text-xs text-muted-foreground">
                {t(
                  "form.mqttRetainHint",
                  "A new subscriber, such as Home Assistant after a restart, reads the current state at once. Events are never retained.",
                )}
              </p>
            </div>
            <Switch
              id="ch-mqtt-retain"
              checked={settings.retain !== false}
              onCheckedChange={(v) => update("retain", v)}
              data-testid="ch-mqtt-retain"
            />
          </div>
          <div className="flex items-center justify-between rounded border p-3">
            <div>
              <Label htmlFor="ch-mqtt-skip-verify" className="font-medium">
                {t("form.mqttSkipTlsVerify", "Skip TLS certificate verification")}
              </Label>
              <p className="text-xs text-muted-foreground">
                {t(
                  "form.mqttSkipTlsVerifyHint",
                  "Only for an mqtts:// broker with a self-signed certificate.",
                )}
              </p>
            </div>
            <Switch
              id="ch-mqtt-skip-verify"
              checked={Boolean(settings.tls_skip_verify)}
              onCheckedChange={(v) => update("tls_skip_verify", v)}
              data-testid="ch-mqtt-skip-verify"
            />
          </div>
        </div>
      );
    case "matrix":
      return (
        <div className="space-y-3">
          <div className="space-y-2">
            <Label htmlFor="ch-matrix-homeserver">
              {t("form.matrixHomeserver", "Homeserver URL")}
            </Label>
            <Input
              id="ch-matrix-homeserver"
              data-testid="ch-matrix-homeserver"
              type="url"
              value={(settings.homeserverUrl as string) || ""}
              onChange={(e) => update("homeserverUrl", e.target.value)}
              placeholder="https://matrix.org"
            />
          </div>
          <SecretPanel
            id="ch-matrix-token"
            label={t("form.matrixAccessToken", "Access token")}
            value={(settings.accessToken as string) || ""}
            onChange={(v) => update("accessToken", v)}
          />
          <div className="space-y-2">
            <Label htmlFor="ch-matrix-room">{t("form.matrixRoom", "Room")}</Label>
            <Input
              id="ch-matrix-room"
              data-testid="ch-matrix-room"
              value={(settings.roomId as string) || ""}
              onChange={(e) => update("roomId", e.target.value)}
              placeholder="!abcdef:matrix.org"
            />
            <p className="text-xs text-muted-foreground">
              {t(
                "form.matrixRoomHint",
                "Room ID (!room:server) or alias (#room:server). Invite the bot to the room first.",
              )}
            </p>
          </div>
        </div>
      );
    case "zulip":
      return (
        <div className="space-y-3">
          <UrlPanel
            label={t("form.zulipSiteUrl", "Site URL")}
            value={(settings.site_url as string) || ""}
            onChange={(v) => update("site_url", v)}
          />
          <div className="space-y-2">
            <Label htmlFor="ch-zulip-bot-email">
              {t("form.zulipBotEmail", "Bot email")}
            </Label>
            <Input
              id="ch-zulip-bot-email"
              data-testid="ch-zulip-bot-email"
              type="email"
              value={(settings.bot_email as string) || ""}
              onChange={(e) => update("bot_email", e.target.value)}
              placeholder="solidping-bot@acme.zulipchat.com"
            />
          </div>
          <SecretPanel
            id="ch-zulip-api-key"
            label={t("form.zulipApiKey", "API key")}
            value={(settings.api_key as string) || ""}
            onChange={(v) => update("api_key", v)}
          />
          <div className="space-y-2">
            <Label htmlFor="ch-zulip-stream">{t("form.zulipStream", "Stream")}</Label>
            <Input
              id="ch-zulip-stream"
              data-testid="ch-zulip-stream"
              value={(settings.stream as string) || ""}
              onChange={(e) => update("stream", e.target.value)}
              placeholder="alerts"
            />
          </div>
        </div>
      );
    case "telegram-bot":
      return (
        <div className="space-y-3">
          <SecretPanel
            id="ch-telegram-bot-token"
            testId="ch-telegram-bot-token"
            label={t("form.telegramBotToken", "Bot token")}
            value={(settings.bot_token as string) || ""}
            onChange={(v) => update("bot_token", v)}
          />
          <p className="text-xs text-muted-foreground">
            {t(
              "form.telegramBotTokenHint",
              "Create a bot with @BotFather in Telegram (/newbot) and paste the token it prints.",
            )}
          </p>
          <div className="space-y-2">
            <Label htmlFor="ch-telegram-chat-id">
              {t("form.telegramChatId", "Chat ID")}
            </Label>
            <Input
              id="ch-telegram-chat-id"
              data-testid="ch-telegram-chat-id"
              value={(settings.chat_id as string) || ""}
              onChange={(e) => update("chat_id", e.target.value)}
              placeholder="123456789 / -1001234567890 / @channelname"
            />
            <p className="text-xs text-muted-foreground">
              {t(
                "form.telegramChatIdHint",
                "Open the bot in Telegram and send /start, or add it to the group or channel and post a message there, then click Find my chat.",
              )}
            </p>
            <p className="text-xs text-muted-foreground">
              {t(
                "form.telegramChatIdFormats",
                "Numeric id (negative for a group or channel), or @channelname for a public channel.",
              )}
            </p>
            <TelegramFindChat
              settings={settings}
              onPick={(id) => update("chat_id", id)}
              org={org}
              channelUid={channelUid}
              privateKeys={privateKeys}
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="ch-telegram-thread-id">
              {t("form.telegramThreadId", "Topic / thread ID")}
            </Label>
            <Input
              id="ch-telegram-thread-id"
              data-testid="ch-telegram-thread-id"
              type="number"
              value={(settings.thread_id as number) || ""}
              onChange={(e) => {
                const raw = e.target.value;
                update("thread_id", raw === "" ? undefined : Number.parseInt(raw, 10));
              }}
            />
            <p className="text-xs text-muted-foreground">
              {t(
                "form.telegramThreadIdHint",
                "Only for forum topics. Leave empty otherwise.",
              )}
            </p>
          </div>
          <div className="space-y-2">
            <Label htmlFor="ch-telegram-format">
              {t("form.telegramFormat", "Message format")}
            </Label>
            <Select
              value={(settings.format as string) || "html"}
              onValueChange={(v) => update("format", v)}
            >
              <SelectTrigger id="ch-telegram-format" data-testid="ch-telegram-format">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="html">{t("form.telegramFormatHtml", "HTML")}</SelectItem>
                <SelectItem value="plain">{t("form.telegramFormatPlain", "Plain text")}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="flex items-center justify-between rounded border p-3">
            <div>
              <Label htmlFor="ch-telegram-silent" className="font-medium">
                {t("form.telegramSilent", "Send silently")}
              </Label>
              <p className="text-xs text-muted-foreground">
                {t("form.telegramSilentHint", "No notification sound or ping on delivery.")}
              </p>
            </div>
            <Switch
              id="ch-telegram-silent"
              checked={Boolean(settings.silent)}
              onCheckedChange={(v) => update("silent", v)}
              data-testid="ch-telegram-silent"
            />
          </div>
          <div className="flex items-center justify-between rounded border p-3">
            <div>
              <Label htmlFor="ch-telegram-show-context" className="font-medium">
                {t("form.telegramShowContext", "Show organization, group and labels")}
              </Label>
              <p className="text-xs text-muted-foreground">
                {t(
                  "form.telegramShowContextHint",
                  "Adds where the check sits to each alert.",
                )}
              </p>
            </div>
            <Switch
              id="ch-telegram-show-context"
              checked={settings.show_context !== false}
              onCheckedChange={(v) => update("show_context", v)}
              data-testid="ch-telegram-show-context"
            />
          </div>
        </div>
      );
    case "pushover":
      return (
        <div className="space-y-3">
          <SecretPanel
            id="ch-pushover-user"
            label={t("form.pushoverUser", "User key")}
            value={(settings.user_key as string) || ""}
            onChange={(v) => update("user_key", v)}
          />
          <SecretPanel
            id="ch-pushover-token"
            label={t("form.pushoverToken", "App token")}
            value={(settings.api_token as string) || ""}
            onChange={(v) => update("api_token", v)}
          />
        </div>
      );
    case "pagerduty":
      return (
        <div className="space-y-3">
          <SecretPanel
            id="ch-pagerduty-key"
            label={t("form.pagerdutyKey", "Integration key")}
            value={(settings.routing_key as string) || ""}
            onChange={(v) => update("routing_key", v)}
          />
          <p className="text-xs text-muted-foreground">
            {t(
              "form.pagerdutyKeyHint",
              "PagerDuty → Service → Integrations → Add integration → Events API v2. Paste the generated integration key here.",
            )}
          </p>
        </div>
      );
    case "twilio":
      return (
        <TwilioPanel settings={settings} update={update} />
      );
    case "smsfactor":
      return (
        <SMSFactorPanel settings={settings} update={update} />
      );
    case "a2a":
      return (
        <A2APanel
          settings={settings}
          update={update}
          org={org}
          channelUid={channelUid}
        />
      );
    case "msteams-bot":
      return (
        <MSTeamsBotPanel
          settings={settings}
          onChange={onChange}
          org={org}
          channelUid={channelUid}
        />
      );
    case "slack":
      return (
        <SlackDestinationPanel
          settings={settings}
          onChange={onChange}
          org={org}
          channelUid={channelUid}
        />
      );
    case "freebox":
      return <FreeboxStatusPanel settings={settings} />;
    case "kubernetes":
      return (
        <KubernetesPanel
          settings={settings}
          onChange={onChange}
          org={org}
          channelUid={channelUid}
          privateKeys={privateKeys}
          canTest={canTest}
        />
      );
    case "webpush":
      return (
        <WebPushChannelPanel
          settings={settings}
          onChange={onChange}
          org={org}
          isEdit={!!channelUid}
        />
      );
    default:
      return null;
  }
}

// FreeboxStatusPanel is a read-only summary shown on the edit page —
// the actual pairing happens on the dedicated create flow and cannot
// be retried from here (re-pairing creates a new channel row).
function FreeboxStatusPanel({ settings }: { settings: Record<string, unknown> }) {
  const { t } = useTranslation("integrations");
  const status = typeof settings.status === "string" ? settings.status : "";
  const baseUrl = typeof settings.baseUrl === "string" ? settings.baseUrl : "";

  return (
    <div className="rounded border bg-muted/30 p-3 text-sm space-y-2">
      {baseUrl && (
        <p>
          <strong>{t("freebox.baseUrl", "Freebox base URL")}:</strong> {baseUrl}
        </p>
      )}
      {status && (
        <p>
          <strong>{t("col.status", "Status")}:</strong>{" "}
          <span data-testid="freebox-status">{status}</span>
        </p>
      )}
      <p className="text-xs text-muted-foreground">
        {t(
          "freebox.baseUrlHint",
          "Leave as-is if SolidPing runs on the same LAN as the Freebox. For remote access, use the public hostname you configured in the Freebox admin under Settings → Freebox OS API.",
        )}
      </p>
    </div>
  );
}

// ---- Kubernetes cluster panel ----

type KubeAuthMode = "token" | "kubeconfig" | "inCluster";

interface KubernetesPanelProps {
  settings: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
  org?: string;
  channelUid?: string;
  privateKeys?: string[];
  canTest?: boolean;
}

// KubernetesPanel collects the public cluster settings (apiServer, caCert,
// insecureSkipTLSVerify, inCluster) and the write-only secret (token or pasted
// kubeconfig). Secrets are never echoed back: when one is already stored
// (present in privateKeys), the input shows a "leave blank to keep" hint and an
// empty value is omitted from the patch so the stored secret is preserved.
function KubernetesPanel({
  settings,
  onChange,
  org,
  channelUid,
  privateKeys,
  canTest = true,
}: KubernetesPanelProps) {
  const { t } = useTranslation("integrations");

  const hasStoredToken = privateKeys?.includes("token") ?? false;
  const hasStoredKubeconfig = privateKeys?.includes("kubeconfig") ?? false;

  // Derive the initial auth mode: in-cluster wins, then a stored kubeconfig,
  // else token (the default for a fresh form).
  const initialMode: KubeAuthMode = settings.inCluster
    ? "inCluster"
    : hasStoredKubeconfig
      ? "kubeconfig"
      : "token";
  const [mode, setMode] = useState<KubeAuthMode>(initialMode);

  const update = (key: string, value: unknown) =>
    onChange({ ...settings, [key]: value });

  // Switching auth mode rewrites the relevant settings so we never send a
  // mismatched combination (e.g. an apiServer alongside inCluster).
  const handleModeChange = (next: KubeAuthMode) => {
    setMode(next);
    const base = { ...settings };
    delete base.token;
    delete base.kubeconfig;

    if (next === "inCluster") {
      onChange({ ...base, inCluster: true });
      return;
    }

    delete base.inCluster;
    onChange(base);
  };

  return (
    <div className="space-y-3" data-testid="kubernetes-panel">
      <div className="space-y-2">
        <Label htmlFor="k8s-auth-mode">
          {t("kubernetes.authMode", "Authentication")}
        </Label>
        <Select value={mode} onValueChange={(v) => handleModeChange(v as KubeAuthMode)}>
          <SelectTrigger id="k8s-auth-mode" data-testid="kubernetes-auth-mode">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="token">
              {t("kubernetes.authToken", "API server + token")}
            </SelectItem>
            <SelectItem value="kubeconfig">
              {t("kubernetes.authKubeconfig", "Kubeconfig")}
            </SelectItem>
            <SelectItem value="inCluster">
              {t("kubernetes.authInCluster", "In-cluster (this cluster)")}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>

      {mode === "inCluster" && (
        <p
          className="rounded border bg-muted/30 p-3 text-xs text-muted-foreground"
          data-testid="kubernetes-incluster-hint"
        >
          {t(
            "kubernetes.inClusterHint",
            "Uses the service-account token mounted in SolidPing's own pod. Only works when SolidPing runs inside the target cluster; no credentials are stored.",
          )}
        </p>
      )}

      {mode === "token" && (
        <>
          <div className="space-y-2">
            <Label htmlFor="k8s-api-server">
              {t("kubernetes.apiServer", "API server URL")}
            </Label>
            <Input
              id="k8s-api-server"
              type="url"
              value={(settings.apiServer as string) || ""}
              onChange={(e) => update("apiServer", e.target.value)}
              placeholder="https://10.0.0.1:6443"
              data-testid="kubernetes-api-server"
            />
          </div>
          <KubeSecretField
            id="k8s-token"
            label={t("kubernetes.token", "Bearer token")}
            value={(settings.token as string) || ""}
            onChange={(v) => update("token", v)}
            stored={hasStoredToken}
            multiline={false}
            testid="kubernetes-token"
          />
          <KubeTlsFields settings={settings} update={update} />
        </>
      )}

      {mode === "kubeconfig" && (
        <KubeSecretField
          id="k8s-kubeconfig"
          label={t("kubernetes.kubeconfig", "Kubeconfig (YAML)")}
          value={(settings.kubeconfig as string) || ""}
          onChange={(v) => update("kubeconfig", v)}
          stored={hasStoredKubeconfig}
          multiline
          testid="kubernetes-kubeconfig"
        />
      )}

      {channelUid && (
        <KubernetesTestSection
          org={org}
          channelUid={channelUid}
          canTest={canTest}
        />
      )}
    </div>
  );
}

// KubeTlsFields renders the CA cert + insecure-skip-tls-verify controls shared
// by the token auth mode.
function KubeTlsFields({
  settings,
  update,
}: {
  settings: Record<string, unknown>;
  update: (key: string, value: unknown) => void;
}) {
  const { t } = useTranslation("integrations");
  const insecure = settings.insecureSkipTLSVerify === true;

  return (
    <>
      <div className="space-y-2">
        <Label htmlFor="k8s-ca-cert">
          {t("kubernetes.caCert", "CA certificate (PEM, optional)")}
        </Label>
        <Textarea
          id="k8s-ca-cert"
          rows={4}
          value={(settings.caCert as string) || ""}
          onChange={(e) => update("caCert", e.target.value)}
          placeholder="-----BEGIN CERTIFICATE-----"
          className="font-mono text-xs"
          disabled={insecure}
          data-testid="kubernetes-ca-cert"
        />
      </div>
      <div className="flex items-center justify-between rounded border p-3">
        <div>
          <Label htmlFor="k8s-insecure" className="font-medium">
            {t("kubernetes.insecure", "Skip TLS verification")}
          </Label>
          <p className="text-xs text-muted-foreground">
            {t(
              "kubernetes.insecureHelp",
              "Disables API-server certificate verification. Use only for clusters with a self-signed cert you cannot pin.",
            )}
          </p>
        </div>
        <Switch
          id="k8s-insecure"
          checked={insecure}
          onCheckedChange={(v) => update("insecureSkipTLSVerify", v)}
          data-testid="kubernetes-insecure"
        />
      </div>
    </>
  );
}

// KubeSecretField is a write-only secret input (single-line password or
// multiline textarea). When a secret is already stored it shows a placeholder
// + hint and starts empty; submitting an empty value preserves the stored
// secret (the backend's PATCH-merge omits absent secret keys).
function KubeSecretField({
  id,
  label,
  value,
  onChange,
  stored,
  multiline,
  testid,
}: {
  id: string;
  label: string;
  value: string;
  onChange: (v: string) => void;
  stored: boolean;
  multiline: boolean;
  testid: string;
}) {
  const { t } = useTranslation("integrations");
  const placeholder = stored
    ? t("kubernetes.secretStored", "•••••••• (stored — leave blank to keep)")
    : "";

  return (
    <div className="space-y-2">
      <Label htmlFor={id}>{label}</Label>
      {multiline ? (
        <Textarea
          id={id}
          rows={8}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={placeholder || "apiVersion: v1\nkind: Config\n..."}
          className="font-mono text-xs"
          data-secret-input
          data-testid={testid}
        />
      ) : (
        <Input
          id={id}
          type="password"
          autoComplete="new-password"
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={placeholder}
          data-testid={testid}
        />
      )}
    </div>
  );
}

// KubernetesTestSection probes the saved cluster connection (the /test
// endpoint hits the cluster's /version). Like the notification test, it runs
// against persisted settings, so it is disabled while there are unsaved edits.
function KubernetesTestSection({
  org,
  channelUid,
  canTest = true,
}: {
  org?: string;
  channelUid: string;
  canTest?: boolean;
}) {
  const { t } = useTranslation("integrations");
  const test = useTestIntegration(org ?? "");
  const [result, setResult] = useState<IntegrationTestResult | null>(null);

  function handleTest() {
    test.mutate(channelUid, {
      onSuccess: (res) => setResult(res),
      onError: (err) =>
        setResult({
          success: false,
          statusCode: 0,
          durationMs: 0,
          error: err instanceof Error ? err.message : String(err),
        }),
    });
  }

  return (
    <div
      className="space-y-2 rounded border p-3"
      data-testid="kubernetes-test-section"
    >
      <div className="flex items-center justify-between gap-3">
        <div>
          <Label className="font-medium">
            {t("kubernetes.testTitle", "Test cluster connection")}
          </Label>
          <p className="text-xs text-muted-foreground">
            {t(
              "kubernetes.testHelp",
              "Probe the cluster API to confirm the credentials work. Uses the saved settings.",
            )}
          </p>
        </div>
        <Tooltip>
          <TooltipTrigger asChild>
            <span tabIndex={0} className="inline-flex">
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={!canTest || test.isPending}
                onClick={handleTest}
                data-testid="kubernetes-send-test"
              >
                {test.isPending ? (
                  <Loader2 className="mr-1 h-4 w-4 animate-spin" />
                ) : (
                  <Send className="mr-1 h-4 w-4" />
                )}
                {t("kubernetes.testButton", "Test connection")}
              </Button>
            </span>
          </TooltipTrigger>
          {!canTest && (
            <TooltipContent>
              {t(
                "form.testNeedsSave",
                "Save your changes first — the test uses the saved settings.",
              )}
            </TooltipContent>
          )}
        </Tooltip>
      </div>
      {result && (
        <Badge
          variant={result.success ? "success" : "destructive"}
          data-testid="kubernetes-test-result"
        >
          {result.success
            ? `${result.detail || t("kubernetes.connected", "Connected")} · ${result.durationMs} ms`
            : `${t("kubernetes.failed", "Failed")} · ${result.durationMs} ms${
                result.error ? ` — ${result.error}` : ""
              }`}
        </Badge>
      )}
    </div>
  );
}

// ---- Web Push channel panel ----

interface WebPushSub {
  endpoint: string;
  keys: { p256dh: string; auth: string };
  label?: string;
}

interface WebPushChannelPanelProps {
  settings: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
  org?: string;
  isEdit?: boolean;
}

/** Manages the list of browser subscriptions for a webpush org channel. */
function WebPushChannelPanel({ settings, onChange, org, isEdit: _isEdit }: WebPushChannelPanelProps) {
  const { t } = useTranslation("integrations");

  const subs: WebPushSub[] = Array.isArray(settings.subscriptions)
    ? (settings.subscriptions as WebPushSub[])
    : [];

  const handleRemove = (endpoint: string) => {
    const updated = subs.filter((s) => s.endpoint !== endpoint);
    onChange({ ...settings, subscriptions: updated });
  };

  const handleSubscription = (subscriptionJson: string) => {
    try {
      const parsed = JSON.parse(subscriptionJson) as WebPushSub;
      // Deduplicate by endpoint.
      const already = subs.some((s) => s.endpoint === parsed.endpoint);
      if (!already) {
        onChange({
          ...settings,
          subscriptions: [...subs, { ...parsed, label: deriveDeviceLabel() }],
        });
      }
    } catch {
      // ignore malformed JSON
    }
  };

  return (
    <div className="space-y-3" data-testid="webpush-channel-panel">
      <p className="text-sm text-muted-foreground">
        {t("hint.webpush", "Receive alerts as browser notifications on your subscribed devices")}
      </p>

      {subs.length === 0 ? (
        <p className="text-sm text-muted-foreground italic" data-testid="webpush-no-subscriptions">
          {t(
            "form.webpushNoSubscriptions",
            "No devices subscribed yet. Click the button below to add this browser.",
          )}
        </p>
      ) : (
        <div className="space-y-2" data-testid="webpush-subscriptions-list">
          {subs.map((sub) => (
            <div key={sub.endpoint} className="flex items-center gap-2 rounded border px-3 py-2">
              <MonitorSmartphone className="h-4 w-4 text-muted-foreground flex-none" />
              <span className="flex-1 text-sm truncate">
                {sub.label || t("form.webpushDefaultDeviceLabel", "Browser")}
              </span>
              <button
                type="button"
                onClick={() => handleRemove(sub.endpoint)}
                className="text-destructive hover:text-destructive/80"
                aria-label={t("form.webpushRemoveSubscription", "Remove subscription")}
                data-testid="remove-webpush-subscription"
              >
                <Trash2 className="h-4 w-4" />
              </button>
            </div>
          ))}
        </div>
      )}

      {org && (
        <WebPushEnableButton
          org={org}
          onSubscription={handleSubscription}
          data-testid="webpush-subscribe-button"
        />
      )}
    </div>
  );
}

// ---- Webhook request headers panel ----

interface WebhookHeadersPanelProps {
  settings: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
  savedSettings?: Record<string, unknown>;
  secretHeaderNames?: string[];
  onValidChange?: (valid: boolean) => void;
  /** Which headers the sender owns (default: the webhook signing headers). */
  policy?: HeaderPolicy;
}

// WebhookHeadersPanel writes the header rows to settings.headers and, for the
// rows marked "Secret", to settings.secretHeaders (sealed at rest, returned by
// name only). The settings_drift_test.go guard reads the update() calls below.
function WebhookHeadersPanel({ settings, onChange, savedSettings, secretHeaderNames, onValidChange, policy = "webhook" }: WebhookHeadersPanelProps) {
  const [rows, setRows] = useState<WebhookHeaderRow[]>(() =>
    headerRowsFromSettings(savedSettings, secretHeaderNames),
  );
  // A save refetches the integration: start again from what is stored.
  const [source, setSource] = useState({ savedSettings, secretHeaderNames });
  if (source.savedSettings !== savedSettings || source.secretHeaderNames !== secretHeaderNames) {
    setSource({ savedSettings, secretHeaderNames });
    setRows(headerRowsFromSettings(savedSettings, secretHeaderNames));
  }

  const valid = headerRowErrors(rows, policy).every((e) => e === undefined);
  useEffect(() => {
    onValidChange?.(valid);
  }, [valid, onValidChange]);

  const apply = (next: WebhookHeaderRow[]) => {
    setRows(next);
    const split = splitHeaderRows(next, {
      headers: savedSettings?.headers,
      secretHeaderNames,
    });
    let out = { ...settings };
    const update = (key: string, value: unknown) => {
      out = { ...out, [key]: value };
    };
    update("headers", split.headers);
    update("secretHeaders", split.secretHeaders);
    onChange(out);
  };

  return <WebhookHeadersEditor rows={rows} onChange={apply} policy={policy} />;
}

// ---- OpenTelemetry (OTLP logs) panel ----

interface OTLPLogsPanelProps {
  settings: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
  savedSettings?: Record<string, unknown>;
  secretHeaderNames?: string[];
  onHeadersValidChange?: (valid: boolean) => void;
}

// OTLPLogsPanel configures an audit log destination that receives the audit
// trail as OTLP/HTTP logs (spec 2026-12-16-05): the logs endpoint, used as is,
// the request headers (the vendor API key goes in a secret one), and under
// "Advanced" the compression and the service.name of the records.
function OTLPLogsPanel({ settings, onChange, savedSettings, secretHeaderNames, onHeadersValidChange }: OTLPLogsPanelProps) {
  const { t } = useTranslation("integrations");
  const update = (key: string, value: unknown) =>
    onChange({ ...settings, [key]: value });

  return (
    <div className="space-y-3" data-testid="otlp-logs-panel">
      <div className="space-y-1">
        <UrlPanel
          label={t("form.otlp.url")}
          value={(settings.url as string) || ""}
          onChange={(v) => update("url", v)}
          placeholder="https://otel-collector.acme.com:4318/v1/logs"
        />
        <p className="text-xs text-muted-foreground" data-testid="otlp-url-hint">
          {t("form.otlp.urlHint")}
        </p>
      </div>
      <WebhookHeadersPanel
        settings={settings}
        onChange={onChange}
        savedSettings={savedSettings}
        secretHeaderNames={secretHeaderNames}
        onValidChange={onHeadersValidChange}
        policy="otlp-logs"
      />
      <details className="rounded border p-3" data-testid="otlp-advanced">
        <summary className="cursor-pointer text-sm font-medium" data-testid="otlp-advanced-toggle">
          {t("form.otlp.advanced")}
        </summary>
        <div className="mt-3 space-y-3">
          <div className="space-y-2">
            <Label htmlFor="ch-otlp-compression">{t("form.otlp.compression")}</Label>
            <Select
              value={(settings.compression as string) || "gzip"}
              onValueChange={(v) => update("compression", v)}
            >
              <SelectTrigger id="ch-otlp-compression" data-testid="ch-otlp-compression">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="gzip">{t("form.otlp.compressionGzip")}</SelectItem>
                <SelectItem value="none">{t("form.otlp.compressionNone")}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-2">
            <Label htmlFor="ch-otlp-service-name">{t("form.otlp.serviceName")}</Label>
            <Input
              id="ch-otlp-service-name"
              data-testid="ch-otlp-service-name"
              value={(settings.serviceName as string) || ""}
              placeholder="solidping-audit"
              onChange={(e) => update("serviceName", e.target.value)}
            />
            <p className="text-xs text-muted-foreground">{t("form.otlp.serviceNameHint")}</p>
          </div>
        </div>
      </details>
    </div>
  );
}

// ---- Syslog (TCP / TLS) panel ----

interface SyslogPanelProps {
  settings: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
  privateKeys?: string[];
}

// SyslogPanel configures an audit log destination that receives the audit
// trail as RFC 5424 syslog over TLS or plain TCP (spec 2026-12-16-06): the
// receiver, the transport, the certificates of TLS (the client key is sealed
// and never shown back), the message header fields under "Advanced", and a
// preview of the line the receiver gets.
function SyslogPanel({ settings, onChange, privateKeys }: SyslogPanelProps) {
  const { t } = useTranslation("integrations");
  const update = (key: string, value: unknown) => {
    const next: Record<string, unknown> = { ...settings, [key]: value };
    if (value === undefined) delete next[key];
    onChange(next);
  };
  const transport = syslogTransport(settings);
  const keyStored = privateKeys?.includes("clientKey") ?? false;
  const str = (key: string) => (typeof settings[key] === "string" ? (settings[key] as string) : "");
  const port = settings.port;
  const facility =
    typeof settings.facility === "string" && settings.facility !== "" ? settings.facility : SYSLOG_DEFAULT_FACILITY;
  const preview = syslogPreview(settings, typeof window === "undefined" ? "" : window.location.hostname);

  return (
    <div className="space-y-3" data-testid="syslog-panel">
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-[1fr_8rem]">
        <div className="space-y-2">
          <Label htmlFor="ch-syslog-host">{t("form.syslog.host")}</Label>
          <Input
            id="ch-syslog-host"
            data-testid="ch-syslog-host"
            value={str("host")}
            placeholder="siem.acme.com"
            onChange={(e) => update("host", e.target.value)}
          />
        </div>
        <div className="space-y-2">
          <Label htmlFor="ch-syslog-port">{t("form.syslog.port")}</Label>
          <Input
            id="ch-syslog-port"
            data-testid="ch-syslog-port"
            type="number"
            inputMode="numeric"
            min={1}
            max={65535}
            value={typeof port === "number" || typeof port === "string" ? String(port) : ""}
            placeholder={String(syslogDefaultPort(transport))}
            onChange={(e) => update("port", e.target.value === "" ? undefined : Number(e.target.value))}
          />
        </div>
      </div>
      <div className="space-y-2">
        <Label htmlFor="ch-syslog-transport">{t("form.syslog.transport")}</Label>
        <Select
          value={transport}
          onValueChange={(v) => onChange(withSyslogTransport(settings, v as SyslogTransport, keyStored))}
        >
          <SelectTrigger id="ch-syslog-transport" data-testid="ch-syslog-transport">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="tls" data-testid="ch-syslog-transport-tls">
              {t("form.syslog.transportTLS")}
            </SelectItem>
            <SelectItem value="tcp" data-testid="ch-syslog-transport-tcp">
              {t("form.syslog.transportTCP")}
            </SelectItem>
          </SelectContent>
        </Select>
        {transport === "tcp" && (
          <p className="flex items-start gap-1 text-xs text-amber-600" data-testid="syslog-cleartext-warning">
            <AlertTriangle className="mt-0.5 h-3 w-3 shrink-0" />
            {t("form.syslog.cleartextWarning")}
          </p>
        )}
      </div>
      {transport === "tls" && (
        <>
          <div className="space-y-2">
            <Label htmlFor="ch-syslog-ca">{t("form.syslog.caCertificate")}</Label>
            <Textarea
              id="ch-syslog-ca"
              data-testid="ch-syslog-ca"
              rows={4}
              className="font-mono text-xs"
              value={str("caCertificate")}
              placeholder="-----BEGIN CERTIFICATE-----"
              onChange={(e) => update("caCertificate", e.target.value)}
            />
            <p className="text-xs text-muted-foreground">{t("form.syslog.caCertificateHint")}</p>
          </div>
          <div className="space-y-2">
            <Label htmlFor="ch-syslog-client-cert">{t("form.syslog.clientCertificate")}</Label>
            <Textarea
              id="ch-syslog-client-cert"
              data-testid="ch-syslog-client-cert"
              rows={4}
              className="font-mono text-xs"
              value={str("clientCertificate")}
              placeholder="-----BEGIN CERTIFICATE-----"
              onChange={(e) => update("clientCertificate", e.target.value)}
            />
          </div>
          <SecretPanel
            id="ch-syslog-client-key"
            label={t("form.syslog.clientKey")}
            value={str("clientKey")}
            multiline
            stored={keyStored}
            storedLabel={t("form.syslog.clientKeyStored")}
            onChange={(v) => update("clientKey", v === "" ? undefined : v)}
          />
        </>
      )}
      <details className="rounded border p-3" data-testid="syslog-advanced">
        <summary className="cursor-pointer text-sm font-medium" data-testid="syslog-advanced-toggle">
          {t("form.syslog.advanced")}
        </summary>
        <div className="mt-3 space-y-3">
          {transport === "tls" && (
            <div className="space-y-2">
              <Label htmlFor="ch-syslog-server-name">{t("form.syslog.serverName")}</Label>
              <Input
                id="ch-syslog-server-name"
                data-testid="ch-syslog-server-name"
                value={str("serverName")}
                placeholder={str("host") || "siem.acme.com"}
                onChange={(e) => update("serverName", e.target.value)}
              />
              <p className="text-xs text-muted-foreground">{t("form.syslog.serverNameHint")}</p>
            </div>
          )}
          <div className="space-y-2">
            <Label htmlFor="ch-syslog-framing">{t("form.syslog.framing")}</Label>
            <Select
              value={str("framing") || "octet-counting"}
              onValueChange={(v) => update("framing", v)}
            >
              <SelectTrigger id="ch-syslog-framing" data-testid="ch-syslog-framing">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="octet-counting">{t("form.syslog.framingOctet")}</SelectItem>
                <SelectItem value="newline" data-testid="ch-syslog-framing-newline">
                  {t("form.syslog.framingNewline")}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-2">
            <Label htmlFor="ch-syslog-facility">{t("form.syslog.facility")}</Label>
            <Select value={facility} onValueChange={(v) => update("facility", v)}>
              <SelectTrigger id="ch-syslog-facility" data-testid="ch-syslog-facility">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {SYSLOG_FACILITIES.map(([name, code]) => (
                  <SelectItem key={name} value={name}>
                    {name} ({code})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-2">
              <Label htmlFor="ch-syslog-app-name">{t("form.syslog.appName")}</Label>
              <Input
                id="ch-syslog-app-name"
                data-testid="ch-syslog-app-name"
                value={str("appName")}
                placeholder={SYSLOG_DEFAULT_APP_NAME}
                onChange={(e) => update("appName", e.target.value)}
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="ch-syslog-hostname">{t("form.syslog.hostname")}</Label>
              <Input
                id="ch-syslog-hostname"
                data-testid="ch-syslog-hostname"
                value={str("hostname")}
                onChange={(e) => update("hostname", e.target.value)}
              />
            </div>
          </div>
        </div>
      </details>
      <div className="space-y-1">
        <p className="text-xs font-medium text-muted-foreground">{t("form.syslog.preview")}</p>
        <pre
          className="overflow-x-auto whitespace-pre-wrap break-all rounded bg-muted p-2 font-mono text-[11px]"
          data-testid="syslog-preview"
        >
          {preview}
        </pre>
      </div>
    </div>
  );
}

// ---- Webhook signing-secret panel ----

interface WebhookSigningPanelProps {
  settings: Record<string, unknown>;
  org: string;
  channelUid: string;
}

// WebhookSigningPanel shows the per-channel Standard Webhooks signing secret
// (retrievable, not a one-time reveal), with copy + rotate actions, a
// rotation-in-progress banner, and a "send test" button reporting the result.
function WebhookSigningPanel({ settings, org, channelUid }: WebhookSigningPanelProps) {
  const { t } = useTranslation("integrations");
  const rotate = useRotateWebhookSecret(org, channelUid);
  // Rotating the secret is an integration write: admin-only.
  const { user } = useAuth();
  const canRotate = Boolean(user?.isAdmin);

  const [copied, setCopied] = useState(false);

  const secret =
    typeof settings.signingSecret === "string" ? settings.signingSecret : "";
  const previousExpiry =
    typeof settings.signingSecretPreviousExpiry === "string"
      ? settings.signingSecretPreviousExpiry
      : "";

  async function handleCopy() {
    if (!secret) return;
    try {
      await copyText(secret);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      // Copy refused: ignore it, the "copied" state stays off.
    }
  }

  return (
    <div
      className="space-y-3 rounded border bg-muted/30 p-3"
      data-testid="webhook-signing-panel"
    >
      <div className="space-y-2">
        <Label htmlFor="ch-signing-secret">
          {t("form.signingSecret", "Signing secret")}
        </Label>
        {secret ? (
          <div className="flex items-center gap-2">
            <Input
              id="ch-signing-secret"
              readOnly
              value={secret}
              className={`font-mono text-xs ${NO_CAPTURE_CLASS}`}
              data-testid="webhook-signing-secret"
              onFocus={(e) => e.currentTarget.select()}
            />
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={handleCopy}
              data-testid="webhook-copy-secret"
            >
              <Copy className="mr-1 h-4 w-4" />
              {copied ? t("form.copied", "Copied") : t("form.copy", "Copy")}
            </Button>
            {canRotate && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={rotate.isPending}
              onClick={() => rotate.mutate()}
              data-testid="webhook-rotate-secret"
            >
              {rotate.isPending ? (
                <Loader2 className="mr-1 h-4 w-4 animate-spin" />
              ) : (
                <RefreshCw className="mr-1 h-4 w-4" />
              )}
              {t("form.rotate", "Rotate")}
            </Button>
            )}
          </div>
        ) : (
          <div className="space-y-2" data-testid="webhook-no-secret">
            <p className="text-xs text-muted-foreground">
              {t(
                "form.signingSecretMissing",
                "No signing secret — will be auto-generated on next delivery. Rotate to generate one now.",
              )}
            </p>
            {canRotate && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={rotate.isPending}
              onClick={() => rotate.mutate()}
              data-testid="webhook-rotate-secret"
            >
              {rotate.isPending ? (
                <Loader2 className="mr-1 h-4 w-4 animate-spin" />
              ) : (
                <RefreshCw className="mr-1 h-4 w-4" />
              )}
              {t("form.generate", "Generate")}
            </Button>
            )}
          </div>
        )}
        <p className="text-xs text-muted-foreground">
          {t(
            "form.signingSecretHelp",
            "Outbound webhooks are signed with this secret using the Standard Webhooks scheme (HMAC-SHA256). Verify it on the receiving end. The official Standard Webhooks libraries take it as is.",
          )}
        </p>
      </div>

      {previousExpiry && (
        <div
          className="rounded border border-yellow-500/40 bg-yellow-500/10 p-2 text-xs"
          data-testid="webhook-rotation-banner"
        >
          {t("form.rotationBanner", "Previous secret active until")}{" "}
          {new Date(previousExpiry).toLocaleString()}.{" "}
          {t("form.rotationBannerHint", "Remove it early by rotating again.")}
        </div>
      )}
    </div>
  );
}

// ---- Slack destination picker ----

type SlackTab = "channel" | "dm";

// ---- Discord ----

interface DiscordDestinationPanelProps {
  settings: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
  org?: string;
  channelUid?: string;
  /** Settings as stored on the server, to tell an unsaved destination apart. */
  savedSettings?: Record<string, unknown>;
}

/**
 * Settings panel for a Discord integration.
 *
 * It covers both Discord modes, because both are live at once and which one an
 * integration is in is a property of its data, not of a separate type:
 *
 *  - Bot mode (a guild is recorded): channel picker, on-call mentions, comment
 *    ingestion — everything the Slack panel offers.
 *  - Legacy webhook mode: the webhook URL field, kept exactly where it was so
 *    an org that never installs the bot sees no change at all.
 *
 * Both are shown together when both are configured: an org migrating from a
 * webhook to the bot needs to see the webhook it is about to stop using.
 */
function DiscordDestinationPanel({
  settings,
  onChange,
  org,
  channelUid,
  savedSettings,
}: DiscordDestinationPanelProps) {
  const { t } = useTranslation("integrations");

  // Whether this instance has a fully configured Discord bot. The backend
  // mounts the install routes on the SAME predicate, so an offered button
  // always has an endpoint behind it (spec 2026-09-19-01).
  const botAvailable = useDiscordBotEnabled();
  const isEditMode = Boolean(org && channelUid);
  const guildId = typeof settings.guild_id === "string" ? settings.guild_id : "";
  const guildName =
    typeof settings.guild_name === "string" ? settings.guild_name : "";
  const isConnected = guildId.length > 0;

  const { data, isLoading, isError } = useDiscordDestinations(
    org ?? "",
    channelUid ?? "",
    isEditMode && isConnected,
  );

  const currentId = (settings.channel_id as string) || "";
  const dmUserId = (settings.dm_user_id as string) || "";

  // The stored destination decides which tab opens, so an integration already
  // pointed at a DM does not appear to be a channel one.
  const [activeTab, setActiveTab] = useState<DiscordTab>(() =>
    dmUserId ? "dm" : "channel",
  );

  const openDM = useOpenDiscordDM(org ?? "", channelUid ?? "");

  function switchTab(tab: DiscordTab) {
    setActiveTab(tab);
    // Clear the selection: a DM channel id and a guild channel id are not
    // interchangeable, and leaving one behind under the other tab is how an
    // alert ends up in the wrong place.
    onChange({
      ...settings,
      channel_id: "",
      channel_name: "",
      dm_user_id: "",
    });
  }

  function selectDM(user: DiscordDestinationUser) {
    // The DM is opened server-side AT PICK TIME, so an admin finds out now
    // whether Discord will carry it rather than during the first incident.
    openDM.mutate(user.id, {
      onSuccess: (resp) =>
        onChange({
          ...settings,
          channel_id: resp.channelId,
          channel_name: resp.name,
          dm_user_id: resp.userId,
        }),
      onError: (err) =>
        toast.error(
          err instanceof Error
            ? err.message
            : t("form.discordDmFailed", "Could not open a DM with that member"),
        ),
    });
  }

  const webhookField = (
    <UrlPanel
      label={t("form.webhookUrl", "Webhook URL")}
      value={(settings.webhook_url as string) || ""}
      onChange={(v) => onChange({ ...settings, webhook_url: v })}
      placeholder="https://discord.com/api/webhooks/…"
    />
  );

  if (!isConnected) {
    return (
      <div className="space-y-3" data-testid="discord-not-connected">
        <div className="rounded border bg-muted/30 p-3 text-sm space-y-3">
          <div className="space-y-1">
            <p className="font-medium">
              {t("form.discordNotConnectedTitle", "Discord server not connected")}
            </p>
            <p className="text-muted-foreground">
              {botAvailable
                ? t(
                    "form.discordNotConnectedBody",
                    "Install the SolidPing bot to get threads, an Acknowledge button, on-call mentions and inbound comments. Without it, alerts are delivered one-way through the webhook URL below.",
                  )
                : t(
                    "form.discordBotUnavailable",
                    "This instance does not have the Discord bot configured, so it cannot be installed here. Alerts are delivered one-way through the webhook URL below.",
                  )}
            </p>
          </div>
          {isEditMode && botAvailable && (
            <Button
              type="button"
              onClick={() => {
                if (!org) return;
                void startDiscordInstall(org, channelUid).catch(() => {
                  toast.error(
                    t("form.discordInstallFailed", "Failed to start Discord install"),
                  );
                });
              }}
              data-testid="discord-install"
            >
              {t("form.discordConnectButton", "Install Discord bot")}
            </Button>
          )}
        </div>
        {/* Webhook mode. On an instance WITH the bot, a fresh Discord
            integration should be installed, not webhook-wired, so an empty
            field here is pure clutter next to the install button. It stays
            visible in the two cases where it is the real answer: the instance
            has no bot to install (webhook is the only transport), or this
            integration already stores a URL — the pre-bot integrations the
            bot rework must never break. Same rule the connected branch below
            already applies. */}
        {(!botAvailable ||
          (typeof settings.webhook_url === "string" &&
            settings.webhook_url.length > 0)) &&
          webhookField}
      </div>
    );
  }

  return (
    <div className="space-y-3" data-testid="discord-connected">
      <div className="rounded border bg-muted/30 p-3 text-sm space-y-3">
        {guildName && (
          <p className="text-muted-foreground">
            <strong>{t("form.discordServer", "Server")}:</strong> {guildName}
          </p>
        )}

        {isLoading ? (
          <div className="flex items-center gap-2 text-muted-foreground">
            <Loader2 className="h-4 w-4 animate-spin" />
            <span>{t("form.discordLoading", "Loading channels…")}</span>
          </div>
        ) : isError ? (
          <p className="text-destructive text-xs">
            {t(
              "form.discordError",
              "Could not reach this Discord server — re-install the bot.",
            )}
          </p>
        ) : (
          <>
            {/* Tab strip, the shape of SlackDestinationPanel's. */}
            <div className="flex gap-1 rounded-md border bg-background p-0.5 w-fit">
              {(["channel", "dm"] as DiscordTab[]).map((tab) => (
                <button
                  key={tab}
                  type="button"
                  onClick={() => switchTab(tab)}
                  className={cn(
                    "rounded px-3 py-1 text-xs font-medium transition-colors",
                    activeTab === tab
                      ? "bg-primary text-primary-foreground"
                      : "text-muted-foreground hover:text-foreground",
                  )}
                  data-testid={`discord-tab-${tab}`}
                >
                  {tab === "channel"
                    ? t("form.discordTabChannel", "Channel")
                    : t("form.discordTabDirectMessage", "Direct message")}
                </button>
              ))}
            </div>

            {activeTab === "channel" ? (
              <DiscordChannelCombobox
                channels={data?.channels ?? []}
                currentId={currentId}
                onSelect={(ch) =>
                  onChange({
                    ...settings,
                    channel_id: ch.id,
                    channel_name: ch.name,
                    dm_user_id: "",
                  })
                }
              />
            ) : (
              <DiscordUserCombobox
                users={data?.users ?? []}
                currentId={dmUserId}
                loading={openDM.isPending}
                onSelect={selectDM}
              />
            )}
          </>
        )}

        {/* mention_on_call is meaningless on a DM destination — a DM already has
            exactly one reader — so the switch is hidden rather than offered and
            silently ignored. The sender skips it regardless. */}
        {activeTab === "channel" && (
          <DiscordMentionSwitch settings={settings} onChange={onChange} />
        )}
        <DiscordCommentIngestionSwitch settings={settings} onChange={onChange} />

        {org && channelUid && currentId && (
          isDiscordDestinationSaved(settings, savedSettings) ? (
            <SlackMemberMapping
              org={org}
              integrationUid={channelUid}
              workspaceUsers={[]}
              variant="discord"
            />
          ) : (
            <div
              className="rounded border bg-background p-3 space-y-3"
              data-testid="discord-mapping-save-first"
            >
              <div className="flex flex-wrap items-start justify-between gap-2">
                <p className="font-medium">
                  {t("form.slackMemberMapping", "Member mapping")}
                </p>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled
                  data-testid="slack-mapping-sync"
                >
                  <RefreshCw className="mr-2 h-4 w-4" />
                  {t("form.slackMappingResync", "Re-sync")}
                </Button>
              </div>
              <p className="text-xs text-muted-foreground">
                {t(
                  "form.discordMappingSaveFirst",
                  "Save your changes first. Member mapping and re-sync become available once the destination is saved.",
                )}
              </p>
            </div>
          )
        )}
      </div>

      {typeof settings.webhook_url === "string" &&
        settings.webhook_url.length > 0 &&
        webhookField}
    </div>
  );
}

/** Which destination kind the Discord panel is editing. */
type DiscordTab = "channel" | "dm";

/**
 * Picks the org member whose DMs the alerts go to.
 *
 * The list is the members whose Discord identity the SENDER can already resolve —
 * an admin mapping, a `discord` contact, or a Discord sign-in. Deliberately NOT
 * the guild member list: that needs the privileged GUILD_MEMBERS intent, and it
 * would say who is in the server without saying which SolidPing account any of
 * them is.
 */
function DiscordUserCombobox({
  users,
  currentId,
  loading,
  onSelect,
}: {
  users: DiscordDestinationUser[];
  currentId: string;
  loading?: boolean;
  onSelect: (user: DiscordDestinationUser) => void;
}) {
  const { t } = useTranslation("integrations");
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (open) {
      setTimeout(() => searchRef.current?.focus(), 0);
    }
  }, [open]);

  const filtered = users.filter((user) =>
    user.name.toLowerCase().includes(search.toLowerCase()),
  );
  const selected = users.find((user) => user.id === currentId);

  if (users.length === 0) {
    return (
      <p className="text-xs text-muted-foreground" data-testid="discord-dm-empty">
        {t(
          "form.discordDmEmpty",
          "No member of this organization has linked a Discord account yet. Each member connects their own under Account \u2192 Notifications.",
        )}
      </p>
    );
  }

  return (
    <div className="space-y-1">
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <Button
            variant="outline"
            role="combobox"
            aria-expanded={open}
            disabled={loading}
            className="w-full justify-between font-normal text-sm"
            data-testid="discord-user-combobox"
          >
            <span className={cn(!selected && "text-muted-foreground")}>
              {selected
                ? selected.name
                : t("form.discordDmPlaceholder", "Select a member\u2026")}
            </span>
            <ChevronsUpDown className="ml-2 h-4 w-4 shrink-0 opacity-50" />
          </Button>
        </PopoverTrigger>
        <PopoverContent className="p-0 w-[280px]" align="start">
          <div className="flex items-center border-b px-3 py-2">
            <Search className="mr-2 h-4 w-4 shrink-0 opacity-50" />
            <input
              ref={searchRef}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t("form.discordDmSearchPlaceholder", "Search members\u2026")}
              className="flex h-8 w-full bg-transparent text-sm outline-none placeholder:text-muted-foreground"
              data-testid="discord-user-search"
            />
          </div>
          <div className="max-h-56 overflow-y-auto p-1">
            {filtered.length === 0 ? (
              <div className="px-3 py-2 text-sm text-muted-foreground">
                {t("form.discordDmNoneFound", "No members found")}
              </div>
            ) : (
              filtered.map((user) => (
                <button
                  key={user.id}
                  type="button"
                  role="option"
                  aria-selected={user.id === currentId}
                  className={cn(
                    "flex w-full items-start gap-2 rounded-sm px-2 py-1.5 text-left text-sm hover:bg-accent cursor-pointer",
                    user.id === currentId && "bg-accent",
                  )}
                  onClick={() => {
                    onSelect(user);
                    setOpen(false);
                    setSearch("");
                  }}
                  data-testid={`discord-user-option-${user.id}`}
                >
                  <Check
                    className={cn(
                      "mt-0.5 h-4 w-4 shrink-0",
                      user.id === currentId ? "opacity-100" : "opacity-0",
                    )}
                  />
                  <div className="font-medium">{user.name}</div>
                </button>
              ))
            )}
          </div>
        </PopoverContent>
      </Popover>
      {loading && (
        <p className="flex items-center gap-2 text-xs text-muted-foreground">
          <Loader2 className="h-3 w-3 animate-spin" />
          {t("form.discordDmOpening", "Opening the DM\u2026")}
        </p>
      )}
    </div>
  );
}

interface DiscordChannelComboboxProps {
  channels: DiscordChannel[];
  currentId: string;
  onSelect: (ch: DiscordChannel) => void;
}

function DiscordChannelCombobox({
  channels,
  currentId,
  onSelect,
}: DiscordChannelComboboxProps) {
  const { t } = useTranslation("integrations");
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (open) {
      setTimeout(() => searchRef.current?.focus(), 0);
    }
  }, [open]);

  const filtered = channels.filter((ch) =>
    ch.name.toLowerCase().includes(search.toLowerCase()),
  );
  const selected = channels.find((ch) => ch.id === currentId);

  if (channels.length === 0) {
    return (
      <p className="text-xs text-muted-foreground">
        {t(
          "form.discordNoChannelsAvailable",
          "No text channels the bot can see. Give it access to a channel in Discord first.",
        )}
      </p>
    );
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          variant="outline"
          role="combobox"
          aria-expanded={open}
          className="w-full justify-between font-normal text-sm"
          data-testid="discord-channel-combobox"
        >
          <span className={cn(!selected && "text-muted-foreground")}>
            {selected ? `#${selected.name}` : t("form.pickChannel", "Pick a channel…")}
          </span>
          <ChevronsUpDown className="ml-2 h-4 w-4 shrink-0 opacity-50" />
        </Button>
      </PopoverTrigger>
      <PopoverContent className="p-0 w-[280px]" align="start">
        <div className="flex items-center border-b px-3 py-2">
          <Search className="mr-2 h-4 w-4 shrink-0 opacity-50" />
          <input
            ref={searchRef}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder={t("form.searchChannelsPlaceholder", "Search channels…")}
            className="flex h-8 w-full bg-transparent text-sm outline-none placeholder:text-muted-foreground"
            data-testid="discord-channel-search"
          />
        </div>
        <div className="max-h-56 overflow-y-auto p-1">
          {filtered.length === 0 ? (
            <div className="px-3 py-2 text-sm text-muted-foreground">
              {t("form.noChannelsFound", "No channels found")}
            </div>
          ) : (
            filtered.map((ch) => (
              <button
                key={ch.id}
                type="button"
                role="option"
                aria-selected={ch.id === currentId}
                className={cn(
                  "flex w-full items-start gap-2 rounded-sm px-2 py-1.5 text-left text-sm hover:bg-accent cursor-pointer",
                  ch.id === currentId && "bg-accent",
                )}
                onClick={() => {
                  onSelect(ch);
                  setOpen(false);
                  setSearch("");
                }}
                data-testid={`discord-channel-option-${ch.id}`}
              >
                <Check
                  className={cn(
                    "mt-0.5 h-4 w-4 shrink-0",
                    ch.id === currentId ? "opacity-100" : "opacity-0",
                  )}
                />
                <div className="font-medium">#{ch.name}</div>
              </button>
            ))
          )}
        </div>
      </PopoverContent>
    </Popover>
  );
}

interface DiscordSwitchProps {
  settings: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
}

function DiscordMentionSwitch({ settings, onChange }: DiscordSwitchProps) {
  const { t } = useTranslation("integrations");

  const checked = settings.mention_on_call === true;

  return (
    <div className="flex items-start justify-between gap-3 rounded border bg-background p-3">
      <div>
        <Label htmlFor="discord-mention-on-call" className="font-medium">
          {t("form.discordMentionOnCall", "Mention the on-call person in alerts")}
        </Label>
        <p className="text-xs text-muted-foreground">
          {t(
            "form.discordMentionOnCallHelp",
            "New and escalated incident messages start by @-mentioning whoever the escalation policy pages first. Members without a mapped Discord account are named in plain text.",
          )}
        </p>
      </div>
      <Switch
        id="discord-mention-on-call"
        checked={checked}
        onCheckedChange={(value) =>
          onChange({ ...settings, mention_on_call: value })
        }
        data-testid="discord-mention-on-call"
      />
    </div>
  );
}

function DiscordCommentIngestionSwitch({
  settings,
  onChange,
}: DiscordSwitchProps) {
  const { t } = useTranslation("integrations");

  const checked = settings.comment_ingestion === "all";

  return (
    <div className="flex items-start justify-between gap-3 rounded border bg-background p-3">
      <div>
        <Label htmlFor="discord-comment-ingestion" className="font-medium">
          {t(
            "form.discordCommentIngestion",
            "Capture every thread reply as a comment",
          )}
        </Label>
        <p className="text-xs text-muted-foreground">
          {t(
            "form.discordCommentIngestionHelp",
            "Off (recommended): only an explicit comment command becomes an incident comment, so triage chatter stays chatter. On: every human reply in a tracked incident thread is saved to the incident timeline. Requires the Discord Gateway and the MESSAGE_CONTENT intent.",
          )}
        </p>
      </div>
      <Switch
        id="discord-comment-ingestion"
        checked={checked}
        onCheckedChange={(value) =>
          onChange({
            ...settings,
            comment_ingestion: value ? "all" : "explicit",
          })
        }
        data-testid="discord-comment-ingestion"
      />
    </div>
  );
}

interface SlackDestinationPanelProps {
  settings: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
  org?: string;
  channelUid?: string;
}

function SlackDestinationPanel({ settings, onChange, org, channelUid }: SlackDestinationPanelProps) {
  const { t } = useTranslation("integrations");

  // If no org/channelUid, we're on the new-channel page (Slack OAuth not yet complete).
  const isEditMode = Boolean(org && channelUid);

  // A channel is connected once the OAuth install has written its workspace
  // identity. team_id is a non-secret field present in the public settings for
  // OAuth-connected channels and absent for tokenless stubs.
  const isConnected =
    typeof settings.team_id === "string" && settings.team_id.length > 0;

  // Derive current tab from existing settings; default to "channel".
  const [activeTab, setActiveTab] = useState<SlackTab>(() => {
    const dt = settings.destination_type;
    return dt === "dm" ? "dm" : "channel";
  });

  // Gate the destinations fetch so a tokenless channel never triggers the
  // backend 409 / Slack API call.
  const { data, isLoading, isError, error: destinationsError } = useSlackDestinations(
    org ?? "",
    channelUid ?? "",
    isEditMode && isConnected,
  );

  // Current selection from settings
  const currentId = (settings.channel_id as string) || "";

  function handleSelect(tab: SlackTab, id: string, name: string) {
    const displayName = tab === "channel" ? `#${name}` : `@${name}`;
    onChange({
      ...settings,
      channel_id: id,
      channel_name: name,
      destination_type: tab,
      display_name: displayName,
    });
  }

  function handleTabSwitch(tab: SlackTab) {
    setActiveTab(tab);
    // Clear selection when switching tabs so the UI is consistent
    onChange({
      ...settings,
      channel_id: "",
      channel_name: "",
      destination_type: tab,
      display_name: "",
    });
  }

  // Show the workspace name if present
  const teamName = typeof settings.team_name === "string" ? settings.team_name : "";

  if (!isEditMode) {
    return (
      <div className="rounded border bg-muted/30 p-3 text-sm space-y-3">
        <p>
          {t(
            "form.slackOauthHint",
            "Slack channels are configured via the Slack OAuth install. The bot will populate workspace and channel names on completion.",
          )}
        </p>
        <MentionOnCallSwitch settings={settings} onChange={onChange} isCreate />
      </div>
    );
  }

  // Editing a Slack channel that was never connected (e.g. a tokenless stub):
  // show an install CTA instead of the broken destination picker.
  if (!isConnected) {
    return (
      <div
        className="rounded border bg-muted/30 p-3 text-sm space-y-3"
        data-testid="slack-not-connected"
      >
        <div className="space-y-1">
          <p className="font-medium">
            {t("form.slackNotConnectedTitle", "Slack workspace not connected")}
          </p>
          <p className="text-muted-foreground">
            {t(
              "form.slackNotConnectedBody",
              "This channel has no linked Slack workspace. Install the SolidPing Slack app to connect one.",
            )}
          </p>
        </div>
        <Button
          type="button"
          onClick={() => {
            if (!org) return;
            void startSlackInstall(org, channelUid).catch(() => {
              toast.error(
                t("form.slackInstallFailed", "Failed to start Slack install"),
              );
            });
          }}
          data-testid="slack-install"
        >
          {t("form.slackConnectButton", "Install Slack app")}
        </Button>
      </div>
    );
  }

  return (
    <div className="rounded border bg-muted/30 p-3 text-sm space-y-3">
      {teamName && (
        <p className="text-muted-foreground">
          <strong>{t("form.slackWorkspaceLabel", "Workspace:")}</strong> {teamName}
        </p>
      )}

      <SlackDmCaptureNotice
        settings={settings}
        org={org}
        channelUid={channelUid}
      />

      {/* Tab strip */}
      <div className="flex gap-1 rounded-md border bg-background p-0.5 w-fit">
        {(["channel", "dm"] as SlackTab[]).map((tab) => (
          <button
            key={tab}
            type="button"
            onClick={() => handleTabSwitch(tab)}
            className={cn(
              "rounded px-3 py-1 text-xs font-medium transition-colors",
              activeTab === tab
                ? "bg-primary text-primary-foreground"
                : "text-muted-foreground hover:text-foreground",
            )}
            data-testid={`slack-tab-${tab}`}
          >
            {tab === "channel"
              ? t("form.slackTabChannel", "Channel")
              : t("form.slackTabDirectMessage", "Direct message")}
          </button>
        ))}
      </div>

      {/* Combobox or states */}
      {isLoading ? (
        <div className="flex items-center gap-2 text-muted-foreground">
          <Loader2 className="h-4 w-4 animate-spin" />
          <span>{t("form.slackLoading", "Loading…")}</span>
        </div>
      ) : isError ? (
        <p className="text-destructive text-xs" data-testid="slack-destinations-error">
          {destinationsError instanceof Error && destinationsError.message
            ? destinationsError.message
            : t(
                "form.slackError",
                "Could not connect to Slack workspace — re-install the bot.",
              )}
        </p>
      ) : activeTab === "channel" ? (
        <SlackChannelCombobox
          channels={data?.channels ?? []}
          currentId={currentId}
          onSelect={(ch) => handleSelect("channel", ch.id, ch.name)}
        />
      ) : (
        <SlackUserCombobox
          users={data?.users ?? []}
          currentId={currentId}
          onSelect={(u) => handleSelect("dm", u.id, u.realName || u.name)}
        />
      )}

      <MentionOnCallSwitch settings={settings} onChange={onChange} />

      <CommentIngestionSwitch settings={settings} onChange={onChange} />

      {org && channelUid && (
        <SlackMemberMapping
          org={org}
          integrationUid={channelUid}
          workspaceUsers={data?.users ?? []}
          workspaceUsersLoading={isLoading}
          workspaceUsersError={
            isError
              ? destinationsError instanceof Error && destinationsError.message
                ? destinationsError.message
                : t(
                    "form.slackError",
                    "Could not connect to Slack workspace — re-install the bot.",
                  )
              : undefined
          }
        />
      )}
    </div>
  );
}

// ---- Mention the on-call person ----

interface MentionOnCallSwitchProps {
  settings: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
  /**
   * True on the create page. A brand-new Slack integration defaults to
   * mentioning the on-call person (spec 2026-08-12-03); an existing one whose
   * settings never carried the key keeps the historical "no mentions" behavior,
   * so the switch must not silently appear enabled there.
   */
  isCreate?: boolean;
}

function MentionOnCallSwitch({
  settings,
  onChange,
  isCreate = false,
}: MentionOnCallSwitchProps) {
  const { t } = useTranslation("integrations");

  const stored = settings.mention_on_call;
  const checked = typeof stored === "boolean" ? stored : isCreate;

  return (
    <div className="flex items-start justify-between gap-3 rounded border bg-background p-3">
      <div>
        <Label htmlFor="slack-mention-on-call" className="font-medium">
          {t("form.slackMentionOnCall", "Mention the on-call person in alerts")}
        </Label>
        <p className="text-xs text-muted-foreground">
          {t(
            "form.slackMentionOnCallHelp",
            "New and escalated incident messages start by @-mentioning whoever the escalation policy pages first. Members without a mapped Slack account are named in plain text.",
          )}
        </p>
      </div>
      <Switch
        id="slack-mention-on-call"
        checked={checked}
        onCheckedChange={(value) =>
          onChange({ ...settings, mention_on_call: value })
        }
        data-testid="slack-mention-on-call"
      />
    </div>
  );
}

// ---- Inbound comment ingestion ----

interface CommentIngestionSwitchProps {
  settings: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
}

/**
 * Chooses how inbound Slack thread replies are treated. Off (the default, and
 * the meaning of an absent value) is "explicit": only `/comment` creates an
 * incident comment. On restores the historical capture-every-reply behavior.
 */
function CommentIngestionSwitch({
  settings,
  onChange,
}: CommentIngestionSwitchProps) {
  const { t } = useTranslation("integrations");

  const checked = settings.comment_ingestion === "all";

  return (
    <div className="flex items-start justify-between gap-3 rounded border bg-background p-3">
      <div>
        <Label htmlFor="slack-comment-ingestion" className="font-medium">
          {t(
            "form.slackCommentIngestion",
            "Capture every thread reply as a comment",
          )}
        </Label>
        <p className="text-xs text-muted-foreground">
          {t(
            "form.slackCommentIngestionHelp",
            "Off (recommended): only an explicit /comment becomes an incident comment, so triage chatter stays chatter. On: every human reply in a tracked incident thread is saved to the incident timeline.",
          )}
        </p>
      </div>
      <Switch
        id="slack-comment-ingestion"
        checked={checked}
        onCheckedChange={(value) =>
          onChange({
            ...settings,
            comment_ingestion: value ? "all" : "explicit",
          })
        }
        data-testid="slack-comment-ingestion"
      />
    </div>
  );
}

// ---- Member mapping ----

interface SlackMemberMappingProps {
  org: string;
  integrationUid: string;
  workspaceUsers: SlackUser[];
  /**
   * "slack" offers a workspace-user picker per row. "discord" does not: a bot
   * cannot look a Discord user up by email, so mappings come from members who
   * signed in with Discord (re-sync picks those up). Rendering a picker with
   * no options would be a dead control that looks broken.
   */
  variant?: "slack" | "discord";
  /** True while the workspace user list (destinations query) is loading. */
  workspaceUsersLoading?: boolean;
  /**
   * The destinations query's `err.message` when it failed to load — carries
   * the API's own `title` (e.g. a 409 "channel is not connected"). Undefined
   * when the list loaded fine (or was never fetched, e.g. Discord).
   */
  workspaceUsersError?: string;
}

/**
 * Shows which org members SolidPing can @-mention on this workspace. Purely an
 * identity surface — it never displays a phone number or any other contact
 * value, because identities are "who I am there", not "how to page me".
 */
function SlackMemberMapping({
  org,
  integrationUid,
  workspaceUsers,
  variant = "slack",
  workspaceUsersLoading = false,
  workspaceUsersError,
}: SlackMemberMappingProps) {
  const { t } = useTranslation("integrations");
  const { data, isLoading, isError } = useIntegrationIdentities(
    org,
    integrationUid,
  );
  const queryClient = useQueryClient();
  const sync = useSyncIntegrationIdentities(org, integrationUid);
  const setIdentity = useSetIntegrationIdentity(org, integrationUid);
  const clearIdentity = useDeleteIntegrationIdentity(org, integrationUid);

  const identities = data?.data ?? [];
  const matched = identities.filter((i) => i.status === "matched");
  const unmatched = identities.filter((i) => i.status !== "matched");

  const runSync = () => {
    sync.mutate(undefined, {
      onSuccess: (result) => {
        toast.success(
          t("form.slackMappingSynced", {
            defaultValue:
              "{{matched}} matched, {{notFound}} not found, {{ambiguous}} ambiguous",
            matched: result.matchedCount,
            notFound: result.notFoundCount,
            ambiguous: result.ambiguousCount,
          }),
        );
        // Re-sync is the natural retry when the workspace list failed to
        // load — bring the pickers back without requiring a page reload.
        void queryClient.invalidateQueries({
          queryKey: ["slack-destinations", org, integrationUid],
        });
      },
      onError: () =>
        toast.error(t("form.slackMappingSyncFailed", "Member sync failed")),
    });
  };

  return (
    <div className="rounded border bg-background p-3 space-y-3">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <p className="font-medium">
            {t("form.slackMemberMapping", "Member mapping")}
          </p>
          <p className="text-xs text-muted-foreground" data-testid="member-mapping-help">
            {variant === "discord"
              ? t(
                  "form.discordMemberMappingHelp",
                  "Which SolidPing members we can @-mention in this server. Members who signed in with Discord are matched automatically; re-sync to pick up new ones.",
                )
              : t(
                  "form.slackMemberMappingHelp",
                  "Which SolidPing members we can @-mention on this workspace. Matched automatically by email; override any row manually.",
                )}
          </p>
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={runSync}
          disabled={sync.isPending}
          data-testid="slack-mapping-sync"
        >
          {sync.isPending ? (
            <Loader2 className="mr-2 h-4 w-4 animate-spin" />
          ) : (
            <RefreshCw className="mr-2 h-4 w-4" />
          )}
          {t("form.slackMappingResync", "Re-sync")}
        </Button>
      </div>

      {isLoading ? (
        <div className="flex items-center gap-2 text-muted-foreground">
          <Loader2 className="h-4 w-4 animate-spin" />
          <span>{t("form.slackLoading", "Loading…")}</span>
        </div>
      ) : isError ? (
        <p className="text-destructive text-xs" data-testid="member-mapping-error">
          {t("form.slackMappingError", "Could not load the member mapping.")}
        </p>
      ) : identities.length === 0 ? (
        <p className="text-xs text-muted-foreground">
          {t("form.slackMappingEmpty", "No organization members yet.")}
        </p>
      ) : variant === "discord" && matched.length === 0 ? (
        /* Discord has no look-up-by-email, so an admin CANNOT map anyone from
           here — the panel is picker-less on purpose. Saying only "0 matched"
           implies the admin is the one who has to act, when in fact the member
           is. So the empty state names the affordance that actually exists. */
        <p
          className="text-xs text-muted-foreground"
          data-testid="discord-mapping-nobody-linked"
        >
          {t(
            "form.discordMappingNobodyLinked",
            "Nobody here has linked a Discord account yet, so channel alerts name people without pinging them. Each member connects their own account under Account → Notifications; re-sync afterwards to pick them up.",
          )}
        </p>
      ) : (
        <div className="space-y-3" data-testid="slack-member-mapping">
          <p className="text-xs text-muted-foreground">
            {t("form.slackMappingCounts", {
              defaultValue: "{{matched}} matched · {{unmatched}} not mapped",
              matched: matched.length,
              unmatched: unmatched.length,
            })}
          </p>
          {workspaceUsersError && (
            <p
              className="text-destructive text-xs"
              data-testid="slack-mapping-users-error"
            >
              {t("form.slackMappingUsersError", {
                defaultValue: "Workspace members could not be loaded: {{reason}}",
                reason: workspaceUsersError,
              })}
            </p>
          )}
          <ul className="divide-y rounded border">
            {identities.map((identity) => (
              <li
                key={identity.userUid}
                className="flex flex-col gap-2 p-2 sm:flex-row sm:items-center sm:justify-between"
                data-testid={`slack-mapping-row-${identity.email}`}
              >
                <div className="min-w-0">
                  <p className="truncate text-sm font-medium">
                    {identity.name || identity.email}
                  </p>
                  <p className="truncate text-xs text-muted-foreground">
                    {identity.email}
                  </p>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <IdentityStatusBadge identity={identity} />
                  {/* Discord renders NO picker: Discord has no
                      look-up-by-email endpoint for bots, so there is no list of
                      workspace members to choose from. Unmounted rather than
                      CSS-hidden, so "no picker" is a fact about the DOM that a
                      test can assert, not a styling coincidence. */}
                  {variant !== "discord" && (
                  <div className="w-full sm:w-[220px]">
                    <SlackUserCombobox
                      users={workspaceUsers}
                      currentId={identity.externalId ?? ""}
                      fallbackLabel={identity.displayName}
                      disabled={workspaceUsersLoading || Boolean(workspaceUsersError)}
                      loading={workspaceUsersLoading}
                      onSelect={(u) =>
                        setIdentity.mutate(
                          {
                            userUid: identity.userUid,
                            externalId: u.id,
                            displayName: u.realName || u.name,
                          },
                          {
                            onError: (err) =>
                              toast.error(
                                err instanceof Error
                                  ? err.message
                                  : t(
                                      "form.slackMappingSetFailed",
                                      "Could not save that mapping",
                                    ),
                              ),
                          },
                        )
                      }
                    />
                  </div>
                  )}
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    disabled={!identity.externalId || clearIdentity.isPending}
                    onClick={() => clearIdentity.mutate(identity.userUid)}
                    aria-label={t("form.slackMappingClear", "Clear mapping")}
                    data-testid={`slack-mapping-clear-${identity.email}`}
                  >
                    <Trash2 className="h-4 w-4 text-destructive" />
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}

function IdentityStatusBadge({
  identity,
}: {
  identity: IntegrationIdentity;
}) {
  const { t } = useTranslation("integrations");

  if (identity.status === "matched") {
    return (
      <Badge variant="secondary" data-testid="slack-mapping-status-matched">
        {identity.source === "manual"
          ? t("form.slackMappingManual", "Manual")
          : t("form.slackMappingMatched", "Matched")}
      </Badge>
    );
  }

  if (identity.status === "ambiguous") {
    return (
      <Badge variant="destructive" data-testid="slack-mapping-status-ambiguous">
        {t("form.slackMappingAmbiguous", "Ambiguous")}
      </Badge>
    );
  }

  return (
    <Badge variant="outline" data-testid="slack-mapping-status-notfound">
      {t("form.slackMappingNotFound", "Not found")}
    </Badge>
  );
}

// ---- Channel combobox ----

interface SlackChannelComboboxProps {
  channels: SlackChannel[];
  currentId: string;
  onSelect: (ch: SlackChannel) => void;
}

function SlackChannelCombobox({ channels, currentId, onSelect }: SlackChannelComboboxProps) {
  const { t } = useTranslation("integrations");
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (open) {
      setTimeout(() => searchRef.current?.focus(), 0);
    }
  }, [open]);

  const filtered = channels.filter((ch) =>
    ch.name.toLowerCase().includes(search.toLowerCase()),
  );

  const selected = channels.find((ch) => ch.id === currentId);
  const label = selected ? `#${selected.name}` : t("form.pickChannel", "Pick a channel…");

  if (channels.length === 0) {
    return (
      <p className="text-xs text-muted-foreground">
        {t("form.slackInviteBotFirst", "Invite the bot to a channel first with")}{" "}
        <code className="font-mono">/invite @solidping</code>.
      </p>
    );
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          variant="outline"
          role="combobox"
          aria-expanded={open}
          className="w-full justify-between font-normal text-sm"
          data-testid="slack-channel-combobox"
        >
          <span className={cn(!selected && "text-muted-foreground")}>{label}</span>
          <ChevronsUpDown className="ml-2 h-4 w-4 shrink-0 opacity-50" />
        </Button>
      </PopoverTrigger>
      <PopoverContent className="p-0 w-[280px]" align="start">
        <div className="flex items-center border-b px-3 py-2">
          <Search className="mr-2 h-4 w-4 shrink-0 opacity-50" />
          <input
            ref={searchRef}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder={t("form.searchChannelsPlaceholder", "Search channels…")}
            className="flex h-8 w-full bg-transparent text-sm outline-none placeholder:text-muted-foreground"
            data-testid="slack-channel-search"
          />
        </div>
        <div className="max-h-56 overflow-y-auto p-1">
          {filtered.length === 0 ? (
            <div className="px-3 py-2 text-sm text-muted-foreground">{t("form.noChannelsFound", "No channels found")}</div>
          ) : (
            filtered.map((ch) => (
              <button
                key={ch.id}
                type="button"
                role="option"
                aria-selected={ch.id === currentId}
                className={cn(
                  "flex w-full items-start gap-2 rounded-sm px-2 py-1.5 text-left text-sm hover:bg-accent cursor-pointer",
                  ch.id === currentId && "bg-accent",
                )}
                onClick={() => {
                  onSelect(ch);
                  setOpen(false);
                  setSearch("");
                }}
                data-testid={`slack-channel-option-${ch.id}`}
              >
                <Check
                  className={cn(
                    "mt-0.5 h-4 w-4 shrink-0",
                    ch.id === currentId ? "opacity-100" : "opacity-0",
                  )}
                />
                <div>
                  <div className="font-medium">#{ch.name}</div>
                  {ch.isPrivate && (
                    <div className="text-xs text-muted-foreground">
                      {t("form.slackChannelPrivate", "Private")}
                    </div>
                  )}
                  {!ch.isMember && (
                    <div className="text-xs text-amber-600">
                      {t(
                        "form.slackBotNotInChannel",
                        "Bot not in channel — run /invite @solidping first",
                      )}
                    </div>
                  )}
                </div>
              </button>
            ))
          )}
        </div>
      </PopoverContent>
    </Popover>
  );
}

// ---- User (DM) combobox ----

interface SlackUserComboboxProps {
  users: SlackUser[];
  currentId: string;
  onSelect: (u: SlackUser) => void;
  /**
   * Name to fall back to when `currentId` is set but not found in `users`
   * (workspace list unavailable, or the person left / isn't returned by
   * `users.list`). Shown as a real selection, not muted — the mapping still
   * holds, we just can't re-resolve it against the live list.
   */
  fallbackLabel?: string;
  /** Disables the trigger — the workspace user list is loading or failed. */
  disabled?: boolean;
  /** Shows a spinner instead of the chevron while the list is loading. */
  loading?: boolean;
}

function SlackUserCombobox({
  users,
  currentId,
  onSelect,
  fallbackLabel,
  disabled = false,
  loading = false,
}: SlackUserComboboxProps) {
  const { t } = useTranslation("integrations");
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (open) {
      setTimeout(() => searchRef.current?.focus(), 0);
    }
  }, [open]);

  const filtered = users.filter(
    (u) =>
      (u.realName || u.name).toLowerCase().includes(search.toLowerCase()) ||
      u.name.toLowerCase().includes(search.toLowerCase()),
  );

  const selected = users.find((u) => u.id === currentId);
  const hasFallback = Boolean(currentId) && Boolean(fallbackLabel);
  const label = selected
    ? `@${selected.realName || selected.name}`
    : hasFallback
      ? `@${fallbackLabel}`
      : t("form.pickPerson", "Pick a person…");
  const isMuted = !selected && !hasFallback;
  // Only claim "not in the workspace list" once the list has actually loaded
  // successfully — during loading/error we don't know that yet, and the
  // error banner above already explains the situation.
  const showNotInWorkspaceHint = !disabled && hasFallback && !selected;

  return (
    <div className="space-y-1">
      <Popover open={open} onOpenChange={(next) => !disabled && setOpen(next)}>
        <PopoverTrigger asChild>
          <Button
            variant="outline"
            role="combobox"
            aria-expanded={open}
            disabled={disabled}
            className="w-full justify-between font-normal text-sm"
            data-testid="slack-user-combobox"
          >
            <span className={cn(isMuted && "text-muted-foreground")}>{label}</span>
            {loading ? (
              <Loader2 className="ml-2 h-4 w-4 shrink-0 animate-spin" />
            ) : (
              <ChevronsUpDown className="ml-2 h-4 w-4 shrink-0 opacity-50" />
            )}
          </Button>
        </PopoverTrigger>
        <PopoverContent className="p-0 w-[280px]" align="start">
          <div className="flex items-center border-b px-3 py-2">
            <Search className="mr-2 h-4 w-4 shrink-0 opacity-50" />
            <input
              ref={searchRef}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t("form.searchPeoplePlaceholder", "Search people…")}
              className="flex h-8 w-full bg-transparent text-sm outline-none placeholder:text-muted-foreground"
              data-testid="slack-user-search"
            />
          </div>
          <div className="max-h-56 overflow-y-auto p-1">
            {filtered.length === 0 ? (
              <div className="px-3 py-2 text-sm text-muted-foreground">{t("form.noPeopleFound", "No people found")}</div>
            ) : (
              filtered.map((u) => (
                <button
                  key={u.id}
                  type="button"
                  role="option"
                  aria-selected={u.id === currentId}
                  className={cn(
                    "flex w-full items-start gap-2 rounded-sm px-2 py-1.5 text-left text-sm hover:bg-accent cursor-pointer",
                    u.id === currentId && "bg-accent",
                  )}
                  onClick={() => {
                    onSelect(u);
                    setOpen(false);
                    setSearch("");
                  }}
                  data-testid={`slack-user-option-${u.id}`}
                >
                  <Check
                    className={cn(
                      "mt-0.5 h-4 w-4 shrink-0",
                      u.id === currentId ? "opacity-100" : "opacity-0",
                    )}
                  />
                  <div className="font-medium">@{u.realName || u.name}</div>
                </button>
              ))
            )}
          </div>
        </PopoverContent>
      </Popover>
      {showNotInWorkspaceHint && (
        <p
          className="text-xs text-muted-foreground"
          data-testid="slack-mapping-not-in-workspace"
        >
          {t(
            "form.slackMappingNotInWorkspaceList",
            "Not in the workspace member list",
          )}
        </p>
      )}
    </div>
  );
}

function ChatWebhookHint({ url, org }: { url: string; org?: string }) {
  const { t } = useTranslation("integrations");
  const params = useParams({ strict: false }) as { org?: string };
  const orgSlug = org ?? params.org;
  const match = detectChatWebhookUrl(url);
  if (!match) return null;

  return (
    <Alert variant="destructive" data-testid="webhook-native-integration-hint">
      <AlertTitle>
        {t("form.nativeHint.title", "This is a {{label}} webhook URL", { label: match.label })}
      </AlertTitle>
      <AlertDescription>
        {t(
          "form.nativeHint.body",
          "A generic webhook cannot deliver to this endpoint: it rejects the SolidPing payload. Use the {{label}} integration instead.",
          { label: match.label },
        )}{" "}
        {orgSlug && (
          <Link
            className="underline"
            data-testid="webhook-native-integration-link"
            to="/orgs/$org/integrations/new"
            params={{ org: orgSlug }}
            search={{ type: match.native, url }}
          >
            {t("form.nativeHint.link", "Open the {{label}} form", { label: match.label })}
          </Link>
        )}
      </AlertDescription>
    </Alert>
  );
}

function UrlPanel({
  label,
  value,
  onChange,
  placeholder = "https://",
}: {
  label: string;
  value: string;
  onChange: (v: string) => void;
  placeholder?: string;
}) {
  return (
    <div className="space-y-2">
      <Label htmlFor="ch-url">{label}</Label>
      <Input
        id="ch-url"
        data-secret-input
        data-testid="ch-url"
        type="url"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder}
      />
    </div>
  );
}

function SecretPanel({
  id,
  label,
  value,
  onChange,
  testId,
  multiline,
  stored,
  storedLabel,
}: {
  id: string;
  label: string;
  value: string;
  onChange: (v: string) => void;
  testId?: string;
  /** A textarea (a PEM key) instead of a single-line password input. */
  multiline?: boolean;
  /** A value is sealed on the server: show a pill, leave blank to keep it. */
  stored?: boolean;
  storedLabel?: string;
}) {
  return (
    <div className="space-y-2">
      <div className="flex items-center gap-2">
        <Label htmlFor={id}>{label}</Label>
        {stored && (
          <Badge variant="secondary" data-testid={`${testId ?? id}-stored`}>
            {storedLabel}
          </Badge>
        )}
      </div>
      {multiline ? (
        <Textarea
          id={id}
          data-testid={testId ?? id}
          data-secret-input
          rows={4}
          className="font-mono text-xs"
          value={value}
          placeholder={stored ? "••••••••" : "-----BEGIN PRIVATE KEY-----"}
          onChange={(e) => onChange(e.target.value)}
        />
      ) : (
        <Input
          id={id}
          data-testid={testId ?? id}
          type="password"
          autoComplete="new-password"
          value={value}
          onChange={(e) => onChange(e.target.value)}
        />
      )}
    </div>
  );
}

// A2APanel configures an AI agent reached over A2A (spec 2026-10-18-02): the
// Agent Card URL, how SolidPing authenticates, and free-text instructions
// added to every message. Its Test button resolves the card from the current,
// possibly unsaved, values and shows the agent SolidPing would talk to.
const TELEGRAM_CHAT_TYPE_KEYS: Record<TelegramChat["type"], string> = {
  private: "form.telegramChatTypePrivate",
  group: "form.telegramChatTypeGroup",
  supergroup: "form.telegramChatTypeSupergroup",
  channel: "form.telegramChatTypeChannel",
};

// TelegramFindChat lists the chats the bot recently heard from, so the chat ID
// does not have to be found by hand. It works before the first save.
function TelegramFindChat({
  settings,
  onPick,
  org,
  channelUid,
  privateKeys,
}: {
  settings: Record<string, unknown>;
  onPick: (chatId: string) => void;
  org?: string;
  channelUid?: string;
  privateKeys?: string[];
}) {
  const { t } = useTranslation("integrations");
  // The create page does not pass org down; read it from the route then.
  const routeOrg = (useParams({ strict: false }) as { org?: string }).org;
  const find = useFindTelegramChats(org ?? routeOrg ?? "");
  const token = ((settings.bot_token as string) || "").trim();
  const hasStoredToken = Boolean(channelUid && privateKeys?.includes("bot_token"));
  // A result belongs to the token it was found with: hidden once it changes.
  const [found, setFound] = useState<{
    token: string;
    result: TelegramChatsResult;
  } | null>(null);
  const result = found?.token === token ? found.result : null;

  function handleFind() {
    find.mutate(
      { settings: { bot_token: token }, integrationUid: channelUid },
      {
        onSuccess: (res) => setFound({ token, result: res }),
        onError: (err) =>
          setFound({
            token,
            result: {
              success: false,
              error: err instanceof Error ? err.message : String(err),
            },
          }),
      },
    );
  }

  return (
    <div className="space-y-2">
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={(!token && !hasStoredToken) || find.isPending}
        onClick={handleFind}
        data-testid="telegram-find-chat"
      >
        {find.isPending ? (
          <Loader2 className="mr-1 h-4 w-4 animate-spin" />
        ) : (
          <Search className="mr-1 h-4 w-4" />
        )}
        {t("form.telegramFindChat", "Find my chat")}
      </Button>

      {result && !result.success && (
        <Alert variant="destructive" data-testid="telegram-find-chat-error">
          <AlertTriangle />
          <AlertDescription className="break-words">
            {integrationErrorMessage(result.code, t) ?? result.error}
          </AlertDescription>
        </Alert>
      )}

      {result?.success && !result.chats?.length && (
        <Alert data-testid="telegram-find-chat-empty">
          <Info />
          <AlertDescription>
            <p>
              {t(
                "form.telegramFindChatEmpty",
                "No chat found yet. Open the bot and send /start, or add it to the group or channel and post a message there, then try again.",
              )}
            </p>
            {result.botUsername && (
              <a
                href={`https://t.me/${result.botUsername}`}
                target="_blank"
                rel="noreferrer"
                className="text-primary underline"
                data-testid="telegram-open-bot"
              >
                {t("form.telegramFindChatOpenBot", "Open @{{username}}", {
                  username: result.botUsername,
                })}
              </a>
            )}
          </AlertDescription>
        </Alert>
      )}

      {result?.success && Boolean(result.chats?.length) && (
        <ul className="space-y-1" data-testid="telegram-chat-list">
          {result.chats?.map((chat) => (
            <li key={chat.id}>
              <Button
                type="button"
                variant="outline"
                className="h-auto w-full flex-wrap justify-start gap-x-2 py-2 text-left whitespace-normal"
                onClick={() => onPick(chat.id)}
                data-testid="telegram-chat-option"
              >
                <span className="font-medium break-all">{chat.title}</span>
                <span className="text-xs text-muted-foreground">
                  {TELEGRAM_CHAT_TYPE_KEYS[chat.type]
                    ? t(TELEGRAM_CHAT_TYPE_KEYS[chat.type])
                    : chat.type}
                </span>
                <span className="font-mono text-xs text-muted-foreground">
                  {chat.id}
                </span>
              </Button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function A2APanel({
  settings,
  update,
  org,
  channelUid,
}: {
  settings: Record<string, unknown>;
  update: (key: string, value: unknown) => void;
  org?: string;
  channelUid?: string;
}) {
  const { t } = useTranslation("integrations");
  // The create page does not pass org down; read it from the route then.
  const routeOrg = (useParams({ strict: false }) as { org?: string }).org;
  const resolve = useResolveA2ACard(org ?? routeOrg ?? "");
  const [result, setResult] = useState<A2ACardResult | null>(null);
  const auth = (settings.auth as string) || "none";

  function handleTest() {
    resolve.mutate(
      { settings, integrationUid: channelUid },
      {
        onSuccess: (res) => setResult(res),
        onError: (err) =>
          setResult({
            success: false,
            error: err instanceof Error ? err.message : String(err),
          }),
      },
    );
  }

  return (
    <div className="space-y-3" data-testid="a2a-panel">
      <div className="space-y-2">
        <Label htmlFor="ch-a2a-card-url">
          {t("a2a.cardUrl", "Agent Card URL")}
        </Label>
        <Input
          id="ch-a2a-card-url"
          data-testid="a2a-card-url"
          type="url"
          placeholder="https://agent.acme.com"
          value={(settings.agent_card_url as string) || ""}
          onChange={(e) => update("agent_card_url", e.target.value)}
        />
        <p className="text-xs text-muted-foreground">
          {t(
            "a2a.cardUrlHint",
            "The full Agent Card URL, or the agent's origin: /.well-known/agent-card.json is then added.",
          )}
        </p>
      </div>

      <div className="space-y-2">
        <Label htmlFor="ch-a2a-auth">{t("a2a.auth", "Authentication")}</Label>
        <Select value={auth} onValueChange={(v) => update("auth", v)}>
          <SelectTrigger id="ch-a2a-auth" data-testid="a2a-auth">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="none" data-testid="a2a-auth-none">
              {t("a2a.authNone", "None")}
            </SelectItem>
            <SelectItem value="bearer" data-testid="a2a-auth-bearer">
              {t("a2a.authBearer", "Bearer token")}
            </SelectItem>
            <SelectItem value="api_key" data-testid="a2a-auth-api-key">
              {t("a2a.authApiKey", "API key header")}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>

      {auth === "bearer" && (
        <SecretPanel
          id="ch-a2a-token"
          testId="a2a-token"
          label={t("a2a.token", "Bearer token")}
          value={(settings.token as string) || ""}
          onChange={(v) => update("token", v)}
        />
      )}

      {auth === "api_key" && (
        <>
          <div className="space-y-2">
            <Label htmlFor="ch-a2a-api-key-header">
              {t("a2a.apiKeyHeader", "Header name")}
            </Label>
            {/* eslint-disable-next-line secret-local/require-secret-input -- the header name the key is sent in, not the key */}
            <Input
              id="ch-a2a-api-key-header"
              data-testid="a2a-api-key-header"
              placeholder="X-Api-Key"
              value={(settings.api_key_header as string) || ""}
              onChange={(e) => update("api_key_header", e.target.value)}
            />
          </div>
          <SecretPanel
            id="ch-a2a-api-key-value"
            testId="a2a-api-key-value"
            label={t("a2a.apiKeyValue", "API key")}
            value={(settings.api_key_value as string) || ""}
            onChange={(v) => update("api_key_value", v)}
          />
        </>
      )}

      <div className="space-y-2">
        <Label htmlFor="ch-a2a-instructions">
          {t("a2a.instructions", "Instructions (optional)")}
        </Label>
        <Textarea
          id="ch-a2a-instructions"
          data-testid="a2a-instructions"
          rows={3}
          placeholder={t(
            "a2a.instructionsPlaceholder",
            "Investigate and report your findings, do not restart anything",
          )}
          value={(settings.instructions as string) || ""}
          onChange={(e) => update("instructions", e.target.value)}
        />
        <p className="text-xs text-muted-foreground">
          {t(
            "a2a.instructionsHint",
            "Added to every message. The agent can investigate with SolidPing's MCP tools: give it an MCP token.",
          )}
        </p>
      </div>

      <div
        className="space-y-2 rounded border p-3"
        data-testid="a2a-test-section"
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <Label className="font-medium">
              {t("a2a.testTitle", "Test the agent")}
            </Label>
            <p className="text-xs text-muted-foreground">
              {t(
                "a2a.testHelp",
                "Fetch the Agent Card with the values above. Nothing is sent to the agent.",
              )}
            </p>
          </div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={resolve.isPending || !settings.agent_card_url}
            onClick={handleTest}
            data-testid="a2a-test"
          >
            {resolve.isPending ? (
              <Loader2 className="mr-1 h-4 w-4 animate-spin" />
            ) : (
              <Send className="mr-1 h-4 w-4" />
            )}
            {t("a2a.testButton", "Test")}
          </Button>
        </div>
        {result && !result.success && (
          <Badge variant="destructive" data-testid="a2a-test-error">
            {result.error || t("a2a.testFailed", "Failed")}
          </Badge>
        )}
        {result?.success && result.agent && (
          <div className="space-y-1 text-sm" data-testid="a2a-test-result">
            <div>
              <span className="font-medium" data-testid="a2a-agent-name">
                {result.agent.name}
              </span>{" "}
              <Badge variant="success" data-testid="a2a-agent-version">
                {t("a2a.protocolVersion", "A2A {{version}}", {
                  version: result.agent.protocolVersion,
                })}
              </Badge>
            </div>
            {result.agent.description && (
              <p className="text-xs text-muted-foreground">
                {result.agent.description}
              </p>
            )}
            {result.agent.skills.length > 0 ? (
              <ul className="list-inside list-disc text-xs" data-testid="a2a-agent-skills">
                {result.agent.skills.map((skill) => (
                  <li key={skill.id} data-testid="a2a-agent-skill">
                    <span className="font-medium">{skill.name}</span>
                    {skill.description ? `: ${skill.description}` : ""}
                  </li>
                ))}
              </ul>
            ) : (
              <p className="text-xs text-muted-foreground">
                {t("a2a.noSkills", "The card lists no skills.")}
              </p>
            )}
          </div>
        )}
      </div>
      {channelUid && (org ?? routeOrg) && (
        <AgentTokensSection
          org={(org ?? routeOrg) as string}
          integrationUid={channelUid}
        />
      )}
    </div>
  );
}

/** E.164 phone-number check (leading +, non-zero first digit, 7–15 digits). */
function isE164(value: string): boolean {
  return /^\+[1-9]\d{6,14}$/.test(value.trim());
}

function TwilioPanel({
  settings,
  update,
}: {
  settings: Record<string, unknown>;
  update: (key: string, value: unknown) => void;
}) {
  const { t } = useTranslation("integrations");
  const toNumbers = (settings.to_numbers as string[] | undefined) ?? [];

  return (
    <div className="space-y-3" data-testid="twilio-panel">
      <div className="space-y-2">
        <Label htmlFor="ch-twilio-sid">
          {t("form.twilioAccountSid", "Account SID")}
        </Label>
        <Input
          id="ch-twilio-sid"
          data-testid="twilio-account-sid"
          placeholder="AC…"
          value={(settings.account_sid as string) || ""}
          onChange={(e) => update("account_sid", e.target.value)}
        />
      </div>

      <SecretPanel
        id="ch-twilio-token"
        label={t("form.twilioAuthToken", "Auth token")}
        value={(settings.auth_token as string) || ""}
        onChange={(v) => update("auth_token", v)}
      />

      <div className="space-y-2">
        <Label htmlFor="ch-twilio-region">
          {t("form.twilioRegion", "Region (optional)")}
        </Label>
        <Input
          id="ch-twilio-region"
          data-testid="twilio-region"
          list="ch-twilio-region-options"
          placeholder="us1"
          value={(settings.region as string) || ""}
          onChange={(e) => update("region", e.target.value.trim().toLowerCase())}
        />
        {/* Suggestions only — any well-formed region token (e.g. "br2") is
            accepted, not just these three. The backend validates by format,
            not an allowlist. */}
        <datalist id="ch-twilio-region-options">
          <option value="us1">{t("form.twilioRegionUs1")}</option>
          <option value="ie1">{t("form.twilioRegionIe1")}</option>
          <option value="au1">{t("form.twilioRegionAu1")}</option>
        </datalist>
        <p className="text-xs text-muted-foreground">
          {t(
            "form.twilioRegionHint",
            "Leave empty for US1 (default). Credentials are region-scoped — an ie1 account's SID and auth token only work against ie1, and won't verify here if pasted from a different region's account.",
          )}
        </p>
      </div>

      <p className="text-xs text-muted-foreground">
        {t(
          "form.twilioSenderHint",
          "Provide exactly one sender: a from-number or a Messaging Service SID.",
        )}
      </p>

      <div className="space-y-2">
        <Label htmlFor="ch-twilio-from">
          {t("form.twilioFromNumber", "From number (E.164)")}
        </Label>
        <Input
          id="ch-twilio-from"
          data-testid="twilio-from-number"
          placeholder="+15551234567"
          value={(settings.from_number as string) || ""}
          onChange={(e) => update("from_number", e.target.value)}
        />
      </div>

      <div className="space-y-2">
        <Label htmlFor="ch-twilio-mss">
          {t("form.twilioMessagingServiceSid", "Messaging Service SID")}
        </Label>
        <Input
          id="ch-twilio-mss"
          data-testid="ch-twilio-mss"
          placeholder="MG…"
          value={(settings.messaging_service_sid as string) || ""}
          onChange={(e) => update("messaging_service_sid", e.target.value)}
        />
      </div>

      <div className="space-y-2">
        <Label htmlFor="ch-twilio-voice-from">
          {t("form.twilioVoiceFrom", "Voice from-number (optional)")}
        </Label>
        <Input
          id="ch-twilio-voice-from"
          data-testid="ch-twilio-voice-from"
          placeholder="+15551234567"
          value={(settings.voice_from_number as string) || ""}
          onChange={(e) => update("voice_from_number", e.target.value)}
        />
        <p className="text-xs text-muted-foreground">
          {t("form.twilioVoiceHint", "Leave empty to disable voice calls.")}
        </p>
      </div>

      <div className="space-y-2">
        <Label htmlFor="ch-twilio-to">
          {t("form.twilioToNumbers", "Shared recipient numbers (optional)")}
        </Label>
        <TokenChipsInput
          id="ch-twilio-to"
          data-testid="twilio-to-numbers"
          value={toNumbers}
          onChange={(next) => update("to_numbers", next)}
          validate={isE164}
          normalize={(v) => v.trim()}
          placeholder="+15551234567"
          invalidTitle={t("form.twilioInvalidNumber", "Not a valid E.164 number")}
          getRemoveLabel={(n) => t("form.twilioRemoveNumber", "Remove {{n}}", { n })}
        />
        <p className="text-xs text-muted-foreground">
          {t(
            "form.twilioToHint",
            "Direct-channel sends (per-check broadcast, test) text these numbers.",
          )}
        </p>
      </div>
    </div>
  );
}

// SMSFactorPanel configures SMS Factor (a French SMS provider): an API token
// (write-only, never echoed back by the API), an optional alphanumeric sender
// name registered at SMS Factor, and the shared recipient numbers. SMS only,
// SMS Factor has no voice calls.
function SMSFactorPanel({
  settings,
  update,
}: {
  settings: Record<string, unknown>;
  update: (key: string, value: unknown) => void;
}) {
  const { t } = useTranslation("integrations");
  const toNumbers = (settings.to_numbers as string[] | undefined) ?? [];

  return (
    <div className="space-y-3" data-testid="smsfactor-panel">
      <SecretPanel
        id="ch-smsfactor-token"
        testId="smsfactor-token"
        label={t("form.smsfactorToken", "API token")}
        value={(settings.token as string) || ""}
        onChange={(v) => update("token", v)}
      />

      <div className="space-y-2">
        <Label htmlFor="ch-smsfactor-sender">
          {t("form.smsfactorSender", "Sender name (optional)")}
        </Label>
        <Input
          id="ch-smsfactor-sender"
          data-testid="smsfactor-sender"
          placeholder="SolidPing"
          maxLength={11}
          value={(settings.sender as string) || ""}
          onChange={(e) => update("sender", e.target.value)}
        />
        <p className="text-xs text-muted-foreground">
          {t(
            "form.smsfactorSenderHint",
            "Up to 11 letters, digits or spaces, registered at SMS Factor. Leave empty to use the account's default sender.",
          )}
        </p>
      </div>

      <div className="space-y-2">
        <Label htmlFor="ch-smsfactor-to">
          {t("form.smsfactorToNumbers", "Shared recipient numbers (optional)")}
        </Label>
        <TokenChipsInput
          id="ch-smsfactor-to"
          data-testid="smsfactor-to-numbers"
          value={toNumbers}
          onChange={(next) => update("to_numbers", next)}
          validate={isE164}
          normalize={(v) => v.trim()}
          placeholder="+33612345678"
          invalidTitle={t("form.smsfactorInvalidNumber", "Not a valid E.164 number")}
          getRemoveLabel={(n) => t("form.smsfactorRemoveNumber", "Remove {{n}}", { n })}
        />
        <p className="text-xs text-muted-foreground">
          {t(
            "form.smsfactorToHint",
            "Direct-channel sends (per-check broadcast, test) text these numbers.",
          )}
        </p>
      </div>
    </div>
  );
}

// ---- Microsoft Teams bot setup panel ----

interface MSTeamsBotPanelProps {
  settings: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
  org?: string;
  channelUid?: string;
}

/**
 * Setup surface for the two-way Microsoft Teams bot (`msteams-bot`).
 *
 * Three things the Slack panel does not have to do, because Bot Framework has
 * no OAuth install and no Socket Mode:
 *  1. it states the public-HTTPS-endpoint requirement up front (a firewalled
 *     self-hosted instance simply cannot use the bot);
 *  2. it offers the generated app package instead of an "Install" redirect;
 *  3. it issues a one-time LINK CODE rather than asking for a tenant id.
 *
 * Point 3 is a security property, not a convenience: a tenant id is a
 * semi-public identifier, so a free-text field would let any org assert
 * ownership of any Microsoft 365 tenant. The tenant is written server-side
 * only, from a signature-verified Bot Framework activity that quotes this
 * code back.
 */
function MSTeamsBotPanel({ settings, onChange, org, channelUid }: MSTeamsBotPanelProps) {
  const { t } = useTranslation("integrations");

  const isEditMode = Boolean(org && channelUid);
  const tenantId = (settings.tenant_id as string) || "";
  const uninstalledAt = (settings.uninstalled_at as string) || "";
  const isLinked = tenantId.length > 0;

  const { data: status } = useMSTeamsBotStatus(org ?? "", isEditMode);
  const { data, isLoading, isError } = useMSTeamsBotDestinations(
    org ?? "",
    channelUid ?? "",
    isEditMode && isLinked,
  );

  const startLink = useStartMSTeamsLink(org ?? "");
  const [linkCode, setLinkCode] = useState<string | null>(null);

  const destinations = data?.destinations ?? [];
  const currentId = (settings.channel_id as string) || "";

  function selectDestination(dest: MSTeamsDestination) {
    onChange({
      ...settings,
      channel_id: dest.id,
      channel_name: dest.name,
      // Keep team_id in step with the selected channel — Teams channels are
      // per-team, so a stale team_id would misattribute the destination.
      team_id: dest.team_id ?? "",
      display_name: dest.name,
    });
  }

  async function handleConnect() {
    if (!org) return;
    try {
      const pending = await startLink.mutateAsync(channelUid);
      setLinkCode(pending.code);
    } catch {
      toast.error(
        t("form.msteamsBotLinkFailed", "Could not create a link code"),
      );
    }
  }

  async function handleDownload() {
    if (!org) return;
    try {
      await downloadMSTeamsManifest(org);
    } catch {
      toast.error(
        t("form.msteamsBotDownloadFailed", "Could not download the Teams app package"),
      );
    }
  }

  if (!isEditMode) {
    return (
      <div className="rounded border bg-muted/30 p-3 text-sm">
        <p>
          {t(
            "form.msteamsBotCreateHint",
            "Create the integration first, then install the Teams app package and run the link command shown here to connect your Microsoft 365 tenant.",
          )}
        </p>
      </div>
    );
  }

  return (
    <div className="space-y-4" data-testid="msteams-bot-panel">
      {status && !status.enabled && (
        <Alert variant="destructive" data-testid="msteams-bot-disabled">
          <AlertTriangle />
          <AlertTitle>
            {t("form.msteamsBotDisabledTitle", "The Teams bot is disabled on this server")}
          </AlertTitle>
          <AlertDescription>
            {t(
              "form.msteamsBotDisabledBody",
              "Enable it in the server settings. Microsoft must be able to reach this instance over public HTTPS — a firewalled deployment cannot use the Teams bot.",
            )}
          </AlertDescription>
        </Alert>
      )}

      {/* Connection status — which tenant this integration is bound to. */}
      {uninstalledAt || data?.uninstalled ? (
        <Alert variant="warning" data-testid="msteams-bot-uninstalled">
          <AlertTriangle />
          <AlertTitle>
            {t("form.msteamsBotUninstalledTitle", "The Teams app was removed")}
          </AlertTitle>
          <AlertDescription>
            {t(
              "form.msteamsBotUninstalled",
              "The Teams app was removed from this tenant. Reinstall it to resume notifications.",
            )}
          </AlertDescription>
        </Alert>
      ) : isLinked ? (
        <Alert variant="success" data-testid="msteams-bot-connected">
          <CheckCircle2 />
          <AlertTitle>{t("form.msteamsBotConnected", "Connected")}</AlertTitle>
          <AlertDescription>
            <span className="block">
              {t("form.msteamsBotTenantLabel", "Microsoft 365 tenant")}:{" "}
              <code className="break-all">{tenantId}</code>
            </span>
          </AlertDescription>
        </Alert>
      ) : (
        <Alert data-testid="msteams-bot-not-connected">
          <Info />
          <AlertTitle>
            {t("form.msteamsBotNotConnectedTitle", "Not connected to Microsoft Teams")}
          </AlertTitle>
          <AlertDescription>
            {t(
              "form.msteamsBotNotConnectedBody",
              "Install the Teams app package, then run the link command below in any channel the bot was added to.",
            )}
          </AlertDescription>
        </Alert>
      )}

      {status?.messagingEndpoint && (
        <div className="space-y-1 text-xs text-muted-foreground">
          <p>
            {t(
              "form.msteamsBotEndpointHint",
              "Microsoft must be able to reach this messaging endpoint over public HTTPS:",
            )}
          </p>
          <code
            className="block break-all rounded bg-muted px-2 py-1"
            data-testid="msteams-bot-endpoint"
          >
            {status.messagingEndpoint}
          </code>
        </div>
      )}

      {/* Step 1 — app package */}
      <div className="space-y-2">
        <Button
          type="button"
          variant="outline"
          onClick={() => void handleDownload()}
          data-testid="msteams-bot-manifest"
        >
          <Download className="mr-2 h-4 w-4" aria-hidden="true" />
          {t("form.msteamsBotDownloadApp", "Download Teams app package")}
        </Button>
        <p className="text-xs text-muted-foreground">
          {t(
            "form.msteamsBotSideloadHint",
            "In Teams, open Apps → Manage your apps → Upload a custom app, pick this zip, then add SolidPing to a team. The channel you add it to becomes a notification destination.",
          )}
        </p>
      </div>

      {/* Step 2 — link code */}
      {!isLinked && (
        <div className="space-y-2">
          <Button
            type="button"
            onClick={() => void handleConnect()}
            disabled={startLink.isPending}
            data-testid="msteams-bot-connect"
          >
            {startLink.isPending && (
              <Loader2 className="mr-2 h-4 w-4 animate-spin" aria-hidden="true" />
            )}
            {t("form.msteamsBotConnectButton", "Connect Microsoft Teams")}
          </Button>

          {linkCode && (
            <div className="space-y-2 rounded border bg-muted/30 p-3">
              <p className="text-xs text-muted-foreground">
                {t(
                  "form.msteamsBotLinkCodeHint",
                  "In a Teams channel where SolidPing was added, send this message. The code can be used once and expires in 30 minutes.",
                )}
              </p>
              <SecretText
                className="block break-all rounded bg-background px-2 py-1 text-sm"
                data-testid="msteams-bot-link-code"
              >
                @SolidPing link {linkCode}
              </SecretText>
            </div>
          )}
        </div>
      )}

      {/* Step 3 — destination picker */}
      <div className="space-y-2">
        <Label>{t("form.msteamsBotDestination", "Notification channel")}</Label>

        {!isLinked ? (
          <p className="text-xs text-muted-foreground">
            {t(
              "form.msteamsBotLinkFirst",
              "Connect a Microsoft 365 tenant first — channels appear here once the bot is added to them.",
            )}
          </p>
        ) : isLoading ? (
          <div className="flex items-center gap-2 text-muted-foreground">
            <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
            <span>{t("form.msteamsBotLoading", "Loading…")}</span>
          </div>
        ) : isError ? (
          <p className="text-xs text-destructive">
            {t("form.msteamsBotError", "Could not load Teams channels.")}
          </p>
        ) : destinations.length === 0 ? (
          <p className="text-xs text-muted-foreground" data-testid="msteams-bot-empty">
            {t(
              "form.msteamsBotNoDestinations",
              "No Teams channels yet. Add SolidPing to a channel in Teams and it will appear here.",
            )}
          </p>
        ) : (
          <ul className="space-y-1" data-testid="msteams-bot-destinations">
            {destinations.map((dest) => (
              <li key={dest.id}>
                <button
                  type="button"
                  onClick={() => selectDestination(dest)}
                  className={cn(
                    "flex w-full items-center justify-between gap-2 rounded border p-2 text-left text-sm hover:bg-accent",
                    dest.id === currentId && "border-primary bg-accent",
                  )}
                  data-testid={`msteams-bot-destination-${dest.id}`}
                >
                  <span className="min-w-0">
                    <span className="block truncate font-medium">{dest.name || dest.id}</span>
                    {dest.team_name && (
                      <span className="block truncate text-xs text-muted-foreground">
                        {dest.team_name}
                      </span>
                    )}
                  </span>
                  {dest.id === currentId && (
                    <Check className="h-4 w-4 shrink-0" aria-hidden="true" />
                  )}
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}

/**
 * "Direct messages need a reinstall" (spec 2026-08-22-02).
 *
 * SolidPing now asks for the `im:history` scope so a DM to the bot lands in the
 * support inbox. Slack DOES NOT GRANT NEW SCOPES TO EXISTING INSTALLS: a
 * workspace connected before that scope was requested keeps its old grant, and
 * Slack simply never delivers `message.im` to us. From the inbox that is
 * indistinguishable from nobody writing in — which is why the state is surfaced
 * here, in the product, instead of leaving an operator to discover it from a
 * silence.
 *
 * Reinstalling is the whole fix, and it reuses the existing install flow with
 * this channel's uid so the callback updates the row rather than creating a
 * second one.
 */
function SlackDmCaptureNotice({
  settings,
  org,
  channelUid,
}: {
  settings: Record<string, unknown>;
  org?: string;
  channelUid?: string;
}) {
  const { t } = useTranslation("integrations");

  const scopes = Array.isArray(settings.scopes) ? (settings.scopes as string[]) : [];
  if (scopes.includes("im:history")) {
    return null;
  }

  return (
    <Alert data-testid="slack-dm-reinstall">
      <AlertTriangle className="h-4 w-4" />
      <AlertTitle>
        {t("form.slackDmUnavailableTitle", "Direct messages are not being captured")}
      </AlertTitle>
      <AlertDescription className="space-y-2">
        <p>
          {t(
            "form.slackDmUnavailableBody",
            "This workspace was connected before SolidPing asked for the im:history scope. " +
              "Slack does not grant new scopes to an existing install, so direct messages to the " +
              "bot never reach the support inbox. Reinstall the app to enable DM capture — " +
              "nothing else about this integration changes.",
          )}
        </p>
        {org ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              void startSlackInstall(org, channelUid).catch(() =>
                toast.error(
                  t("form.slackInstallFailed", "Failed to start Slack install"),
                ),
              );
            }}
            data-testid="slack-dm-reinstall-button"
          >
            {t("form.slackReinstallButton", "Reinstall Slack app")}
          </Button>
        ) : null}
      </AlertDescription>
    </Alert>
  );
}
