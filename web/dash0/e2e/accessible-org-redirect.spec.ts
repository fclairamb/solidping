import { test as base, expect, type Page } from "@playwright/test";
import { test, API_BASE, uniqueStamp } from "./fixtures";

/**
 * Spec 2026-09-08-01 §C — landing on an org you cannot use is no longer a dead
 * end.
 *
 * Any session can end up on a foreign org URL: a bookmark to an org you were
 * removed from, a link a colleague pasted from THEIR org, a slug from an old
 * email, the live demo entered from another org's login page. Before this
 * spec, the org layout let non-members "fall through to the normal 403
 * handling": every child query answered 403, `QueryErrorView` rendered
 * "Permission Denied", and that card's only button linked back to the very
 * same org. There was no way out but editing the URL by hand.
 *
 * The client already holds the answer — `/auth/me` returns every org the user
 * belongs to — so the layout now redirects to one they can use, and says so.
 */

/** An org slug nobody is a member of. */
const FOREIGN_ORG = "not-my-org";

/**
 * Provisions a REAL ordinary (non-super-admin) member and, unless `adopt` is
 * false, seeds the browser with its session.
 *
 * The suite's shared `test@test.com` fixture cannot carry these tests: it is a
 * **superadmin** (server/test/testdata/testdata.go), and a superadmin crosses
 * orgs on its claims alone — `pickAccessibleOrg` deliberately hands it back the
 * URL's org untouched. Running the non-member case as that user would assert
 * nothing at all. So: seed a zero-org user through the test-only
 * `POST /api/v1/test/users` endpoint (the same one create-org.spec.ts uses, and
 * for the same reason — `POST /auth/register` is not usable in this
 * environment), log in for real, and create one organization through
 * `POST /api/v1/orgs`, whose response carries the fresh org-scoped session the
 * browser then adopts.
 *
 * @returns the slug of the single org this session belongs to.
 */
async function seedOrdinaryMember(page: Page, adopt = true): Promise<string> {
  const stamp = uniqueStamp();
  const email = `accessible-org-${stamp}@unknown.example`;
  const password = "Strong-Pass-123!";

  const created = await page.request.post(`${API_BASE}/api/v1/test/users`, {
    data: { email, password, name: "Accessible Org User" },
  });
  if (created.status() !== 201) {
    // `base.skip`, not `test.skip`: this helper only ever runs inside a
    // `base(...)` test, and a runtime skip must come from the same test object
    // that declared the running test.
    base.skip(
      true,
      `test user-seed endpoint unavailable (server not in SP_RUNMODE=test?): ${created.status()}`,
    );
  }

  const loginResp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { email, password },
  });
  expect(loginResp.status()).toBe(200);
  const noOrgSession = (await loginResp.json()) as { accessToken: string };

  const slug = `acc-${stamp}`;
  const orgResp = await page.request.post(`${API_BASE}/api/v1/orgs`, {
    headers: { Authorization: `Bearer ${noOrgSession.accessToken}` },
    data: { name: `Accessible Org ${stamp}`, slug },
  });
  expect(orgResp.status()).toBe(201);
  const session = (await orgResp.json()) as {
    slug: string;
    accessToken: string;
    refreshToken?: string;
    expiresIn?: number;
  };
  expect(session.slug).toBe(slug);

  if (!adopt) return slug;

  await page.addInitScript(
    ({ accessToken, refreshToken, expiresIn }) => {
      localStorage.setItem("solidping_session_token", accessToken as string);
      if (refreshToken) {
        localStorage.setItem("solidping_refresh_token", refreshToken as string);
      }
      if (expiresIn) {
        localStorage.setItem(
          "solidping_expires_at",
          String(Date.now() + Number(expiresIn) * 1000),
        );
        localStorage.setItem("solidping_expires_in", String(expiresIn));
      }
    },
    {
      accessToken: session.accessToken,
      refreshToken: session.refreshToken ?? "",
      expiresIn: session.expiresIn ?? 0,
    },
  );

  return slug;
}

// Uses the plain (unauthenticated) `page` fixture: every test here brings its
// own session, either a freshly provisioned ordinary member or — for the
// super-admin control — the shared fixture.
base.describe("Redirect to an accessible org", () => {
  base("a member landing on an org they do not belong to is redirected to their own, with no 403", async ({
    page,
  }) => {
    const myOrg = await seedOrdinaryMember(page);

    // The "no 403s" harness from create-org.spec.ts. The whole point of the
    // fix is that the children never mount against the foreign org, so not one
    // org-scoped request may be refused on the way out.
    const forbiddenUrls: string[] = [];
    page.on("response", (response) => {
      if (response.status() === 403) forbiddenUrls.push(response.url());
    });

    await page.goto(`orgs/${FOREIGN_ORG}`);

    await page.waitForURL(new RegExp(`/orgs/${myOrg}(/|$)`), { timeout: 20000 });
    expect(page.url()).not.toContain(FOREIGN_ORG);

    // The redirect is explained rather than silent — otherwise the URL just
    // changes under the visitor with no hint that their link was wrong.
    await expect(page.locator("[data-sonner-toaster]")).toContainText(new RegExp(FOREIGN_ORG), {
      timeout: 10000,
    });

    // And the destination is a WORKING dashboard, not another error card.
    await expect(page.getByTestId("sidebar-trigger")).toBeVisible({
      timeout: 20000,
    });
    await page.waitForLoadState("networkidle");
    expect(
      forbiddenUrls,
      "no request may be answered 403 on the way out of a foreign org",
    ).toEqual([]);
  });

  base("a sub-path of a foreign org lands on the org root, not a 404 one hop later", async ({
    page,
  }) => {
    // Check / status-page / incident uids do not carry across organizations,
    // so the sub-path is deliberately dropped: preserving it would only 404
    // against the org the visitor was sent to.
    const myOrg = await seedOrdinaryMember(page);

    await page.goto(
      `orgs/${FOREIGN_ORG}/checks/00000000-0000-0000-0000-000000000000`,
    );

    await page.waitForURL(new RegExp(`/orgs/${myOrg}/?$`), { timeout: 20000 });
    await expect(page.getByTestId("sidebar-trigger")).toBeVisible({
      timeout: 20000,
    });
  });

  base("an org the user IS a member of is never redirected away", async ({
    page,
  }) => {
    // The positive control: without it, a guard that always redirected would
    // pass both tests above.
    const myOrg = await seedOrdinaryMember(page);

    await page.goto(`orgs/${myOrg}`);
    await page.waitForLoadState("networkidle");

    expect(page.url()).toContain(`/orgs/${myOrg}`);
    await expect(page.getByTestId("sidebar-trigger")).toBeVisible({
      timeout: 20000,
    });
  });
});

base.describe("Request access from the redirect (solidping-business#150)", () => {
  base("requesting access to an org that exists files a membership request", async ({
    page,
  }) => {
    // Someone else's org: it exists, this session is not a member.
    const otherOrg = await seedOrdinaryMember(page, false);
    const myOrg = await seedOrdinaryMember(page);

    await page.goto(`orgs/${otherOrg}`);
    await page.waitForURL(new RegExp(`/orgs/${myOrg}(/|$)`), { timeout: 20000 });

    // It exists: the toast says the user lacks access, and only that.
    const toaster = page.locator("[data-sonner-toaster]");
    await expect(toaster).toContainText(
      `You don't have access to ${otherOrg} — showing ${myOrg} instead.`,
      { timeout: 10000 },
    );
    await expect(toaster).not.toContainText("doesn't exist");

    await page.getByTestId("request-org-access-button").click();
    await expect(toaster).toContainText(
      `Access to ${otherOrg} requested`,
      { timeout: 10000 },
    );
  });

  base("an org that does not exist is reported as missing, with nothing to request", async ({
    page,
  }) => {
    // The org exists or it doesn't, and the user is told which: no "you don't
    // have access, or it doesn't exist", and no Request access button for an
    // org nobody could approve.
    const myOrg = await seedOrdinaryMember(page);

    await page.goto(`orgs/${FOREIGN_ORG}`);
    await page.waitForURL(new RegExp(`/orgs/${myOrg}(/|$)`), { timeout: 20000 });

    const toaster = page.locator("[data-sonner-toaster]");
    await expect(toaster).toContainText(
      `The organization ${FOREIGN_ORG} doesn't exist — showing ${myOrg} instead.`,
      { timeout: 10000 },
    );
    await expect(toaster).not.toContainText("don't have access");
    await expect(page.getByTestId("request-org-access-button")).toHaveCount(0);
  });
});

test.describe("Redirect to an accessible org (super admin)", () => {
  test("a super admin keeps an existing org the URL names, membership or not", async ({
    authenticatedPage: page,
  }) => {
    // `test@test.com` is a superadmin (testdata.go). Super admins cross orgs on
    // their claims alone, so the guard must leave them exactly where they
    // asked to be — including on an org they hold no membership in. This is
    // the positive control of the next test: it proves the missing-org
    // redirect keys on existence rather than firing for every non-membership.
    const otherOrg = await seedOrdinaryMember(page, false);

    await page.goto(`orgs/${otherOrg}`);
    await page.waitForLoadState("networkidle");

    expect(page.url()).toContain(`/orgs/${otherOrg}`);
    await expect(page.getByTestId("sidebar-trigger")).toBeVisible({ timeout: 20000 });
  });

  test("a super admin on an org that does not exist is told so and sent to their own", async ({
    authenticatedPage: page,
  }) => {
    // solidping-business#150: before, the super admin stayed on the missing
    // org and every page rendered empty against it.
    await page.goto(`orgs/${FOREIGN_ORG}/integrations`);

    await page.waitForURL(/\/orgs\/test\/?$/, { timeout: 20000 });
    await expect(page.locator("[data-sonner-toaster]")).toContainText(
      `The organization ${FOREIGN_ORG} doesn't exist`,
      { timeout: 10000 },
    );
    await expect(page.getByTestId("sidebar-trigger")).toBeVisible({ timeout: 20000 });
  });
});
