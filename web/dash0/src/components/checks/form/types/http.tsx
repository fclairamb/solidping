import { useTranslation } from "react-i18next";
import { Plus, Trash2 } from "lucide-react";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { KeyValueRows } from "@/components/ui/key-value-rows";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { TokenChipsInput } from "@/components/shared/token-chips-input";
import {
  dedupeStatusPatterns,
  isValidStatusPattern,
  normalizeStatusPattern,
} from "@/lib/http-status";
import { getFieldError } from "@/hooks/use-check-validation";
import {
  JsonAssertionEditor,
  BodyAssertionEditor,
  HeaderAssertionEditor,
  type AssertionNode,
} from "@/components/checks/json-assertion-editor";
import type { CheckTypeModule } from "./index";
import type { CheckConfig, CheckTypeFieldsProps, FieldErrors } from "./common";
import { getConfigField, validationMessage } from "./common";
import { useCheckFormFields } from "./context";
import { useLocalSocketOffered } from "../local-socket";
import { fieldErrorId, fieldErrorProps } from "./field-error";

export type HttpVersion = "1.1" | "2" | "3";

// The select's options. "3" is disabled on a tunneled check, mirroring the
// server's validation (QUIC runs over UDP, the SSH tunnel forwards TCP only).
export function httpVersionOptions(
  tunneled: boolean,
): { value: HttpVersion; labelKey: string; disabled: boolean }[] {
  return [
    { value: "1.1", labelKey: "http.httpVersion11", disabled: false },
    { value: "2", labelKey: "http.httpVersion2", disabled: false },
    { value: "3", labelKey: "http.httpVersion3", disabled: tunneled },
  ];
}

// A YAML manifest may store the version as a number (2, 1.1), so both shapes
// are read. Anything unknown reads as the default, like the server.
function seedHttpVersion(raw: unknown): HttpVersion {
  const value = typeof raw === "number" ? String(raw) : raw;
  return value === "2" || value === "3" ? value : "1.1";
}

export interface HttpState {
  url: string;
  method: string;
  // A list of exact codes ("200") and/or NXX wildcards ("4XX"). Always
  // normalized (trimmed + uppercased) and de-duplicated — see
  // dedupeStatusPatterns. Never empty in practice: fromConfig defaults it to
  // ["2XX"] (the server default) when the config carries neither status key.
  expectedStatusCodes: string[];
  username: string;
  password: string;
  secretHeaders: { key: string; value: string }[];
  // Both default to true (today's behavior). false is the only value ever
  // written to config — see toConfig — matching the server's omit-at-default
  // GetConfig style.
  verifySsl: boolean;
  followRedirects: boolean;
  // Gates which followed redirect hop is allowed: "any" (default, implicit —
  // never written to config, matching the server's omit-at-default GetConfig)
  // or "same-host" (refuse a hop whose host differs from the previous one).
  redirectHostPolicy: "any" | "same-host";
  // URL the redirect chain must end on ("" = not asserted). Only meaningful
  // with followRedirects on; toConfig drops it otherwise.
  expectedFinalUrl: string;
  // The HTTP version the target must speak. "1.1" is the default and is never
  // written to config (the server omits it at default too). "3" is refused on
  // a tunneled check: the SSH tunnel only carries TCP.
  httpVersion: HttpVersion;
  // Opt-in capture of what the probe received when the check FAILS, kept as
  // incident diagnostics. Defaults to false (off) — unlike the two above, whose
  // default is on — because a response body can contain PII or session
  // material. Only `true` is ever written to config, mirroring the server's
  // omit-at-default GetConfig.
  captureFailureResponse: boolean;
  // Keep the connection open between probes (issue 1291). Only written when
  // on, and only for GET/HEAD without a Unix socket: the server refuses it
  // otherwise.
  reuseConnections: boolean;
  // Unix socket the request is sent through ("" = none). The url keeps its
  // role: path and query are the request, host the Host header.
  unixSocket: string;
  // Per-section dirty flags. Secrets are never returned by GET, so an untouched
  // section's inputs are empty and MUST NOT be serialized — omitting the keys is
  // what makes the server's preserve-absent-secrets merge keep the stored
  // values. Sending them anyway is what used to wipe secret headers on every
  // edit. Each flag is seeded by `fromConfig` from whether the config actually
  // carried those values, and set by the inputs' own onChange.
  authDirty: boolean;
  headersDirty: boolean;
  // The JSONPath assertion AST (assertion leaf or and/or group), or null when
  // no assertion is configured. Unlike the secret fields above this is a
  // public config key — it always comes back on GET, so no dirty flag is
  // needed: toConfig writes it whenever non-null and omits the key otherwise,
  // and an absent key is what actually clears a stored value (it isn't a
  // secret field, so the server's PATCH-merge drops any public key missing
  // from the submitted config — see toConfig below).
  jsonPathAssertions: AssertionNode | null;
  // The plain-text body assertion AST, or null when none is configured. Same
  // shape and same omit-to-clear rules as jsonPathAssertions above; the
  // difference is the subject — the raw response body rather than a JSONPath
  // query result — so leaves carry no `path`.
  bodyAssertions: AssertionNode | null;
  headerAssertions: AssertionNode | null;
  // Request body. Public, round-trips on GET, so no dirty flag: written
  // whenever non-empty, cleared by emptying the textarea. Deliberately written
  // even when the method is GET/HEAD (where the editor is hidden) so switching
  // method to GET and back does not destroy a body the user may still want —
  // the backend ignores a body on a GET probe.
  body: string;
  // Plain (non-secret) request headers. Unlike secretHeaders these come back
  // on GET, so there is no dirty flag either: an empty editor omits the key,
  // which is what clears the stored value.
  headers: { key: string; value: string }[];
}

// METHODS_WITHOUT_BODY are the verbs whose probe never carries a request body,
// so the body editor is hidden for them (hidden, not cleared — see HttpState).
const METHODS_WITHOUT_BODY = ["GET", "HEAD"];

// seedExpectedStatusCodes implements the fromConfig precedence from spec
// 2026-07-21-02: prefer the new expectedStatusCodes list; else fall back to
// the legacy single expectedStatus int as one exact chip; else default to
// the implicit ["2XX"] (any 2xx, the server default).
// The server resolves both spellings of both keys (checkhttp's resolveKey), so
// a check created through the API/CLI/manifest may well carry the snake_case
// one; reading only the camelCase spelling seeded the default ["2XX"], which
// toConfig then omitted as implicit — silently widening the check's contract.
function seedExpectedStatusCodes(config: CheckConfig): string[] {
  const rawCodes = config.expectedStatusCodes ?? config.expected_status_codes;
  if (Array.isArray(rawCodes) && rawCodes.length > 0) {
    const deduped = dedupeStatusPatterns(rawCodes.map(String));
    if (deduped.length > 0) return deduped;
  }
  const legacy = config.expectedStatus ?? config.expected_status;
  if (legacy !== undefined && legacy !== null && String(legacy) !== "") {
    const deduped = dedupeStatusPatterns([String(legacy)]);
    if (deduped.length > 0) return deduped;
  }
  return ["2XX"];
}

// seedJsonPathAssertions reads the assertion tree from config, preferring the
// canonical camelCase key over the snake_case alias the server also resolves
// on read (the reverse priority of captureFailureResponse, whose canonical
// key is snake_case — see HTTPConfig.GetConfig, which only ever emits
// `jsonPathAssertions`). Anything that isn't a plain object is treated as
// absent rather than throwing, matching the form's generally lenient seeding.
function seedJsonPathAssertions(config: CheckConfig): AssertionNode | null {
  const raw = config.jsonPathAssertions ?? config.json_path_assertions;
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
  return raw as AssertionNode;
}

// seedBodyAssertions is the same seeding for the body-assertion tree. The
// server emits only `bodyAssertions`; the snake_case alias is read too because
// FromMap accepts it, so a config-as-code file spelled that way must not lose
// its assertion the first time the form saves the check.
function seedBodyAssertions(config: CheckConfig): AssertionNode | null {
  const raw = config.bodyAssertions ?? config.body_assertions;
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
  return raw as AssertionNode;
}

// seedHeaderAssertions seeds the response-header assertion tree, reading both
// spellings like seedBodyAssertions.
function seedHeaderAssertions(config: CheckConfig): AssertionNode | null {
  const raw = config.headerAssertions ?? config.header_assertions;
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
  return raw as AssertionNode;
}

// seedHeaderRows turns a config header map into editor rows, tolerating a
// missing or malformed value the same lenient way the rest of the seeding does.
function seedHeaderRows(raw: unknown): { key: string; value: string }[] {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return [];
  return Object.entries(raw as Record<string, unknown>).map(([key, value]) => ({
    key,
    value: value === undefined || value === null ? "" : String(value),
  }));
}

export function httpFromConfig(config: CheckConfig): HttpState {
  const rawHeaders = config.secretHeaders;
  const hasHeaders =
    !!rawHeaders &&
    typeof rawHeaders === "object" &&
    !Array.isArray(rawHeaders);
  const secretHeaders = hasHeaders
    ? Object.entries(rawHeaders as Record<string, string>).map(
        ([key, value]) => ({ key, value }),
      )
    : [];
  const username = getConfigField(config, "username");
  const password = getConfigField(config, "password");
  // Both keys are only ever stored at their non-default (false) value — see
  // toConfig — so anything other than a literal `false` (absent, true, or a
  // malformed value) means "on", matching the server's default.
  //
  // The snake_case fallback is load-bearing, not cosmetic: the server resolves
  // both spellings (checkhttp's resolveKey), and reading only the camelCase one
  // seeded `true` for a check stored with `verify_ssl: false`, which toConfig
  // then omitted as the default — silently turning TLS verification back ON on
  // the next UI save. Same class of loss as the keys this spec is named after,
  // except this one weakens a security control.
  const verifySsl = (config.verifySsl ?? config.verify_ssl) !== false;
  const followRedirects =
    (config.followRedirects ?? config.follow_redirects) !== false;
  // Any value other than the literal "same-host" (absent, "any", or
  // malformed) means the default — matching the server's own fallback for an
  // absent/empty key.
  const rawRedirectHostPolicy =
    config.redirectHostPolicy ?? config.redirect_host_policy;
  const redirectHostPolicy: HttpState["redirectHostPolicy"] =
    rawRedirectHostPolicy === "same-host" ? "same-host" : "any";
  const rawExpectedFinalUrl =
    config.expectedFinalUrl ?? config.expected_final_url;
  const expectedFinalUrl =
    typeof rawExpectedFinalUrl === "string" ? rawExpectedFinalUrl : "";
  // Canonical key is snake_case (the server accepts the camelCase alias on
  // read but always re-emits the snake one), so read both and prefer the
  // canonical spelling.
  const captureFailureResponse =
    config.capture_failure_response === true ||
    config.captureFailureResponse === true;
  return {
    url: getConfigField(config, "url"),
    method: getConfigField(config, "method") || "GET",
    expectedStatusCodes: seedExpectedStatusCodes(config),
    username,
    password,
    secretHeaders,
    verifySsl,
    followRedirects,
    redirectHostPolicy,
    expectedFinalUrl,
    httpVersion: seedHttpVersion(config.httpVersion),
    captureFailureResponse,
    reuseConnections: config.reuseConnections === true,
    unixSocket: getConfigField(config, "unix_socket"),
    jsonPathAssertions: seedJsonPathAssertions(config),
    bodyAssertions: seedBodyAssertions(config),
    headerAssertions: seedHeaderAssertions(config),
    body: getConfigField(config, "body"),
    headers: seedHeaderRows(config.headers),
    // Seeding matters three ways: a legacy row's username is public and comes
    // back, so it round-trips and folds into `basicAuth` on save; a prefill link
    // (`?username=probe`) must submit what it prefilled; and on a deployment
    // running the plaintext fallback the values do come back.
    authDirty: !!username || !!password,
    headersDirty: secretHeaders.length > 0,
  };
}

/** reuseConnections is only available for GET and HEAD, without a socket. */
export function canReuseConnections(state: HttpState): boolean {
  return (
    (state.method === "GET" || state.method === "HEAD") &&
    state.unixSocket.trim() === ""
  );
}

export function httpToConfig(state: HttpState): {
  config: CheckConfig;
  errors: FieldErrors;
} {
  const cfg: CheckConfig = {};
  if (state.url) cfg.url = state.url;
  if (state.method && state.method !== "GET") cfg.method = state.method;
  // The default ["2XX"] (or an empty list) stays implicit: omit both status
  // keys, the server then accepts any 2xx. An explicit ["200"] is written, or
  // picking 200 would silently save 2XX. Otherwise write the
  // list and never the deprecated `expectedStatus`: toConfig rebuilds the
  // config object from state every time, so a legacy key from a previously
  // saved check drops off automatically the next time this form saves it.
  const codes = state.expectedStatusCodes;
  const isImplicitDefault =
    codes.length === 0 || (codes.length === 1 && codes[0] === "2XX");
  if (!isImplicitDefault) {
    cfg.expectedStatusCodes = codes;
  }
  if (state.authDirty) {
    if (state.username || state.password) {
      // The server folds this pair into the encrypted `basicAuth` key.
      if (state.username) cfg.username = state.username;
      if (state.password) cfg.password = state.password;
    } else {
      // Touched and emptied → explicitly clear the stored credential.
      cfg.basicAuth = null;
    }
  }
  if (state.headersDirty) {
    const shMap: Record<string, string> = {};
    for (const { key, value } of state.secretHeaders) {
      if (key) shMap[key] = value;
    }
    // An explicit {} clears; when the section is untouched the key is absent
    // entirely and the stored headers are preserved.
    cfg.secretHeaders = shMap;
  }
  // Only the non-default (false) value is ever written, matching the
  // server's GetConfig omit-at-default style — an unset/true config
  // round-trips without ever writing the key.
  if (!state.verifySsl) cfg.verifySsl = false;
  if (!state.followRedirects) cfg.followRedirects = false;
  // Only the non-default ("same-host") value is ever written, matching the
  // server's own omit-at-default GetConfig style.
  if (state.redirectHostPolicy === "same-host") {
    cfg.redirectHostPolicy = "same-host";
  }
  // The server rejects expectedFinalUrl with redirects off, so the key is
  // dropped together with the hidden field.
  if (state.followRedirects && state.expectedFinalUrl.trim() !== "") {
    cfg.expectedFinalUrl = state.expectedFinalUrl.trim();
  }
  if (state.httpVersion !== "1.1") cfg.httpVersion = state.httpVersion;
  // Written only when opted in, under the canonical snake_case key.
  if (state.captureFailureResponse) cfg.capture_failure_response = true;
  if (state.reuseConnections && canReuseConnections(state)) {
    cfg.reuseConnections = true;
  }
  if (state.unixSocket.trim() !== "") cfg.unix_socket = state.unixSocket.trim();
  // Not a secret field (see HttpState.jsonPathAssertions), so — like
  // expectedStatusCodes above — omitting the key is itself what clears a
  // stored value: the server's PATCH-merge drops any public key absent from
  // the submitted config rather than preserving it.
  if (state.jsonPathAssertions) {
    cfg.jsonPathAssertions = state.jsonPathAssertions;
  }
  // Same omit-to-clear rule, under the canonical camelCase key the server
  // emits. `bodyAssertions` is in ownedKeys, so it is a MODELED key: the
  // passthrough will not resurrect a value this form just cleared.
  if (state.bodyAssertions) {
    cfg.bodyAssertions = state.bodyAssertions;
  }
  // Same omit-to-clear rule. `headers_pattern` stays unowned (survives a save).
  if (state.headerAssertions) {
    cfg.headerAssertions = state.headerAssertions;
  }
  // Same omit-to-clear rule as jsonPathAssertions: both are public keys that
  // round-trip on GET, so writing them only when non-empty is what lets the
  // user clear them. The body is written regardless of method — see HttpState.
  if (state.body) cfg.body = state.body;
  const headerMap: Record<string, string> = {};
  for (const { key, value } of state.headers) {
    if (key) headerMap[key] = value;
  }
  if (Object.keys(headerMap).length > 0) cfg.headers = headerMap;
  const errors: FieldErrors = [];
  if (!state.url) errors.push({ name: "url", message: validationMessage("urlRequired") });
  // Invalid chips block save with a field-scoped error, the same mechanism
  // the URL-required check above uses (see check-form.tsx's
  // `serialized.errors` / `blockingErrors`) — the chip itself is also flagged
  // destructive-red by TokenChipsInput, but that's a live hint, not what
  // gates the actual submit.
  const invalidCodes = codes.filter((code) => !isValidStatusPattern(code));
  if (invalidCodes.length > 0) {
    errors.push({
      name: "expectedStatusCodes",
      message: validationMessage("invalidStatusCodes", {
        count: invalidCodes.length,
        codes: invalidCodes.join(", "),
      }),
    });
  }
  return { config: cfg, errors };
}

// HttpRequestLine is the method + URL row, shared with the health check form.
export function HttpRequestLine({
  state,
  onChange,
  errors,
}: CheckTypeFieldsProps<HttpState>) {
  const { t } = useTranslation("checks");
  return (
    <>
      <div className="space-y-2">
        <Label>{t("http.request")}</Label>
        <div className="flex gap-2">
          <Select
            value={state.method}
            onValueChange={(method) => onChange({ ...state, method })}
          >
            <SelectTrigger aria-label={t("http.requestMethod")} className="w-28" data-testid="check-method-select">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {[
                "GET",
                "POST",
                "PUT",
                "PATCH",
                "QUERY",
                "DELETE",
                "HEAD",
                "OPTIONS",
              ].map((m) => (
                <SelectItem key={m} value={m}>
                  {m}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Input {...fieldErrorProps(errors, "url")}
            id="url"
            type="url"
            placeholder="https://example.com"
            value={state.url}
            onChange={(e) => onChange({ ...state, url: e.target.value })}
            className={cn(
              "flex-1",
              getFieldError(errors, "url") && "border-destructive",
            )}
            data-testid="check-url-input"
          />
        </div>
        {getFieldError(errors, "url") && (
          <p id={fieldErrorId("url")} data-testid="check-url-error" className="text-xs text-destructive">
            {getFieldError(errors, "url")}
          </p>
        )}
      </div>
    </>
  );
}

function Fields({ state, onChange, errors }: CheckTypeFieldsProps<HttpState>) {
  const { t } = useTranslation("checks");
  const invalidCodes = state.expectedStatusCodes.filter(
    (code) => !isValidStatusPattern(code),
  );
  const statusCodesError =
    invalidCodes.length > 0
      ? t("form.statusCodeInvalidSummary", "Invalid: {{codes}}", {
          codes: invalidCodes.join(", "),
        })
      : getFieldError(errors, "expected_status_codes");
  return (
    <>
      <HttpRequestLine state={state} onChange={onChange} errors={errors} />
      <div className="space-y-2">
        <Label htmlFor="expectedStatusCodes">{t("http.expectedStatus")}</Label>
        <TokenChipsInput
          id="expectedStatusCodes"
          value={state.expectedStatusCodes}
          onChange={(codes) =>
            onChange({ ...state, expectedStatusCodes: codes })
          }
          aria-invalid={!!statusCodesError}
          aria-describedby={
            statusCodesError ? fieldErrorId("expected_status_codes") : undefined
          }
          validate={isValidStatusPattern}
          normalize={normalizeStatusPattern}
          placeholder="2XX"
          data-testid="check-expected-status-codes"
          invalidTitle={t(
            "form.statusCodeInvalid",
            "Not a valid status code or wildcard (e.g. 200, 4XX)",
          )}
          getRemoveLabel={(code) =>
            t("form.removeStatusCode", "Remove {{code}}", { code })
          }
        />
        <p className="text-xs text-muted-foreground">
          {t(
            "form.expectedStatusCodesHint",
            "Exact codes or ranges: 200, 201, 4XX",
          )}
        </p>
        {statusCodesError && (
          <p
            id={fieldErrorId("expected_status_codes")}
            className="text-xs text-destructive"
            data-testid="check-expected-status-codes-error"
          >
            {statusCodesError}
          </p>
        )}
      </div>
    </>
  );
}

// AuthFields renders the "Authentication & secrets" section body: Basic-Auth
// credentials plus editable secret request headers.
export function HttpAuthFields({
  state,
  onChange,
}: CheckTypeFieldsProps<HttpState>) {
  const { t } = useTranslation("checks");
  const { configPrivateKeys, browserSealed } = useCheckFormFields();
  const { secretHeaders } = state;
  const storedAuth = !!configPrivateKeys?.includes("basicAuth");
  const storedHeaders = !!configPrivateKeys?.includes("secretHeaders");
  const hasNewSecretHeaders = secretHeaders.some(
    (row) => !!row.key || !!row.value,
  );
  // A browser-sealed check stores all its secrets in one blob the server
  // cannot open: clearing one of them means clearing every stored key the
  // form is not replacing in the same save. Do that here so Remove on a
  // sealed check never ends in a refused PATCH; typed replacements are kept.
  const clearBasicAuth = () =>
    onChange({
      ...state,
      username: "",
      password: "",
      authDirty: true,
      ...(browserSealed && storedHeaders && !hasNewSecretHeaders
        ? { secretHeaders: [], headersDirty: true }
        : {}),
    });
  const clearSecretHeaders = () =>
    onChange({
      ...state,
      secretHeaders: [],
      headersDirty: true,
      ...(browserSealed && storedAuth && !state.username && !state.password
        ? { username: "", password: "", authDirty: true }
        : {}),
    });
  return (
    <>
      <div className="space-y-2">
        <div className="flex gap-4">
          <div className="space-y-2 flex-1">
            <Label htmlFor="username">
              {t("http.usernameOptionalBasicAuth")}
            </Label>
            <Input
              id="username"
              type="text"
              placeholder="user"
              data-secret-input
              value={state.username}
              onChange={(e) =>
                onChange({
                  ...state,
                  username: e.target.value,
                  authDirty: true,
                })
              }
              data-testid="check-username-input"
            />
          </div>
          <div className="space-y-2 flex-1">
            <Label htmlFor="password">{t("form.passwordOptional")}</Label>
            <Input
              id="password"
              type="password"
              value={state.password}
              onChange={(e) =>
                onChange({
                  ...state,
                  password: e.target.value,
                  authDirty: true,
                })
              }
              data-testid="check-password-input"
            />
          </div>
        </div>
        {storedAuth && !state.authDirty && (
          <div className="flex flex-wrap items-center gap-2">
            <p
              className="text-xs text-muted-foreground"
              data-testid="basic-auth-encrypted"
            >
              <span className="font-mono tracking-widest">••••</span>{" "}
              <span className="italic">
                {t("http.encryptedEnterNewValues")}
              </span>
            </p>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-7 px-2 text-xs text-destructive"
              onClick={clearBasicAuth}
              data-secret-input
              data-testid="remove-basic-auth-button"
            >
              <Trash2 className="h-3.5 w-3.5 mr-1" />
              {t("http.removeBasicAuth", "Remove basic auth")}
            </Button>
          </div>
        )}
      </div>
      <div className="space-y-2">
        <div>
          <Label>{t("secretHeaders")}</Label>
          <p className="text-xs text-muted-foreground mt-0.5">
            {t("secretHeadersDescription")}
          </p>
        </div>
        {storedHeaders && !state.headersDirty && (
          <div className="flex flex-wrap items-center gap-2">
            <p
              className="text-xs text-muted-foreground"
              data-testid="secret-headers-encrypted"
            >
              <span className="font-mono tracking-widest">••••</span>{" "}
              <span className="italic">
                {t("http.encryptedEnterNewValues")}
              </span>
            </p>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-7 px-2 text-xs text-destructive"
              onClick={clearSecretHeaders}
              data-secret-input
              data-testid="remove-secret-headers-button"
            >
              <Trash2 className="h-3.5 w-3.5 mr-1" />
              {t("http.removeSecretHeaders", "Remove secret headers")}
            </Button>
          </div>
        )}
        {secretHeaders.map((row, idx) => (
          <div key={idx} className="flex gap-2 items-center">
            <Input
              type="text"
              placeholder="Header-Name"
              value={row.key}
              onChange={(e) => {
                const updated = [...secretHeaders];
                updated[idx] = { ...updated[idx], key: e.target.value };
                onChange({
                  ...state,
                  secretHeaders: updated,
                  headersDirty: true,
                });
              }}
              className="flex-1"
              data-secret-input
              data-testid={`secret-header-key-${idx}`}
            />
            <Input
              type="password"
              data-secret-input
              placeholder="value"
              value={row.value}
              onChange={(e) => {
                const updated = [...secretHeaders];
                updated[idx] = { ...updated[idx], value: e.target.value };
                onChange({
                  ...state,
                  secretHeaders: updated,
                  headersDirty: true,
                });
              }}
              className="flex-1"
              data-testid={`secret-header-value-${idx}`}
            />
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="text-destructive shrink-0"
              aria-label={t("common:remove")}
              onClick={() =>
                onChange({
                  ...state,
                  secretHeaders: secretHeaders.filter((_, i) => i !== idx),
                  headersDirty: true,
                })
              }
              data-secret-input
              data-testid={`secret-header-remove-${idx}`}
            >
              <Trash2 className="h-4 w-4" />
            </Button>
          </div>
        ))}
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() =>
            // Adding a blank row is deliberately NOT dirtying: typing into it
            // is. Otherwise a stray click on "add" followed by a save would
            // clear the stored headers.
            onChange({
              ...state,
              secretHeaders: [...secretHeaders, { key: "", value: "" }],
            })
          }
          data-secret-input
          data-testid="add-secret-header-button"
        >
          <Plus className="h-4 w-4 mr-1" />
          {t("addSecretHeader")}
        </Button>
      </div>
    </>
  );
}

// OptionsFields renders the "Advanced" section's HTTP-specific toggles:
// TLS certificate verification and redirect following. Both default on
// (today's hardcoded behavior).
export function HttpOptionsFields(props: CheckTypeFieldsProps<HttpState>) {
  return <HttpOptionsBody {...props} assertions />;
}

// HttpOptionsBody is the Advanced section body. `assertions` shows the
// response assertion editors; the health check hides them because its health
// document is the only thing that judges the response.
export function HttpOptionsBody({
  state,
  onChange,
  errors,
  assertions,
}: CheckTypeFieldsProps<HttpState> & { assertions: boolean }) {
  const { t } = useTranslation("checks");
  const { tunneled, type } = useCheckFormFields();
  const socketOffered = useLocalSocketOffered();
  // A stored socket is always shown, even where it is no longer offered.
  const showSocket =
    type === "http" && (socketOffered || state.unixSocket !== "");
  return (
    <div className="space-y-3">
      {showSocket && (
        <div className="space-y-2">
          <Label htmlFor="http-unix-socket">{t("network.socketPath")}</Label>
          <Input {...fieldErrorProps(errors, "unix_socket")}
            id="http-unix-socket"
            type="text"
            placeholder="/run/app/app.sock"
            value={state.unixSocket}
            onChange={(e) => onChange({ ...state, unixSocket: e.target.value })}
            className={cn(
              "font-mono",
              getFieldError(errors, "unix_socket") && "border-destructive",
            )}
            data-testid="http-unix-socket"
          />
          <p className="text-xs text-muted-foreground">
            {t("network.socketHelp")}
          </p>
          {getFieldError(errors, "unix_socket") && (
            <p id={fieldErrorId("unix_socket")} className="text-xs text-destructive">{getFieldError(errors, "unix_socket")}</p>
          )}
        </div>
      )}
      <div className="space-y-2">
        <Label htmlFor="http-version">{t("http.httpVersion")}</Label>
        <Select
          value={state.httpVersion}
          onValueChange={(value) =>
            onChange({ ...state, httpVersion: value as HttpVersion })
          }
        >
          <SelectTrigger
            id="http-version"
            className="w-56"
            data-testid="check-http-version-select"
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {httpVersionOptions(tunneled).map((option) => (
              <SelectItem
                key={option.value}
                value={option.value}
                disabled={option.disabled}
                data-testid={`check-http-version-${option.value}`}
              >
                {t(option.labelKey)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <p className="text-xs text-muted-foreground">
          {tunneled
            ? t("http.httpVersion3Tunneled")
            : t("http.httpVersionHelp")}
        </p>
      </div>
      <div className="flex items-center gap-2">
        <Switch
          id="http-verify-ssl"
          checked={state.verifySsl}
          onCheckedChange={(verifySsl) => onChange({ ...state, verifySsl })}
          data-testid="check-verify-ssl-switch"
        />
        <Label htmlFor="http-verify-ssl">
          {t("form.verifyTlsCertificate")}
        </Label>
      </div>
      {!state.verifySsl && (
        <p
          className="text-xs text-yellow-700 dark:text-yellow-400"
          data-testid="check-verify-ssl-warning"
        >
          {t("grpc.tlsSkipVerifyWarning")}
        </p>
      )}
      <div className="flex items-center gap-2">
        <Switch
          id="http-follow-redirects"
          checked={state.followRedirects}
          onCheckedChange={(followRedirects) =>
            onChange({ ...state, followRedirects })
          }
          data-testid="check-follow-redirects-switch"
        />
        <Label htmlFor="http-follow-redirects">
          {t("http.followRedirects")}
        </Label>
      </div>
      {!state.followRedirects && (
        <p className="text-xs text-muted-foreground">
          {t("http.followRedirectsOffHelp")}
        </p>
      )}
      {state.followRedirects && (
        <div className="space-y-2 pl-1">
          <Label htmlFor="http-redirect-host-policy">
            {t("http.redirectHostPolicy")}
          </Label>
          <Select
            value={state.redirectHostPolicy}
            onValueChange={(value) =>
              onChange({
                ...state,
                redirectHostPolicy: value as HttpState["redirectHostPolicy"],
              })
            }
          >
            <SelectTrigger
              id="http-redirect-host-policy"
              className="w-56"
              data-testid="check-redirect-host-policy-select"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="any">
                {t("http.redirectHostPolicyAny")}
              </SelectItem>
              <SelectItem value="same-host">
                {t("http.redirectHostPolicySameHost")}
              </SelectItem>
            </SelectContent>
          </Select>
          {state.redirectHostPolicy === "same-host" && (
            <p className="text-xs text-muted-foreground">
              {t("http.redirectHostPolicySameHostHelp")}
            </p>
          )}
          <Label htmlFor="http-expected-final-url">
            {t("http.expectedFinalUrl")}
          </Label>
          <Input {...fieldErrorProps(errors, "expectedFinalUrl")}
            id="http-expected-final-url"
            type="url"
            placeholder="https://www.example.com/"
            value={state.expectedFinalUrl}
            onChange={(e) =>
              onChange({ ...state, expectedFinalUrl: e.target.value })
            }
            className={cn(
              getFieldError(errors, "expectedFinalUrl") &&
                "border-destructive",
            )}
            data-testid="check-expected-final-url-input"
          />
          <p className="text-xs text-muted-foreground">
            {t("http.expectedFinalUrlHelp")}
          </p>
          {getFieldError(errors, "expectedFinalUrl") && (
            <p
              id={fieldErrorId("expectedFinalUrl")}
              className="text-xs text-destructive"
              data-testid="check-expected-final-url-error"
            >
              {getFieldError(errors, "expectedFinalUrl")}
            </p>
          )}
        </div>
      )}
      <div className="flex items-center gap-2">
        <Switch
          id="http-capture-failure-response"
          checked={state.captureFailureResponse}
          onCheckedChange={(captureFailureResponse) =>
            onChange({ ...state, captureFailureResponse })
          }
          data-testid="check-capture-failure-response-switch"
        />
        <Label htmlFor="http-capture-failure-response">
          {t("http.captureFailingResponse")}
        </Label>
      </div>
      {state.captureFailureResponse && (
        <p
          className="text-xs text-yellow-700 dark:text-yellow-400"
          data-testid="check-capture-failure-response-warning"
        >
          {t("http.captureFailingResponseHelp")}
        </p>
      )}
      {canReuseConnections(state) && (
        <>
          <div className="flex items-center gap-2">
            <Switch
              id="http-reuse-connections"
              checked={state.reuseConnections}
              onCheckedChange={(reuseConnections) =>
                onChange({ ...state, reuseConnections })
              }
              data-testid="check-reuse-connections-switch"
            />
            <Label htmlFor="http-reuse-connections">
              {t("http.reuseConnections")}
            </Label>
          </div>
          <p
            className="text-xs text-muted-foreground"
            data-testid="check-reuse-connections-help"
          >
            {t("http.reuseConnectionsHelp")}
          </p>
        </>
      )}
      {!METHODS_WITHOUT_BODY.includes(state.method) && (
        <div className="space-y-2 border-t pt-3">
          <div>
            <Label htmlFor="http-body">
              {t("http.requestBody", "Request body")}
            </Label>
            <p className="text-xs text-muted-foreground mt-0.5">
              {t(
                "http.requestBodyDescription",
                "Sent as-is. Set a Content-Type header to match (e.g. application/json).",
              )}
            </p>
          </div>
          <Textarea
            id="http-body"
            rows={4}
            value={state.body}
            onChange={(e) => onChange({ ...state, body: e.target.value })}
            className="font-mono text-xs"
            data-testid="check-http-body-input"
          />
        </div>
      )}
      <div className="space-y-2 border-t pt-3">
        <div>
          <Label>{t("http.requestHeaders", "Request headers")}</Label>
          <p className="text-xs text-muted-foreground mt-0.5">
            {t(
              "http.requestHeadersDescription",
              "Plain headers, stored and shown in clear. Put API keys and tokens in Secret headers instead.",
            )}
          </p>
        </div>
        <KeyValueRows
          rows={state.headers}
          onChange={(headers) => onChange({ ...state, headers })}
          addLabel={t("http.addRequestHeader", "Add header")}
          keyPlaceholder="Header-Name"
          valuePlaceholder="value"
          removeLabel={(key) =>
            t("http.removeRequestHeader", "Remove {{header}}", {
              header: key || "header",
            })
          }
          testIdPrefix="request-header"
        />
      </div>
      {assertions && (
        <>
      <div className="space-y-2 border-t pt-3">
        <div>
          <Label>{t("jsonAssertions")}</Label>
          <p className="text-xs text-muted-foreground mt-0.5">
            {t(
              "jsonAssertionsDescription",
              "Validate fields in the JSON response body against a JSONPath expression.",
            )}
          </p>
        </div>
        <JsonAssertionEditor
          value={state.jsonPathAssertions}
          onChange={(jsonPathAssertions) =>
            onChange({ ...state, jsonPathAssertions })
          }
        />
      </div>
      <div className="space-y-2 border-t pt-3">
        <div>
          <Label>{t("headerAssertions")}</Label>
          <p className="text-xs text-muted-foreground mt-0.5">
            {t("headerAssertionsDescription")}
          </p>
        </div>
        <HeaderAssertionEditor
          value={state.headerAssertions}
          onChange={(headerAssertions) =>
            onChange({ ...state, headerAssertions })
          }
        />
      </div>
      <div className="space-y-2 border-t pt-3">
        <div>
          <Label>{t("bodyAssertions")}</Label>
          <p className="text-xs text-muted-foreground mt-0.5">
            {t("bodyAssertionsDescription")}
          </p>
        </div>
        <BodyAssertionEditor
          value={state.bodyAssertions}
          onChange={(bodyAssertions) => onChange({ ...state, bodyAssertions })}
        />
      </div>
        </>
      )}
    </div>
  );
}

// httpOptionsSummary drives the "Advanced" section's summary line/customized
// flag for the HTTP-specific toggles above.
export function httpOptionsSummary(state: HttpState): {
  text: string;
  customized: boolean;
} {
  const parts: string[] = [];
  if (state.httpVersion !== "1.1") parts.push(`HTTP/${state.httpVersion}`);
  if (!state.verifySsl) parts.push("TLS verification off");
  if (!state.followRedirects) parts.push("redirects not followed");
  if (state.followRedirects && state.redirectHostPolicy === "same-host")
    parts.push("redirects restricted to same host");
  if (state.followRedirects && state.expectedFinalUrl.trim() !== "")
    parts.push("final URL asserted");
  if (state.captureFailureResponse) parts.push("failure response captured");
  if (state.reuseConnections && canReuseConnections(state))
    parts.push("connection reused");
  if (state.unixSocket.trim() !== "") parts.push("Unix socket");
  if (state.jsonPathAssertions) parts.push("JSON assertions");
  if (state.headerAssertions) parts.push("header assertions");
  if (state.bodyAssertions) parts.push("body assertions");
  if (state.body) parts.push("request body");
  const headerCount = state.headers.filter((h) => h.key).length;
  if (headerCount > 0)
    parts.push(`${headerCount} header${headerCount === 1 ? "" : "s"}`);
  return { text: parts.join(" · "), customized: parts.length > 0 };
}

export const httpModule: CheckTypeModule<HttpState> = {
  types: ["http"],
  // Both spellings of every aliased key: the server's resolveKey accepts the
  // snake_case form, so declaring only the camelCase one would make the
  // passthrough resurrect a snake-spelled value the form just cleared.
  // Deliberately NOT listed (and therefore preserved untouched): body_expect,
  // body_reject, body_pattern, body_pattern_reject, headers_pattern.
  ownedKeys: [
    "url",
    "method",
    "expectedStatus",
    "expected_status",
    "expectedStatusCodes",
    "expected_status_codes",
    "username",
    "password",
    "basicAuth",
    "secretHeaders",
    "verifySsl",
    "verify_ssl",
    "followRedirects",
    "follow_redirects",
    "redirectHostPolicy",
    "redirect_host_policy",
    "expectedFinalUrl",
    "expected_final_url",
    "httpVersion",
    "capture_failure_response",
    "captureFailureResponse",
    "reuseConnections",
    "unix_socket",
    "jsonPathAssertions",
    "json_path_assertions",
    "bodyAssertions",
    "body_assertions",
    "headerAssertions",
    "header_assertions",
    "body",
    "headers",
  ],
  fromConfig: httpFromConfig,
  toConfig: httpToConfig,
  Fields,
};

// "Authentication & secrets" summary for the collapsed section header.
//
// `configPrivateKeys` is load-bearing: a folded check's credential and secret
// headers are encrypted server-side and never come back on GET, so the state
// alone would render "none" for a check that very much has credentials.
export function httpAuthSummary(
  state: HttpState,
  configPrivateKeys?: string[],
): {
  text: string;
  customized: boolean;
} {
  const storedAuth = !!configPrivateKeys?.includes("basicAuth");
  const storedHeaders = !!configPrivateKeys?.includes("secretHeaders");
  const parts: string[] = [];
  const hasAuth = state.authDirty
    ? !!state.username || !!state.password
    : !!state.username || storedAuth;
  if (hasAuth) parts.push("basic auth");
  const headerCount = state.secretHeaders.filter((h) => h.key).length;
  if (headerCount > 0)
    parts.push(`${headerCount} secret header${headerCount === 1 ? "" : "s"}`);
  else if (!state.headersDirty && storedHeaders) parts.push("secret headers");
  const customized = parts.length > 0;
  return { text: parts.join(" · ") || "none", customized };
}
