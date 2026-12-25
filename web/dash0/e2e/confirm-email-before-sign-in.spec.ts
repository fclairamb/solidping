import type { Page } from "@playwright/test";
import { test, expect } from "./fixtures";

// Spec 2026-12-25-02: a sign-up waiting for its email confirmation is told so
// at sign-in, and can have the email sent again. Needs the server started with
// SP_AUTH_REGISTRATION_EMAIL_PATTERN=".*" (see
// confirm-registration-no-org.spec.ts).

const PASSWORD = "Strong-Pass-123!";
const RESEND_PATH = "/api/v1/auth/resend-confirmation";

async function signUp(page: Page, email: string) {
  await page.goto("orgs/test/register");
  await page.locator("#email").fill(email);
  await page.locator("#password").fill(PASSWORD);
  await page.getByRole("button", { name: "Create account" }).click();
  await expect(page.getByTestId("register-confirmation-message")).toContainText(email);
}

async function signIn(page: Page, email: string, password: string) {
  await page.getByTestId("login-email").fill(email);
  await page.getByTestId("login-password").fill(password);
  await page.getByTestId("login-submit").click();
}

test.describe("Confirm the email before signing in", () => {
  test("the email can be sent again after signing up, and from sign-in", async ({ page }) => {
    const email = `alice-${Date.now()}@acme.com`;
    const button = page.getByTestId("resend-confirmation-button");
    const status = page.getByTestId("resend-confirmation-status");

    await page.clock.install();
    await signUp(page, email);

    // An email just left: the countdown is already running.
    await expect(page.getByTestId("confirmation-spam-hint")).toBeVisible();
    await expect(button).toBeDisabled();
    await expect(button).toHaveText(/\(\d+ s\)/);

    await page.clock.fastForward(61_000);
    await expect(button).toBeEnabled();
    await expect(button).toHaveText("Send it again");

    const [resend] = await Promise.all([
      page.waitForResponse((response) => response.url().endsWith(RESEND_PATH)),
      button.click(),
    ]);
    expect(resend.status()).toBe(200);
    expect(resend.request().postDataJSON()).toEqual({ email });
    await expect(status).toContainText(email);
    await expect(button).toBeDisabled();

    // Sign-in: a wrong password says nothing about the pending sign-up.
    await page.goto("orgs/test/login");
    await signIn(page, email, "not-the-password");
    await expect(page.getByTestId("login-error")).toHaveText("Wrong email, username or password.");
    await expect(button).toHaveCount(0);
    await expect(page.getByTestId("confirmation-spam-hint")).toHaveCount(0);

    // The right one, in another case, does.
    const typed = email.toUpperCase();
    await signIn(page, typed, PASSWORD);
    await expect(page.getByTestId("login-error")).toHaveText("Confirm your email address first.");
    await expect(page.getByTestId("confirmation-spam-hint")).toBeVisible();
    await expect(button).toBeEnabled();

    // It sends to the submitted address, not to what the input holds now.
    await page.getByTestId("login-email").fill("bob@acme.com");
    const [second] = await Promise.all([
      page.waitForResponse((response) => response.url().endsWith(RESEND_PATH)),
      button.click(),
    ]);
    expect(second.request().postDataJSON()).toEqual({ email: typed });
    await expect(status).toContainText(typed);

    // The next attempt clears it.
    await signIn(page, email, "not-the-password");
    await expect(page.getByTestId("login-error")).toHaveText("Wrong email, username or password.");
    await expect(button).toHaveCount(0);
  });

  test("a sign-in refusal is in the language of the page", async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem("solidping_language", "fr"));
    await page.goto("orgs/test/login");
    await signIn(page, "nobody@acme.com", "not-the-password");
    await expect(page.getByTestId("login-error")).toHaveText("Identifiant ou mot de passe incorrect.");
  });
});
