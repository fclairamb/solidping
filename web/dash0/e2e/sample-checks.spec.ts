import { test, expect, API_BASE, uniqueStamp, type Page } from "./fixtures";

// Spec 2026-12-16-22: the dashboard says which checks are samples, why one
// could not run, and removes (or keeps) them in one click.
//
// Samples are org-wide (the notice counts and removes all of them), so every
// test works in its own throwaway org, created through the real
// POST /api/v1/orgs by a seeded user, never in the shared `test` org. The
// samples come from the test-mode POST /api/v1/test/checks/samples. Pending and
// ok samples are enabled and really run: the pending one targets a closed local
// port so it stays pending, the ok one the server's own health endpoint.

interface SeededOrg {
  slug: string;
  token: string;
  samples: { ok: string; pending: string; paused: string };
  ordinary: string;
}

const PAUSED_ERROR = "dial tcp 127.0.0.1:9: connect: connection refused";
const CLOSED_PORT_URL = "http://127.0.0.1:9/";

async function seedOrg(page: Page): Promise<SeededOrg> {
  const stamp = uniqueStamp();
  const email = `samples-${stamp}@unknown.example`;
  const password = "Strong-Pass-123!";

  const userResp = await page.request.post(`${API_BASE}/api/v1/test/users`, {
    data: { email, password, name: "Sample Owner" },
  });
  expect(userResp.status()).toBe(201);
  const loginResp = await page.request.post(`${API_BASE}/api/v1/auth/login`, { data: { email, password } });
  expect(loginResp.status()).toBe(200);
  const userToken = ((await loginResp.json()) as { accessToken: string }).accessToken;

  const slug = `samples-${stamp}`;
  const orgResp = await page.request.post(`${API_BASE}/api/v1/orgs`, {
    headers: { Authorization: `Bearer ${userToken}` },
    data: { name: `Samples ${stamp}`, slug },
  });
  expect(orgResp.status()).toBe(201);
  const org = (await orgResp.json()) as { accessToken: string; refreshToken?: string; expiresIn?: number };

  // The browser gets the org-scoped session, the way a real login would.
  await page.addInitScript(
    ({ accessToken, refreshToken, expiresIn, orgSlug }) => {
      localStorage.setItem("solidping_session_token", accessToken);
      if (refreshToken) localStorage.setItem("solidping_refresh_token", refreshToken);
      if (expiresIn) {
        localStorage.setItem("solidping_expires_at", String(Date.now() + Number(expiresIn) * 1000));
        localStorage.setItem("solidping_expires_in", String(expiresIn));
      }
      localStorage.setItem("solidping_org", orgSlug);
    },
    { accessToken: org.accessToken, refreshToken: org.refreshToken ?? "", expiresIn: org.expiresIn ?? 0, orgSlug: slug },
  );

  const samplesResp = await page.request.post(`${API_BASE}/api/v1/test/checks/samples`, {
    data: {
      org: slug,
      samples: [
        {
          slug: "sample-ok",
          name: "Sample OK",
          type: "http",
          config: { url: `${API_BASE}/api/mgmt/health` },
          sampleState: "ok",
        },
        {
          slug: "sample-pending",
          name: "Sample Pending",
          type: "http",
          config: { url: CLOSED_PORT_URL },
          sampleState: "pending",
        },
        {
          slug: "sample-paused",
          name: "Sample Paused",
          type: "http",
          config: { url: CLOSED_PORT_URL },
          sampleState: "unavailable",
          error: PAUSED_ERROR,
        },
      ],
    },
  });
  expect(samplesResp.status()).toBe(201);
  const created = ((await samplesResp.json()) as { data: { uid: string; slug: string }[] }).data;
  const uidOf = (s: string) => created.find((c) => c.slug === s)!.uid;

  const ordinaryResp = await page.request.post(`${API_BASE}/api/v1/orgs/${slug}/checks`, {
    headers: { Authorization: `Bearer ${org.accessToken}` },
    data: { name: "Ordinary heartbeat", slug: "ordinary", type: "heartbeat", config: { token: `hb-${stamp}` }, period: "01:00:00" },
  });
  expect(ordinaryResp.status()).toBe(201);

  return {
    slug,
    token: org.accessToken,
    samples: { ok: uidOf("sample-ok"), pending: uidOf("sample-pending"), paused: uidOf("sample-paused") },
    ordinary: ((await ordinaryResp.json()) as { uid: string }).uid,
  };
}

async function getCheck(page: Page, org: SeededOrg, uid: string) {
  const resp = await page.request.get(`${API_BASE}/api/v1/orgs/${org.slug}/checks/${uid}`, {
    headers: { Authorization: `Bearer ${org.token}` },
  });
  return { status: resp.status(), body: resp.ok() ? ((await resp.json()) as Record<string, unknown>) : {} };
}

function row(page: Page, uid: string) {
  return page.locator(`[data-testid="check-row"][data-check-uid="${uid}"]`);
}

async function deleteOrg(page: Page, org: SeededOrg) {
  await page.request.delete(`${API_BASE}/api/v1/orgs/${org.slug}`, {
    headers: { Authorization: `Bearer ${org.token}` },
  });
}

test.describe("Sample checks", () => {
  test("labels the samples and says why the paused one could not run", async ({ page }) => {
    const org = await seedOrg(page);
    try {
      await page.goto(`orgs/${org.slug}/checks`);
      await expect(page.getByTestId("check-row")).toHaveCount(4);

      for (const uid of Object.values(org.samples)) {
        await expect(row(page, uid).getByTestId("sample-badge").filter({ visible: true })).toHaveCount(1);
      }
      await expect(row(page, org.ordinary).getByTestId("sample-badge")).toHaveCount(0);

      const paused = row(page, org.samples.paused);
      await expect(paused.getByTestId("sample-could-not-run").filter({ visible: true })).toHaveText("Could not run here");
      await expect(row(page, org.samples.ok).getByTestId("sample-could-not-run")).toHaveCount(0);

      const notice = page.getByTestId("samples-notice");
      await expect(notice).toContainText("3 of these checks are samples");
      await expect(page.getByTestId("samples-notice-paused")).toContainText("1 could not run from this server");

      // "Show the samples" narrows the list to them.
      await page.getByTestId("samples-notice-filter").click();
      await expect(page).toHaveURL(/sample=true/);
      await expect(page.getByTestId("check-row")).toHaveCount(3);
      await page.getByTestId("samples-notice-filter").click();
      await expect(page.getByTestId("check-row")).toHaveCount(4);

      // The paused sample's page: the last error, Try again and Delete.
      await paused.getByTestId("check-row-name").click();
      const alert = page.getByTestId("sample-unavailable-alert");
      await expect(alert).toContainText("Could not run here");
      await expect(page.getByTestId("sample-last-error")).toHaveText(PAUSED_ERROR);
      await expect(page.getByTestId("sample-try-again")).toBeVisible();
      await expect(page.getByTestId("sample-delete")).toBeVisible();
      await expect(page.getByTestId("check-detail-header").getByTestId("sample-badge")).toBeVisible();

      // The dashboard: one line, no button.
      await page.goto(`orgs/${org.slug}`);
      const line = page.getByTestId("dashboard-samples-line");
      await expect(line).toContainText("3 sample checks");
      await expect(line).toContainText("1 could not run here");
      await expect(line.locator("button")).toHaveCount(0);
    } finally {
      await deleteOrg(page, org);
    }
  });

  test("Try again enables the paused sample, back to pending", async ({ page }) => {
    const org = await seedOrg(page);
    try {
      await page.goto(`orgs/${org.slug}/checks/${org.samples.paused}`);
      await page.getByTestId("sample-try-again").click();

      await expect
        .poll(async () => {
          const { body } = await getCheck(page, org, org.samples.paused);
          return `${body.enabled}/${body.sampleState}`;
        })
        .toBe("true/pending");
      await expect(page.getByTestId("sample-unavailable-alert")).toBeHidden();
    } finally {
      await deleteOrg(page, org);
    }
  });

  test("Remove the samples deletes exactly the samples after one confirmation", async ({ page }) => {
    const org = await seedOrg(page);
    try {
      await page.goto(`orgs/${org.slug}/checks`);
      await expect(page.getByTestId("check-row")).toHaveCount(4);

      await page.getByTestId("samples-notice-remove").click();
      const dialog = page.getByTestId("checks-bulk-delete-dialog");
      await expect(dialog).toBeVisible();
      await expect(page.getByTestId("checks-bulk-delete-summary")).toContainText("3 checks will be deleted");
      await expect(page.getByTestId("checks-bulk-delete-confirm-input")).toHaveCount(0);
      await page.getByTestId("checks-bulk-delete-confirm").click();
      await expect(dialog).toBeHidden();

      await expect(page.getByTestId("check-row")).toHaveCount(1);
      await expect(row(page, org.ordinary)).toBeVisible();
      await expect(page.getByTestId("samples-notice")).toBeHidden();

      for (const uid of Object.values(org.samples)) {
        expect((await getCheck(page, org, uid)).status).toBe(404);
      }
      expect((await getCheck(page, org, org.ordinary)).status).toBe(200);
    } finally {
      await deleteOrg(page, org);
    }
  });

  test("Keep them turns the samples into regular checks", async ({ page }) => {
    const org = await seedOrg(page);
    try {
      await page.goto(`orgs/${org.slug}/checks`);
      await expect(page.getByTestId("samples-notice")).toBeVisible();

      await page.getByTestId("samples-notice-keep").click();
      await expect(page.getByTestId("samples-notice")).toBeHidden();
      await expect(page.getByTestId("sample-badge")).toHaveCount(0);
      await expect(page.getByTestId("check-row")).toHaveCount(4);

      for (const uid of Object.values(org.samples)) {
        const { status, body } = await getCheck(page, org, uid);
        expect(status).toBe(200);
        expect(body.sample).toBeUndefined();
      }
      // The paused one is kept as an ordinary disabled check.
      expect((await getCheck(page, org, org.samples.paused)).body.enabled).toBe(false);
    } finally {
      await deleteOrg(page, org);
    }
  });

  test("on a phone the badge, the paused state and the notice buttons are reachable", async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    const org = await seedOrg(page);
    try {
      await page.goto(`orgs/${org.slug}/checks`);
      await expect(page.getByTestId("check-row")).toHaveCount(4);

      for (const uid of Object.values(org.samples)) {
        await expect(row(page, uid).getByTestId("sample-badge").filter({ visible: true })).toHaveCount(1);
      }
      await expect(
        row(page, org.samples.paused).getByTestId("sample-could-not-run").filter({ visible: true }),
      ).toHaveText("Could not run here");

      for (const id of ["samples-notice-remove", "samples-notice-keep", "samples-notice-filter"]) {
        const button = page.getByTestId(id);
        await expect(button).toBeVisible();
        const box = await button.boundingBox();
        expect(box).not.toBeNull();
        expect(box!.x).toBeGreaterThanOrEqual(0);
        expect(box!.x + box!.width).toBeLessThanOrEqual(390);
      }
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
      expect(overflow).toBeLessThanOrEqual(0);
    } finally {
      await deleteOrg(page, org);
    }
  });
});
