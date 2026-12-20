/**
 * Builds the copyable Markdown, HTML and `<object>` embed snippets of the
 * check badge page (`checks.$checkUid.badges.tsx`).
 *
 * The check name is member-controlled free text: it used to land verbatim in
 * `alt="..."` and in `![...]`, so a name with `"` or `<` broke out of the
 * attribute and a name with `]` rewrote the Markdown link (spec
 * 2026-12-20-03). It now goes through the same escaping as the status-page
 * badge snippets.
 */

import {
  escapeHtmlAttribute,
  escapeMarkdownAltText,
} from "@/lib/status-page-badge-embed";

export interface CheckBadgeEmbedSnippets {
  /** Markdown snippet: `![alt](badge)`. */
  markdownCode: string;
  /** HTML snippet: a bare `<img>`. */
  htmlCode: string;
  /** Interactive HTML embed: an `<object>` with the `<img>` as its no-SVG fallback. */
  objectCode: string;
}

export function buildCheckBadgeEmbed(
  name: string,
  badgeUrl: string,
): CheckBadgeEmbedSnippets {
  const markdownCode = `![${escapeMarkdownAltText(name)} badge](${badgeUrl})`;
  const htmlCode = `<img src="${badgeUrl}" alt="${escapeHtmlAttribute(name)} badge" />`;
  const objectCode = `<object type="image/svg+xml" data="${badgeUrl}">
  ${htmlCode}
</object>`;
  return { markdownCode, htmlCode, objectCode };
}
