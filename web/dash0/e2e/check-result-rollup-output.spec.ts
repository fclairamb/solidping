import { test, expect } from "./fixtures";

// A rollup row keeps the output its results had in common. Its page must show
// that output like a raw result's page does. Rollups can't be created through
// the public API, so the check and the result are both mocked.

const CHECK_UID = "eeeeeeee-0000-7000-8000-000000000199";
const RESULT_UID = "eeeeeeee-0000-7000-8000-0000000001c7";

test.describe("Rollup result output", () => {
  for (const { name, type, output } of [
    {
      name: "shows the output kept by an hourly rollup",
      type: "http",
      output: { error: "connection refused" },
    },
    {
      name: "does not date the evaluation of an hourly rollup from its bucket start",
      type: "heartbeat",
      output: {
        evaluation: true,
        message: "Heartbeat overdue",
        lastSignalAt: "2026-12-19T22:00:00Z",
      },
    },
  ]) {
    test(name, async ({ authenticatedPage: page }) => {
      await page.route(
        (url) => url.pathname.endsWith(`/api/v1/orgs/test/checks/${CHECK_UID}`),
        (route) =>
          route.fulfill({
            json: { uid: CHECK_UID, name: "E2E rollup", slug: "e2e-rollup", type, enabled: true, config: {} },
          }),
      );
      await page.route(`**/api/v1/orgs/*/checks/*/results/${RESULT_UID}*`, (route) =>
        route.fulfill({
          json: {
            uid: RESULT_UID,
            checkUid: CHECK_UID,
            status: "down",
            periodType: "hour",
            periodStart: "2026-12-19T23:00:00Z",
            periodEnd: "2026-12-19T23:59:59.999Z",
            totalChecks: 1,
            successfulChecks: 0,
            output,
          },
        }),
      );

      await page.goto(`orgs/test/checks/${CHECK_UID}/results/${RESULT_UID}`);

      if (type === "http") {
        await expect(page.getByTestId("result-output")).toContainText("connection refused");
        return;
      }

      const card = page.getByTestId("evaluation-card");
      await expect(card).toContainText("Heartbeat overdue");
      await expect(card).not.toContainText("before this evaluation");
    });
  }
});
