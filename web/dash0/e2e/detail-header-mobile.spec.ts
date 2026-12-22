import { test, expect, API_BASE, DASH_BASE, uniqueStamp } from "./fixtures";
import type { Page } from "@playwright/test";

// fclairamb/solidping-business#209: on a phone the status page detail header
// kept its title and its five action buttons on one line. The buttons cannot
// shrink, so the title disappeared and the description wrapped to one word per
// line. The maintenance window and on-call schedule pages shared that header.
// Title and description must get the full width, with the actions below them.

const DESCRIPTION =
  "Live status of the acme service, published from an independent instance outside the monitored infrastructure.";

type DetailPage = {
  name: string;
  /** Prefix of the header's testids: `<prefix>-title`, `-description`, `-actions`. */
  prefix: string;
  collection: string;
  route: string;
  payload: (title: string, stamp: string) => Record<string, unknown>;
};

const DETAIL_PAGES: DetailPage[] = [
  {
    name: "status page",
    prefix: "status-page-detail",
    collection: "status-pages",
    route: "status-pages",
    payload: (title, stamp) => ({
      name: title,
      slug: `e2e-hdr-${stamp}`,
      description: DESCRIPTION,
      visibility: "public",
    }),
  },
  {
    name: "maintenance window",
    prefix: "mw-detail",
    collection: "maintenance-windows",
    route: "maintenance-windows",
    payload: (title) => ({
      title,
      description: DESCRIPTION,
      startAt: new Date(Date.now() + 24 * 3600_000).toISOString(),
      endAt: new Date(Date.now() + 25 * 3600_000).toISOString(),
      recurrence: "none",
    }),
  },
  {
    name: "on-call schedule",
    prefix: "oncall-detail",
    collection: "on-call-schedules",
    route: "on-call",
    payload: (title) => ({
      name: title,
      timezone: "UTC",
      rotationType: "weekly",
      handoffTime: "09:00",
      handoffWeekday: 1,
      startAt: new Date(Date.now() - 24 * 3600_000).toISOString(),
      userUids: [],
    }),
  },
];

async function login(page: Page): Promise<Record<string, string>> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  expect(resp.ok()).toBe(true);
  return { Authorization: `Bearer ${(await resp.json()).accessToken}` };
}

for (const detail of DETAIL_PAGES) {
  test(`${detail.name} detail header stacks on a phone and stays on one row on desktop`, async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const headers = await login(page);
    const stamp = uniqueStamp();
    const title = `Acme ${stamp}`;
    const collection = `${API_BASE}/api/v1/orgs/test/${detail.collection}`;

    const created = await page.request.post(collection, {
      headers,
      data: detail.payload(title, stamp),
    });
    expect(created.status(), await created.text()).toBeLessThan(300);
    const { uid } = (await created.json()) as { uid: string };

    try {
      const heading = page.getByTestId(`${detail.prefix}-title`);
      const description = page.getByTestId(`${detail.prefix}-description`);
      const actions = page.getByTestId(`${detail.prefix}-actions`);
      const boxes = async () => {
        const [h, d, a] = await Promise.all(
          [heading, description, actions].map((l) => l.boundingBox()),
        );
        if (!h || !d || !a) throw new Error("the header is not rendered");
        return { h, d, a };
      };

      await page.setViewportSize({ width: 390, height: 844 });
      await page.goto(`${DASH_BASE}/orgs/test/${detail.route}/${uid}`);
      await expect(heading).toHaveText(title);
      await expect(heading).toBeVisible();

      const phone = await boxes();
      // The whole title shows: its box is not cut by `truncate`.
      expect(
        await heading.evaluate((el) => el.scrollWidth - el.clientWidth),
      ).toBeLessThanOrEqual(1);
      expect(phone.d.width).toBeGreaterThan(300);
      expect(phone.a.y).toBeGreaterThanOrEqual(phone.d.y + phone.d.height);
      expect(phone.a.x + phone.a.width).toBeLessThanOrEqual(390);
      expect(
        await page.evaluate(
          () =>
            document.documentElement.scrollWidth -
            document.documentElement.clientWidth,
        ),
      ).toBeLessThanOrEqual(1);

      await page.setViewportSize({ width: 1280, height: 800 });
      await expect(page.getByTestId("app-sidebar")).toBeVisible();
      // Polled: the sidebar animates its width when the layout switches.
      await expect
        .poll(async () => {
          const { h, a } = await boxes();
          return a.y < h.y + h.height && a.x >= h.x + h.width;
        })
        .toBe(true);
    } finally {
      await page.request.delete(`${collection}/${uid}`, { headers });
    }
  });
}
