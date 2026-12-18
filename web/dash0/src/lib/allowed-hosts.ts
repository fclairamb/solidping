// The allowed hosts of a js check (spec 2026-12-17-33), resolved the way the
// server does (server/internal/checkers/checkjs/config/allowedhosts.go): an
// `env:KEY` entry stands for the host of the URL in env.KEY, or the value
// itself when it is a bare host.

export const ALLOWED_HOSTS_ENV_PREFIX = "env:";

const HOST_RE =
  /^(?:[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?\.)*[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?$/;
const IPV4_RE = /^\d{1,3}(?:\.\d{1,3}){3}$/;

function isHost(host: string): boolean {
  const bare = host.replace(/^\[/, "").replace(/\]$/, "");
  if (bare.includes(":")) return /^[0-9a-f:.]+$/i.test(bare);
  if (IPV4_RE.test(bare)) return true;
  return host.length <= 253 && HOST_RE.test(host.toLowerCase().replace(/\.$/, ""));
}

/** The host an `env:KEY` entry stands for, or "" when the value holds none. */
export function envValueHost(value: string | undefined): string {
  const trimmed = (value ?? "").trim();
  if (!trimmed || trimmed.includes("${")) return "";
  let host = trimmed;
  if (trimmed.includes("://")) {
    try {
      host = new URL(trimmed).hostname;
    } catch {
      return "";
    }
  } else {
    const ported = /^(.+):(\d+)$/.exec(trimmed);
    if (ported && !ported[1].includes(":")) host = ported[1];
  }
  if (!isHost(host)) return "";
  return host.replace(/^\[/, "").replace(/\]$/, "").replace(/\.$/, "").toLowerCase();
}

export interface ResolvedAllowedHosts {
  /** The hosts the script may contact (`*.` wildcards kept). */
  hosts: string[];
  /** The `env:KEY` entries with no host. */
  unresolved: string[];
}

/** Resolves entries against env, as a run of the check would. */
export function resolveAllowedHosts(
  entries: readonly string[] | undefined,
  env: Record<string, string> | undefined,
): ResolvedAllowedHosts {
  const out: ResolvedAllowedHosts = { hosts: [], unresolved: [] };
  for (const entry of entries ?? []) {
    if (!entry.startsWith(ALLOWED_HOSTS_ENV_PREFIX)) {
      out.hosts.push(entry.toLowerCase());
      continue;
    }
    const host = envValueHost(env?.[entry.slice(ALLOWED_HOSTS_ENV_PREFIX.length)]);
    if (host) out.hosts.push(host);
    else out.unresolved.push(entry);
  }
  return out;
}

/** Reads `allowedHosts` off a config, ignoring anything but strings. */
export function allowedHostsOf(config: Record<string, unknown> | undefined): string[] {
  const raw = config?.allowedHosts;
  return Array.isArray(raw) ? raw.filter((entry): entry is string => typeof entry === "string") : [];
}

/** Reads `env` off a config as a string map. */
export function envOf(config: Record<string, unknown> | undefined): Record<string, string> {
  const raw = config?.env;
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return {};
  const out: Record<string, string> = {};
  for (const [key, value] of Object.entries(raw as Record<string, unknown>)) {
    if (typeof value === "string") out[key] = value;
  }
  return out;
}
