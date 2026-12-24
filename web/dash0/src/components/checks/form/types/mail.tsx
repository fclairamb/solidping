import { useTranslation } from "react-i18next";
import { cn } from "@/lib/utils";
import { NO_CAPTURE_CLASS } from "@/lib/no-capture";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Checkbox } from "@/components/ui/checkbox";
import { Switch } from "@/components/ui/switch";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { getFieldError } from "@/hooks/use-check-validation";
import { useChecks } from "@/api/hooks";
import { useEmailAddressDomain, emailCheckAddress } from "@/api/email-inbox";
import { checkLabel } from "@/components/checks/tunnel";
import type { CheckTypeModule } from "./index";
import type { CheckConfig, CheckTypeFieldsProps, FieldErrors } from "./common";
import { getConfigField, validationMessage } from "./common";
import { useCheckFormFields } from "./context";
import {
  SocketTargetSwitch,
  socketRequired,
  useShowTargetSwitch,
  type SocketTargetMode,
} from "./socket-target";
import { fieldErrorId, fieldErrorProps } from "./field-error";

const hostRequired = (host: string): FieldErrors =>
  host ? [] : [{ name: "host", message: validationMessage("hostRequired") }];

// smtpSendModeErrors validates the send-mode fields on top of the plain
// host requirement — mail_from and delivery_to are only required when send
// mode itself is on. Revised design (2026-08-19): delivery_to is the
// operative recipient field; delivery_check_uid is optional bonus metadata
// and never required.
function smtpSendModeErrors(state: SmtpState): FieldErrors {
  const errors =
    state.targetMode === "socket"
      ? socketRequired(state.socket)
      : hostRequired(state.host);
  if (!state.sendEmail) return errors;
  if (!state.mailFrom) {
    errors.push({
      name: "mail_from",
      message: validationMessage("mailFromRequired"),
    });
  }
  if (!state.deliveryTo) {
    errors.push({
      name: "delivery_to",
      message: validationMessage("deliveryCheckRequired"),
    });
  }
  return errors;
}

// ── SMTP ──
export interface SmtpState {
  targetMode: SocketTargetMode;
  socket: string;
  host: string;
  port: string;
  startTLS: boolean;
  tlsVerify: boolean;
  checkAuth: boolean;
  ehloDomain: string;
  expectGreeting: string;
  username: string;
  password: string;
  // Send mode: submits a real, system-generated probe email through the
  // monitored server, addressed to deliveryTo. Revised design (2026-08-19,
  // superseding the original reference-only design): deliveryTo is the
  // OPERATIVE recipient address, stored directly rather than resolved from a
  // reference at dispatch time — see the backend SMTPConfig.DeliveryTo doc
  // comment. deliveryCheckUid is optional bonus metadata (attribution + the
  // dashboard's pairing links only); the picker below still drives the UI,
  // it just now populates both fields from the chosen check.
  sendEmail: boolean;
  mailFrom: string;
  deliveryTo: string;
  deliveryCheckUid: string;
}

export const smtpModule: CheckTypeModule<SmtpState> = {
  types: ["smtp"],
  ownedKeys: [
    "host",
    "port",
    "socket",
    "starttls",
    "tls_verify",
    "check_auth",
    "ehlo_domain",
    "expect_greeting",
    "username",
    "password",
    "send_email",
    "mail_from",
    "delivery_to",
    "delivery_check_uid",
  ],
  fromConfig: (config) => ({
    targetMode: getConfigField(config, "socket") ? "socket" : "host",
    socket: getConfigField(config, "socket"),
    host: getConfigField(config, "host"),
    port: getConfigField(config, "port"),
    startTLS: getConfigField(config, "starttls") === "true",
    tlsVerify: getConfigField(config, "tls_verify") === "true",
    checkAuth: getConfigField(config, "check_auth") === "true",
    ehloDomain: getConfigField(config, "ehlo_domain"),
    expectGreeting: getConfigField(config, "expect_greeting"),
    username: getConfigField(config, "username"),
    password: getConfigField(config, "password"),
    sendEmail: getConfigField(config, "send_email") === "true",
    mailFrom: getConfigField(config, "mail_from"),
    deliveryTo: getConfigField(config, "delivery_to"),
    deliveryCheckUid: getConfigField(config, "delivery_check_uid"),
  }),
  toConfig: (state) => {
    const cfg: CheckConfig = {};
    const socketMode = state.targetMode === "socket";
    if (socketMode) {
      if (state.socket) cfg.socket = state.socket;
    } else {
      if (state.host) cfg.host = state.host;
      if (state.port) cfg.port = parseInt(state.port, 10);
      if (state.startTLS) cfg.starttls = true;
      if (state.tlsVerify) cfg.tls_verify = true;
    }
    if (state.ehloDomain) cfg.ehlo_domain = state.ehloDomain;
    if (state.expectGreeting) cfg.expect_greeting = state.expectGreeting;
    if (state.checkAuth) cfg.check_auth = true;
    if (state.username) cfg.username = state.username;
    if (state.password) cfg.password = state.password;
    if (state.sendEmail) {
      cfg.send_email = true;
      if (state.mailFrom) cfg.mail_from = state.mailFrom;
      if (state.deliveryTo) cfg.delivery_to = state.deliveryTo;
      if (state.deliveryCheckUid)
        cfg.delivery_check_uid = state.deliveryCheckUid;
    }
    return { config: cfg, errors: smtpSendModeErrors(state) };
  },
  Fields: SmtpFields,
};

function SmtpFields({
  state,
  onChange,
  errors,
}: CheckTypeFieldsProps<SmtpState>) {
  const { t } = useTranslation("checks");
  const showSwitch = useShowTargetSwitch(state.targetMode);
  const socketMode = showSwitch && state.targetMode === "socket";
  return (
    <>
      {showSwitch && (
        <SocketTargetSwitch
          prefix="smtp"
          mode={state.targetMode}
          socket={state.socket}
          placeholder="/run/postfix/submission.sock"
          errors={errors}
          onModeChange={(targetMode) => onChange({ ...state, targetMode })}
          onSocketChange={(socket) => onChange({ ...state, socket })}
        />
      )}
      {!socketMode && (
        <div className="space-y-2">
          <Label>{t("form.host")}</Label>
          <div className="flex gap-2">
            <Input
              id="host"
              type="text"
              placeholder="mail.example.com"
              value={state.host}
              onChange={(e) => onChange({ ...state, host: e.target.value })}
              className="flex-1"
              data-testid="check-host-input"
            />
            <Input
              id="port"
              type="number"
              placeholder="25"
              value={state.port}
              onChange={(e) => onChange({ ...state, port: e.target.value })}
              className="w-24"
              data-testid="check-port-input"
            />
          </div>
        </div>
      )}
      <div className="space-y-3">
        {!socketMode && (
          <label className="flex items-center gap-2">
            <Checkbox
              checked={state.startTLS}
              onCheckedChange={(v) =>
                onChange({ ...state, startTLS: v === true })
              }
              data-testid="check-starttls-checkbox"
            />
            <span className="text-sm">{t("mail.useStarttls")}</span>
          </label>
        )}
        {!socketMode && (
          <label className="flex items-center gap-2">
            <Checkbox
              checked={state.tlsVerify}
              onCheckedChange={(v) =>
                onChange({ ...state, tlsVerify: v === true })
              }
              data-testid="check-tls-verify-checkbox"
            />
            <span className="text-sm">{t("form.verifyTlsCertificate")}</span>
          </label>
        )}
        <label className="flex items-center gap-2">
          <Checkbox
            checked={state.checkAuth}
            onCheckedChange={(v) =>
              onChange({ ...state, checkAuth: v === true })
            }
            data-testid="check-auth-checkbox"
          />
          <span className="text-sm">{t("mail.checkAuthSupport")}</span>
        </label>
      </div>
      <div className="space-y-2">
        <Label htmlFor="ehloDomain">{t("mail.ehloDomainOptional")}</Label>
        <Input
          id="ehloDomain"
          type="text"
          placeholder="example.com"
          value={state.ehloDomain}
          onChange={(e) => onChange({ ...state, ehloDomain: e.target.value })}
          data-testid="check-ehlo-domain-input"
        />
      </div>
      <div className="space-y-2">
        <Label htmlFor="expectGreeting">
          {t("mail.expectedGreetingOptional")}
        </Label>
        <Input
          id="expectGreeting"
          type="text"
          placeholder="220"
          value={state.expectGreeting}
          onChange={(e) =>
            onChange({ ...state, expectGreeting: e.target.value })
          }
          data-testid="check-expect-greeting-input"
        />
      </div>
      <div className="flex gap-4">
        <div className="space-y-2 flex-1">
          <Label htmlFor="username">
            {t("mail.usernameOptionalAuthPlain")}
          </Label>
          <Input
            id="username"
            type="text"
            placeholder="user@example.com"
            value={state.username}
            onChange={(e) => onChange({ ...state, username: e.target.value })}
            data-testid="check-username-input"
          />
        </div>
        <div className="space-y-2 flex-1">
          <Label htmlFor="password">{t("form.passwordOptional")}</Label>
          <Input
            id="password"
            type="password"
            value={state.password}
            onChange={(e) => onChange({ ...state, password: e.target.value })}
            data-testid="check-password-input"
          />
        </div>
      </div>
      <SmtpSendModeFields state={state} onChange={onChange} errors={errors} />
    </>
  );
}

// SmtpSendModeFields renders the send-mode toggle and, when enabled, the
// mail_from input and the same-org email-check picker. The picker remains
// the way users choose a delivery target — it just now populates deliveryTo
// (the operative recipient) from the chosen check's token + the instance's
// inbox domain, alongside deliveryCheckUid (bonus metadata for the pairing
// links). Per the spec's resolved open question: no "create a delivery check
// for me" affordance anywhere here — the picker only, plain text when the
// org has none yet.
function SmtpSendModeFields({
  state,
  onChange,
  errors,
}: CheckTypeFieldsProps<SmtpState>) {
  const { t } = useTranslation("checks");
  const { org } = useCheckFormFields();
  const { data: emailChecks } = useChecks(org, { type: "email", limit: 100 });
  const { data: emailDomain } = useEmailAddressDomain();
  const candidates = emailChecks ?? [];

  function selectDeliveryCheck(uid: string) {
    const check = candidates.find((c) => c.uid === uid);
    const token =
      typeof check?.config?.["token"] === "string" ? check.config["token"] : "";
    const deliveryTo =
      token && emailDomain ? emailCheckAddress(token, emailDomain) : "";
    onChange({ ...state, deliveryCheckUid: uid, deliveryTo });
  }

  return (
    <div
      className="space-y-3 rounded-md border p-3"
      data-testid="check-smtp-send-mode-section"
    >
      <label className="flex items-center gap-2">
        <Switch
          checked={state.sendEmail}
          onCheckedChange={(sendEmail) => onChange({ ...state, sendEmail })}
          data-testid="check-smtp-send-email-switch"
        />
        <span className="text-sm font-medium">{t("mail.sendProbeEmail")}</span>
      </label>
      <p className="text-xs text-muted-foreground">
        {t("mail.sendProbeEmailHelp")}
      </p>
      {state.sendEmail && (
        <>
          <div className="space-y-2">
            <Label htmlFor="smtp-mail-from">{t("mail.mailFrom")}</Label>
            <Input {...fieldErrorProps(errors, "mail_from")}
              id="smtp-mail-from"
              type="text"
              placeholder="prober@example.com"
              value={state.mailFrom}
              onChange={(e) => onChange({ ...state, mailFrom: e.target.value })}
              className={cn(
                getFieldError(errors, "mail_from") && "border-destructive",
              )}
              data-testid="check-smtp-mail-from-input"
            />
            {getFieldError(errors, "mail_from") && (
              <p id={fieldErrorId("mail_from")} className="text-xs text-destructive">{getFieldError(errors, "mail_from")}</p>
            )}
          </div>
          <div className="space-y-2">
            <Label htmlFor="smtp-delivery-check">
              {t("mail.deliveryCheck")}
            </Label>
            {!emailDomain ? (
              <Alert variant="destructive">
                <AlertDescription>
                  {t("mail.emailInboxNotConfigured")}
                </AlertDescription>
              </Alert>
            ) : candidates.length === 0 ? (
              <Alert data-testid="check-smtp-no-email-checks">
                <AlertDescription>
                  {t("mail.noEmailChecksYet")}
                </AlertDescription>
              </Alert>
            ) : (
              <Select
                value={state.deliveryCheckUid}
                onValueChange={selectDeliveryCheck}
              >
                <SelectTrigger
                  id="smtp-delivery-check"
                  data-testid="check-smtp-delivery-select"
                >
                  <SelectValue
                    placeholder={t("mail.selectEmailCheckPlaceholder")}
                  />
                </SelectTrigger>
                <SelectContent>
                  {candidates.map((check) => (
                    <SelectItem key={check.uid} value={check.uid}>
                      {checkLabel(check)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
            {state.deliveryTo && (
              <p
                className={`text-xs text-muted-foreground ${NO_CAPTURE_CLASS}`}
                data-testid="check-smtp-delivery-to"
              >
                {t("mail.probeEmailAddressedTo", { address: state.deliveryTo })}
              </p>
            )}
            {getFieldError(errors, "delivery_to") && (
              <p id={fieldErrorId("delivery_to")} className="text-xs text-destructive">{getFieldError(errors, "delivery_to")}</p>
            )}
          </div>
        </>
      )}
    </div>
  );
}

// ── POP3 / IMAP ──
export interface MailboxState {
  host: string;
  port: string;
  tls: boolean;
  startTLS: boolean;
  username: string;
  password: string;
}

export const mailboxModule: CheckTypeModule<MailboxState> = {
  types: ["pop3", "imap"],
  ownedKeys: ["host", "port", "tls", "starttls", "username", "password"],
  fromConfig: (config) => ({
    host: getConfigField(config, "host"),
    port: getConfigField(config, "port"),
    tls: getConfigField(config, "tls") === "true",
    startTLS: getConfigField(config, "starttls") === "true",
    username: getConfigField(config, "username"),
    password: getConfigField(config, "password"),
  }),
  toConfig: (state) => {
    const cfg: CheckConfig = {};
    if (state.host) cfg.host = state.host;
    if (state.port) cfg.port = parseInt(state.port, 10);
    if (state.tls) cfg.tls = true;
    if (state.startTLS) cfg.starttls = true;
    if (state.username) cfg.username = state.username;
    if (state.password) cfg.password = state.password;
    return { config: cfg, errors: hostRequired(state.host) };
  },
  Fields: MailboxFields,
};

function MailboxFields({
  state,
  onChange,
  errors,
}: CheckTypeFieldsProps<MailboxState>) {
  // D2: selecting the implicit-TLS well-known port (993 IMAP / 995 POP3)
  // auto-checks the TLS toggle; unchecking TLS restores the plaintext port as
  // the placeholder. Purely client-side guidance — the server derives
  // independently regardless of what the client sends.
  const { t } = useTranslation("checks");
  const { type } = useCheckFormFields();
  const implicitTLSPort = type === "pop3" ? "995" : "993";
  const plaintextPort = type === "pop3" ? "110" : "143";
  return (
    <>
      <div className="space-y-2">
        <Label>{t("form.host")}</Label>
        <div className="flex gap-2">
          <Input {...fieldErrorProps(errors, "host")}
            id="host"
            type="text"
            placeholder="mail.example.com"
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
            placeholder={state.tls ? implicitTLSPort : plaintextPort}
            value={state.port}
            onChange={(e) => {
              const value = e.target.value;
              onChange({
                ...state,
                port: value,
                tls:
                  value === implicitTLSPort && !state.startTLS
                    ? true
                    : state.tls,
              });
            }}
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
            checked={state.tls}
            onCheckedChange={(v) => onChange({ ...state, tls: v === true })}
            data-testid="check-tls-checkbox"
          />
          <span className="text-sm">{t("mail.useImplicitTls")}</span>
        </label>
        {(state.tls || state.port === implicitTLSPort) && (
          <p
            className="text-xs text-muted-foreground"
            data-testid="check-implicit-tls-hint"
          >
            {t("mail.implicitTlsPortHint", { port: implicitTLSPort })}
          </p>
        )}
        <label className="flex items-center gap-2">
          <Checkbox
            checked={state.startTLS}
            onCheckedChange={(v) =>
              onChange({ ...state, startTLS: v === true })
            }
            data-testid="check-starttls-checkbox"
          />
          <span className="text-sm">{t("mail.useStarttls")}</span>
        </label>
      </div>
      <div className="space-y-2">
        <Label htmlFor="username">{t("form.usernameOptional")}</Label>
        <Input
          id="username"
          type="text"
          placeholder="user"
          value={state.username}
          onChange={(e) => onChange({ ...state, username: e.target.value })}
          data-testid="check-username-input"
        />
      </div>
      <div className="space-y-2">
        <Label htmlFor="password">{t("form.passwordOptional")}</Label>
        <Input
          id="password"
          type="password"
          value={state.password}
          onChange={(e) => onChange({ ...state, password: e.target.value })}
          data-testid="check-password-input"
        />
      </div>
    </>
  );
}
