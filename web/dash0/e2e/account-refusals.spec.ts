import { test, expect, API_BASE } from "./fixtures";

/**
 * A refused sign-up or invitation says why, in the page's language, next to
 * the field at fault. The dashboard used to show the title of the 422 alone:
 * "Validation error", in English.
 *
 * The browser's own type="email" check accepts this address, the server
 * refuses it: that gap is how the refusal reaches the form.
 */
const REFUSED_EMAIL = "alice..smith@acme.com";

test.describe("Refused email address", () => {
  test("sign-up names the problem under the email field, in French", async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem("solidping_language", "fr"));
    await page.goto("orgs/test/register");

    const email = page.locator("#email");
    await email.fill(REFUSED_EMAIL);
    await page.locator("#password").fill("Strong-Pass-123!");
    const refused = page.waitForResponse((r) => r.url().endsWith("/api/v1/auth/register"));
    await page.getByRole("button", { name: "Créer un compte" }).click();
    expect((await refused).status()).toBe(422);

    await expect(page.getByTestId("register-email-error")).toHaveText("Saisissez une adresse e-mail valide.");
    await expect(email).toHaveAttribute("aria-invalid", "true");
    await expect(email).toBeFocused();
    // The message above is the only alert: no banner with the bare title.
    await expect(page.getByRole("alert")).toHaveCount(1);

    await email.fill("alice.smith@acme.com");
    await expect(page.getByTestId("register-email-error")).toHaveCount(0);
  });

  test("the invite dialog names the problem under the email field", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await page.goto("orgs/test/organization/invitations");
    await page.getByRole("button", { name: "Invite" }).click();

    const dialog = page.getByRole("dialog");
    const email = dialog.getByTestId("invitation-email-input");
    await email.fill(REFUSED_EMAIL);
    await dialog.getByRole("button", { name: "Send invitation" }).click();

    await expect(dialog.getByTestId("invitation-email-error")).toHaveText("Enter a valid email address.");
    await expect(email).toBeFocused();
    await expect(dialog.getByRole("alert")).toHaveCount(1);
  });

  test("a refused acceptance is translated on the invitation page", async ({ authenticatedPage, page }) => {
    const created = await authenticatedPage.request.post(`${API_BASE}/api/v1/orgs/test/invitations`, {
      data: { email: `refused-${Date.now()}@acme.com`, role: "user", expiresIn: "24h", app: "dash0" },
    });
    expect(created.status()).toBe(201);
    const { uid, token } = (await created.json()) as { uid: string; token: string };

    await page.addInitScript(() => localStorage.setItem("solidping_language", "fr"));
    await page.goto(`invite/${token}`);
    await page.locator("#password").fill("Strong-Pass-123!");

    // Revoked while the page is open: the acceptance is refused with a 404.
    const revoked = await authenticatedPage.request.delete(`${API_BASE}/api/v1/orgs/test/invitations/${uid}`);
    expect(revoked.ok()).toBe(true);
    await page.locator("button[type=submit]").click();

    await expect(page.getByRole("alert")).toHaveText("Ce lien d'invitation est invalide ou a expiré.");
  });
});
