import { API_BASE, DASH_BASE, expect, getAuthToken, test, uniqueStamp, type Page } from "./fixtures";

// Coverage for spec 2026-09-25-34: the check page's Screenshots card.
//
// Seeded in test mode (server/test/testdata/testdata.go,
// createTestIncidentScreenshot): the browser check "shot-check" carries an
// incident screenshot from eu-west (the newest) and an older check-scoped
// capture from us-east, so the card has a latest capture with an incident link
// and one thumbnail in the strip. shot-check is seeded DISABLED: enabled, it
// would run every minute and, wherever the worker can start a Chrome, store
// newer `default`-region failure captures that push the fixture out of
// "latest". Tests that need a runnable check create their own.
//
// "Capture now" is driven for real up to the API: the side-car has no browser
// engine, so the capture itself is never produced here (the forced capture is
// covered by the Go tests in checkbrowser/checkjs/incidents/checkjobsvc). What
// this pins is the button, its pending state, and the rate-limit message.
const SHOT_CHECK = "00000000-0000-0000-0000-000000000025";
const SHOT_INCIDENT = "00000000-0000-0000-0000-000000000026";

async function createCheck(
  page: Page,
  token: string,
  data: Record<string, unknown>,
): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
    headers: { Authorization: `Bearer ${token}` },
    data,
  });
  expect(resp.status(), await resp.text()).toBe(201);

  return ((await resp.json()) as { uid: string }).uid;
}

async function deleteCheck(page: Page, token: string, uid: string): Promise<void> {
  await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, {
    headers: { Authorization: `Bearer ${token}` },
  });
}

test.describe("Check page screenshots", () => {
  test("shows the latest capture with its region, incident link and older captures", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    await page.goto(`${DASH_BASE}/orgs/test/checks/${SHOT_CHECK}`);

    const card = page.getByTestId("check-screenshots-card");
    await expect(card).toBeVisible();
    await expect(card).toContainText("Screenshots");

    await expect(page.getByTestId("check-screenshot-region")).toHaveText("eu-west");
    await expect(page.getByTestId("check-screenshot-trigger")).toHaveText("Opened an incident");

    const img = page.getByTestId("check-screenshot-image");
    const src = await img.getAttribute("src");
    expect(src).toContain("/pub/files/");
    expect(src).toContain("sig=");
    // The signed URL really serves a decodable image (a broken src leaves
    // naturalWidth at 0, which "visible" alone would not catch).
    await expect
      .poll(() => img.evaluate((el) => (el as HTMLImageElement).naturalWidth))
      .toBeGreaterThan(0);

    // The older, check-scoped capture sits in the strip.
    await expect(page.getByTestId("check-screenshots-thumbnail")).toHaveCount(1);
    await expect(page.getByTestId("check-screenshots-thumbnail")).toHaveAttribute(
      "title",
      /us-east/,
    );

    const incidentLink = page.getByTestId("check-screenshot-incident-link");
    await expect(incidentLink).toHaveAttribute("href", new RegExp(`/incidents/${SHOT_INCIDENT}$`));
    await incidentLink.click();
    await expect(page).toHaveURL(new RegExp(`/incidents/${SHOT_INCIDENT}$`));
    await expect(page.getByTestId("incident-screenshot-card")).toBeVisible();
  });

  test("shows the empty state on a browser check with no capture", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const uid = await createCheck(page, token, {
      name: `E2E screenshots empty ${uniqueStamp()}`,
      type: "browser",
      // Pinned, not auto: the fixture's single cloud region reports no
      // `browser` capability (there is no Chrome behind this server), and
      // automatic placement refuses to place where the check could not run.
      // A pinned region is never capability-filtered, so placement stays out
      // of what this spec is about.
      placement: "pinned",
      regions: ["default"],
      period: "01:00:00",
      config: { url: "https://acme.com/empty" },
    });

    try {
      await page.goto(`${DASH_BASE}/orgs/test/checks/${uid}`);

      const empty = page.getByTestId("check-screenshots-empty");
      await expect(empty).toBeVisible();
      await expect(empty).toContainText("No screenshot yet. Captures are taken when a run fails.");

      // The screenshot option is off, so the card links to it.
      const enable = page.getByTestId("check-screenshots-enable-link");
      await expect(enable).toHaveAttribute("href", /section=browser-screenshot/);
      await enable.click();
      await expect(page.getByTestId("check-browser-screenshot-checkbox")).toBeVisible();
      await expect(page.getByTestId("check-browser-screenshot-checkbox")).not.toBeChecked();
    } finally {
      await deleteCheck(page, token, uid);
    }
  });

  test("renders nothing for an http check", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const uid = await createCheck(page, token, {
      name: `E2E screenshots http ${uniqueStamp()}`,
      type: "http",
      config: { url: "https://acme.com/health" },
    });

    try {
      // Positive control: the card renders on the seeded browser check, so the
      // absence below is the type guard and not a wrong test id.
      await page.goto(`${DASH_BASE}/orgs/test/checks/${SHOT_CHECK}`);
      await expect(page.getByTestId("check-screenshots-card")).toBeVisible();

      await page.goto(`${DASH_BASE}/orgs/test/checks/${uid}`);
      await expect(page.getByTestId("check-detail-header")).toBeVisible();
      await expect(page.getByTestId("check-screenshots-card")).toHaveCount(0);
    } finally {
      await deleteCheck(page, token, uid);
    }
  });

  test("Capture now schedules a run, then is rate limited", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const uid = await createCheck(page, token, {
      name: `E2E capture now ${uniqueStamp()}`,
      type: "browser",
      // Pinned for the same reason as the empty-state check above.
      placement: "pinned",
      regions: ["default"],
      period: "01:00:00",
      config: { url: "https://acme.com/capture" },
    });

    // The listing is intercepted so the pending state does not depend on what
    // is behind this server: with no Chrome the real run fails within seconds,
    // and the listing's captureOutcome would end the wait before it is seen.
    // The POST and its rate limit stay real.
    await page.route(`**/api/v1/orgs/test/checks/${uid}/screenshots?*`, async (route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ data: [] }),
      });
    });

    try {
      await page.goto(`${DASH_BASE}/orgs/test/checks/${uid}`);

      const button = page.getByTestId("check-screenshots-capture-now");
      await expect(button).toBeEnabled();

      const accepted = page.waitForResponse(
        (resp) =>
          resp.url().endsWith(`/checks/${uid}/screenshots/capture`) &&
          resp.request().method() === "POST",
      );
      await button.click();
      expect((await accepted).status()).toBe(202);

      await expect(page.locator("[data-sonner-toaster]")).toContainText(/Capture requested/);
      await expect(page.getByTestId("check-screenshots-pending")).toBeVisible();
      await expect(button).toBeDisabled();

      // A second request inside the minute is refused, with the delay.
      const again = await page.request.post(
        `${API_BASE}/api/v1/orgs/test/checks/${uid}/screenshots/capture`,
        { headers: { Authorization: `Bearer ${token}` } },
      );
      expect(again.status()).toBe(429);
      expect(Number(again.headers()["retry-after"])).toBeGreaterThan(0);

      // And the UI says so: a fresh page has no pending state, the click goes
      // through to the server, and the refusal becomes a readable message.
      await page.reload();
      await page.getByTestId("check-screenshots-capture-now").click();
      await expect(page.locator("[data-sonner-toaster]")).toContainText(/Capture now is rate limited\. Try again in \d+ s\./);
    } finally {
      await page.unroute(`**/api/v1/orgs/test/checks/${uid}/screenshots?*`);
      await deleteCheck(page, token, uid);
    }
  });

  // Spec 2026-09-27-01: a "Capture now" whose run comes back without a
  // screenshot is reported by the listing (`captureOutcome`), and the card
  // stops waiting and says why — but only for THIS request, and not before.
  //
  // The listing is intercepted so the outcome is deterministic: this side-car
  // may or may not have a Chrome behind it, so the real run could succeed,
  // fail, or never be claimed. The POST is real; its requestedAt is what the
  // injected outcome answers. The recording of the outcome itself is covered
  // by the Go tests (checkworker/backend, handlers/workers, checkscreenshots).
  test("a Capture now that produced no screenshot stops waiting and says why", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const uid = await createCheck(page, token, {
      name: `E2E capture failed ${uniqueStamp()}`,
      type: "browser",
      // Pinned for the same reason as the empty-state check above.
      placement: "pinned",
      regions: ["default"],
      period: "01:00:00",
      config: { url: "https://acme.com/capture-failed" },
    });

    // What the intercepted listing reports as the latest failed request.
    let outcome: { requestedAt: string; failed: boolean; error?: string } | undefined = {
      // An EARLIER failed request: it must not end the new wait.
      requestedAt: "2026-01-01T00:00:00.000001Z",
      failed: true,
      error: "an older failure",
    };

    await page.route(`**/api/v1/orgs/test/checks/${uid}/screenshots?*`, async (route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ data: [], captureOutcome: outcome }),
      });
    });

    try {
      await page.goto(`${DASH_BASE}/orgs/test/checks/${uid}`);

      const button = page.getByTestId("check-screenshots-capture-now");
      await expect(button).toBeEnabled();
      // An old failure is not shown before anything was requested.
      await expect(page.getByTestId("check-screenshots-failed")).toHaveCount(0);

      const accepted = page.waitForResponse(
        (resp) =>
          resp.url().endsWith(`/checks/${uid}/screenshots/capture`) &&
          resp.request().method() === "POST",
      );
      await button.click();
      const resp = await accepted;
      expect(resp.status()).toBe(202);
      const { requestedAt } = (await resp.json()) as { requestedAt: string };

      // Waiting: capturing, no failure — the older outcome does not match, even
      // across a poll (the card re-lists every 5 s while waiting).
      await expect(page.getByTestId("check-screenshots-pending")).toBeVisible();
      const polled = page.waitForResponse((r) =>
        r.url().includes(`/checks/${uid}/screenshots?`),
      );
      await polled;
      await expect(page.getByTestId("check-screenshots-pending")).toBeVisible();
      await expect(page.getByTestId("check-screenshots-failed")).toHaveCount(0);
      await expect(button).toBeDisabled();
      await expect(button).toContainText("Capturing");

      // The run reports this request as failed.
      outcome = { requestedAt, failed: true, error: "the capture timed out after 5s" };

      const failed = page.getByTestId("check-screenshots-failed");
      await expect(failed).toBeVisible({ timeout: 15_000 });
      await expect(failed).toContainText("The capture failed");
      await expect(page.getByTestId("check-screenshots-failed-reason")).toHaveText(
        "the capture timed out after 5s",
      );
      await expect(
        page.locator("[data-sonner-toaster]"),
      ).toContainText("The capture failed: the capture timed out after 5s");
      await expect(page.getByTestId("check-screenshots-pending")).toHaveCount(0);
      await expect(button).toBeEnabled();
      await expect(button).toContainText("Capture now");
    } finally {
      await page.unroute(`**/api/v1/orgs/test/checks/${uid}/screenshots?*`);
      await deleteCheck(page, token, uid);
    }
  });

  test("the card is usable on mobile", async ({ authenticatedPage }) => {
    const page = authenticatedPage;

    await page.setViewportSize({ width: 375, height: 812 });
    await page.goto(`${DASH_BASE}/orgs/test/checks/${SHOT_CHECK}`);

    const card = page.getByTestId("check-screenshots-card");
    await expect(card).toBeVisible();

    // At 375px the card sits below the fold once the check has history; the
    // image is lazy, so bring the card into view before judging it.
    await card.scrollIntoViewIfNeeded();

    const img = page.getByTestId("check-screenshot-image");
    await img.scrollIntoViewIfNeeded();
    await expect(img).toBeVisible();
    // Loaded for real, not just a laid-out box.
    await expect
      .poll(() => img.evaluate((el) => (el as HTMLImageElement).naturalWidth))
      .toBeGreaterThan(0);
    await expect(page.getByTestId("check-screenshots-capture-now")).toBeVisible();

    const hasOverflow = await page.evaluate(
      () => document.documentElement.scrollWidth > document.documentElement.clientWidth + 1,
    );
    expect(hasOverflow).toBe(false);
  });
});
