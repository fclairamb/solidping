import { test, expect } from "@playwright/test";
import {
  API_BASE as BASE,
  STATUS_BASE,
  resolveDefaultStatusPage,
} from "./fixtures";

/** Obtain a JWT token for the test org (same recipe as status-updates.spec.ts). */
async function getToken(): Promise<string> {
  const res = await fetch(`${BASE}/api/v1/auth/login`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      org: "test",
      email: "test@test.com",
      password: "test",
    }),
  });
  if (!res.ok) throw new Error(`login failed: ${res.status}`);
  const data = (await res.json()) as { accessToken: string };
  return data.accessToken;
}

/** Fetch the default status page UID for an org. */
async function getDefaultStatusPageUID(
  token: string,
  org: string,
): Promise<string> {
  const res = await fetch(`${BASE}/api/v1/status-pages/${org}`, {
    headers: { Authorization: `Bearer ${token}` },
  });
  if (!res.ok) throw new Error(`status page lookup failed: ${res.status}`);
  const data = (await res.json()) as { uid: string };
  return data.uid;
}

// The public page in Portuguese. A regional catalog that never renders is
// invisible to a key-parity test: the page just shows English (or the raw key)
// with no error, which is how pt-BR/pt-PT shipped dead the first time —
// `nonExplicitSupportedLngs` made i18next look "pt-BR" up under "pt".
test.describe("Public status page in Portuguese", () => {
  for (const { tag, htmlLang, poweredBy } of [
    { tag: "pt-BR", htmlLang: "pt-BR", poweredBy: "Desenvolvido por SolidPing.io" },
    { tag: "pt-PT", htmlLang: "pt-PT", poweredBy: "Desenvolvido por SolidPing.io" },
    // A bare `pt` is European Portuguese, as the server resolves it.
    { tag: "pt", htmlLang: "pt-PT", poweredBy: "Desenvolvido por SolidPing.io" },
  ]) {
    test(`?lang=${tag} renders Portuguese labels`, async ({ page }) => {
      const target = await resolveDefaultStatusPage();
      const pageErrors: string[] = [];
      page.on("pageerror", (err) => pageErrors.push(err.message));

      await page.goto(
        `${BASE}${STATUS_BASE}/${target.org}/${target.slug}?lang=${encodeURIComponent(tag)}`,
      );
      await page.waitForLoadState("networkidle");

      await expect(page.getByText(target.name).first()).toBeVisible({
        timeout: 10000,
      });
      await expect(page.locator("html")).toHaveAttribute("lang", htmlLang);
      await expect(page.getByText(poweredBy).first()).toBeVisible();
      // No raw key leaked into the page instead of a translation.
      await expect(page.getByText(/^status\./)).toHaveCount(0);
      expect(pageErrors).toEqual([]);
    });
  }

  test("the language switcher offers both Portuguese variants and switches", async ({
    page,
  }) => {
    const target = await resolveDefaultStatusPage();

    await page.goto(
      `${BASE}${STATUS_BASE}/${target.org}/${target.slug}?lang=en`,
    );
    await page.waitForLoadState("networkidle");

    await page.getByTestId("language-switcher").click();
    await expect(
      page.getByTestId("language-switcher-option-pt-BR"),
    ).toBeVisible();
    await expect(
      page.getByTestId("language-switcher-option-pt-PT"),
    ).toBeVisible();

    await page.getByTestId("language-switcher-option-pt-BR").click();

    await expect(page.locator("html")).toHaveAttribute("lang", "pt-BR");
    await expect(
      page.getByTestId("language-switcher-code"),
    ).toHaveText("PT-BR");
    await expect(
      page.getByText("Desenvolvido por SolidPing.io").first(),
    ).toBeVisible();
  });

  test("?lang=pt-BR renders update timestamps with a localized date and a timezone abbreviation", async ({
    page,
  }) => {
    const target = await resolveDefaultStatusPage();

    const token = await getToken();
    const pageUID = await getDefaultStatusPageUID(token, "test");
    const createRes = await fetch(
      `${BASE}/api/v1/orgs/test/status-updates`,
      {
        method: "POST",
        headers: {
          Authorization: `Bearer ${token}`,
          "Content-Type": "application/json",
        },
        body: JSON.stringify({
          statusPageUid: pageUID,
          kind: "info",
          title: "Locale timestamp test",
          bodyMarkdown: "Timestamp rendering check.",
          publishedAt: new Date().toISOString(),
        }),
      },
    );
    if (createRes.status === 404 || createRes.status === 405) {
      test.skip(true, "Status updates API not available yet");
      return;
    }
    expect(createRes.ok).toBe(true);
    const created = (await createRes.json()) as { uid: string };

    await page.goto(
      `${BASE}${STATUS_BASE}/${target.org}/${target.slug}?lang=pt-BR`,
    );
    await page.waitForLoadState("networkidle");

    const card = page.locator(`#update-${created.uid}`);
    await expect(card).toBeVisible({ timeout: 10_000 });

    // The absolute timestamp (title of the <time>) must be formatted in
    // Portuguese (a Portuguese month abbreviation like "dez.") AND carry a
    // timezone abbreviation — before the fix it rendered in the browser's
    // locale with no timezone at all.
    const title = await card.locator("time").first().getAttribute("title");
    expect(title).toMatch(/\b(jan|fev|mar|abr|mai|jun|jul|ago|set|out|nov|dez)\.?\b/i);
    expect(title).toMatch(/UTC|GMT|[-+]\d{2}:?\d{2}|\b[A-Z]{2,5}$/);
  });

  test("relative timestamps refresh without API polling (30s tick)", async ({
    page,
  }) => {
    test.slow();
    const target = await resolveDefaultStatusPage();

    const token = await getToken();
    const pageUID = await getDefaultStatusPageUID(token, "test");
    const createRes = await fetch(
      `${BASE}/api/v1/orgs/test/status-updates`,
      {
        method: "POST",
        headers: {
          Authorization: `Bearer ${token}`,
          "Content-Type": "application/json",
        },
        body: JSON.stringify({
          statusPageUid: pageUID,
          kind: "info",
          title: "Relative tick test",
          bodyMarkdown: "Relative time freshness check.",
          publishedAt: new Date().toISOString(),
        }),
      },
    );
    if (createRes.status === 404 || createRes.status === 405) {
      test.skip(true, "Status updates API not available yet");
      return;
    }
    expect(createRes.ok).toBe(true);
    const created = (await createRes.json()) as { uid: string };

    // Install a controlled clock before navigation so Date.now() and the
    // 30 s ticker are deterministic; the refetches still hit the mocked/
    // real endpoints normally.
    await page.clock.install();
    await page.goto(
      `${BASE}${STATUS_BASE}/${target.org}/${target.slug}?lang=pt-BR`,
    );

    const card = page.locator(`#update-${created.uid}`);
    await expect(card).toBeVisible({ timeout: 10_000 });
    const timeEl = card.locator("time").first();

    // Just published: "agora mesmo" (numeric:auto RelativeTimeFormat for
    // sub-minute gaps).
    await expect(timeEl).toHaveText(/agora|segundo/i, { timeout: 10_000 });

    // Advance past the 30 s tick: the label must recompute to "há 1 minuto"
    // without any network activity — fastForward fires the shared ticker.
    await page.clock.fastForward(61_000);
    await expect(timeEl).toHaveText(/há 1 minuto/, { timeout: 10_000 });
  });
});
