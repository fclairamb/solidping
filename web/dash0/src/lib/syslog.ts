// Client-side mirror of the syslog audit destination (spec 2026-12-16-06):
// the defaults, the facility names and the preview of the line the receiver
// gets. The server (internal/auditstream/syslog) is the reference.

/** Facility names and their codes, as the server accepts them. */
export const SYSLOG_FACILITIES: ReadonlyArray<readonly [string, number]> = [
  ["kern", 0],
  ["user", 1],
  ["mail", 2],
  ["daemon", 3],
  ["auth", 4],
  ["syslog", 5],
  ["lpr", 6],
  ["news", 7],
  ["uucp", 8],
  ["cron", 9],
  ["authpriv", 10],
  ["ftp", 11],
  ["ntp", 12],
  ["logaudit", 13],
  ["logalert", 14],
  ["clock", 15],
  ["local0", 16],
  ["local1", 17],
  ["local2", 18],
  ["local3", 19],
  ["local4", 20],
  ["local5", 21],
  ["local6", 22],
  ["local7", 23],
];

export const SYSLOG_DEFAULT_FACILITY = "logaudit";
export const SYSLOG_DEFAULT_APP_NAME = "solidping";

/** Settings that only apply to the TLS transport. */
export const SYSLOG_TLS_KEYS = ["caCertificate", "clientCertificate", "clientKey", "serverName"] as const;

export type SyslogTransport = "tls" | "tcp";

export function syslogTransport(settings: Record<string, unknown>): SyslogTransport {
  return settings.transport === "tcp" ? "tcp" : "tls";
}

/** The port used when none is set: 6514 with TLS, 514 without. */
export function syslogDefaultPort(transport: SyslogTransport): number {
  return transport === "tls" ? 6514 : 514;
}

/** The code of a facility setting (a name or a number), the default when unknown. */
export function syslogFacilityCode(value: unknown): number {
  if (typeof value === "number" && Number.isInteger(value) && value >= 0 && value <= 23) {
    return value;
  }
  const name = typeof value === "string" ? value.trim().toLowerCase() : "";
  const found = SYSLOG_FACILITIES.find(([n]) => n === name);
  if (found) return found[1];
  if (/^\d+$/.test(name) && Number(name) <= 23) return Number(name);
  return 13;
}

/**
 * Settings after a transport change: plain TCP drops the TLS settings (the
 * server refuses them together). A stored client key is cleared with an
 * explicit empty value, an unsaved one is just removed.
 */
export function withSyslogTransport(
  settings: Record<string, unknown>,
  transport: SyslogTransport,
  storedKey: boolean,
): Record<string, unknown> {
  const next: Record<string, unknown> = { ...settings, transport };
  if (transport === "tcp") {
    for (const key of SYSLOG_TLS_KEYS) delete next[key];
    if (storedKey) next.clientKey = "";
  }
  return next;
}

const SAMPLE_EVENT = {
  uid: "0b0c6f8e-5d1a-4c47-9e0f-3f6a2d8c1b7e",
  eventType: "member.invited",
  actorType: "user",
  payload: { target_type: "member", email: "bob@acme.com", role: "user" },
  createdAt: "2026-12-16T09:12:44.512Z",
  category: "member",
  organization: { uid: "1f4e…", slug: "acme" },
};

/**
 * The framed line the receiver gets for a sample "member.invited" event, built
 * from the current settings. hostname is the default HOSTNAME (the host the
 * dashboard is served from, like server.base_url).
 */
export function syslogPreview(settings: Record<string, unknown>, hostname: string): string {
  const pri = syslogFacilityCode(settings.facility) * 8 + 5;
  const appName = (typeof settings.appName === "string" && settings.appName.trim()) || SYSLOG_DEFAULT_APP_NAME;
  const host = (typeof settings.hostname === "string" && settings.hostname.trim()) || hostname || "-";
  const message = `<${pri}>1 2026-12-16T09:12:44.512000Z ${host} ${appName} - ${SAMPLE_EVENT.eventType} - ${JSON.stringify(SAMPLE_EVENT)}`;
  if (settings.framing === "newline") return message;
  return `${new TextEncoder().encode(message).length} ${message}`;
}
