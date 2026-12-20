// Check templates (spec 2026-12-17-30): the reserved label keys the server
// writes, and what a template expects from a check made from it.

/** The reserved template label keys: written by the server only. */
export const RESERVED_TEMPLATE_LABEL_KEYS = [
  "solidping-template",
  "solidping-template-linked",
  "solidping-template-source",
  "solidping-template-hash",
] as const;

export function isReservedTemplateLabelKey(key: string): boolean {
  return (RESERVED_TEMPLATE_LABEL_KEYS as readonly string[]).includes(key);
}

/** Splits a label map into the editable labels and the reserved ones. */
export function splitReservedLabels(labels: Record<string, string> | undefined): {
  editable: Record<string, string>;
  reserved: Record<string, string>;
} {
  const editable: Record<string, string> = {};
  const reserved: Record<string, string> = {};
  for (const [key, value] of Object.entries(labels ?? {})) {
    if (isReservedTemplateLabelKey(key)) reserved[key] = value;
    else editable[key] = value;
  }
  return { editable, reserved };
}

/**
 * Writes the values of the expected secrets into a config: `password` sets
 * the key, `secrets.PASSWORD` an entry of the `secrets` map.
 */
export function withTemplateSecrets(
  config: Record<string, unknown> | undefined,
  secrets: Record<string, string>,
): Record<string, unknown> {
  const out: Record<string, unknown> = { ...(config ?? {}) };
  for (const [path, value] of Object.entries(secrets)) {
    const dot = path.indexOf(".");
    if (dot < 0) {
      out[path] = value;
      continue;
    }
    const key = path.slice(0, dot);
    const sub = path.slice(dot + 1);
    const current = out[key];
    const map = current && typeof current === "object" ? { ...(current as Record<string, unknown>) } : {};
    map[sub] = value;
    out[key] = map;
  }
  return out;
}

/** The config keys that name the target of a check, in the order the
 * server's target extraction reads them. */
export const TARGET_CONFIG_KEYS = ["url", "host", "target", "domain"] as const;

/** The inputs of a template the reader has to look at: the target field and,
 * for a JavaScript check, the script's `env` parameters. */
export function templateInputs(type: string | undefined, config: Record<string, unknown> | undefined): {
  target?: string;
  env: string[];
} {
  const target = TARGET_CONFIG_KEYS.find((key) => typeof config?.[key] === "string");
  const envValue = config?.env;
  const env =
    type === "js" && envValue && typeof envValue === "object" ? Object.keys(envValue as Record<string, unknown>) : [];
  return { target, env };
}
