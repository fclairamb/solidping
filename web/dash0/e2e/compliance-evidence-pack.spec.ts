import { execFileSync } from "node:child_process";
import { test, expect, API_BASE, uniqueStamp } from "./fixtures";

// Spec 2026-12-13-12: an org admin opens the Compliance page, picks a period,
// downloads the evidence pack and finds every file of the pack in the zip. A
// plain `user` sees Permission Denied.
//
// Runs in a throwaway org with throwaway users.
test.describe("Organization > compliance evidence pack", () => {
  const PASSWORD = "Evidence-Pack-Pass-123!";

  type Page = import("@playwright/test").Page;

  async function seedUser(page: Page, email: string): Promise<string> {
    const resp = await page.request.post(`${API_BASE}/api/v1/test/users`, {
      data: { email, password: PASSWORD, name: email.split("@")[0] },
    });
    if (resp.status() !== 201) {
      test.skip(true, `test user-seed endpoint unavailable: ${resp.status()}`);
    }

    const login = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: { email, password: PASSWORD },
    });
    expect(login.status()).toBe(200);

    return ((await login.json()) as { accessToken: string }).accessToken;
  }

  test("an admin downloads the pack; a user is denied", async ({ page, browser }) => {
    const stamp = uniqueStamp();
    const ownerEmail = `ep-owner-${stamp}@unknown.example`;
    const memberEmail = `ep-member-${stamp}@unknown.example`;
    const slug = `ep-${stamp}`;

    const ownerToken = await seedUser(page, ownerEmail);
    const createOrg = await page.request.post(`${API_BASE}/api/v1/orgs`, {
      headers: { Authorization: `Bearer ${ownerToken}` },
      data: { name: `Evidence Pack ${stamp}`, slug },
    });
    expect(createOrg.status()).toBe(201);
    const orgSession = (await createOrg.json()) as {
      accessToken: string;
      refreshToken?: string;
      expiresIn?: number;
    };

    await seedUser(page, memberEmail);
    const addMember = await page.request.post(`${API_BASE}/api/v1/orgs/${slug}/members`, {
      headers: { Authorization: `Bearer ${orgSession.accessToken}` },
      data: { email: memberEmail, role: "user" },
    });
    expect(addMember.status()).toBe(201);

    await page.addInitScript(
      ({ accessToken, refreshToken, expiresIn, slug }) => {
        localStorage.setItem("solidping_session_token", accessToken);
        if (refreshToken) localStorage.setItem("solidping_refresh_token", refreshToken);
        if (expiresIn) {
          localStorage.setItem("solidping_expires_at", String(Date.now() + expiresIn * 1000));
          localStorage.setItem("solidping_expires_in", String(expiresIn));
        }
        localStorage.setItem("solidping_org", slug);
      },
      {
        accessToken: orgSession.accessToken,
        refreshToken: orgSession.refreshToken ?? "",
        expiresIn: orgSession.expiresIn ?? 0,
        slug,
      },
    );

    // The Compliance tab of the organization navigation.
    await page.goto(`orgs/${slug}/organization/members`);
    await page.getByRole("link", { name: "Compliance" }).click();
    await page.waitForURL(new RegExp(`/orgs/${slug}/organization/compliance`));

    // Last quarter by default, one line per file, and the presets move the range.
    await expect(page.getByTestId("compliance-file")).toHaveCount(11);
    const quarterRange = await page.getByTestId("compliance-range").innerText();
    await page.getByTestId("compliance-preset-lastYear").click();
    await expect(page.getByTestId("compliance-range")).not.toHaveText(quarterRange);
    await page.getByTestId("compliance-preset-lastQuarter").click();
    await expect(page.getByTestId("compliance-range")).toHaveText(quarterRange);

    // A custom range over a year is refused before any request.
    await page.getByTestId("compliance-preset-custom").click();
    await page.getByTestId("compliance-from").fill("2020-01-01");
    await page.getByTestId("compliance-to").fill("2026-01-01");
    await expect(page.getByTestId("compliance-invalid-range")).toBeVisible();
    await expect(page.getByTestId("compliance-download")).toBeDisabled();
    await page.getByTestId("compliance-preset-lastMonth").click();

    // Usable on a phone.
    await page.setViewportSize({ width: 375, height: 700 });
    await expect(page.getByTestId("compliance-download")).toBeVisible();

    // The download is a zip with every file of the pack.
    const [download] = await Promise.all([
      page.waitForEvent("download"),
      page.getByTestId("compliance-download").click(),
    ]);
    expect(download.suggestedFilename()).toMatch(
      new RegExp(`^solidping-evidence-${slug}-\\d{4}-\\d{2}-\\d{2}-\\d{4}-\\d{2}-\\d{2}\\.zip$`),
    );
    const zipPath = test.info().outputPath("pack.zip");
    await download.saveAs(zipPath);

    const names = execFileSync("unzip", ["-Z1", zipPath], { encoding: "utf8" })
      .split("\n")
      .filter(Boolean);
    for (const name of [
      "README.html",
      "availability.html",
      "incidents.csv",
      "incidents.html",
      "audit-log.csv",
      "changes.csv",
      "inventory.csv",
      "access-review.csv",
      "coverage.csv",
      "manifest.json",
    ]) {
      expect(names).toContain(name);
    }
    expect(names[names.length - 1]).toBe("manifest.json");

    // A plain user is denied, not redirected.
    const context = await browser.newContext();
    const member = await context.newPage();
    await member.goto(`orgs/${slug}/login`);
    await member.getByTestId("login-email").fill(memberEmail);
    await member.getByTestId("login-password").fill(PASSWORD);
    await member.getByTestId("login-submit").click();
    await member.waitForURL((url) => !url.pathname.endsWith("/login"));

    await member.goto(`orgs/${slug}/organization/compliance`);
    await expect(member.getByTestId("permission-denied")).toBeVisible();
    await expect(member).toHaveURL(new RegExp(`/orgs/${slug}/organization/compliance`));

    await context.close();
  });
});
