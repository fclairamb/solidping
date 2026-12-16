// Request headers of a webhook integration (spec 2026-12-16-03 §3). A row is
// written to settings.headers, or to settings.secretHeaders when "Secret" is
// checked. Secret values never come back on a read: a stored secret header is
// listed by name (secretHeaderNames) and an untouched one is sent with an
// empty value, which the API reads as "keep the stored value".

export interface WebhookHeaderRow {
  name: string;
  value: string;
  secret: boolean;
  /** A secret header already stored on the server (its value is hidden). */
  stored: boolean;
}

/** The three Standard Webhooks headers the sender always sets itself. */
const SIGNING_HEADERS = ["webhook-id", "webhook-timestamp", "webhook-signature"];

const CREDENTIAL_NAMES = ["authorization", "proxy-authorization", "cookie"];
const CREDENTIAL_PARTS = ["key", "token", "secret", "password"];

/** Whether a header name looks like it carries a credential. */
export function looksLikeCredential(name: string): boolean {
  const lower = name.trim().toLowerCase();
  if (!lower) return false;
  return (
    CREDENTIAL_NAMES.includes(lower) ||
    CREDENTIAL_PARTS.some((part) => lower.includes(part))
  );
}

export function isSigningHeader(name: string): boolean {
  return SIGNING_HEADERS.includes(name.trim().toLowerCase());
}

/** The headers the OTLP logs sink sets itself (notifications.IsReservedOTLPHeader). */
const OTLP_RESERVED_HEADERS = ["content-type", "content-encoding", "content-length", "user-agent"];

export function isReservedOTLPHeader(name: string): boolean {
  return OTLP_RESERVED_HEADERS.includes(name.trim().toLowerCase());
}

/**
 * Which headers a type's sender owns: the webhook's signing headers, or the
 * OTLP sink's content headers.
 */
export type HeaderPolicy = "webhook" | "otlp-logs";

function stringMap(raw: unknown): Record<string, string> {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return {};
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(raw as Record<string, unknown>)) {
    if (typeof v === "string") out[k] = v;
  }
  return out;
}

/** The rows of the editor, from the stored settings and secret names. */
export function headerRowsFromSettings(
  settings: Record<string, unknown> | undefined,
  secretHeaderNames: readonly string[] | undefined,
): WebhookHeaderRow[] {
  const plain = Object.entries(stringMap(settings?.headers)).map(
    ([name, value]) => ({ name, value, secret: false, stored: false }),
  );
  const secret = (secretHeaderNames ?? []).map((name) => ({
    name,
    value: "",
    secret: true,
    stored: true,
  }));
  return [...plain, ...secret];
}

export type HeaderRowError = "signing" | "reserved" | "duplicate";

/** The error of each row (undefined when valid), in row order. */
export function headerRowErrors(
  rows: readonly WebhookHeaderRow[],
  policy: HeaderPolicy = "webhook",
): (HeaderRowError | undefined)[] {
  const seen = new Set<string>();
  return rows.map((row) => {
    const lower = row.name.trim().toLowerCase();
    if (!lower) return undefined;
    if (policy === "webhook" && isSigningHeader(lower)) return "signing";
    if (policy === "otlp-logs" && isReservedOTLPHeader(lower)) return "reserved";
    if (seen.has(lower)) return "duplicate";
    seen.add(lower);
    return undefined;
  });
}

/**
 * The settings values of the rows. A key is undefined when it must not be
 * sent: no plain header before nor after, or secret headers untouched (the
 * same stored names, none given a new value), so the stored values are kept.
 */
export function splitHeaderRows(
  rows: readonly WebhookHeaderRow[],
  saved: {
    headers?: unknown;
    secretHeaderNames?: readonly string[];
  },
): {
  headers: Record<string, string> | undefined;
  secretHeaders: Record<string, string> | undefined;
} {
  const headers: Record<string, string> = {};
  const secretHeaders: Record<string, string> = {};
  for (const row of rows) {
    const name = row.name.trim();
    if (!name) continue;
    if (row.secret) {
      secretHeaders[name] = row.value;
    } else {
      headers[name] = row.value;
    }
  }

  const hadPlain = Object.keys(stringMap(saved.headers)).length > 0;
  const storedNames = saved.secretHeaderNames ?? [];
  const secretNames = Object.keys(secretHeaders);
  const secretUntouched =
    secretNames.length === storedNames.length &&
    storedNames.every((n) => secretHeaders[n] === "");

  return {
    headers: Object.keys(headers).length > 0 || hadPlain ? headers : undefined,
    secretHeaders: secretUntouched ? undefined : secretHeaders,
  };
}
