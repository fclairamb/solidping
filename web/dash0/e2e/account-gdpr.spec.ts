import { test as base, expect, type Page } from "@playwright/test";
import { API_BASE, uniqueStamp } from "./fixtures";

/**
 * GDPR self-service (rights of access, portability and erasure): Account >
 * Profile downloads the account's personal data, and deletes the account,
 * which the server refuses while the user is an organization's only owner.
 */

const PASSWORD = "Strong-Pass-123!";

interface Seeded {
  email: string;
  slug: string;
  accessToken: string;
}

/** A zero-org user (test-only endpoint) who then creates one organization. */
async function seedOwner(page: Page): Promise<Seeded> {
  const stamp = uniqueStamp();
  const email = `gdpr-${stamp}@unknown.example`;

  const created = await page.request.post(`${API_BASE}/api/v1/test/users`, {
    data: { email, password: PASSWORD, name: "Alice" },
  });
  if (created.status() !== 201) {
    base.skip(true, `test user-seed endpoint unavailable: ${created.status()}`);
  }

  const login = await page.request.post(`${API_BASE}/api/v1/auth/login`, { data: { email, password: PASSWORD } });
  expect(login.status()).toBe(200);
  const { accessToken } = (await login.json()) as { accessToken: string };

  const slug = `gdpr-${stamp}`;
  const org = await page.request.post(`${API_BASE}/api/v1/orgs`, {
    headers: { Authorization: `Bearer ${accessToken}` },
    data: { name: `GDPR ${stamp}`, slug },
  });
  expect(org.status()).toBe(201);
  const session = (await org.json()) as { accessToken: string; refreshToken?: string; expiresIn?: number };

  await page.addInitScript(
    ({ token, refresh, expiresIn }) => {
      localStorage.setItem("solidping_session_token", token);
      if (refresh) localStorage.setItem("solidping_refresh_token", refresh);
      localStorage.setItem("solidping_expires_at", String(Date.now() + expiresIn * 1000));
      localStorage.setItem("solidping_expires_in", String(expiresIn));
    },
    { token: session.accessToken, refresh: session.refreshToken ?? "", expiresIn: session.expiresIn ?? 3600 },
  );

  return { email, slug, accessToken: session.accessToken };
}

base.describe("Account GDPR self-service", () => {
  base("downloads the account's data and refuses to delete a sole owner", async ({ page }) => {
    const { email, slug } = await seedOwner(page);

    await page.goto(`orgs/${slug}/account/profile`);

    const downloadPromise = page.waitForEvent("download");
    await page.getByTestId("profile-personal-data-download").click();
    const download = await downloadPromise;
    expect(download.suggestedFilename()).toBe("solidping-account.json");
    const path = await download.path();
    const { readFileSync } = await import("node:fs");
    const exported = JSON.parse(readFileSync(path, "utf8")) as {
      profile: { email: string };
      organizations: { slug: string; role: string }[];
    };
    expect(exported.profile.email).toBe(email);
    expect(exported.organizations).toEqual([expect.objectContaining({ slug, role: "owner" })]);
    expect(JSON.stringify(exported)).not.toContain("passwordHash");

    await page.getByTestId("delete-account").click();
    await page.getByTestId("delete-account-input").fill(email);
    await page.getByTestId("delete-account-confirm").click();

    await expect(page.locator("[data-sonner-toaster]")).toContainText(slug, { timeout: 10000 });
    await expect(page).toHaveURL(new RegExp(`/orgs/${slug}/account/profile`));
  });

  base("a user with no organization left can delete the account", async ({ page }) => {
    const { email, slug, accessToken } = await seedOwner(page);

    // Deleting the organization hands back an org-less session.
    const orgDelete = await page.request.delete(`${API_BASE}/api/v1/orgs/${slug}`, {
      headers: { Authorization: `Bearer ${accessToken}` },
      data: { slug },
    });
    expect(orgDelete.status()).toBe(200);
    const { accessToken: orgless } = (await orgDelete.json()) as { accessToken: string };

    const wrong = await page.request.delete(`${API_BASE}/api/v1/auth/me`, {
      headers: { Authorization: `Bearer ${orgless}` },
      data: { email: "someone-else@unknown.example" },
    });
    expect(wrong.status()).toBe(422);

    const deleted = await page.request.delete(`${API_BASE}/api/v1/auth/me`, {
      headers: { Authorization: `Bearer ${orgless}` },
      data: { email },
    });
    expect(deleted.status()).toBe(204);

    const login = await page.request.post(`${API_BASE}/api/v1/auth/login`, { data: { email, password: PASSWORD } });
    expect(login.status()).toBe(401);
  });
});
