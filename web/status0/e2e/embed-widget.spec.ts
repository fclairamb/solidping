import { test, expect, type APIRequestContext, type Page } from "@playwright/test";
import { API_BASE as BASE, STATUS_BASE } from "./fixtures";

/**
 * Embeddable status widget, `/embed/v1/widget.js` (spec 2026-08-08-08).
 *
 * These tests deliberately run the widget from a FOREIGN origin: the fixture
 * page is served by a Playwright route on `http://widget-host.test/`, so the
 * script load and the summary fetch are genuinely cross-origin, exactly as
 * they are on a customer's site. Anything that only worked same-origin (a
 * missing CORS header, a credentialed fetch) fails here.
 *
 * Everything under `/embed/v1/` is a frozen public contract, so these are
 * contract tests, not implementation tests: they assert what a customer's page
 * ends up with, not how the widget got there.
 */

const FIXTURE_ORIGIN = "http://widget-host.test";
const FIXTURE_URL = `${FIXTURE_ORIGIN}/embed-fixture.html`;

/**
 * Chrome's Private/Local Network Access checks block a page on a public origin
 * from touching a loopback address — an artifact of the SolidPing server
 * living on localhost during tests, not of the widget. In production both the
 * customer's site and the SolidPing host are ordinary public origins and PNA
 * never applies. CORS itself stays fully enforced with these flags, which is
 * the check that actually matters here: the positive tests below only pass
 * because the API really does answer cross-origin.
 */
test.use({
  launchOptions: {
    args: [
      "--disable-features=LocalNetworkAccessChecks,PrivateNetworkAccessChecks,BlockInsecurePrivateNetworkRequests",
    ],
  },
});

/** Credentials per seeded org: `make dev` seeds `default`, test mode `test`. */
const ORG_LOGINS = [
  { org: "default", email: "admin@solidping.io", password: "solidpass" },
  { org: "test", email: "test@test.com", password: "test" },
];

const PILL = '[data-testid="solidping-widget-pill"]';
const LABEL = '[data-testid="solidping-widget-label"]';
const UPDATED = '[data-testid="solidping-widget-updated"]';
const NEW_TAB_HINT = '[data-testid="solidping-widget-new-tab-hint"]';
const SUMMARY_ROUTE = "**/api/v1/status-pages/**/summary";

async function login(
  request: APIRequestContext,
): Promise<{ org: string; token: string }> {
  const wanted = process.env.E2E_ORG;
  const candidates = wanted
    ? ORG_LOGINS.filter((c) => c.org === wanted)
    : ORG_LOGINS;

  for (const { org, email, password } of candidates) {
    const response = await request.post(`${BASE}/api/v1/auth/login`, {
      data: { org, email, password },
    });
    if (response.ok()) {
      const body = (await response.json()) as { accessToken: string };

      return { org, token: body.accessToken };
    }
  }

  throw new Error(`Could not log in to ${BASE} for any known seeded org`);
}

/** Seeds a public, enabled status page the widget can actually resolve. */
async function seedPublicPage(
  request: APIRequestContext,
): Promise<{ org: string; slug: string; name: string }> {
  const { org, token } = await login(request);
  const suffix = Date.now().toString().slice(-9);
  const slug = `e2e-widget-${suffix}`;
  const name = `E2E Widget ${suffix}`;

  const response = await request.post(`${BASE}/api/v1/orgs/${org}/status-pages`, {
    headers: { Authorization: `Bearer ${token}` },
    data: { name, slug, enabled: true, visibility: "public" },
  });
  expect(
    response.status(),
    `POST status-pages -> ${await response.text()}`,
  ).toBeLessThan(300);

  return { org, slug, name };
}

/**
 * Serves a host page on a foreign origin carrying the exact snippet we hand
 * customers in the dashboard. Only the fixture HTML is intercepted; the
 * widget script and the summary API are fetched from the real server.
 */
async function gotoFixture(page: Page, scriptAttributes: string) {
  const html = `<!doctype html>
<html><head><meta charset="utf-8"><title>host site</title></head>
<body>
  <h1>Customer marketing site</h1>
  <p id="anchor">Status:
    <script async src="${BASE}/embed/v1/widget.js" ${scriptAttributes}></script>
  </p>
</body></html>`;

  await page.route(`${FIXTURE_ORIGIN}/**`, (route) =>
    route.fulfill({ status: 200, contentType: "text/html", body: html }),
  );
  await page.goto(FIXTURE_URL);
}

/** Fulfills every summary request with a caller-supplied hostile payload. */
async function stubSummary(page: Page, body: unknown) {
  await page.route("**/api/v1/status-pages/**/summary", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      headers: { "Access-Control-Allow-Origin": "*" },
      body: JSON.stringify(body),
    }),
  );
}

test.describe("Embeddable status widget", () => {
  test.describe.configure({ timeout: 90_000 });

  // --- Staleness, live region, new-tab hint (audit finding S-M9). ---

  test("marks the widget stale after two consecutive failed polls and recovers on the next success", async ({
    page,
  }) => {
    const okBody = {
      status: "operational",
      page: { name: "ok", slug: "ok", url: "https://status.example.com/" },
    };
    let failing = false;
    let failedPolls = 0;
    let releaseSecond = () => {};
    const secondGate = new Promise<void>((resolve) => {
      releaseSecond = resolve;
    });
    // One route handler for the whole test (no unroute/reroute race): healthy
    // until `failing` flips, then the first failure aborts immediately and the
    // second is held on secondGate so the "still green after one failure"
    // assertion is deterministic rather than racing the 200ms tick.
    await page.route(SUMMARY_ROUTE, async (route) => {
      if (!failing) {
        return route.fulfill({
          status: 200,
          contentType: "application/json",
          headers: { "Access-Control-Allow-Origin": "*" },
          body: JSON.stringify(okBody),
        });
      }
      // Hold every poll after the first failure BEFORE incrementing, so the
      // "exactly one failure so far" state persists until the test releases
      // secondGate (no sampling race against the 200ms tick).
      if (failedPolls >= 1) await secondGate;
      failedPolls++;
      return route.abort();
    });

    await gotoFixture(page, `data-page="x/y" data-poll-interval="200"`);

    const pill = page.locator(PILL);
    await expect(pill).toBeVisible({ timeout: 30_000 });
    await expect(page.locator(LABEL)).toHaveText("All systems operational");

    failing = true;
    await expect.poll(() => failedPolls, { timeout: 10_000 }).toBe(1);
    await expect(page.locator(LABEL)).toHaveText("All systems operational");

    // Second consecutive failure: the neutral unknown state replaces the
    // (now untrustworthy) green, with data-stale as the embedder CSS hook on
    // the host element (reachable from host-page CSS, unlike the shadow root).
    const staleAttr = () =>
      page.evaluate(() =>
        document
          .querySelector("[data-solidping-widget]")
          ?.getAttribute("data-stale"),
      );

    releaseSecond();
    await expect(page.locator(LABEL)).toHaveText("Status unknown", {
      timeout: 10_000,
    });
    expect(await staleAttr()).toBe("true");
    expect(await pill.getAttribute("class")).toContain("sp-unknown");

    // Screen-reader-only staleness line reports the age of the last good
    // poll (well under a minute ago here, so it floors at 1 minute).
    await expect(page.locator(UPDATED)).toHaveText(/Last updated \d+ min ago/);

    // Recovery: the next successful poll restores the real status.
    failing = false;
    await expect(page.locator(LABEL)).toHaveText("All systems operational", {
      timeout: 10_000,
    });
    expect(await staleAttr()).toBe("false");
    expect(await page.locator(UPDATED).textContent()).toBe("");
  });

  test("renders the unknown state after two failed polls even when nothing ever succeeded", async ({
    page,
  }) => {
    await page.route(SUMMARY_ROUTE, (route) => route.abort());
    await gotoFixture(page, `data-page="any/thing" data-poll-interval="200"`);

    // No successful poll ever happened, so there is no stale green to show —
    // but after the failure threshold the widget still surfaces a neutral
    // unavailable state instead of staying blank forever.
    await expect(page.locator(PILL)).toBeVisible({ timeout: 10_000 });
    await expect(page.locator(LABEL)).toHaveText("Status unknown");
    expect(
      await page.evaluate(() =>
        document
          .querySelector("[data-solidping-widget]")
          ?.getAttribute("data-stale"),
      ),
    ).toBe("true");
    // No last-success timestamp exists, so no updated-age line is rendered.
    expect(await page.locator(UPDATED).textContent()).toBe("");
  });

  test("the status label is a polite live region and updates are announced", async ({
    page,
  }) => {
    await stubSummary(page, {
      status: "operational",
      page: { name: "ok", slug: "ok", url: "https://status.example.com/" },
    });

    await gotoFixture(page, `data-page="x/y"`);

    const label = page.locator(LABEL);
    await expect(label).toBeVisible({ timeout: 30_000 });
    expect(await label.getAttribute("role")).toBe("status");
    expect(await label.getAttribute("aria-live")).toBe("polite");

    // A status change really does flow through the live region element.
    await page.unroute(SUMMARY_ROUTE);
    await stubSummary(page, {
      status: "down",
      page: { name: "ok", slug: "ok", url: "https://status.example.com/" },
    });
    // Default 60 s cadence is too slow here; force a fast poll instead.
    await gotoFixture(page, `data-page="x/y" data-poll-interval="200"`);
    await expect(page.locator(LABEL)).toHaveText("Major outage", {
      timeout: 10_000,
    });
    expect(await page.locator(LABEL).getAttribute("role")).toBe("status");
  });

  test("linked pills announce that they open in a new tab without changing the visible label", async ({
    page,
  }) => {
    await stubSummary(page, {
      status: "operational",
      page: { name: "ok", slug: "ok", url: "https://status.example.com/" },
    });

    await gotoFixture(page, `data-page="x/y"`);

    const pill = page.locator(PILL);
    await expect(pill).toBeVisible({ timeout: 30_000 });

    expect(await pill.getAttribute("target")).toBe("_blank");
    expect(await pill.getAttribute("rel")).toContain("noopener");

    // The hint is a screen-reader-only sibling of the label, so the visible
    // label text is unchanged while the accessible name includes the hint.
    const hint = page.locator(NEW_TAB_HINT);
    await expect(hint).toHaveText("(opens in a new tab)");
    await expect(page.locator(LABEL)).toHaveText("All systems operational");

    // The accessible name includes the hint (subtree text, as screen readers
    // flatten it).
    const name = await pill.evaluate((el) => el.textContent);
    expect(name).toContain("(opens in a new tab)");
  });

  test("the new-tab hint can be overridden and is absent on non-linked pills", async ({
    page,
  }) => {
    await stubSummary(page, {
      status: "operational",
      page: { name: "ok", slug: "ok", url: "https://status.example.com/" },
    });

    await gotoFixture(
      page,
      `data-page="x/y" data-label-new-tab="opens separately"`,
    );
    await expect(page.locator(PILL)).toBeVisible({ timeout: 30_000 });
    await expect(page.locator(NEW_TAB_HINT)).toHaveText("opens separately");

    // data-link="false" degrades the pill to an inert span: no link, no hint.
    await gotoFixture(page, `data-page="x/y" data-link="false"`);
    await expect(page.locator(PILL)).toBeVisible({ timeout: 30_000 });
    expect(await page.locator(NEW_TAB_HINT).count()).toBe(0);
    expect(await page.locator(PILL).getAttribute("target")).toBeNull();
  });

  test("serves the widget script with a long public cache lifetime", async ({
    request,
  }) => {
    const response = await request.get(`${BASE}/embed/v1/widget.js`);
    expect(response.status()).toBe(200);
    expect(response.headers()["content-type"]).toContain(
      "application/javascript",
    );
    expect(response.headers()["cache-control"]).toBe("public, max-age=3600");
  });

  test("renders an inline pill in shadow DOM, linking to the status page", async ({
    page,
    request,
  }) => {
    const { org, slug } = await seedPublicPage(request);

    await gotoFixture(page, `data-page="${org}/${slug}"`);

    // Playwright selectors pierce open shadow roots, so this locator only
    // resolves if the pill really is inside the shadow tree.
    const pill = page.locator(PILL);
    await expect(pill).toBeVisible({ timeout: 30_000 });

    // A freshly created page has no resources, so it rolls up to "unknown"
    // (models.RollupPageStatus) — the label is the built-in English default.
    await expect(page.locator(LABEL)).toHaveText("Status unknown");

    const href = await pill.getAttribute("href");
    expect(href).toContain(`${STATUS_BASE}/${org}/${slug}`);
    expect(href).toMatch(/^https?:\/\//);
    expect(await pill.getAttribute("rel")).toContain("noopener");

    // Inline mode renders where the tag sits, not appended to <body>.
    const insideAnchor = await page.evaluate(
      () => document.querySelector("#anchor [data-solidping-widget]") !== null,
    );
    expect(insideAnchor).toBe(true);

    // The host element must be a shadow host, not plain light DOM.
    const hasShadowRoot = await page.evaluate(
      () =>
        (document.querySelector("[data-solidping-widget]") as HTMLElement)
          .shadowRoot !== null,
    );
    expect(hasShadowRoot).toBe(true);
  });

  test("renders a fixed corner pill in floating mode", async ({
    page,
    request,
  }) => {
    const { org, slug } = await seedPublicPage(request);

    await gotoFixture(
      page,
      `data-page="${org}/${slug}" data-mode="floating" data-position="bottom-left" data-theme="dark"`,
    );

    const pill = page.locator(PILL);
    await expect(pill).toBeVisible({ timeout: 30_000 });

    // Floating mode escapes the surrounding paragraph and is appended to
    // <body> so `position: fixed` is not trapped by a transformed ancestor.
    const placement = await page.evaluate(() => {
      const host = document.querySelector(
        "[data-solidping-widget]",
      ) as HTMLElement;
      const root = host.shadowRoot!.querySelector(".sp-root") as HTMLElement;

      return {
        parentIsBody: host.parentElement === document.body,
        position: getComputedStyle(root).position,
        classes: root.className,
      };
    });
    expect(placement.parentIsBody).toBe(true);
    expect(placement.position).toBe("fixed");
    expect(placement.classes).toContain("sp-bottom-left");
    expect(placement.classes).toContain("sp-dark");
  });

  test("applies per-state label overrides", async ({ page, request }) => {
    const { org, slug } = await seedPublicPage(request);

    await gotoFixture(
      page,
      `data-page="${org}/${slug}" data-label-unknown="Checking things"`,
    );

    await expect(page.locator(LABEL)).toHaveText("Checking things", {
      timeout: 30_000,
    });
  });

  // --- Spec 2026-08-08-09: data-force-status and data-size. ---

  test("data-force-status renders each state statically without ever polling the summary endpoint", async ({
    page,
  }) => {
    const FORCED_LABELS: Record<string, string> = {
      operational: "All systems operational",
      degraded: "Degraded performance",
      down: "Major outage",
      maintenance: "Under maintenance",
      unknown: "Status unknown",
    };

    for (const status of Object.keys(FORCED_LABELS)) {
      let summaryRequested = false;
      await page.route("**/api/v1/status-pages/**/summary", (route) => {
        summaryRequested = true;
        return route.abort();
      });

      await gotoFixture(
        page,
        `data-page="any/thing" data-force-status="${status}"`,
      );

      const pill = page.locator(PILL);
      await expect(pill).toBeVisible({ timeout: 30_000 });
      await expect(page.locator(LABEL)).toHaveText(FORCED_LABELS[status]);
      expect(await pill.getAttribute("href")).toBeNull();
      expect(summaryRequested, `status=${status}`).toBe(false);

      await page.unroute("**/api/v1/status-pages/**/summary");
    }
  });

  test("ignores an invalid data-force-status and falls back to normal polling", async ({
    page,
    request,
  }) => {
    const { org, slug } = await seedPublicPage(request);

    await gotoFixture(
      page,
      `data-page="${org}/${slug}" data-force-status="not-a-real-status"`,
    );

    // Falls through to the real poll, which resolves the seeded (resource-less)
    // page to "unknown" — proof the invalid value was ignored rather than
    // silently rendering nothing.
    await expect(page.locator(LABEL)).toHaveText("Status unknown", {
      timeout: 30_000,
    });
  });

  test("data-size scales the pill and md stays pixel-identical to the default", async ({
    page,
  }) => {
    const measure = async () => {
      await expect(page.locator(PILL)).toBeVisible({ timeout: 30_000 });
      return page.evaluate(() => {
        const host = document.querySelector(
          "[data-solidping-widget]",
        ) as HTMLElement;
        const pill = host.shadowRoot!.querySelector(
          '[data-testid="solidping-widget-pill"]',
        ) as HTMLElement;
        const style = getComputedStyle(pill);
        return { padding: style.padding, fontSize: style.fontSize };
      });
    };

    await gotoFixture(page, `data-page="any/thing" data-force-status="operational"`);
    const noAttr = await measure();

    await gotoFixture(
      page,
      `data-page="any/thing" data-force-status="operational" data-size="md"`,
    );
    const explicitMd = await measure();
    expect(explicitMd).toEqual(noAttr);

    // An unrecognized value falls back to "md" — same as the doc-comment
    // contract for every other enum attribute on this widget.
    await gotoFixture(
      page,
      `data-page="any/thing" data-force-status="operational" data-size="xl"`,
    );
    const invalidSize = await measure();
    expect(invalidSize).toEqual(noAttr);

    await gotoFixture(
      page,
      `data-page="any/thing" data-force-status="operational" data-size="sm"`,
    );
    const sm = await measure();
    expect(sm).not.toEqual(noAttr);

    await gotoFixture(
      page,
      `data-page="any/thing" data-force-status="operational" data-size="lg"`,
    );
    const lg = await measure();
    expect(lg).not.toEqual(noAttr);
    expect(lg).not.toEqual(sm);

    // sm < default(md) < lg, confirmed via the parsed pixel font-size.
    const px = (v: string) => parseFloat(v);
    expect(px(sm.fontSize)).toBeLessThan(px(noAttr.fontSize));
    expect(px(lg.fontSize)).toBeGreaterThan(px(noAttr.fontSize));
  });

  test("renders a hostile label as text under data-force-status, with no network path to race against", async ({
    page,
  }) => {
    const hostile = `<img src=x onerror="window.__pwned=1">`;
    await gotoFixture(
      page,
      `data-page="any/thing" data-force-status="down" data-label-down="${hostile.replace(/"/g, "&quot;")}"`,
    );

    const label = page.locator(LABEL);
    await expect(label).toBeVisible({ timeout: 30_000 });
    await expect(label).toHaveText(hostile);

    const injected = await page.evaluate(() => {
      const host = document.querySelector(
        "[data-solidping-widget]",
      ) as HTMLElement;

      return {
        images: host.shadowRoot!.querySelectorAll("img").length,
        pwned: (window as unknown as { __pwned?: number }).__pwned ?? 0,
      };
    });
    expect(injected.images).toBe(0);
    expect(injected.pwned).toBe(0);
  });

  test("renders the unknown pill after repeated failures for an unknown page slug", async ({
    page,
  }) => {
    // An unknown slug 404s on every poll; after the failure threshold the
    // widget surfaces the neutral unknown state instead of staying invisible
    // forever (and never leaves a stale green behind).
    await gotoFixture(
      page,
      `data-page="nope-org/nope-slug" data-poll-interval="200"`,
    );

    await expect(page.locator(PILL)).toBeVisible({ timeout: 10_000 });
    await expect(page.locator(LABEL)).toHaveText("Status unknown");
    // The host page's own content is untouched.
    await expect(page.locator("#anchor")).toHaveText(/Status:/);
  });

  test("renders the unknown pill when the summary request fails outright", async ({
    page,
  }) => {
    await page.route("**/api/v1/status-pages/**/summary", (route) =>
      route.abort(),
    );
    await gotoFixture(page, `data-page="any/thing" data-poll-interval="200"`);

    await expect(page.locator(PILL)).toBeVisible({ timeout: 10_000 });
    await expect(page.locator(LABEL)).toHaveText("Status unknown");
  });

  // --- Security: this script runs on pages we do not control. ---

  test("renders a hostile label as text, never as markup", async ({ page }) => {
    await stubSummary(page, {
      status: "operational",
      page: { name: "ok", slug: "ok", url: `${BASE}${STATUS_BASE}/x/y` },
    });

    const hostile = `<img src=x onerror="window.__pwned=1">`;
    await gotoFixture(
      page,
      `data-page="x/y" data-label-operational="${hostile.replace(/"/g, "&quot;")}"`,
    );

    const label = page.locator(LABEL);
    await expect(label).toBeVisible({ timeout: 30_000 });
    // Verbatim text — the angle brackets survived as characters.
    await expect(label).toHaveText(hostile);

    const injected = await page.evaluate(() => {
      const host = document.querySelector(
        "[data-solidping-widget]",
      ) as HTMLElement;

      return {
        images: host.shadowRoot!.querySelectorAll("img").length,
        pwned: (window as unknown as { __pwned?: number }).__pwned ?? 0,
      };
    });
    expect(injected.images).toBe(0);
    expect(injected.pwned).toBe(0);
  });

  test("drops a hostile page.url instead of turning it into an href", async ({
    page,
  }) => {
    await stubSummary(page, {
      status: "down",
      page: {
        name: "evil",
        slug: "evil",
        url: "javascript:window.__pwned=1",
      },
    });

    await gotoFixture(page, `data-page="x/y"`);

    const pill = page.locator(PILL);
    await expect(pill).toBeVisible({ timeout: 30_000 });
    await expect(page.locator(LABEL)).toHaveText("Major outage");

    const anchor = await page.evaluate(() => {
      const host = document.querySelector(
        "[data-solidping-widget]",
      ) as HTMLElement;
      const el = host.shadowRoot!.querySelector(
        '[data-testid="solidping-widget-pill"]',
      )!;

      return { tag: el.tagName.toLowerCase(), href: el.getAttribute("href") };
    });
    // No anchor, no href: an unusable scheme degrades to a plain, inert pill.
    expect(anchor.href).toBeNull();
    expect(anchor.tag).toBe("span");
  });

  test("keeps the pill inert for a non-http page.url scheme (data:)", async ({
    page,
  }) => {
    await stubSummary(page, {
      status: "operational",
      page: {
        name: "ok",
        slug: "ok",
        url: "data:text/html,<script>window.__pwned=1</script>",
      },
    });

    await gotoFixture(page, `data-page="x/y"`);

    await expect(page.locator(PILL)).toBeVisible({ timeout: 30_000 });
    expect(await page.locator(PILL).getAttribute("href")).toBeNull();
  });

  // Positive control for the two tests above: with a legitimate http(s) URL
  // the very same code path DOES produce a clickable anchor, so those
  // assertions cannot be passing merely because nothing ever links.
  test("still links when page.url is a legitimate https URL", async ({
    page,
  }) => {
    await stubSummary(page, {
      status: "operational",
      page: { name: "ok", slug: "ok", url: "https://status.example.com/" },
    });

    await gotoFixture(page, `data-page="x/y"`);

    const pill = page.locator(PILL);
    await expect(pill).toBeVisible({ timeout: 30_000 });
    expect(await pill.getAttribute("href")).toBe("https://status.example.com/");
    expect(
      await page.evaluate(() => {
        const host = document.querySelector(
          "[data-solidping-widget]",
        ) as HTMLElement;

        return host
          .shadowRoot!.querySelector(
            '[data-testid="solidping-widget-pill"]',
          )!
          .tagName.toLowerCase();
      }),
    ).toBe("a");
  });

  // --- Spec 2026-08-10: data-link opt-out. ---

  test("data-link=\"false\" keeps the pill an inert span even with a valid page.url", async ({
    page,
  }) => {
    await stubSummary(page, {
      status: "operational",
      page: { name: "ok", slug: "ok", url: "https://status.example.com/" },
    });

    await gotoFixture(page, `data-page="x/y" data-link="false"`);

    const pill = page.locator(PILL);
    await expect(pill).toBeVisible({ timeout: 30_000 });

    const result = await page.evaluate(() => {
      const host = document.querySelector(
        "[data-solidping-widget]",
      ) as HTMLElement;
      const el = host.shadowRoot!.querySelector(
        '[data-testid="solidping-widget-pill"]',
      )!;

      return {
        tag: el.tagName.toLowerCase(),
        href: el.getAttribute("href"),
        target: el.getAttribute("target"),
      };
    });
    expect(result.tag).toBe("span");
    expect(result.href).toBeNull();
    expect(result.target).toBeNull();
  });

  // Regression pin on the additive guarantee: omitting data-link must leave
  // existing pasted snippets linking exactly as before this attribute
  // existed. This is a positive control for the test above — proof the span
  // there comes from data-link="false", not from some unrelated regression
  // that silently stopped linking altogether.
  test("omitting data-link keeps the existing linked-when-safe behavior unchanged", async ({
    page,
  }) => {
    await stubSummary(page, {
      status: "operational",
      page: { name: "ok", slug: "ok", url: "https://status.example.com/" },
    });

    await gotoFixture(page, `data-page="x/y"`);

    const pill = page.locator(PILL);
    await expect(pill).toBeVisible({ timeout: 30_000 });
    expect(await pill.getAttribute("href")).toBe("https://status.example.com/");
    expect(
      await page.evaluate(() => {
        const host = document.querySelector(
          "[data-solidping-widget]",
        ) as HTMLElement;

        return host
          .shadowRoot!.querySelector(
            '[data-testid="solidping-widget-pill"]',
          )!
          .tagName.toLowerCase();
      }),
    ).toBe("a");
  });

  test("an unrecognized data-link value falls back to the default linked behavior", async ({
    page,
  }) => {
    await stubSummary(page, {
      status: "operational",
      page: { name: "ok", slug: "ok", url: "https://status.example.com/" },
    });

    await gotoFixture(page, `data-page="x/y" data-link="nope"`);

    const pill = page.locator(PILL);
    await expect(pill).toBeVisible({ timeout: 30_000 });
    expect(await pill.getAttribute("href")).toBe("https://status.example.com/");
  });

  test("never sends credentials with the summary request", async ({ page }) => {
    let sawCookieOrAuth = false;
    await page.route("**/api/v1/status-pages/**/summary", async (route) => {
      const headers = route.request().headers();
      if (headers["cookie"] || headers["authorization"]) {
        sawCookieOrAuth = true;
      }
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        headers: { "Access-Control-Allow-Origin": "*" },
        body: JSON.stringify({
          status: "operational",
          page: { name: "ok", slug: "ok", url: "https://status.example.com/" },
        }),
      });
    });

    await gotoFixture(page, `data-page="x/y"`);
    await expect(page.locator(PILL)).toBeVisible({ timeout: 30_000 });
    expect(sawCookieOrAuth).toBe(false);
  });
});
