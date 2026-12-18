// Sharing check templates (spec 2026-12-17-32): the shapes a template link
// may take, the address of a reader's own instance, the share link and its
// snippets, and what the form reads from a template document.

import type { TemplateDocument } from "@/api/hooks";

/** The longest template URL a link may carry. */
export const TEMPLATE_URL_MAX = 2000;

const ORG_SLUG = /^[a-z0-9][a-z0-9-]{0,99}$/;
const CHECK_SLUG = /^[a-z][a-z0-9-]{2,99}$/;

/** A template link value: `<org>/<slug>` of this instance, or an https URL. */
export type TemplateLinkValue = { kind: "ref"; org: string; slug: string } | { kind: "url"; url: string };

/**
 * Reads the `template` value of a link. Two shapes only: `<org>/<slug>` with
 * the slug rules, or an absolute https URL of at most 2,000 characters.
 * Anything else is null and is forwarded nowhere.
 */
export function parseTemplateLinkValue(value: unknown): TemplateLinkValue | null {
  if (typeof value !== "string" || value === "") return null;

  if (value.includes("://")) {
    if (value.length > TEMPLATE_URL_MAX) return null;
    try {
      const url = new URL(value);
      if (url.protocol !== "https:" || !url.hostname || url.username || url.password) return null;
      return { kind: "url", url: value };
    } catch {
      return null;
    }
  }

  const parts = value.split("/");
  if (parts.length !== 2 || !ORG_SLUG.test(parts[0]) || !CHECK_SLUG.test(parts[1])) return null;
  return { kind: "ref", org: parts[0], slug: parts[1] };
}

/** True for a host a plain-http instance address may use: loopback or private. */
export function isPrivateHost(hostname: string): boolean {
  const host = hostname.replace(/^\[|\]$/g, "").toLowerCase();
  if (host === "localhost" || host.endsWith(".localhost") || host.endsWith(".local") || host.endsWith(".lan")) {
    return true;
  }
  if (host === "::1" || host.startsWith("fc") || host.startsWith("fd") || host.startsWith("fe80:")) {
    return host.includes(":");
  }
  const octets = host.split(".").map(Number);
  if (octets.length !== 4 || octets.some((octet) => !Number.isInteger(octet) || octet < 0 || octet > 255)) {
    return false;
  }
  const [a, b] = octets;
  return a === 127 || a === 10 || (a === 192 && b === 168) || (a === 172 && b >= 16 && b <= 31) || (a === 169 && b === 254);
}

/**
 * The address of the reader's own instance: `https://`, or `http://` for a
 * private or loopback host. The dashboard path a reader may paste with it
 * (`/d`, `/d/add`) is dropped. Null when refused.
 */
export function normalizeInstanceAddress(input: string): { base: string; host: string } | null {
  const trimmed = input.trim();
  if (!trimmed) return null;

  let url: URL;
  try {
    url = new URL(trimmed);
  } catch {
    return null;
  }

  if (url.username || url.password) return null;
  if (url.protocol !== "https:" && !(url.protocol === "http:" && isPrivateHost(url.hostname))) return null;

  const path = url.pathname.replace(/\/+$/, "").replace(/\/d(\/add)?$/, "");
  return { base: `${url.origin}${path}`, host: url.host };
}

/** Where "Add to my own SolidPing" sends the browser. */
export function ownInstanceTarget(base: string, documentURL: string): string {
  return `${base}/d/add?template=${encodeURIComponent(documentURL)}`;
}

/** The public document URL of a template of this instance. */
export function sharedTemplateDocumentURL(origin: string, org: string, slug: string): string {
  return `${origin}/api/v1/orgs/${org}/check-templates/${slug}`;
}

/** The share link of a template of this instance. */
export function templateShareLink(origin: string, basepath: string, ref: string): string {
  return `${origin}${basepath}/add?template=${ref}`;
}

/** The README snippets of a share link: a small "Add to SolidPing" link. */
export function templateShareSnippets(link: string): { markdown: string; html: string } {
  return {
    markdown: `[Add to SolidPing](${link})`,
    html: `<a href="${link.replace(/&/g, "&amp;").replace(/"/g, "&quot;")}">Add to SolidPing</a>`,
  };
}

const OWN_INSTANCE_KEY = "solidping_own_instance";

/** The reader's own instance address, remembered across visits. */
export function rememberedInstance(): string {
  try {
    return localStorage.getItem(OWN_INSTANCE_KEY) ?? "";
  } catch {
    return "";
  }
}

export function rememberInstance(address: string): void {
  try {
    localStorage.setItem(OWN_INSTANCE_KEY, address);
  } catch {
    // Storage blocked: the address is typed again next time.
  }
}

/** A Go duration (`5m`, `1h30m`, `90s`) or `HH:MM:SS` as `HH:MM:SS`. */
export function durationToHMS(value: string | undefined): string | undefined {
  if (!value) return undefined;
  if (/^\d+:\d{2}:\d{2}$/.test(value)) return value;

  const match = /^(?:(\d+)h)?(?:(\d+)m)?(?:(\d+)s)?$/.exec(value);
  if (!match || value === "") return undefined;
  const total = Number(match[1] ?? 0) * 3600 + Number(match[2] ?? 0) * 60 + Number(match[3] ?? 0);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(Math.floor(total / 3600))}:${pad(Math.floor((total % 3600) / 60))}:${pad(total % 60)}`;
}

/** What the new-check form reads from a template document. */
export function templateDocumentCheck(document: TemplateDocument | undefined): {
  type: string;
  name?: string;
  description?: string;
  period?: string;
  config: Record<string, unknown>;
} | null {
  const check = document?.checks?.[0];
  if (!check?.type) return null;
  return {
    type: check.type,
    name: check.name,
    description: check.description,
    period: durationToHMS(check.period ?? document?.defaults?.period),
    config: check.config ?? {},
  };
}

/** An expected secret of a document (`config.secrets.PASSWORD`) as a path in
 * the config (`secrets.PASSWORD`). */
export function configSecretPath(path: string): string {
  return path.startsWith("config.") ? path.slice("config.".length) : path;
}

/** Where a template comes from, for the review step: the host of a URL, or
 * the reference itself. */
export function templateOrigin(source: string | undefined): string {
  if (!source) return "";
  if (!source.includes("://")) return source;
  try {
    return new URL(source).host;
  } catch {
    return source;
  }
}

/**
 * The address to read a copied template again from its
 * `solidping-template-source`: a reference of this instance as is,
 * `<host>/<org>/<slug>` as the public read of that instance, a URL as is.
 * Undefined for a pasted document.
 */
export function templateSourceAddress(source: string | undefined): string | undefined {
  if (!source || source === "document") return undefined;
  if (source.includes("://")) return source;
  const parts = source.split("/");
  if (parts.length === 2) return source;
  if (parts.length === 3 && parts.every(Boolean)) {
    return `https://${parts[0]}/api/v1/orgs/${parts[1]}/check-templates/${parts[2]}`;
  }
  return undefined;
}
