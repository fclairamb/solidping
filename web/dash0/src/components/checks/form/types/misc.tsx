import { useTranslation } from "react-i18next";
import CodeMirror from "@uiw/react-codemirror";
import { JsTestRun } from "@/components/checks/js-test-run";
import { javascript } from "@codemirror/lang-javascript";
import { cn } from "@/lib/utils";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Checkbox } from "@/components/ui/checkbox";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { CollapsibleSection } from "@/components/ui/collapsible-section";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  KeyValueRows,
  type KeyValueRow,
} from "@/components/ui/key-value-rows";
import { SecretKeyValueRows } from "@/components/ui/secret-key-value-rows";
import { getFieldError } from "@/hooks/use-check-validation";
import { useEmailAddressDomain } from "@/api/email-inbox";
import type { CheckTypeModule } from "./index";
import type { CheckConfig, CheckTypeFieldsProps, FieldErrors } from "./common";
import { getConfigField, splitBlocklists, validationMessage } from "./common";
import { useCheckFormFields } from "./context";
import { PortInput, PortRangeError } from "../port-input";
import { applyHostInput } from "./ports";
import { AIBlockEditor } from "@/components/checks/ai-block-editor";
import { AllowedHostsEditor } from "@/components/checks/allowed-hosts-editor";
import { useSuggestAllowedHosts } from "@/api/hooks";
import { allowedHostsOf } from "@/lib/allowed-hosts";
import {
  aiBlockStateFromConfig,
  aiBlockStateToConfig,
  contractLines,
  type AIBlockState,
} from "@/components/checks/ai-block";
import { fieldErrorId, fieldErrorProps } from "./field-error";

const hostRequired = (host: string): FieldErrors =>
  host ? [] : [{ name: "host", message: validationMessage("hostRequired") }];

// ── SSL ──
export interface SslState {
  host: string;
  port: string;
  serverName: string;
  criticalDays: string;
  warningDays: string;
  requirePostQuantum: boolean;
  requirePostQuantumCertificate: boolean;
}

export const sslModule: CheckTypeModule<SslState> = {
  types: ["ssl"],
  ownedKeys: ["host", "port", "serverName", "server_name", "criticalDays", "thresholdDays", "threshold_days", "warningDays", "warning_days", "requirePostQuantum", "requirePostQuantumCertificate"],
  fromConfig: (config) => ({
    host: getConfigField(config, "host"),
    port: getConfigField(config, "port"),
    serverName:
      getConfigField(config, "serverName") ||
      getConfigField(config, "server_name"),
    criticalDays:
      getConfigField(config, "criticalDays") ||
      getConfigField(config, "thresholdDays") ||
      getConfigField(config, "threshold_days"),
    warningDays:
      getConfigField(config, "warningDays") ||
      getConfigField(config, "warning_days"),
    // A stored check without the key stays off: the dated default of a new
    // check (create-defaults.ts) never reaches an existing one.
    requirePostQuantum: config.requirePostQuantum === true,
    requirePostQuantumCertificate: config.requirePostQuantumCertificate === true,
  }),
  toConfig: (state) => {
    const cfg: CheckConfig = {};
    if (state.host) cfg.host = state.host;
    if (state.port) cfg.port = parseInt(state.port, 10);
    if (state.serverName) cfg.serverName = state.serverName;
    if (state.criticalDays) cfg.criticalDays = parseInt(state.criticalDays, 10);
    if (state.warningDays) cfg.warningDays = parseInt(state.warningDays, 10);
    if (state.requirePostQuantum) cfg.requirePostQuantum = true;
    if (state.requirePostQuantumCertificate) cfg.requirePostQuantumCertificate = true;
    return { config: cfg, errors: hostRequired(state.host) };
  },
  Fields: SslFields,
};

function SslFields({ state, onChange, errors }: CheckTypeFieldsProps<SslState>) {
  const { t } = useTranslation("checks");
  return (
    <>
      <div className="space-y-2">
        <Label>{t("form.host")}</Label>
        <div className="flex gap-2">
          <Input {...fieldErrorProps(errors, "host")}
            id="host"
            type="text"
            placeholder="example.com"
            value={state.host}
            onChange={(e) => onChange(applyHostInput(state, e.target.value))}
            className={cn(
              "flex-1",
              getFieldError(errors, "host") && "border-destructive",
            )}
            data-testid="check-host-input"
          />
          <PortInput
            placeholder="443"
            value={state.port}
            onChange={(port) => onChange({ ...state, port })}
            invalid={Boolean(getFieldError(errors, "port"))}
          />
        </div>
        <PortRangeError value={state.port} />
        {getFieldError(errors, "host") && (
          <p id={fieldErrorId("host")} className="text-xs text-destructive">{getFieldError(errors, "host")}</p>
        )}
        {getFieldError(errors, "port") && (
          <p id={fieldErrorId("port")} className="text-xs text-destructive">{getFieldError(errors, "port")}</p>
        )}
      </div>
      <div className="space-y-2">
        <Label htmlFor="serverName">{t("misc.serverNameSniOptional")}</Label>
        <Input
          id="serverName"
          type="text"
          placeholder={t("misc.defaultsToHost")}
          value={state.serverName}
          onChange={(e) => onChange({ ...state, serverName: e.target.value })}
          data-testid="check-server-name-input"
        />
      </div>
      <div className="flex gap-4">
        <div className="space-y-2 w-40">
          <Label htmlFor="criticalDays">{t("form.criticalDaysLabel")}</Label>
          <Input
            id="criticalDays"
            type="number"
            placeholder="30"
            value={state.criticalDays}
            onChange={(e) => onChange({ ...state, criticalDays: e.target.value })}
            data-testid="check-critical-days-input"
          />
          <p className="text-xs text-muted-foreground">
            {t("form.criticalDaysHelp")}
          </p>
        </div>
        <div className="space-y-2 w-40">
          <Label htmlFor="warningDays">{t("form.warningDaysLabel")}</Label>
          <Input
            id="warningDays"
            type="number"
            placeholder="30"
            value={state.warningDays}
            onChange={(e) => onChange({ ...state, warningDays: e.target.value })}
            data-testid="check-warning-days-input"
          />
          <p className="text-xs text-muted-foreground">
            {t("form.warningDaysHelp")}
          </p>
        </div>
      </div>
      <div className="space-y-1">
        <label className="flex items-center gap-2">
          <Checkbox
            checked={state.requirePostQuantum}
            onCheckedChange={(v) => onChange({ ...state, requirePostQuantum: v === true })}
            data-testid="check-require-post-quantum-checkbox"
          />
          <span className="text-sm">{t("misc.requirePostQuantum")}</span>
        </label>
        <p className="text-xs text-muted-foreground">
          {t("misc.requirePostQuantumHelp")}
        </p>
      </div>
      <div className="space-y-1">
        <label className="flex items-center gap-2">
          <Checkbox
            checked={state.requirePostQuantumCertificate}
            onCheckedChange={(v) =>
              onChange({ ...state, requirePostQuantumCertificate: v === true })
            }
            data-testid="check-require-post-quantum-certificate-checkbox"
          />
          <span className="text-sm">{t("misc.requirePostQuantumCertificate")}</span>
        </label>
        <p className="text-xs text-muted-foreground">
          {t("misc.requirePostQuantumCertificateHelp")}
        </p>
      </div>
    </>
  );
}

// ── NTP ──
export interface NtpState {
  host: string;
  port: string;
  version: string;
  offsetWarnMs: string;
  offsetCritMs: string;
  maxStratum: string;
}

export const ntpModule: CheckTypeModule<NtpState> = {
  types: ["ntp"],
  ownedKeys: ["host", "port", "version", "offset_warn_ms", "offset_crit_ms", "max_stratum"],
  fromConfig: (config) => ({
    host: getConfigField(config, "host"),
    port: getConfigField(config, "port"),
    version: String(getConfigField(config, "version") || "4"),
    offsetWarnMs: getConfigField(config, "offset_warn_ms"),
    offsetCritMs: getConfigField(config, "offset_crit_ms"),
    maxStratum: getConfigField(config, "max_stratum"),
  }),
  toConfig: (state) => {
    const cfg: CheckConfig = {};
    if (state.host) cfg.host = state.host;
    if (state.port) cfg.port = parseInt(state.port, 10);
    if (state.version) cfg.version = parseInt(state.version, 10);
    if (state.offsetWarnMs)
      cfg.offset_warn_ms = parseInt(state.offsetWarnMs, 10);
    if (state.offsetCritMs)
      cfg.offset_crit_ms = parseInt(state.offsetCritMs, 10);
    if (state.maxStratum) cfg.max_stratum = parseInt(state.maxStratum, 10);
    return { config: cfg, errors: hostRequired(state.host) };
  },
  Fields: NtpFields,
};

function NtpFields({ state, onChange, errors }: CheckTypeFieldsProps<NtpState>) {
  const { t } = useTranslation("checks");
  return (
    <>
      <div className="space-y-2">
        <Label>{t("form.host")}</Label>
        <div className="flex gap-2">
          <Input {...fieldErrorProps(errors, "host")}
            id="host"
            type="text"
            placeholder="pool.ntp.org"
            value={state.host}
            onChange={(e) => onChange({ ...state, host: e.target.value })}
            className={cn(
              "flex-1",
              getFieldError(errors, "host") && "border-destructive",
            )}
            data-testid="check-host-input"
          />
          <Input {...fieldErrorProps(errors, "port")}
            id="port"
            type="number"
            placeholder="123"
            value={state.port}
            onChange={(e) => onChange({ ...state, port: e.target.value })}
            className={cn(
              "w-24",
              getFieldError(errors, "port") && "border-destructive",
            )}
            data-testid="check-port-input"
          />
        </div>
        {getFieldError(errors, "host") && (
          <p id={fieldErrorId("host")} className="text-xs text-destructive">{getFieldError(errors, "host")}</p>
        )}
        {getFieldError(errors, "port") && (
          <p id={fieldErrorId("port")} className="text-xs text-destructive">{getFieldError(errors, "port")}</p>
        )}
      </div>
      <div className="space-y-2 w-40">
        <Label htmlFor="ntpVersion">{t("misc.version")}</Label>
        <Select
          value={state.version}
          onValueChange={(version) => onChange({ ...state, version })}
        >
          <SelectTrigger id="ntpVersion" data-testid="check-ntp-version-select">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="4">4</SelectItem>
            <SelectItem value="3">3</SelectItem>
          </SelectContent>
        </Select>
      </div>
      <div className="flex gap-4">
        <div className="space-y-2 w-40">
          <Label htmlFor="ntpOffsetCritMs">{t("misc.offsetCriticalMs")}</Label>
          <Input
            id="ntpOffsetCritMs"
            type="number"
            min={0}
            placeholder={t("misc.offPlaceholder")}
            value={state.offsetCritMs}
            onChange={(e) => onChange({ ...state, offsetCritMs: e.target.value })}
            data-testid="check-ntp-offset-crit-input"
          />
          <p className="text-xs text-muted-foreground">
            {t("misc.offsetCriticalHelp")}
          </p>
        </div>
        <div className="space-y-2 w-40">
          <Label htmlFor="ntpOffsetWarnMs">{t("misc.offsetWarningMs")}</Label>
          <Input
            id="ntpOffsetWarnMs"
            type="number"
            min={0}
            placeholder={t("misc.offPlaceholder")}
            value={state.offsetWarnMs}
            onChange={(e) => onChange({ ...state, offsetWarnMs: e.target.value })}
            data-testid="check-ntp-offset-warn-input"
          />
          <p className="text-xs text-muted-foreground">
            {t("misc.offsetWarningHelp")}
          </p>
        </div>
      </div>
      <div className="space-y-2 w-40">
        <Label htmlFor="ntpMaxStratum">{t("misc.maxStratumOptional")}</Label>
        <Input
          id="ntpMaxStratum"
          type="number"
          min={1}
          max={15}
          placeholder={t("misc.offPlaceholder")}
          value={state.maxStratum}
          onChange={(e) => onChange({ ...state, maxStratum: e.target.value })}
          data-testid="check-ntp-max-stratum-input"
        />
        <p className="text-xs text-muted-foreground">
          {t("misc.maxStratumHelp")}
        </p>
      </div>
    </>
  );
}

// ── RDP ──
export interface RdpState {
  host: string;
  port: string;
  requireNLA: boolean;
  warningDays: string;
  criticalDays: string;
  username: string;
  password: string;
  domain: string;
  screenshot: boolean;
  endSession: string;
}

export const rdpModule: CheckTypeModule<RdpState> = {
  types: ["rdp"],
  ownedKeys: [
    "host",
    "port",
    "require_nla",
    "warning_days",
    "critical_days",
    "username",
    "password",
    "domain",
    "screenshot",
    "end_session",
  ],
  fromConfig: (config) => ({
    host: getConfigField(config, "host"),
    port: getConfigField(config, "port"),
    requireNLA: getConfigField(config, "require_nla") === "true",
    warningDays: getConfigField(config, "warning_days"),
    criticalDays: getConfigField(config, "critical_days"),
    username: getConfigField(config, "username"),
    password: getConfigField(config, "password"),
    domain: getConfigField(config, "domain"),
    screenshot: getConfigField(config, "screenshot") === "true",
    endSession: getConfigField(config, "end_session"),
  }),
  toConfig: (state) => {
    const cfg: CheckConfig = {};
    if (state.host) cfg.host = state.host;
    if (state.port) cfg.port = parseInt(state.port, 10);
    if (state.requireNLA) cfg.require_nla = true;
    if (state.username) cfg.username = state.username;
    if (state.password) cfg.password = state.password;
    if (state.domain) cfg.domain = state.domain;
    if (state.screenshot) cfg.screenshot = true;
    if (state.endSession) cfg.end_session = state.endSession;
    if (state.warningDays) cfg.warning_days = parseInt(state.warningDays, 10);
    if (state.criticalDays) cfg.critical_days = parseInt(state.criticalDays, 10);
    return { config: cfg, errors: rdpErrors(state) };
  },
  Fields: RdpFields,
};

// rdpErrors checks the credentials pairing the backend validator enforces:
// username and password go together, and screenshot needs both.
function rdpErrors(state: RdpState): FieldErrors {
  const errors: FieldErrors = hostRequired(state.host);

  const hasUser = Boolean(state.username);
  const hasPass = Boolean(state.password);
  if (hasUser && !hasPass) {
    errors.push({ name: "password", message: validationMessage("passwordRequiredWithUsername") });
  }
  if (hasPass && !hasUser) {
    errors.push({ name: "username", message: validationMessage("usernameRequiredWithPassword") });
  }
  if (state.screenshot && !(hasUser && hasPass)) {
    errors.push({ name: "screenshot", message: validationMessage("screenshotRequiresCredentials") });
  }

  return errors;
}

function RdpFields({ state, onChange, errors }: CheckTypeFieldsProps<RdpState>) {
  const { t } = useTranslation("checks");
  return (
    <>
      <div className="space-y-2">
        <Label>{t("form.host")}</Label>
        <div className="flex gap-2">
          <Input {...fieldErrorProps(errors, "host")}
            id="host"
            type="text"
            placeholder="rdp.example.internal"
            value={state.host}
            onChange={(e) => onChange({ ...state, host: e.target.value })}
            className={cn(
              "flex-1",
              getFieldError(errors, "host") && "border-destructive",
            )}
            data-testid="check-host-input"
          />
          <Input {...fieldErrorProps(errors, "port")}
            id="port"
            type="number"
            placeholder="3389"
            value={state.port}
            onChange={(e) => onChange({ ...state, port: e.target.value })}
            className={cn(
              "w-24",
              getFieldError(errors, "port") && "border-destructive",
            )}
            data-testid="check-port-input"
          />
        </div>
        {getFieldError(errors, "host") && (
          <p id={fieldErrorId("host")} className="text-xs text-destructive">{getFieldError(errors, "host")}</p>
        )}
        {getFieldError(errors, "port") && (
          <p id={fieldErrorId("port")} className="text-xs text-destructive">{getFieldError(errors, "port")}</p>
        )}
      </div>
      <div className="space-y-2">
        <label className="flex items-center gap-2">
          <Checkbox
            checked={state.requireNLA}
            onCheckedChange={(v) => onChange({ ...state, requireNLA: v === true })}
            data-testid="check-rdp-require-nla-checkbox"
          />
          <span className="text-sm">
            {t("misc.requireNla")}
          </span>
        </label>
        <p className="text-xs text-muted-foreground">
          {t("misc.requireNlaHelp")}
        </p>
      </div>
      <div className="flex gap-4">
        <div className="space-y-2 w-40">
          <Label htmlFor="rdpCriticalDays">{t("misc.certCriticalDays")}</Label>
          <Input
            id="rdpCriticalDays"
            type="number"
            min={0}
            placeholder={t("misc.offPlaceholder")}
            value={state.criticalDays}
            onChange={(e) => onChange({ ...state, criticalDays: e.target.value })}
            data-testid="check-rdp-critical-days-input"
          />
          <p className="text-xs text-muted-foreground">
            {t("misc.rdpCertCriticalHelp")}
          </p>
        </div>
        <div className="space-y-2 w-40">
          <Label htmlFor="rdpWarningDays">{t("misc.certWarningDays")}</Label>
          <Input
            id="rdpWarningDays"
            type="number"
            min={0}
            placeholder={t("misc.offPlaceholder")}
            value={state.warningDays}
            onChange={(e) => onChange({ ...state, warningDays: e.target.value })}
            data-testid="check-rdp-warning-days-input"
          />
          <p className="text-xs text-muted-foreground">
            {t("misc.rdpCertWarningHelp")}
          </p>
        </div>
      </div>
      <div className="space-y-2">
        <div className="flex gap-4">
          <div className="flex-1 space-y-2">
            <Label htmlFor="rdp-username">{t("form.usernameOptional")}</Label>
            <Input {...fieldErrorProps(errors, "username")}
              id="rdp-username"
              type="text"
              placeholder="svc-monitor"
              value={state.username}
              onChange={(e) => onChange({ ...state, username: e.target.value })}
              className={cn(
                getFieldError(errors, "username") && "border-destructive",
              )}
              data-testid="check-rdp-username-input"
            />
          </div>
          <div className="flex-1 space-y-2">
            <Label htmlFor="rdp-domain">{t("misc.rdpDomainOptional")}</Label>
            <Input
              id="rdp-domain"
              type="text"
              placeholder="acme"
              value={state.domain}
              onChange={(e) => onChange({ ...state, domain: e.target.value })}
              data-testid="check-rdp-domain-input"
            />
          </div>
        </div>
        <div className="space-y-2">
          <Label htmlFor="rdp-password">{t("form.passwordOptional")}</Label>
          <Input {...fieldErrorProps(errors, "password")}
            id="rdp-password"
            type="password"
            value={state.password}
            onChange={(e) => onChange({ ...state, password: e.target.value })}
            className={cn(
              getFieldError(errors, "password") && "border-destructive",
            )}
            data-testid="check-rdp-password-input"
          />
          {getFieldError(errors, "username") && (
            <p id={fieldErrorId("username")} className="text-xs text-destructive">{getFieldError(errors, "username")}</p>
          )}
          {getFieldError(errors, "password") && (
            <p id={fieldErrorId("password")} className="text-xs text-destructive">{getFieldError(errors, "password")}</p>
          )}
        </div>
        <p className="text-xs text-muted-foreground">
          {t("misc.rdpLogonHelp")}
        </p>
      </div>
      <div className="space-y-2">
        <label className="flex items-center gap-2">
          <Checkbox
            checked={state.screenshot}
            onCheckedChange={(v) => onChange({ ...state, screenshot: v === true })}
            data-testid="check-rdp-screenshot-checkbox"
          />
          <span className="text-sm">{t("misc.rdpScreenshot")}</span>
        </label>
        {getFieldError(errors, "screenshot") && (
          <p id={fieldErrorId("screenshot")} className="text-xs text-destructive">{getFieldError(errors, "screenshot")}</p>
        )}
      </div>
      <div className="space-y-2">
        <Label htmlFor="rdp-end-session">{t("misc.rdpEndSession")}</Label>
        <select
          id="rdp-end-session"
          value={state.endSession}
          onChange={(e) => onChange({ ...state, endSession: e.target.value })}
          className="w-40 rounded-md border bg-transparent px-2 py-1 text-sm"
          data-testid="check-rdp-end-session-select"
        >
          <option value="">{t("misc.rdpEndSessionLogoff")}</option>
          <option value="disconnect">{t("misc.rdpEndSessionDisconnect")}</option>
        </select>
        <p className="text-xs text-muted-foreground">
          {t("misc.rdpEndSessionHelp")}
        </p>
      </div>
      <p className="text-xs text-muted-foreground">
        {t("misc.rdpPreAuthHelp")}
      </p>
      <p className="text-xs text-amber-600 dark:text-amber-500" data-testid="check-rdp-caveats">
        {t("misc.rdpCaveatsHelp")}
      </p>
    </>
  );
}

// ── VNC ──
export interface VncState {
  host: string;
  port: string;
  password: string;
  requireAuth: boolean;
  screenshot: boolean;
  username: string;
  tlsVerify: boolean;
}

// VNC_MAX_USERNAME_LEN is Apple Remote Desktop's 64-byte field minus the
// null terminator (backend MaxUsernameLen).
const VNC_MAX_USERNAME_LEN = 63;

export const vncModule: CheckTypeModule<VncState> = {
  types: ["vnc"],
  ownedKeys: ["host", "port", "password", "requireAuth", "screenshot", "username", "tlsVerify"],
  fromConfig: (config) => ({
    host: getConfigField(config, "host"),
    port: getConfigField(config, "port"),
    password: getConfigField(config, "password"),
    // Default on: only an explicit false turns the audit off.
    requireAuth: getConfigField(config, "requireAuth") !== "false",
    screenshot: getConfigField(config, "screenshot") === "true",
    username: getConfigField(config, "username"),
    tlsVerify: getConfigField(config, "tlsVerify") === "true",
  }),
  toConfig: (state) => {
    const cfg: CheckConfig = {};
    if (state.host) cfg.host = state.host;
    if (state.port) cfg.port = parseInt(state.port, 10);
    if (state.password) cfg.password = state.password;
    // Always explicit, so switching it back on overrides a stored false.
    cfg.requireAuth = state.requireAuth;
    if (state.screenshot) cfg.screenshot = true;
    if (state.username) cfg.username = state.username;
    if (state.tlsVerify) cfg.tlsVerify = true;
    return { config: cfg, errors: vncErrors(state) };
  },
  Fields: VncFields,
};

// vncErrors mirrors the backend validator: host required, screenshot and
// username need a password, username fits ARD's field. The screenshot error is keyed on `password` on purpose: the
// form drops an error whose field is stored encrypted (configPrivateKeys), so
// editing a check whose password was never echoed back still saves.
function vncErrors(state: VncState): FieldErrors {
  const errors: FieldErrors = hostRequired(state.host);
  if (state.screenshot && !state.password) {
    errors.push({ name: "password", message: validationMessage("screenshotRequiresPassword") });
  } else if (state.username && !state.password) {
    errors.push({ name: "password", message: validationMessage("usernameRequiresPassword") });
  }
  if (new TextEncoder().encode(state.username).length > VNC_MAX_USERNAME_LEN) {
    errors.push({
      name: "username",
      message: validationMessage("vncUsernameTooLong", { max: VNC_MAX_USERNAME_LEN }),
    });
  }
  return errors;
}

function VncFields({ state, onChange, errors }: CheckTypeFieldsProps<VncState>) {
  const { t } = useTranslation("checks");
  const { configPrivateKeys } = useCheckFormFields();
  const passwordStored = !!configPrivateKeys?.includes("password");
  return (
    <>
      <div className="space-y-2">
        <Label>{t("form.host")}</Label>
        <div className="flex gap-2">
          <Input {...fieldErrorProps(errors, "host")}
            id="host"
            type="text"
            placeholder="vnc.example.internal"
            value={state.host}
            onChange={(e) => onChange({ ...state, host: e.target.value })}
            className={cn(
              "flex-1",
              getFieldError(errors, "host") && "border-destructive",
            )}
            data-testid="check-host-input"
          />
          <Input {...fieldErrorProps(errors, "port")}
            id="port"
            type="number"
            placeholder="5900"
            value={state.port}
            onChange={(e) => onChange({ ...state, port: e.target.value })}
            className={cn(
              "w-24",
              getFieldError(errors, "port") && "border-destructive",
            )}
            data-testid="check-port-input"
          />
        </div>
        {getFieldError(errors, "host") && (
          <p id={fieldErrorId("host")} className="text-xs text-destructive">{getFieldError(errors, "host")}</p>
        )}
        {getFieldError(errors, "port") && (
          <p id={fieldErrorId("port")} className="text-xs text-destructive">{getFieldError(errors, "port")}</p>
        )}
      </div>
      <div className="space-y-2">
        <label className="flex items-center gap-2">
          <Checkbox
            checked={state.requireAuth}
            onCheckedChange={(v) => onChange({ ...state, requireAuth: v === true })}
            data-testid="check-vnc-require-auth-checkbox"
          />
          <span className="text-sm">{t("misc.vncRequireAuth")}</span>
        </label>
        <p className="text-xs text-muted-foreground">
          {t("misc.vncRequireAuthHelp")}
        </p>
      </div>
      <div className="space-y-2">
        <Label htmlFor="vnc-username">{t("misc.vncUsername")}</Label>
        <Input {...fieldErrorProps(errors, "username")}
          id="vnc-username"
          type="text"
          autoComplete="off"
          value={state.username}
          onChange={(e) => onChange({ ...state, username: e.target.value })}
          className={cn(getFieldError(errors, "username") && "border-destructive")}
          data-testid="check-vnc-username-input"
        />
        {getFieldError(errors, "username") && (
          <p id={fieldErrorId("username")} className="text-xs text-destructive">{getFieldError(errors, "username")}</p>
        )}
        <p className="text-xs text-muted-foreground">
          {t("misc.vncUsernameHelp")}
        </p>
      </div>
      <div className="space-y-2">
        <Label htmlFor="vnc-password">{t("form.passwordOptional")}</Label>
        <Input {...fieldErrorProps(errors, "password")}
          id="vnc-password"
          type="password"
          value={state.password}
          onChange={(e) => onChange({ ...state, password: e.target.value })}
          className={cn(
            getFieldError(errors, "password") && !passwordStored && "border-destructive",
          )}
          data-testid="check-vnc-password-input"
        />
        {passwordStored && !state.password && (
          <p className="text-xs text-muted-foreground" data-testid="vnc-password-encrypted">
            <span className="font-mono tracking-widest">••••</span>{" "}
            <span className="italic">{t("sip.passwordEncrypted")}</span>
          </p>
        )}
        {getFieldError(errors, "password") && !passwordStored && (
          <p id={fieldErrorId("password")} className="text-xs text-destructive">{getFieldError(errors, "password")}</p>
        )}
        <p className="text-xs text-muted-foreground">
          {t("misc.vncPasswordHelp")}
        </p>
      </div>
      <div className="space-y-2">
        <label className="flex items-center gap-2">
          <Checkbox
            checked={state.screenshot}
            onCheckedChange={(v) => onChange({ ...state, screenshot: v === true })}
            data-testid="check-vnc-screenshot-checkbox"
          />
          <span className="text-sm">{t("misc.vncScreenshot")}</span>
        </label>
      </div>
      <div className="space-y-2">
        <label className="flex items-center gap-2">
          <Checkbox
            checked={state.tlsVerify}
            onCheckedChange={(v) => onChange({ ...state, tlsVerify: v === true })}
            data-testid="check-vnc-tls-verify-checkbox"
          />
          <span className="text-sm">{t("misc.vncTlsVerify")}</span>
        </label>
        <p className="text-xs text-muted-foreground">
          {t("misc.vncTlsVerifyHelp")}
        </p>
      </div>
      <p className="text-xs text-muted-foreground">
        {t("misc.vncSharedHelp")}
      </p>
    </>
  );
}

// ── SIP ──
export interface SipState {
  host: string;
  port: string;
  transport: string;
  mode: string;
  domain: string;
  username: string;
  password: string;
  expectStatus: string;
}

export const sipModule: CheckTypeModule<SipState> = {
  types: ["sip"],
  ownedKeys: ["host", "port", "transport", "mode", "domain", "username", "password", "expect_status"],
  fromConfig: (config) => ({
    host: getConfigField(config, "host"),
    port: getConfigField(config, "port"),
    transport: getConfigField(config, "transport") || "udp",
    mode: getConfigField(config, "mode") || "options",
    domain: getConfigField(config, "domain"),
    username: getConfigField(config, "username"),
    password: getConfigField(config, "password"),
    expectStatus: getConfigField(config, "expect_status"),
  }),
  toConfig: (state) => {
    const cfg: CheckConfig = {};
    if (state.host) cfg.host = state.host;
    if (state.port) cfg.port = parseInt(state.port, 10);
    if (state.transport && state.transport !== "udp")
      cfg.transport = state.transport;
    if (state.mode && state.mode !== "options") cfg.mode = state.mode;
    if (state.domain) cfg.domain = state.domain;
    if (state.mode === "register") {
      if (state.username) cfg.username = state.username;
      if (state.password) cfg.password = state.password;
    }
    if (state.mode === "options" && state.expectStatus)
      cfg.expect_status = state.expectStatus;
    const errors: FieldErrors = [];
    if (!state.host) errors.push({ name: "host", message: validationMessage("hostRequired") });
    else if (state.mode === "register") {
      if (!state.username)
        errors.push({
          name: "username",
          message: validationMessage("usernameRequiredRegister"),
        });
      if (!state.password)
        errors.push({
          name: "password",
          message: validationMessage("passwordRequiredRegister"),
        });
    }
    return { config: cfg, errors };
  },
  Fields: SipFields,
};

function SipFields({ state, onChange }: CheckTypeFieldsProps<SipState>) {
  const { t } = useTranslation("checks");
  const { configPrivateKeys } = useCheckFormFields();
  return (
    <>
      <div className="space-y-2">
        <Label>{t("form.host")}</Label>
        <div className="flex gap-2">
          <Input
            id="host"
            type="text"
            placeholder="pbx.example.com"
            value={state.host}
            onChange={(e) => onChange({ ...state, host: e.target.value })}
            className="flex-1"
            data-testid="check-sip-host-input"
          />
          <Input
            id="port"
            type="number"
            placeholder={state.transport === "tls" ? "5061" : "5060"}
            value={state.port}
            onChange={(e) => onChange({ ...state, port: e.target.value })}
            className="w-24"
            data-testid="check-sip-port-input"
          />
        </div>
      </div>
      <div className="flex gap-4">
        <div className="space-y-2 flex-1">
          <Label htmlFor="sipTransport">{t("sip.transport")}</Label>
          <Select
            value={state.transport}
            onValueChange={(transport) => onChange({ ...state, transport })}
          >
            <SelectTrigger id="sipTransport" data-testid="check-sip-transport-select">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="udp">UDP</SelectItem>
              <SelectItem value="tcp">TCP</SelectItem>
              <SelectItem value="tls">TLS</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div className="space-y-2 flex-1">
          <Label htmlFor="sipMode">{t("sip.mode")}</Label>
          <Select
            value={state.mode}
            onValueChange={(mode) => onChange({ ...state, mode })}
          >
            <SelectTrigger id="sipMode" data-testid="check-sip-mode-select">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="options">{t("sip.modeOptions")}</SelectItem>
              <SelectItem value="register">{t("sip.modeRegister")}</SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>
      <div className="space-y-2">
        <Label htmlFor="domain">{t("sip.domain")}</Label>
        <Input
          id="domain"
          type="text"
          placeholder={t("misc.defaultsToHost")}
          value={state.domain}
          onChange={(e) => onChange({ ...state, domain: e.target.value })}
          data-testid="check-sip-domain-input"
        />
        <p className="text-xs text-muted-foreground">{t("sip.domainHelp")}</p>
      </div>
      {state.mode === "register" ? (
        <div className="flex gap-4">
          <div className="space-y-2 flex-1">
            <Label htmlFor="username">{t("sip.username")}</Label>
            <Input
              id="username"
              type="text"
              placeholder="1001"
              value={state.username}
              onChange={(e) => onChange({ ...state, username: e.target.value })}
              data-testid="check-sip-username-input"
            />
          </div>
          <div className="space-y-2 flex-1">
            <Label htmlFor="password">{t("sip.password")}</Label>
            <Input
              id="password"
              type="password"
              value={state.password}
              onChange={(e) => onChange({ ...state, password: e.target.value })}
              data-testid="check-sip-password-input"
            />
            {configPrivateKeys?.includes("password") && !state.password && (
              <p className="text-xs text-muted-foreground">
                <span className="font-mono tracking-widest">••••</span>{" "}
                <span className="italic">{t("sip.passwordEncrypted")}</span>
              </p>
            )}
          </div>
        </div>
      ) : (
        <div className="space-y-2">
          <Label htmlFor="sipExpectStatus">{t("sip.expectStatus")}</Label>
          <Input
            id="sipExpectStatus"
            type="text"
            placeholder="200,405"
            value={state.expectStatus}
            onChange={(e) => onChange({ ...state, expectStatus: e.target.value })}
            data-testid="check-sip-expect-status-input"
          />
          <p className="text-xs text-muted-foreground">
            {t("sip.expectStatusHelp")}
          </p>
        </div>
      )}
    </>
  );
}

// ── JavaScript ──
export interface JsState {
  script: string;
  // Plaintext script parameters. Public config, so they come back on GET and
  // need no dirty flag: an empty editor omits the key, which is what clears a
  // stored value.
  env: KeyValueRow[];
  // Credentials. Encrypted at rest and NEVER returned on a read, so the editor
  // starts empty on every edit and must not be serialized until the operator
  // actually touches it — see secretsDirty.
  secrets: KeyValueRow[];
  // Dirty flag for the `secrets` section. Not dirty ⇒ `secrets` is absent from
  // the submitted config ⇒ the server's preserve-absent-secrets merge keeps the
  // stored map. Sending it anyway is what wipes a credential on every unrelated
  // edit (specs 2026-05-18-07, 2026-08-28-12). Always seeded false: unlike
  // HTTP's basic-auth pair there is no public half that could come back.
  secretsDirty: boolean;
  // The prompt, contract and repair mode of an AI-authored check (spec
  // 2026-10-03-07). Undefined for a hand-written script.
  ai?: AIBlockState;
  // The hosts every run is held to (spec 2026-12-17-33). Empty: no restriction.
  allowedHosts: string[];
}

// seedKeyValueRows turns a config map into editor rows, tolerating a missing or
// malformed value the same lenient way the rest of the seeding does.
function seedKeyValueRows(raw: unknown): KeyValueRow[] {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return [];
  return Object.entries(raw as Record<string, unknown>).map(([key, value]) => ({
    key,
    value: value === undefined || value === null ? "" : String(value),
  }));
}

// rowsToMap drops rows with no key — a freshly added blank row must not write
// an empty-named entry.
function rowsToMap(rows: KeyValueRow[]): Record<string, string> {
  const out: Record<string, string> = {};
  for (const { key, value } of rows) {
    if (key) out[key] = value;
  }
  return out;
}

export const jsModule: CheckTypeModule<JsState> = {
  types: ["js"],
  ownedKeys: ["script", "env", "secrets", "ai", "allowedHosts"],
  fromConfig: (config) => ({
    script: getConfigField(config, "script"),
    allowedHosts: allowedHostsOf(config),
    ai: aiBlockStateFromConfig(config.ai),
    env: seedKeyValueRows(config.env),
    // `secrets` is never in a GET response; if a deployment somehow returned
    // it, seeding from it would re-send a credential the operator never typed.
    secrets: [],
    secretsDirty: false,
  }),
  // A sample declares secret KEYS (empty values) so the editor shows the row to
  // fill. The value is forced to "" whatever the sample carries, and
  // `secretsDirty` stays false until the user types.
  fromSample: (config) => ({
    ...jsModule.fromConfig(config),
    secrets: Object.keys(
      config.secrets && typeof config.secrets === "object" && !Array.isArray(config.secrets)
        ? (config.secrets as Record<string, unknown>)
        : {}
    ).map((key) => ({ key, value: "" })),
  }),
  toConfig: (state) => {
    const cfg: CheckConfig = {};
    if (state.script) cfg.script = state.script;
    const env = rowsToMap(state.env);
    if (Object.keys(env).length > 0) cfg.env = env;
    // Untouched ⇒ key absent ⇒ the stored secrets are preserved. Touched ⇒ the
    // map is sent, and an explicit {} is what clears them.
    if (state.secretsDirty) cfg.secrets = rowsToMap(state.secrets);
    if (state.ai) cfg.ai = aiBlockStateToConfig(state.ai);
    const allowedHosts = state.allowedHosts.map((entry) => entry.trim()).filter(Boolean);
    if (allowedHosts.length > 0) cfg.allowedHosts = allowedHosts;
    const errors: FieldErrors = state.script
      ? []
      : [{ name: "script", message: validationMessage("scriptRequired") }];
    // The server rejects a prompt without a contract.
    if (state.ai && state.ai.prompt.trim() && contractLines(state.ai.contract).length === 0) {
      errors.push({ name: "aiContract", message: validationMessage("aiContractRequired") });
    }
    return { config: cfg, errors };
  },
  Fields: JsFields,
};

function JsFields({ state, onChange, errors }: CheckTypeFieldsProps<JsState>) {
  const { t } = useTranslation("checks");
  const { configPrivateKeys, org, checkUid } = useCheckFormFields();
  const suggestAllowedHosts = useSuggestAllowedHosts(org);
  const env = rowsToMap(state.env);
  const fillAllowedHosts = () => {
    suggestAllowedHosts.mutate(
      { script: state.script, env },
      { onSuccess: (data) => onChange({ ...state, allowedHosts: data.allowedHosts }) },
    );
  };
  return (
    <div className="space-y-4">
      {state.ai && (
        <div className="space-y-1">
          <AIBlockEditor
            org={org}
            checkUid={checkUid}
            value={state.ai}
            onChange={(ai) => onChange({ ...state, ai })}
            env={rowsToMap(state.env)}
            typedSecrets={state.secretsDirty ? rowsToMap(state.secrets) : undefined}
            onRegenerated={(script, ai) => onChange({ ...state, script, ai })}
          />
          {getFieldError(errors, "aiContract") && (
            <p id={fieldErrorId("aiContract")} className="text-xs text-destructive">{getFieldError(errors, "aiContract")}</p>
          )}
        </div>
      )}
      <div className="space-y-2">
        <Label htmlFor="script">{t("misc.script")}</Label>
        <CodeMirror
          value={state.script}
          onChange={(value) => onChange({ ...state, script: value })}
          extensions={[javascript()]}
          theme={
            document.documentElement.classList.contains("dark") ? "dark" : "light"
          }
          height="200px"
          className={cn(
            "rounded-md border text-sm",
            getFieldError(errors, "script") && "border-destructive",
          )}
          data-testid="check-script"
        />
        {getFieldError(errors, "script") && (
          <p id={fieldErrorId("script")} className="text-xs text-destructive">{getFieldError(errors, "script")}</p>
        )}
        <p className="text-xs text-muted-foreground">
          {t("misc.scriptHelp")}
        </p>
        <JsTestRun
          org={org}
          config={{
            script: state.script,
            env: rowsToMap(state.env),
            secrets: state.secretsDirty ? rowsToMap(state.secrets) : undefined,
            allowedHosts: state.allowedHosts.filter((entry) => entry.trim()),
          }}
        />
      </div>
      <div className="space-y-2">
        <div>
          <Label>{t("misc.jsEnv")}</Label>
          <p className="text-xs text-muted-foreground mt-0.5">
            {t("misc.jsEnvHelp")}
          </p>
        </div>
        <KeyValueRows
          rows={state.env}
          onChange={(env) => onChange({ ...state, env })}
          addLabel={t("misc.jsAddEnv")}
          keyPlaceholder="BASE_URL"
          valuePlaceholder="https://acme.com"
          removeLabel={(key) => t("misc.jsRemoveEnv", { key })}
          testIdPrefix="js-env"
        />
      </div>
      <AllowedHostsEditor
        value={state.allowedHosts}
        onChange={(allowedHosts) => onChange({ ...state, allowedHosts })}
        env={env}
        onFill={fillAllowedHosts}
        filling={suggestAllowedHosts.isPending}
        error={
          getFieldError(errors, "allowedHosts") ??
          (suggestAllowedHosts.error instanceof Error ? suggestAllowedHosts.error.message : undefined)
        }
      />
      <SecretKeyValueRows
        label={t("misc.jsSecrets")}
        description={t("misc.jsSecretsHelp")}
        rows={state.secrets}
        dirty={state.secretsDirty}
        onChange={(secrets, secretsDirty) =>
          onChange({ ...state, secrets, secretsDirty })
        }
        stored={configPrivateKeys?.includes("secrets")}
        storedLabel={t("http.encryptedEnterNewValues")}
        addLabel={t("misc.jsAddSecret")}
        keyPlaceholder="PASSWORD"
        valuePlaceholder="value"
        removeLabel={(key) => t("misc.jsRemoveSecret", { key })}
        testIdPrefix="js-secret"
      />
    </div>
  );
}

// ── Sleep (synthetic) ──
export interface SleepState {
  sleepMs: string;
  jitterMs: string;
  status: string;
}

export const sleepModule: CheckTypeModule<SleepState> = {
  types: ["sleep"],
  ownedKeys: ["sleep_ms", "jitter_ms", "status"],
  fromConfig: (config) => ({
    sleepMs: getConfigField(config, "sleep_ms"),
    jitterMs: getConfigField(config, "jitter_ms"),
    status: getConfigField(config, "status") || "up",
  }),
  toConfig: (state) => {
    const cfg: CheckConfig = {};
    if (state.sleepMs) cfg.sleep_ms = parseInt(state.sleepMs, 10);
    if (state.jitterMs) cfg.jitter_ms = parseInt(state.jitterMs, 10);
    if (state.status && state.status !== "up") cfg.status = state.status;
    const errors: FieldErrors = state.sleepMs
      ? []
      : [{ name: "sleep_ms", message: validationMessage("sleepDurationRequired") }];
    return { config: cfg, errors };
  },
  Fields: SleepFields,
};

function SleepFields({ state, onChange, errors }: CheckTypeFieldsProps<SleepState>) {
  const { t } = useTranslation("checks");
  return (
    <>
      <Alert>
        <AlertDescription className="text-xs">
          {t("misc.sleepSyntheticHelp")}
        </AlertDescription>
      </Alert>
      <div className="flex gap-4">
        <div className="space-y-2 w-40">
          <Label htmlFor="sleepMs">{t("misc.sleepDurationMs")}</Label>
          <Input {...fieldErrorProps(errors, "sleep_ms")}
            id="sleepMs"
            type="number"
            min={1}
            placeholder="500"
            value={state.sleepMs}
            onChange={(e) => onChange({ ...state, sleepMs: e.target.value })}
            className={cn(getFieldError(errors, "sleep_ms") && "border-destructive")}
            data-testid="check-sleep-ms-input"
          />
          {getFieldError(errors, "sleep_ms") && (
            <p id={fieldErrorId("sleep_ms")} className="text-xs text-destructive">{getFieldError(errors, "sleep_ms")}</p>
          )}
        </div>
        <div className="space-y-2 w-40">
          <Label htmlFor="jitterMs">{t("misc.jitterMsOptional")}</Label>
          <Input {...fieldErrorProps(errors, "jitter_ms")}
            id="jitterMs"
            type="number"
            min={0}
            placeholder="0"
            value={state.jitterMs}
            onChange={(e) => onChange({ ...state, jitterMs: e.target.value })}
            className={cn(getFieldError(errors, "jitter_ms") && "border-destructive")}
            data-testid="check-jitter-ms-input"
          />
          {getFieldError(errors, "jitter_ms") && (
            <p id={fieldErrorId("jitter_ms")} className="text-xs text-destructive">{getFieldError(errors, "jitter_ms")}</p>
          )}
        </div>
      </div>
      <p className="text-xs text-muted-foreground">
        {t("misc.jitterHelp")}
      </p>
      <div className="space-y-2 w-40">
        <Label htmlFor="sleepStatus">{t("misc.forcedStatusOptional")}</Label>
        <Select
          value={state.status}
          onValueChange={(status) => onChange({ ...state, status })}
        >
          <SelectTrigger id="sleepStatus" data-testid="check-sleep-status-select">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="up">{t("misc.statusUpDefault")}</SelectItem>
            <SelectItem value="down">{t("status.down")}</SelectItem>
            <SelectItem value="timeout">{t("misc.statusTimeout")}</SelectItem>
            <SelectItem value="error">{t("misc.statusError")}</SelectItem>
          </SelectContent>
        </Select>
        {getFieldError(errors, "status") && (
          <p id={fieldErrorId("status")} className="text-xs text-destructive">{getFieldError(errors, "status")}</p>
        )}
      </div>
    </>
  );
}

// ── Heartbeat (passive) ──
export type EmptyState = Record<string, never>;

export const heartbeatModule: CheckTypeModule<EmptyState> = {
  types: ["heartbeat"],
  // Models no config key at all — which is exactly what makes the shared
  // form's passthrough preserve a heartbeat's public `token` on save.
  ownedKeys: [],
  fromConfig: () => ({}),
  toConfig: () => ({ config: {}, errors: [] }),
  Fields: HeartbeatFields,
};

function HeartbeatFields() {
  const { t } = useTranslation("checks");
  return (
    <p className="text-sm text-muted-foreground">
      {t("misc.heartbeatHelp")}
    </p>
  );
}

// ── Email (passive) ──
// The optional sender-authentication policy (spec 2026-11-12-03). Every field
// absent means a delivered message is "up" and nothing more is evaluated.
export interface EmailState {
  requireSpf: string; // "off" | "none" | "softfail" | "pass"
  requireDkim: boolean;
  requireDmarc: string; // "off" | "pass"
  checkBlocklists: boolean;
  blocklists: string;
  maxDeliveryDelay: string; // Go duration such as "10m"; "" = no limit
}

const EMAIL_AUTH_OFF = "off";

export const emailModule: CheckTypeModule<EmailState> = {
  types: ["email"],
  // Everything else (the public `token`) is carried through by the shared form's
  // passthrough; only the authentication keys are modelled here.
  ownedKeys: ["require_spf", "require_dkim", "require_dmarc", "check_blocklists", "blocklists", "max_delivery_delay"],
  fromConfig: (config) => ({
    requireSpf: getConfigField(config, "require_spf") || EMAIL_AUTH_OFF,
    requireDkim: getConfigField(config, "require_dkim") === "true",
    requireDmarc: getConfigField(config, "require_dmarc") || EMAIL_AUTH_OFF,
    checkBlocklists:
      getConfigField(config, "check_blocklists") === "true" ||
      (Array.isArray(config.blocklists) && config.blocklists.length > 0),
    blocklists: Array.isArray(config.blocklists)
      ? (config.blocklists as string[]).join("\n")
      : getConfigField(config, "blocklists"),
    maxDeliveryDelay: getConfigField(config, "max_delivery_delay"),
  }),
  toConfig: (state) => {
    const cfg: CheckConfig = {};
    if (state.requireSpf !== EMAIL_AUTH_OFF) cfg.require_spf = state.requireSpf;
    if (state.requireDkim) cfg.require_dkim = true;
    if (state.requireDmarc !== EMAIL_AUTH_OFF) cfg.require_dmarc = state.requireDmarc;
    if (state.checkBlocklists) {
      cfg.check_blocklists = true;
      const zones = splitBlocklists(state.blocklists);
      if (zones.length > 0) cfg.blocklists = zones;
    }
    const delay = state.maxDeliveryDelay.trim();
    if (delay) cfg.max_delivery_delay = delay;
    return { config: cfg, errors: [] };
  },
  Fields: EmailFields,
};

function EmailFields({ state, onChange }: CheckTypeFieldsProps<EmailState>) {
  const { t } = useTranslation("checks");
  const { data: emailDomain } = useEmailAddressDomain();
  if (!emailDomain) {
    return (
      <Alert variant="destructive">
        <AlertDescription>{t("mail.emailInboxNotConfigured")}</AlertDescription>
      </Alert>
    );
  }
  const customized =
    state.requireSpf !== EMAIL_AUTH_OFF ||
    state.requireDkim ||
    state.requireDmarc !== EMAIL_AUTH_OFF ||
    state.checkBlocklists;
  return (
    <>
      <p className="text-sm text-muted-foreground">
        {t("misc.emailGeneratedHelp")}
      </p>
      <div className="space-y-2">
        <Label htmlFor="emailMaxDeliveryDelay">{t("misc.emailMaxDeliveryDelay")}</Label>
        <Input
          id="emailMaxDeliveryDelay"
          placeholder="10m"
          value={state.maxDeliveryDelay}
          onChange={(e) => onChange({ ...state, maxDeliveryDelay: e.target.value })}
          data-testid="email-max-delivery-delay-input"
        />
        <p className="text-xs text-muted-foreground" data-testid="email-max-delivery-delay-help">
          {t("misc.emailMaxDeliveryDelayHelp")}
        </p>
      </div>
      <CollapsibleSection
        title={t("misc.emailAuthTitle")}
        customized={customized}
        defaultOpen={customized}
        data-testid="email-auth-section"
      >
        <div className="space-y-4">
          <p className="text-xs text-muted-foreground">{t("misc.emailAuthHelp")}</p>
          <div className="space-y-2">
            <Label htmlFor="emailRequireSpf">{t("misc.emailRequireSpf")}</Label>
            <Select
              value={state.requireSpf}
              onValueChange={(requireSpf) => onChange({ ...state, requireSpf })}
            >
              <SelectTrigger id="emailRequireSpf" data-testid="email-require-spf-select">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={EMAIL_AUTH_OFF}>{t("misc.emailAuthOff")}</SelectItem>
                <SelectItem value="none">{t("misc.emailSpfNone")}</SelectItem>
                <SelectItem value="softfail">{t("misc.emailSpfSoftfail")}</SelectItem>
                <SelectItem value="pass">{t("misc.emailSpfPass")}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <label className="flex items-center gap-2">
            <Switch
              checked={state.requireDkim}
              onCheckedChange={(requireDkim) => onChange({ ...state, requireDkim })}
              data-testid="email-require-dkim-switch"
            />
            <span className="text-sm font-medium">{t("misc.emailRequireDkim")}</span>
          </label>
          <div className="space-y-2">
            <Label htmlFor="emailRequireDmarc">{t("misc.emailRequireDmarc")}</Label>
            <Select
              value={state.requireDmarc}
              onValueChange={(requireDmarc) => onChange({ ...state, requireDmarc })}
            >
              <SelectTrigger id="emailRequireDmarc" data-testid="email-require-dmarc-select">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={EMAIL_AUTH_OFF}>{t("misc.emailAuthOff")}</SelectItem>
                <SelectItem value="pass">{t("misc.emailDmarcPass")}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <label className="flex items-center gap-2">
            <Switch
              checked={state.checkBlocklists}
              onCheckedChange={(checkBlocklists) => onChange({ ...state, checkBlocklists })}
              data-testid="email-check-blocklists-switch"
            />
            <span className="text-sm font-medium">{t("misc.emailCheckBlocklists")}</span>
          </label>
          {state.checkBlocklists && (
            <div className="space-y-2">
              <Label htmlFor="emailBlocklists">{t("misc.emailBlocklists")}</Label>
              <Textarea
                id="emailBlocklists"
                rows={3}
                placeholder={"zen.spamhaus.org\nbl.spamcop.net"}
                value={state.blocklists}
                onChange={(e) => onChange({ ...state, blocklists: e.target.value })}
                data-testid="email-blocklists-input"
              />
              <p className="text-xs text-muted-foreground">{t("misc.emailBlocklistsHelp")}</p>
            </div>
          )}
        </div>
      </CollapsibleSection>
    </>
  );
}

// ── Private location liveness (passive, system-created) ──
// Spec 2026-09-25-05. SolidPing creates one per private location; the form
// only ever edits it, and the location it watches is read-only (the server
// refuses a change too). The shared form omits `config` from a passive
// check's edit payload, so the region is never resubmitted.
export interface PrivateLocationState {
  region: string;
}

export const privateLocationModule: CheckTypeModule<PrivateLocationState> = {
  types: ["private-location"],
  ownedKeys: ["region"],
  fromConfig: (config) => ({ region: getConfigField(config, "region") }),
  toConfig: (state) => ({
    config: { region: state.region },
    errors: state.region ? [] : [{ name: "region", message: validationMessage("regionRequired") }],
  }),
  Fields: PrivateLocationFields,
};

function PrivateLocationFields({ state }: CheckTypeFieldsProps<PrivateLocationState>) {
  const { t } = useTranslation("checks");
  return (
    <div className="space-y-2">
      <Label htmlFor="privateLocationRegion">{t("misc.privateLocationRegion")}</Label>
      {/* eslint-disable-next-line secret-local/require-secret-input -- a region name, not a credential */}
      <Input
        id="privateLocationRegion"
        value={state.region}
        disabled
        readOnly
        data-testid="check-private-location-region"
      />
      <p className="text-sm text-muted-foreground">{t("misc.privateLocationHelp")}</p>
    </div>
  );
}
