import { readFileSync } from "node:fs";
import { test, expect, API_BASE, uniqueStamp } from "./fixtures";

// Spec 2026-12-16-31: the "Monitoring coverage" section of Organization >
// Compliance. Its tiles match the API, a check that alerts nobody is listed
// and leaves the list once a policy pages someone, the period drives the
// disabled-check list, the CSV is coverage.csv, it fits a phone, and a plain
// user is denied.
//
// Runs in a throwaway org with throwaway users.
test.describe("Organization > compliance monitoring coverage", () => {
  const PASSWORD = "Coverage-Report-Pass-123!";

  type Page = import("@playwright/test").Page;

  interface Summary {
    checks: number;
    checksUnrouted: number;
    policies: number;
    policiesWithGaps: number;
    members: number;
    membersUnreached: number;
    checksDisabledInPeriod: number;
  }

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

  const pad = (value: number) => String(value).padStart(2, "0");
  const isoDay = (date: Date) =>
    `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;

  test("an admin reads the report; a user is denied", async ({ page, browser }) => {
    const stamp = uniqueStamp();
    const ownerEmail = `cov-owner-${stamp}@unknown.example`;
    const memberEmail = `cov-member-${stamp}@unknown.example`;
    const slug = `cov-${stamp}`;

    const ownerToken = await seedUser(page, ownerEmail);
    const createOrg = await page.request.post(`${API_BASE}/api/v1/orgs`, {
      headers: { Authorization: `Bearer ${ownerToken}` },
      data: { name: `Coverage ${stamp}`, slug },
    });
    expect(createOrg.status()).toBe(201);
    const orgSession = (await createOrg.json()) as {
      accessToken: string;
      refreshToken?: string;
      expiresIn?: number;
    };
    const auth = { headers: { Authorization: `Bearer ${orgSession.accessToken}` } };

    await seedUser(page, memberEmail);
    const addMember = await page.request.post(`${API_BASE}/api/v1/orgs/${slug}/members`, {
      ...auth,
      data: { email: memberEmail, role: "user" },
    });
    expect(addMember.status()).toBe(201);

    // Two checks with no policy and no channel (a new check gets the org's
    // "Email alerts" channel: take it off), one that keeps it, and one
    // disabled today.
    const createCheck = async (name: string, channels = true) => {
      const resp = await page.request.post(`${API_BASE}/api/v1/orgs/${slug}/checks`, {
        ...auth,
        data: { name, type: "http", config: { url: `https://example.com/${name}` } },
      });
      expect(resp.status()).toBe(201);
      const check = (await resp.json()) as { uid: string };
      if (!channels) {
        const cleared = await page.request.put(
          `${API_BASE}/api/v1/orgs/${slug}/checks/${check.uid}/integrations`,
          { ...auth, data: { connectionUids: [] } },
        );
        expect(cleared.ok()).toBeTruthy();
      }
      return check;
    };
    const target = await createCheck(`cov-target-${stamp}`, false);
    const other = await createCheck(`cov-other-${stamp}`, false);
    const channel = await createCheck(`cov-channel-${stamp}`);
    const paused = await createCheck(`cov-paused-${stamp}`);
    const disable = await page.request.patch(
      `${API_BASE}/api/v1/orgs/${slug}/checks/${paused.uid}`,
      { ...auth, data: { enabled: false } },
    );
    expect(disable.ok()).toBeTruthy();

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

    // Last quarter by default: the tiles show the counts the API returns.
    const firstReport = page.waitForResponse(
      (resp) => resp.url().includes(`/orgs/${slug}/monitoring-coverage?`) && resp.ok(),
    );
    await page.goto(`orgs/${slug}/organization/compliance`);
    const report = (await (await firstReport).json()) as { summary: Summary };
    const tile = (key: string) => page.getByTestId(`coverage-tile-${key}`);

    await expect(page.getByTestId("coverage-card")).toBeVisible();
    await expect(tile("unrouted")).toHaveAttribute("data-count", String(report.summary.checksUnrouted));
    await expect(tile("policies")).toHaveAttribute(
      "data-count",
      String(report.summary.policiesWithGaps),
    );
    await expect(tile("members")).toHaveAttribute(
      "data-count",
      String(report.summary.membersUnreached),
    );
    await expect(tile("disabled")).toHaveAttribute(
      "data-count",
      String(report.summary.checksDisabledInPeriod),
    );
    expect(report.summary.checksUnrouted).toBe(2);
    // The check was disabled today, after last quarter.
    expect(report.summary.checksDisabledInPeriod).toBe(0);

    // No policy at all: one callout, and the check is in the first list.
    await expect(page.getByTestId("coverage-no-policy")).toBeVisible();
    const unrouted = page.getByTestId("coverage-list-unrouted");
    const targetRow = unrouted.getByTestId(`coverage-unrouted-row-${target.uid}`);
    await expect(targetRow).toBeVisible();
    await expect(targetRow).toContainText(`cov-target-${stamp}`);
    await expect(targetRow).toContainText("No escalation policy");

    // A check that only posts to a channel is in the secondary list.
    await expect(
      page.getByTestId(`coverage-channel-only-row-${channel.uid}`),
    ).toContainText("Email alerts");

    // Its link opens the check.
    await targetRow.getByTestId("coverage-check-link").click();
    await page.waitForURL(new RegExp(`/orgs/${slug}/checks/${target.uid}`));
    await page.goBack();
    await expect(page.getByTestId("coverage-card")).toBeVisible();

    // Positive control: a policy that pages the admins takes it off the list.
    const createPolicy = await page.request.post(
      `${API_BASE}/api/v1/orgs/${slug}/escalation-policies`,
      {
        ...auth,
        data: {
          name: `Page admins ${stamp}`,
          repeatMax: 0,
          steps: [{ delaySeconds: 0, targets: [{ type: "all_admins" }] }],
        },
      },
    );
    expect(createPolicy.ok()).toBeTruthy();
    const policy = (await createPolicy.json()) as { uid: string };
    const assign = await page.request.patch(
      `${API_BASE}/api/v1/orgs/${slug}/checks/${target.uid}`,
      { ...auth, data: { escalationPolicyUid: policy.uid } },
    );
    expect(assign.ok()).toBeTruthy();

    await page.reload();
    await expect(tile("unrouted")).toHaveAttribute("data-count", "1");
    await expect(page.getByTestId("coverage-no-policy")).toHaveCount(0);
    await expect(
      unrouted.getByTestId(`coverage-unrouted-row-${target.uid}`),
    ).toHaveCount(0);
    await expect(
      unrouted.getByTestId(`coverage-unrouted-row-${other.uid}`),
    ).toBeVisible();

    // A period that includes today refetches and lists the disabled check.
    // The period ends at the current second (truncated): wait until the API
    // counts the change made earlier in the same second.
    const today = isoDay(new Date());
    const timezone = await page.evaluate(() => Intl.DateTimeFormat().resolvedOptions().timeZone);
    await expect
      .poll(async () => {
        const resp = await page.request.get(
          `${API_BASE}/api/v1/orgs/${slug}/monitoring-coverage?section=disabledChecks&from=${today}&timezone=${encodeURIComponent(timezone)}`,
          auth,
        );
        return ((await resp.json()) as { summary: Summary }).summary.checksDisabledInPeriod;
      })
      .toBe(1);
    const refetched = page.waitForResponse(
      (resp) =>
        resp.url().includes(`/orgs/${slug}/monitoring-coverage?`) &&
        resp.url().includes(`from=${today}`),
    );
    await page.getByTestId("compliance-preset-custom").click();
    await page.getByTestId("compliance-from").fill(today);
    await page.getByTestId("compliance-to").fill(today);
    const periodReport = (await (await refetched).json()) as {
      summary: Summary;
      disabledChecks: { checkUid: string }[];
    };
    expect(periodReport.disabledChecks.map((row) => row.checkUid)).toContain(paused.uid);
    await expect(tile("disabled")).toHaveAttribute("data-count", "1");
    const disabledRow = page
      .getByTestId("coverage-list-disabled")
      .getByTestId(`coverage-disabled-row-${paused.uid}`);
    await expect(disabledRow).toBeVisible();
    await expect(disabledRow.getByTestId("coverage-still-disabled")).toBeVisible();
    await expect(disabledRow.getByTestId("coverage-disabled-interval")).toContainText(ownerEmail);

    // The CSV is the coverage.csv of the pack.
    const [download] = await Promise.all([
      page.waitForEvent("download"),
      page.getByTestId("coverage-download-csv").click(),
    ]);
    expect(download.suggestedFilename()).toMatch(
      new RegExp(`^solidping-coverage-${slug}-\\d{4}-\\d{2}-\\d{2}-\\d{4}-\\d{2}-\\d{2}\\.csv$`),
    );
    const csvPath = test.info().outputPath("coverage.csv");
    await download.saveAs(csvPath);
    const csv = readFileSync(csvPath, "utf8");
    expect(csv.split("\n")[0]).toBe("kind,subject_uid,subject_name,status,detail,from,to,seconds,actor");
    expect(csv).toContain(`cov-paused-${stamp}`);

    // On a phone: the tiles go two by two and nothing overflows.
    await page.setViewportSize({ width: 375, height: 800 });
    await expect(tile("disabled")).toBeVisible();
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
    const [first, second] = await Promise.all([
      tile("unrouted").boundingBox(),
      tile("policies").boundingBox(),
    ]);
    expect(first && second && Math.abs(first.y - second.y) < 2).toBeTruthy();
    for (const box of [first, second]) {
      expect(box && box.x + box.width <= 375).toBeTruthy();
    }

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
    await expect(member.getByTestId("coverage-card")).toHaveCount(0);
    await expect(member).toHaveURL(new RegExp(`/orgs/${slug}/organization/compliance`));

    await context.close();
  });
});
