import { test, expect } from "./fixtures";

// Issue #1467: an ICMP check on an instance whose workers cannot open an ICMP
// socket says so on the check form, names the missing `icmp` capability and
// links to the fix. The validate answer is mocked: whether the E2E server can
// ping depends on the host it runs on.

test.describe("icmp check on a server without an ICMP socket", () => {
  test("shows the icmp warning with the docs link before saving", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    await page.route("**/checks/validate", async (route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          valid: false,
          fields: [
            {
              name: "regions",
              code: "INVALID_PLACEMENT",
              message:
                "regions: no region can run this ICMP check: the workers of every candidate region report no `icmp` capability",
            },
          ],
          warnings: [
            {
              name: "regions",
              code: "REGION_NO_ICMP",
              severity: "warning",
              message:
                "this is an ICMP check, but default report no ICMP socket on their live workers (net.ipv4.ping_group_range does not cover the server",
            },
          ],
        }),
      });
    });

    await page.goto("orgs/test/checks/new?checkType=icmp");
    await expect(page.getByTestId("check-name-input")).toBeVisible();
    await page.getByTestId("check-host-input").fill("example.com");

    const warning = page.getByTestId("check-icmp-warning");
    await expect(warning).toBeVisible({ timeout: 15_000 });
    await expect(warning).toContainText("`icmp` capability");
    await expect(warning).toContainText("ping_group_range");

    const link = page.getByTestId("check-icmp-warning-link");
    await expect(link).toHaveAttribute("href", /^https:\/\/docs\.solidping\.io\/features\/check-types#icmp$/);
  });
});
