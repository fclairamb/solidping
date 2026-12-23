#!/usr/bin/env node
// Adds to the Crowdin project the languages of `export_languages` (crowdin.yml)
// it does not have yet.
//
// Why: the Crowdin CLI refuses to download anything when one exported language
// is not a target of the project ("Language 'pl' doesn't exist in the
// project"), so a language wired in the code broke the sync until someone also
// added it on crowdin.com. crowdin.yml is now the only place to declare it.
//
// It only adds: a target that crowdin.yml does not list stays (a language can
// be translated on Crowdin before the code loads it).
//
// Usage: CROWDIN_PROJECT_ID=... CROWDIN_PERSONAL_TOKEN=... node scripts/crowdin-languages.mjs

import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const API = process.env.CROWDIN_API_URL || "https://api.crowdin.com/api/v2";

/** The Crowdin ids listed under `export_languages:` (a flat list, so no YAML parser). */
export function exportLanguages(yaml) {
  const block = /^export_languages:[^\n]*\n((?:[ \t]*(?:-[^\n]*|#[^\n]*)?\n)*)/m.exec(`${yaml}\n`);
  const ids = [...(block?.[1] ?? "").matchAll(/^[ \t]*-[ \t]*["']?([A-Za-z-]+)/gm)].map((m) => m[1]);
  if (ids.length === 0) throw new Error("no export_languages found in crowdin.yml");
  return ids;
}

async function project(id, token, init = {}) {
  const res = await fetch(`${API}/projects/${id}`, {
    ...init,
    headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json" },
  });
  if (!res.ok) {
    throw new Error(`Crowdin ${init.method ?? "GET"} project: HTTP ${res.status} ${await res.text()}`);
  }
  return (await res.json()).data;
}

async function main() {
  const { CROWDIN_PROJECT_ID: id, CROWDIN_PERSONAL_TOKEN: token } = process.env;
  if (!id || !token) throw new Error("CROWDIN_PROJECT_ID and CROWDIN_PERSONAL_TOKEN are required");

  const wanted = exportLanguages(fs.readFileSync(path.join(ROOT, "crowdin.yml"), "utf-8"));
  const { targetLanguageIds: current } = await project(id, token);
  const missing = wanted.filter((lang) => !current.includes(lang));
  if (missing.length === 0) {
    console.log("The Crowdin project has every language of crowdin.yml.");
    return;
  }

  const { targetLanguageIds: updated } = await project(id, token, {
    method: "PATCH",
    body: JSON.stringify([
      { op: "replace", path: "/targetLanguageIds", value: [...current, ...missing] },
    ]),
  });
  const refused = missing.filter((lang) => !updated.includes(lang));
  if (refused.length > 0) throw new Error(`Crowdin did not add: ${refused.join(", ")}`);
  console.log(`Added to the Crowdin project: ${missing.join(", ")}`);
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().catch((err) => {
    console.error(`::error::${err.message}`);
    process.exit(1);
  });
}
