import { themes as prismThemes } from "prism-react-renderer";
import type { Config } from "@docusaurus/types";
import type * as Preset from "@docusaurus/preset-classic";
import type * as OpenApiPlugin from "docusaurus-plugin-openapi-docs";

// SolidPing documentation site — canonical URL https://solidping.io/docs/.
// This is the docs-only half of the former solidping-website Docusaurus site;
// the marketing landing, blog, and SaaS/legal pages stay on www.solidping.io.
// Docs live under baseUrl '/docs/' with routeBasePath '/', so a page is
// solidping.io/docs/<page>. docs.solidping.io only redirects into it.
//
// The API reference under /api is generated at build time from the canonical
// spec at ../../server/internal/app/openapi/openapi.yaml (relative path, same
// repo — no cross-repo fetch), so it cannot drift from the server.
// True for the sidebar category Docusaurus autogenerates over docs/api — the
// directory docusaurus-plugin-openapi-docs writes the reference into. Matched
// by the doc ids it contains rather than by its label, which depends on a
// _category_.json the generator unlinks on every run (see the comment on
// sidebarItemsGenerator below).
function isGeneratedApiCategory(item: { type: string; items?: unknown[] }): boolean {
  if (item.type !== "category" || !Array.isArray(item.items) || item.items.length === 0) {
    return false;
  }

  return item.items.every(
    (child) =>
      typeof child === "object" &&
      child !== null &&
      "type" in child &&
      (child as { type: string }).type === "doc" &&
      "id" in child &&
      typeof (child as { id: unknown }).id === "string" &&
      ((child as { id: string }).id === "api" ||
        (child as { id: string }).id.startsWith("api/")),
  );
}

// Locale set the site knows how to build. Matches the dashboard's supported
// languages (web/dash0/src/locales) so docs and product agree on codes.
const ALLOWED_LOCALES = ["en", "fr", "de", "es", "pt-BR", "pt-PT", "zh"] as const;

// Which locales this build includes. Defaults to English-only: the docs are
// embedded in every self-hosted server binary (server/internal/app/docsres),
// and each extra locale adds tens of MB of HTML to it. Cloud/docs-host builds
// opt in with DOCS_LOCALES=en,fr,de,es,pt-BR,pt-PT,zh (see Makefile and
// Dockerfile). Unknown codes fail the build instead of silently skipping a
// language.
function docsLocalesFromEnv(): string[] {
  const requested = (process.env.DOCS_LOCALES ?? "en")
    .split(",")
    .map((locale) => locale.trim())
    .filter((locale) => locale !== "");

  const unknown = requested.filter((locale) => !(ALLOWED_LOCALES as readonly string[]).includes(locale));
  if (unknown.length > 0) {
    throw new Error(
      `DOCS_LOCALES contains unsupported locale(s): ${unknown.join(", ")}. ` +
        `Supported: ${ALLOWED_LOCALES.join(", ")}`,
    );
  }

  // "en" is the defaultLocale and must always be present and first.
  return Array.from(new Set<string>(["en", ...requested]));
}

const docsLocales = docsLocalesFromEnv();

const config: Config = {
  title: "SolidPing Docs",
  tagline: "Documentation for SolidPing — open-source uptime monitoring & alerting",
  favicon: "img/favicon.ico",

  // Canonical origin for sitemap, canonical links and llms.txt: link
  // https://solidping.io/docs/..., never docs.solidping.io (a redirect only).
  url: "https://solidping.io",
  // Docs are served at the /docs path on every host (like /d and /s),
  // so they work on the main domain (solidping.io/docs) with no extra infra.
  // docs.solidping.io redirects its root into /docs (see handlerWithDocsHost).
  baseUrl: "/docs/",

  organizationName: "fclairamb",
  projectName: "solidping",
  trailingSlash: false,

  onBrokenLinks: "throw",

  customFields: {
    // Hosts that serve this documentation but NOT the API: handlerWithDocsHost
    // (server/internal/app/server.go) redirects every non-/docs path on them
    // into /docs, so docs.solidping.io/api/v1/... never reaches an API. The
    // swizzled Base URL control (src/theme/ApiExplorer/Server) reads this to
    // decide whether to prefer the current origin or the spec's declared cloud
    // server. Comma-separated SP_DOCS_HOSTS lets a fork or a staging docs host
    // set its own; matching is on hostname only, so ports are irrelevant here.
    docsHosts: (process.env.SP_DOCS_HOSTS ?? "docs.solidping.io")
      .split(",")
      .map((host) => host.trim())
      .filter((host) => host !== ""),
  },

  // Tells the cloud's docs from a self-hosted copy, for the navbar CTA.
  clientModules: ["./src/clientModules/deployment.ts"],

  // Enable Mermaid so ```mermaid fences render as themed diagrams.
  markdown: {
    mermaid: true,
  },

  i18n: {
    defaultLocale: "en",
    locales: docsLocales,
    // Keep Docusaurus's default prefix behaviour: English stays at /docs/<page>
    // (no prefix, so existing URLs and backlinks are untouched) and every
    // other locale is served under /docs/<locale>/<page>.
    localeConfigs: {
      en: { label: "English", direction: "ltr", htmlLang: "en" },
      fr: { label: "Français", direction: "ltr", htmlLang: "fr" },
      de: { label: "Deutsch", direction: "ltr", htmlLang: "de" },
      es: { label: "Español", direction: "ltr", htmlLang: "es" },
      "pt-BR": { label: "Português (Brasil)", direction: "ltr", htmlLang: "pt-BR" },
      "pt-PT": { label: "Português (Portugal)", direction: "ltr", htmlLang: "pt-PT" },
      zh: { label: "简体中文", direction: "ltr", htmlLang: "zh-Hans" },
    },
  },

  presets: [
    [
      "classic",
      {
        docs: {
          sidebarPath: "./sidebars.ts",
          // Render API reference pages with the OpenAPI theme component.
          docItemComponent: "@theme/ApiItem",
          // Docs ARE the site — serve them at the root, not under /docs.
          routeBasePath: "/",
          editUrl: "https://github.com/fclairamb/solidping/tree/main/web/docs/",
          // Drop the autogenerated category for docs/api. The reference is
          // supplied explicitly by sidebars.ts from the generated
          // docs/api/sidebar.ts slice; left in, the autogenerator would ALSO
          // list all 275 operation pages flat, because groupPathsBy: "tag"
          // does not create per-tag subdirectories on disk.
          //
          // The match is on CONTENT, not on the category's label. The label is
          // not stable: `gen-api-docs` runs cleanApiDocs first, which globs
          // ["*.json", "!versions.json"] over the output dir and unlinks every
          // match — so a docs/api/_category_.json is deleted on every single
          // run and Docusaurus falls back to the bare directory name. Keying
          // this filter on a label produced by a file the generator deletes is
          // how the flat listing survived once already.
          async sidebarItemsGenerator({ defaultSidebarItemsGenerator, ...args }) {
            const items = await defaultSidebarItemsGenerator(args);

            return items.filter((item) => !isGeneratedApiCategory(item));
          },
        },
        // Blog stays on www.solidping.io.
        blog: false,
        theme: {
          customCss: "./src/css/custom.css",
        },
      } satisfies Preset.Options,
    ],
  ],

  plugins: [
    [
      // Pages that moved keep their old URL alive: the plugin writes a small
      // HTML page at each "from" path that sends the reader on to the new one
      // (the Go server serves the docs as static files, so there is no
      // server-side redirect table to put them in).
      "@docusaurus/plugin-client-redirects",
      {
        redirects: [
          { from: "/features/3d-printers", to: "/guides/3d-printers" },
          { from: "/features/prefill-check-links", to: "/guides/prefill-check-links" },
        ],
      },
    ],
    [
      "docusaurus-plugin-llms",
      {
        generateLLMsTxt: true,
        generateLLMsFullTxt: true,
        generateMarkdownFiles: true,
        excludeImports: true,
        docsDir: "docs",
        ignoreFiles: [],
        title: "SolidPing",
        description:
          "SolidPing is an open-source uptime monitoring and alerting platform: 48 check types (HTTP, TCP, DNS, SSL, databases, message queues, gRPC, Kubernetes and more), distributed workers, status pages, on-call and 16 notification channels. Free to self-host (AGPL-3.0), or hosted at solidping.io.",
        includeBlog: false,
      },
    ],
    [
      "docusaurus-plugin-openapi-docs",
      {
        id: "api",
        docsPluginId: "classic",
        config: {
          solidping: {
            // Relative path to the canonical spec in the same repo — no fetch.
            specPath: "../../server/internal/app/openapi/openapi.yaml",
            outputDir: "docs/api",
            hideSendButton: true,
            // The intro page is generated, so its slug has to come from the
            // generator. This template is the plugin's built-in info template
            // plus `slug: /api`, which is what puts the landing page at
            // /docs/api instead of /docs/api/solidping-api.
            infoTemplate: "./templates/openapi-info.mustache",
            sidebarOptions: {
              // One sidebar category per tag instead of 276 alphabetical pages.
              groupPathsBy: "tag",
              // "tag" gives every group its own landing page built from the
              // tag's description: in the spec, and keeps the intro doc at the
              // top of the slice. "info" would drop the intro doc from the
              // sidebar entirely and point all 31 categories at that same page.
              // Every tag an operation uses must be DECLARED for this to work —
              // asserted by TestOpenAPI_EveryOperationTagIsDeclared.
              categoryLinkSource: "tag",
            },
          } satisfies OpenApiPlugin.Options,
        },
      },
    ],
  ],

  themes: [
    "docusaurus-theme-openapi-docs",
    "@docusaurus/theme-mermaid",
    [
      require.resolve("@easyops-cn/docusaurus-search-local"),
      {
        hashed: true, // long-term-cacheable index filenames
        docsRouteBasePath: "/", // docs are served at the site root (routeBasePath: "/")
        indexBlog: false, // blog is disabled
        highlightSearchTermsOnTargetPage: true,
      } satisfies import("@easyops-cn/docusaurus-search-local").PluginOptions,
    ],
  ],

  themeConfig: {
    // Open Graph / Twitter card shared with www.solidping.io (same file in the
    // solidping-website repo) so links to the docs unfurl like links to the site.
    image: "img/social-card.jpg",
    metadata: [
      { property: "og:site_name", content: "SolidPing" },
      { property: "og:image:width", content: "1200" },
      { property: "og:image:height", content: "630" },
      { name: "theme-color", content: "#0a1731" },
    ],
    colorMode: {
      defaultMode: "light",
      respectPrefersColorScheme: true,
    },
    // Match Mermaid's light/dark palettes to the site's color modes.
    mermaid: {
      theme: { light: "neutral", dark: "dark" },
    },
    // The www.solidping.io navbar (styles copied into src/css/custom.css,
    // which also tags the brand "Docs"), with the docs' own sections on the
    // left. "Start free" only shows on the cloud's own docs, not on the copy
    // inside every self-hosted binary: src/clientModules/deployment.ts.
    navbar: {
      title: "SolidPing",
      logo: {
        alt: "SolidPing",
        src: "img/logo.png",
        width: 26,
        height: 26,
      },
      items: [
        {
          to: "/intro",
          label: "Guides",
          position: "left",
          // Every doc page except the API reference and the changelog, which
          // have their own entries. Matched against the full path, baseUrl
          // included; the landing page (/docs/) matches none of the three.
          activeBaseRegex: "^/docs/(?!api(/|$)|changelog$|search$).",
        },
        { to: "/api", label: "API", position: "left", activeBasePath: "api" },
        { to: "/changelog", label: "Changelog", position: "left" },
        // Only rendered on multi-locale builds, so the English-only self-hosted
        // binary keeps today's navbar. Switching preserves the current path.
        ...(docsLocales.length > 1
          ? [{ type: "localeDropdown" as const, position: "right" as const }]
          : []),
        { type: "search", position: "right" },
        {
          href: "https://www.solidping.io",
          label: "solidping.io",
          className: "navbar-site-link",
          position: "right",
        },
        {
          href: "https://github.com/fclairamb/solidping",
          label: "GitHub",
          "aria-label": "SolidPing on GitHub",
          className: "navbar-github-link",
          position: "right",
        },
        {
          href: "https://solidping.io/",
          label: "Start free",
          className: "navbar-cta",
          position: "right",
        },
      ],
    },
    // Laid out by src/theme/Footer/Layout (brand column + these columns).
    footer: {
      style: "dark",
      logo: {
        alt: "SolidPing",
        src: "img/logo.png",
        href: "https://www.solidping.io",
        width: 28,
        height: 28,
      },
      links: [
        {
          title: "Documentation",
          items: [
            { label: "Introduction", to: "/intro" },
            { label: "Installation", to: "/category/installation" },
            { label: "Configuration", to: "/configuration" },
            { label: "Features", to: "/category/features" },
            { label: "API reference", to: "/api" },
            { label: "Changelog", to: "/changelog" },
          ],
        },
        {
          title: "Community",
          items: [
            {
              label: "GitHub Discussions",
              href: "https://github.com/fclairamb/solidping/discussions",
            },
            {
              label: "GitHub Issues",
              href: "https://github.com/fclairamb/solidping/issues",
            },
            { label: "Source code", href: "https://github.com/fclairamb/solidping" },
          ],
        },
        {
          title: "SolidPing",
          items: [
            { label: "Website", href: "https://www.solidping.io" },
            { label: "Pricing", href: "https://www.solidping.io/pricing" },
            { label: "Live demo", href: "https://solidping.io/demo" },
            { label: "System status", href: "https://status.solidping.io/" },
            { label: "Terms of service", href: "https://www.solidping.io/terms" },
          ],
        },
      ],
      copyright: `© ${new Date().getFullYear()} SolidPing.`,
    },
    // Code samples on the API reference pages: curl first (the default tab),
    // then the raw HTTP request. The theme's default is every language its
    // generator knows, eighteen of them.
    languageTabs: [
      { highlight: "bash", language: "curl", logoClass: "curl" },
      { highlight: "http", language: "http", logoClass: "http" },
    ],
    prism: {
      theme: prismThemes.github,
      // Night Owl's navy sits on the navy dark page; Dracula's purple-grey
      // did not.
      darkTheme: prismThemes.nightOwl,
      additionalLanguages: ["bash", "yaml", "docker", "json", "http"],
    },
  } satisfies Preset.ThemeConfig,
};

export default config;
