// The docs used to be served under /docs/. GitHub Pages has no redirect rules,
// so the build publishes something at every old address instead: a page that
// sends the reader on for HTML, a plain copy for the text files.

/** URL path a built HTML file is served at (`trailingSlash: false`). */
export function servedPath(htmlFile: string): string {
  const path = htmlFile
    .replace(/\\/g, "/")
    .replace(/\.html$/, "")
    .replace(/(^|\/)index$/, "");

  return `/${path}`;
}

/** HTML page that sends the reader to `target`, keeping the query and the hash. */
export function redirectPage(target: string, origin: string): string {
  const href = target.replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;");
  const script = JSON.stringify(target).replace(/</g, "\\u003c");

  // The meta refresh is in <noscript>: it would drop the query and the hash.
  return `<!DOCTYPE html>
<html lang="en">
  <head>
    <meta charset="UTF-8">
    <title>Page moved</title>
    <link rel="canonical" href="${origin}${href}">
    <script>location.replace(${script} + location.search + location.hash);</script>
    <noscript><meta http-equiv="refresh" content="0; url=${href}"></noscript>
  </head>
  <body><p>This page moved to <a href="${href}">${origin}${href}</a>.</p></body>
</html>
`;
}
