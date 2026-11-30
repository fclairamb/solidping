import { test, expect, API_BASE } from "./fixtures";
import type { Page } from "@playwright/test";

// Spec 2026-11-30-05: the status page editor adds several checks in one dialog
// submit, and "Add all checks" selects the ones not yet on the section.

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  return (await resp.json()).accessToken;
}

async function post(
  page: Page,
  token: string,
  path: string,
  data: Record<string, unknown>,
): Promise<Record<string, unknown>> {
  const resp = await page.request.post(`${API_BASE}${path}`, {
    headers: { Authorization: `Bearer ${token}` },
    data,
  });
  expect(resp.status(), `POST ${path} -> ${await resp.text()}`).toBeLessThan(300);
  return resp.json();
}

test("adds several checks in one submit, then all the remaining ones", async ({
  authenticatedPage,
}) => {
  const page = authenticatedPage;
  const token = await getAuthToken(page);
  const suffix = Date.now().toString().slice(-9);

  const checks: Record<string, unknown>[] = [];
  for (let i = 0; i < 5; i++) {
    checks.push(
      await post(page, token, "/api/v1/orgs/test/checks", {
        type: "http",
        name: `acme-many-${suffix}-${i}`,
        config: { url: `https://httpbin.org/anything/${suffix}-${i}` },
        period: "00:05:00",
      }),
    );
  }

  const statusPage = await post(page, token, "/api/v1/orgs/test/status-pages", {
    name: `E2E Many ${suffix}`,
    slug: `e2e-many-${suffix}`,
    visibility: "public",
  });
  const section = await post(
    page,
    token,
    `/api/v1/orgs/test/status-pages/${statusPage.uid}/sections`,
    { name: "Core", slug: "core" },
  );

  await page.goto(`orgs/test/status-pages/${statusPage.uid}`);

  // "Core" is the last section (a default "Services" section is seeded first).
  await page.getByRole("button", { name: "Add Component" }).last().click();
  await page.getByTestId("resource-check-multi").getByRole("button").first().click();
  for (let i = 0; i < 3; i++) {
    await page
      .getByTestId(`resource-check-multi-option-${checks[i].uid}`)
      .click();
  }
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("resource-add-submit")).toContainText("Add 3 components");
  await page.getByTestId("resource-add-submit").click();

  const listResources = async () => {
    const resp = await page.request.get(
      `${API_BASE}/api/v1/orgs/test/status-pages/${statusPage.uid}/sections/${section.uid}/resources`,
      { headers: { Authorization: `Bearer ${token}` } },
    );
    return (await resp.json()).data as { checkUid: string }[];
  };
  await expect.poll(async () => (await listResources()).length).toBe(3);

  // "Add all checks" selects only what is not yet in the section: the org may
  // hold other checks, so assert on ours.
  await page.getByRole("button", { name: "Add Component" }).last().click();
  await page.getByTestId("resource-add-all-checks").click();
  await expect(page.getByTestId("resource-add-submit")).toContainText("Add ");
  await expect(page.getByTestId("resource-add-submit")).toBeEnabled();
  await page.getByTestId("resource-add-submit").click();

  await expect
    .poll(async () => {
      const present = new Set((await listResources()).map((r) => r.checkUid));
      return checks.every((c) => present.has(c.uid as string));
    })
    .toBe(true);
  const uids = (await listResources()).map((r) => r.checkUid);
  expect(new Set(uids).size).toBe(uids.length);
});
