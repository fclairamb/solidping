import { test, expect, type Page, type Request } from "@playwright/test";
import { DASH_BASE } from "./fixtures";

/**
 * Proves the privacy guarantee of spec 2026-08-02-08: with no PostHog
 * credentials configured (the state of every stock/self-hosted install, which
 * is exactly how the E2E server runs), the dashboard must:
 *
 *  1. download NO analytics JavaScript, and
 *  2. issue ZERO requests to any PostHog host.
 *
 * These tests use the plain `page` fixture (not the authenticated one) so the
 * pre-login boot path — the one that reads the public config endpoint — is
 * covered too.
 */

// Any host that would indicate PostHog ingestion or asset delivery.
const POSTHOG_HOST_RE = /posthog|ph-cdn/i;

// The lazily imported analytics chunk. src/lib/posthog-loader.ts exists purely
// so this chunk gets a recognizable filename instead of an opaque one.
const POSTHOG_CHUNK_RE = /posthog-loader/i;

function collectRequests(page: Page): Request[] {
  const seen: Request[] = [];
  page.on("request", (request) => seen.push(request));

  return seen;
}

function hostOf(url: string): string {
  try {
    return new URL(url).host;
  } catch {
    return "";
  }
}

test.describe("product analytics is inert when not configured", () => {
  test("the public config endpoint reports disabled and omits the key", async ({ request }) => {
    const response = await request.get("/api/v1/config");
    expect(response.ok()).toBe(true);

    const body = await response.json();
    expect(body).toHaveProperty("posthog");
    expect(body.posthog.enabled).toBe(false);

    // The core contract: ABSENT, not empty-string.
    expect(body.posthog).not.toHaveProperty("projectApiKey");
    expect(body.posthog).not.toHaveProperty("host");

    // And no secret ever leaks through this public endpoint.
    expect(JSON.stringify(body)).not.toContain("personal");
  });

  test("the login page makes zero requests to a PostHog host", async ({ page }) => {
    const requests = collectRequests(page);

    await page.goto("orgs/test/login");
    await page.waitForLoadState("networkidle");
    // The analytics boot runs in an effect after first paint; give it room to
    // misbehave before asserting it did nothing.
    await page.waitForTimeout(2000);

    const urls = requests.map((r) => r.url());

    expect(
      urls.filter((u) => POSTHOG_HOST_RE.test(hostOf(u))),
      "no request may reach a PostHog host when analytics is unconfigured",
    ).toEqual([]);

    expect(
      urls.filter((u) => POSTHOG_CHUNK_RE.test(u)),
      "the posthog-js chunk must never be downloaded when analytics is unconfigured",
    ).toEqual([]);

    // Sanity checks so an empty request list can never be a false pass caused
    // by a page that simply never loaded.
    await expect(page.getByTestId("login-title")).toBeVisible();
    expect(urls.length).toBeGreaterThan(3);
    expect(urls.some((u) => u.includes("/api/v1/config"))).toBe(true);
  });

  test("index.html contains no analytics script tag", async ({ request }) => {
    const response = await request.get(`${DASH_BASE}/`);
    const html = await response.text();
    expect(html.toLowerCase()).not.toContain("posthog");
  });
});

/**
 * Positive control for the tests above. Without it, "zero requests" would be
 * indistinguishable from an analytics boot that is simply broken and could
 * never fire under any configuration.
 *
 * The public config endpoint is stubbed to report PostHog as enabled. The
 * dashboard's Content-Security-Policy is computed SERVER-side from the
 * server's own PostHog config (spec 2026-09-25-28), and the E2E server has
 * none, so the stub must point at the first-party `/ingest` proxy, the host
 * a default setup uses and the one the policy already allows as 'self'.
 * Those calls are intercepted, so the control never leaves the machine.
 */

/** The first-party PostHog proxy path (config.PostHogProxyPath). */
const INGEST_PATH = "/ingest";

/** The answer the consent banner stores (lib/analytics-consent.ts). */
const CONSENT_KEY = "solidping_analytics_consent";

/** Stores a "yes" to the analytics question before the page loads. */
async function grantAnalyticsConsent(page: Page): Promise<void> {
  await page.addInitScript((key) => {
    window.localStorage.setItem(key, JSON.stringify({ value: "granted", at: new Date().toISOString() }));
  }, CONSENT_KEY);
}

async function stubPostHogConfig(
  page: Page,
  host: string,
  consent = true,
  requireConsent?: boolean,
): Promise<void> {
  if (consent) {
    await grantAnalyticsConsent(page);
  }
  await page.route("**/api/v1/config", async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        posthog: {
          enabled: true,
          projectApiKey: "phc_e2e_positive_control",
          host,
          requireConsent,
        },
      }),
    });
  });
}

test.describe("product analytics loads once configured", () => {
  test("stubbing the config endpoint makes the dashboard load posthog-js", async ({ page }) => {
    await stubPostHogConfig(page, INGEST_PATH);

    // Intercept every call to the first-party proxy so the control stays
    // offline (the real proxy would forward to PostHog Cloud).
    const ingestUrls: string[] = [];
    await page.route(
      (url) => url.pathname.startsWith(`${INGEST_PATH}/`),
      async (route) => {
        ingestUrls.push(route.request().url());
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({ status: 1 }),
        });
      },
    );

    const requests = collectRequests(page);

    await page.goto("orgs/test/login");
    await page.waitForLoadState("networkidle");

    // The analytics chunk is fetched lazily as soon as the config resolves.
    await expect
      .poll(() => requests.map((r) => r.url()).filter((u) => POSTHOG_CHUNK_RE.test(u)).length, {
        message: "the posthog-js chunk must be downloaded once the server reports it enabled",
        timeout: 15000,
      })
      .toBeGreaterThan(0);

    // …and it must then actually talk to the configured PostHog host.
    await expect
      .poll(() => ingestUrls.length, {
        message: "an initialized PostHog client must reach its configured host",
        timeout: 20000,
      })
      .toBeGreaterThan(0);
  });

  // The other half of the same contract, made explicit: the dashboard can only
  // reach a third-party analytics host the SERVER was configured with. A host
  // that exists only in what the browser was told (here a stubbed config
  // naming PostHog Cloud, which this server does not use) is refused by the
  // policy before any request leaves the page.
  test("a PostHog host absent from the server config is refused by the CSP", async ({ page }) => {
    await page.addInitScript(() => {
      const store: string[] = [];
      (window as unknown as { __cspViolations: string[] }).__cspViolations = store;
      document.addEventListener("securitypolicyviolation", (event) => {
        store.push(`${event.effectiveDirective} ${event.blockedURI}`);
      });
    });

    await stubPostHogConfig(page, "https://eu.i.posthog.com");

    // Anything that DID get out would land here.
    const escaped: string[] = [];
    await page.route(/posthog\.com/, async (route) => {
      escaped.push(route.request().url());
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ status: 1 }),
      });
    });

    const requests = collectRequests(page);

    await page.goto("orgs/test/login");
    await page.waitForLoadState("networkidle");

    // Not vacuous: the client did boot and try.
    await expect
      .poll(() => requests.map((r) => r.url()).filter((u) => POSTHOG_CHUNK_RE.test(u)).length, {
        message: "the posthog-js chunk must be downloaded once the config reports it enabled",
        timeout: 15000,
      })
      .toBeGreaterThan(0);

    // The stored value is "<directive> <blockedURI>": parse the URI and compare
    // its host, so a violation naming some OTHER host that merely contains the
    // substring (an attacker-controlled path, say) cannot satisfy this.
    await expect
      .poll(
        async () =>
          (
            await page.evaluate(
              () => (window as unknown as { __cspViolations?: string[] }).__cspViolations ?? [],
            )
          ).filter((violation) => {
            const blockedURI = violation.slice(violation.indexOf(" ") + 1);
            try {
              return new URL(blockedURI).hostname === "eu.i.posthog.com";
            } catch {
              return false;
            }
          }).length,
        {
          message: "the policy must refuse the unconfigured PostHog host",
          timeout: 20000,
        },
      )
      .toBeGreaterThan(0);

    expect(escaped, "no request may reach a host the server CSP does not allow").toEqual([]);
  });
});

test.describe("product analytics waits for consent", () => {
  test("configured analytics asks first and loads nothing until accepted", async ({ page }) => {
    await stubPostHogConfig(page, INGEST_PATH, false);
    await page.route(
      (url) => url.pathname.startsWith(`${INGEST_PATH}/`),
      async (route) => {
        await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ status: 1 }) });
      },
    );

    const requests = collectRequests(page);
    const chunks = () => requests.map((r) => r.url()).filter((u) => POSTHOG_CHUNK_RE.test(u)).length;

    await page.goto("orgs/test/login");
    const banner = page.getByTestId("analytics-consent-banner");
    await expect(banner).toBeVisible();
    await page.waitForTimeout(1000);
    expect(chunks(), "no analytics code before an answer").toBe(0);

    await page.getByTestId("analytics-consent-accept").click();
    await expect(banner).toBeHidden();
    await expect
      .poll(chunks, { message: "accepting loads posthog-js", timeout: 15000 })
      .toBeGreaterThan(0);
  });

  test("refusing keeps analytics off and is remembered", async ({ page }) => {
    await stubPostHogConfig(page, INGEST_PATH, false);

    const requests = collectRequests(page);
    const chunks = () => requests.map((r) => r.url()).filter((u) => POSTHOG_CHUNK_RE.test(u)).length;

    await page.goto("orgs/test/login");
    await page.getByTestId("analytics-consent-refuse").click();
    await expect(page.getByTestId("analytics-consent-banner")).toBeHidden();

    await page.reload();
    await page.waitForLoadState("networkidle");
    await page.waitForTimeout(1000);
    await expect(page.getByTestId("analytics-consent-banner")).toBeHidden();
    expect(chunks(), "a refusal loads no analytics code").toBe(0);
  });

  test("Global Privacy Control counts as a refusal", async ({ page }) => {
    await page.addInitScript(() => {
      Object.defineProperty(Navigator.prototype, "globalPrivacyControl", { get: () => true });
    });
    await stubPostHogConfig(page, INGEST_PATH, false);

    const requests = collectRequests(page);

    await page.goto("orgs/test/login");
    await page.waitForLoadState("networkidle");
    await page.waitForTimeout(1000);
    await expect(page.getByTestId("analytics-consent-banner")).toBeHidden();
    expect(requests.map((r) => r.url()).filter((u) => POSTHOG_CHUNK_RE.test(u))).toHaveLength(0);
  });

  test("posthog.require_consent off skips the banner and loads analytics", async ({ page }) => {
    await stubPostHogConfig(page, INGEST_PATH, false, false);
    await page.route(
      (url) => url.pathname.startsWith(`${INGEST_PATH}/`),
      async (route) => {
        await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ status: 1 }) });
      },
    );

    const requests = collectRequests(page);
    const chunks = () => requests.map((r) => r.url()).filter((u) => POSTHOG_CHUNK_RE.test(u)).length;

    await page.goto("orgs/test/login");
    await expect
      .poll(chunks, { message: "analytics load without asking", timeout: 15000 })
      .toBeGreaterThan(0);
    await expect(page.getByTestId("analytics-consent-banner")).toBeHidden();
  });

  test("posthog.require_consent off still honours an opt-out", async ({ page }) => {
    await page.addInitScript((key) => {
      window.localStorage.setItem(key, JSON.stringify({ value: "denied", at: new Date().toISOString() }));
    }, CONSENT_KEY);
    await stubPostHogConfig(page, INGEST_PATH, false, false);

    const requests = collectRequests(page);

    await page.goto("orgs/test/login");
    await page.waitForLoadState("networkidle");
    await page.waitForTimeout(1000);
    await expect(page.getByTestId("analytics-consent-banner")).toBeHidden();
    expect(requests.map((r) => r.url()).filter((u) => POSTHOG_CHUNK_RE.test(u))).toHaveLength(0);
  });
});
