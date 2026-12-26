#!/usr/bin/env bun
/**
 * Keep the old https://docs.solidping.io/docs/<path> links alive: other
 * projects published them when the docs were served under /docs/.
 *
 * Runs last in the `build` script, over the finished build/ (every locale).
 * GitHub Pages cannot answer a 301, so each HTML page gets a redirect page
 * under build/docs/, and the .md and .txt files, which cannot redirect, a copy.
 * An unknown /docs/<path> still answers 404.
 */
import { copyFile, mkdir, readdir, rm, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { redirectPage, servedPath } from "../src/lib/oldDocsPath";

const origin = "https://docs.solidping.io";
const buildDir = join(dirname(fileURLToPath(import.meta.url)), "..", "build");
const oldDir = join(buildDir, "docs");

async function main() {
  // Left by a previous run: never redirect to a redirect.
  await rm(oldDir, { recursive: true, force: true });

  const files = await readdir(buildDir, { recursive: true });
  let redirects = 0;
  let copies = 0;
  for (const file of files) {
    const isPage = file.endsWith(".html") && !/(^|[\\/])404\.html$/.test(file);
    const isText = /\.(md|txt)$/.test(file) && file !== "robots.txt";
    if (!isPage && !isText) continue;

    const target = join(oldDir, file);
    await mkdir(dirname(target), { recursive: true });
    if (isPage) {
      await writeFile(target, redirectPage(servedPath(file), origin));
      redirects++;
    } else {
      await copyFile(join(buildDir, file), target);
      copies++;
    }
  }

  if (redirects === 0) throw new Error(`no HTML page found in ${buildDir}`);
  console.log(`[gen-old-docs-paths] ${redirects} redirects and ${copies} copies under /docs/`);
}

await main();
