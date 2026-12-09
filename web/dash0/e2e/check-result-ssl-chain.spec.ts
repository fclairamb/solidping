import { test, expect } from "./fixtures";

// fclairamb/solidping-business#145: a single result's page must render its
// output like the check page renders the last result. For an SSL check that
// means the certificate chain card, not the chain as raw JSON in the Output
// dump. Results can't be created through the public API, so the check and the
// result are both mocked.

const CHECK_UID = "eeeeeeee-0000-7000-8000-000000000145";
const RESULT_UID = "eeeeeeee-0000-7000-8000-0000000001aa";

test.describe("Result detail output cards", () => {
  test("an SSL result shows the certificate chain card", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    await page.route(
      (url) => url.pathname.endsWith(`/api/v1/orgs/test/checks/${CHECK_UID}`),
      (route) =>
        route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({
            uid: CHECK_UID,
            name: "E2E SSL chain",
            slug: "e2e-ssl-chain",
            type: "ssl",
            enabled: true,
            config: { host: "example.com" },
          }),
        }),
    );
    await page.route(`**/api/v1/orgs/*/checks/*/results/${RESULT_UID}*`, (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          uid: RESULT_UID,
          checkUid: CHECK_UID,
          status: "up",
          durationMs: 42,
          periodStart: "2026-12-04T09:00:00Z",
          periodType: "raw",
          output: {
            message: "certificate valid",
            chainVerified: true,
            chain: [
              {
                subject: "CN=example.com",
                issuer: "CN=E2E Intermediate CA",
                notAfter: "2027-03-01T00:00:00Z",
                daysRemaining: 87,
                signatureAlgorithm: "ECDSA-SHA256",
              },
              {
                subject: "CN=E2E Intermediate CA",
                issuer: "CN=E2E Root CA",
                notAfter: "2030-01-01T00:00:00Z",
                daysRemaining: 1119,
              },
            ],
            soonestExpiring: { subject: "CN=example.com", daysRemaining: 87 },
          },
        }),
      }),
    );

    await page.goto(`orgs/test/checks/${CHECK_UID}/results/${RESULT_UID}`);

    const card = page.getByTestId("ssl-chain-card");
    await expect(card).toBeVisible();
    await expect(card).toContainText("CN=E2E Intermediate CA");
    // The chain has its own card: the raw Output dump keeps the rest only.
    const dump = page.getByTestId("result-output");
    await expect(dump).toContainText("certificate valid");
    await expect(dump).not.toContainText("E2E Root CA");
    // The Output is a key/value table, one row per remaining key.
    await expect(dump.getByRole("row", { name: /chainVerified/ })).toContainText("true");

    // The whole raw result stays reachable, collapsed at the bottom.
    const raw = page.getByTestId("result-raw");
    await expect(raw).toBeHidden();
    await page.getByTestId("result-raw-toggle").click();
    await expect(raw).toContainText("E2E Root CA");
    await expect(raw).toContainText('"soonestExpiring"');
  });
});
