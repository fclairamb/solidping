import { test, expect, API_BASE } from "./fixtures";

// Regression e2e for spec 2026-08-29-06: confirming a brand-new
// email+password registration whose email matches no org's auto-join
// pattern used to come back from the backend with no access token at all.
// The frontend then persisted the literal string "undefined" as the
// session, and /no-org's first authenticated call 401'd the user straight
// back to /login — right after their account was actually created (the
// perceived state was "registration failed", and retrying then failed
// again with email-taken).
//
// Registration is disabled by default (auth.registration_email_pattern
// unset); this suite's side-car test server must be started with
// SP_AUTH_REGISTRATION_EMAIL_PATTERN=".*" for this test to be able to
// drive the real register -> confirm-registration flow, rather than the
// `POST /test/users` shortcut other specs use. That shortcut exists
// specifically because PUT-ing the system parameter at *runtime* does NOT
// take effect (see create-org.spec.ts's comment): systemconfig's DB
// overlay onto the live config is applied once, at process boot, so only
// an env var set before the server starts actually enables registration
// for this flow.
// Spec 2026-10-30-04: such a user used to land on /no-org; they now get a
// personal org and land on its dashboard (no join request, no invitation).
test.describe("Confirm registration with no matching org", () => {
  test("register -> confirm lands the user on their personal org, authenticated, no bounce to login", async ({
    page,
  }) => {
    const stamp = Date.now();
    const email = `confirm-no-org-${stamp}@unknown.example`;
    const password = "Strong-Pass-123!";

    // A pre-existing, unrelated bug found while writing this test (not part
    // of spec 2026-08-29-06) used to bounce an unauthenticated visitor here
    // straight to /login before the form ever rendered — OrgLayout called
    // an authenticated call unconditionally, including on this public route, and
    // its 401 triggered the "session expired" redirect. Fixed by spec
    // 2026-08-29-12 (and /api/v1/config is public since spec 2026-09-29-05), so
    // no stub is needed here any more; register-page-stays-public coverage for that bug
    // lives in login.spec.ts's "Register: public route stays public".
    await page.goto("orgs/test/register");

    await page.locator("#name").fill("Confirm No Org User");
    await page.locator("#email").fill(email);
    await page.locator("#password").fill(password);
    await page.getByRole("button", { name: "Create account" }).click();

    // "Check your email" success screen renders the address back.
    await expect(page.getByTestId("register-confirmation-message")).toContainText(email, { timeout: 10000 });

    // Fetch the one-shot confirmation token the same way a real user would:
    // from the confirmation email, not the pending state entry. The entry
    // only ever stores sha256(token) now (spec 2026-09-25-30), so the
    // plaintext token can no longer be read back from
    // /api/v1/test/state-entries — recover it from the queued
    // "registration.html" email job's ConfirmURL instead (test-mode-only
    // introspection endpoint, mirrors the backend unit tests'
    // extractRegistrationConfirmToken helper).
    const jobsResp = await page.request.get(
      `${API_BASE}/api/v1/test/jobs?type=email`,
    );
    expect(jobsResp.status()).toBe(200);
    const { data: jobs } = (await jobsResp.json()) as {
      data: Array<{
        config: {
          template?: string;
          to?: string[];
          templateData?: { ConfirmURL?: string };
          sealedTemplateData?: string;
        };
      }>;
    };

    const job = jobs.find(
      (j) =>
        j.config.template === "registration.html" &&
        j.config.to?.includes(email),
    );
    expect(job, "the registration confirmation email must have been queued").toBeTruthy();
    // The link is sealed out of templateData (spec 2026-12-18-14). The
    // side-car has no master key, so the envelope is a plaintext v3 one
    // ({"v":3,"alg":..,"data":{..}}) and can be read back here.
    const sealed = job?.config.sealedTemplateData
      ? (JSON.parse(job.config.sealedTemplateData) as { data?: { ConfirmURL?: string } }).data
      : undefined;
    const confirmURL = sealed?.ConfirmURL ?? job?.config.templateData?.ConfirmURL;
    expect(confirmURL).toBeTruthy();
    const token = (confirmURL as string).split("/").pop() as string;
    expect(token).toBeTruthy();

    await page.goto(`confirm-registration/${token}`);

    // The "confirmed" screen flashes, then the route auto-navigates after
    // 1.5s — wait for the real destination, not the flash.
    // "<first name>'s organization": the slug derives from the first name.
    await page.waitForURL(/\/orgs\/confirm[^/]*(\/|\?|$)/, { timeout: 15000 });
    expect(page.url()).not.toContain("/no-org");

    // Must NOT have bounced to login — the bug this spec fixes.
    expect(page.url()).not.toContain("/login");
    expect(page.url()).not.toContain("session_expired");

    // The session must be a real token, not the literal string "undefined"
    // (the root cause this spec fixes at the source: client.ts's setSession
    // used to be handed `data.accessToken === undefined` and dutifully
    // persisted it).
    const storedToken = await page.evaluate(() =>
      window.localStorage.getItem("solidping_session_token"),
    );
    expect(storedToken).toBeTruthy();
    expect(storedToken).not.toBe("undefined");

    // And the page must actually be authenticated and working: the org
    // dashboard shell renders for a signed-in user with real API access.
    await expect(page.getByTestId("app-sidebar")).toBeVisible({ timeout: 10000 });
  });
});
